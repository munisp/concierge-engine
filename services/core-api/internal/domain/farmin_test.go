package domain

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"concierge-engine/services/core-api/internal/model"
	"concierge-engine/services/core-api/internal/partnerbridge"
)

type fakeBridge struct {
	quote      *partnerbridge.Quote
	booking    *partnerbridge.Booking
	quoteErr   error
	bookingErr error
	quoteCalls int
	bookCalls  int
	lastIdem   string
}

func (f *fakeBridge) RequestQuote(ctx context.Context, q *partnerbridge.QuoteRequest) (*partnerbridge.Quote, error) {
	f.quoteCalls++
	if f.quoteErr != nil {
		return nil, f.quoteErr
	}
	return f.quote, nil
}

func (f *fakeBridge) CreateBooking(ctx context.Context, b *partnerbridge.BookingRequest) (*partnerbridge.Booking, error) {
	f.bookCalls++
	f.lastIdem = b.IdempotencyKey
	if f.bookingErr != nil {
		return nil, f.bookingErr
	}
	return f.booking, nil
}

func farmFixtures() (*fakeBridge, *partnerbridge.MapProjectionStore) {
	fb := &fakeBridge{
		quote: &partnerbridge.Quote{QuoteID: "q_1", AmountMinor: 2450,
			Currency: "EUR", ExpiresAt: "2026-12-12T00:00:00Z", Engine: "rate_engine"},
		booking: &partnerbridge.Booking{BookingID: "bk_1", Status: "created",
			Tenant: "lisboa_prime"},
	}
	return fb, partnerbridge.NewMapProjectionStore()
}

func farmRequest() *model.ServiceRequest {
	return &model.ServiceRequest{
		ID: "sr_1", TenantID: "t1", State: model.StateQuoting,
		Items: []model.ServiceItem{{
			ID: "it_1", Vertical: "transport",
			PickupAddress: "R. Augusta 120", DropoffAddress: "LIS Airport",
			PickupAt: time.Now().Add(24 * time.Hour).Unix(), Passengers: 2,
		}, {
			ID: "it_2", Vertical: "restaurant",
		}},
	}
}

func TestFarmInNeedsWiring(t *testing.T) {
	if _, err := NewFarmInService(nil, "PT", partnerbridge.NewMapProjectionStore()); err == nil {
		t.Fatal("nil bridge must refuse")
	}
	fb, store := farmFixtures()
	if _, err := NewFarmInService(fb, "XX", store); err == nil {
		t.Fatal("unknown market must refuse")
	}
	if _, err := NewFarmInService(fb, "PT", nil); err == nil {
		t.Fatal("nil projection store must refuse")
	}
}

func TestFarmItemHappyPath(t *testing.T) {
	fb, store := farmFixtures()
	svc, err := NewFarmInService(fb, "PT", store)
	if err != nil {
		t.Fatal(err)
	}
	rec, err := svc.FarmItem(context.Background(), "t1", farmRequest(), "it_1")
	if err != nil {
		t.Fatal(err)
	}
	if rec.BookingID != "bk_1" || rec.QuoteID != "q_1" ||
		rec.AmountMinor != 2450 || rec.Currency != "EUR" {
		t.Fatalf("bad record: %+v", rec)
	}
	if !strings.HasPrefix(fb.lastIdem, "fi-") {
		t.Fatalf("idempotency key must be deterministic fi-*, got %q", fb.lastIdem)
	}
}

func TestFarmItemIdempotentPerItem(t *testing.T) {
	fb, store := farmFixtures()
	svc, _ := NewFarmInService(fb, "PT", store)
	r1, err := svc.FarmItem(context.Background(), "t1", farmRequest(), "it_1")
	if err != nil {
		t.Fatal(err)
	}
	r2, err := svc.FarmItem(context.Background(), "t1", farmRequest(), "it_1")
	if err != nil {
		t.Fatal(err)
	}
	if r1 != r2 {
		t.Fatal("same item must replay the same record")
	}
	if fb.bookCalls != 1 {
		t.Fatalf("bridge booked %d times — replay must not double-book", fb.bookCalls)
	}
}

func TestFarmItemRefusals(t *testing.T) {
	fb, store := farmFixtures()
	svc, _ := NewFarmInService(fb, "PT", store)
	if _, err := svc.FarmItem(context.Background(), "t1", farmRequest(), "it_2"); err == nil ||
		!strings.Contains(err.Error(), "not farmable") {
		t.Fatalf("restaurant vertical must refuse, got %v", err)
	}
	if _, err := svc.FarmItem(context.Background(), "t1", farmRequest(), "it_99"); err == nil {
		t.Fatal("unknown item must refuse")
	}
	sr := farmRequest()
	sr.Items[0].DropoffAddress = ""
	if _, err := svc.FarmItem(context.Background(), "t1", sr, "it_1"); err == nil ||
		!strings.Contains(err.Error(), "pickup AND dropoff") {
		t.Fatalf("unlocated demand must refuse, got %v", err)
	}
}

func TestFarmItemBridgeFailurePropagates(t *testing.T) {
	fb, store := farmFixtures()
	fb.bookingErr = errors.New("supply unavailable")
	svc, _ := NewFarmInService(fb, "PT", store)
	if _, err := svc.FarmItem(context.Background(), "t1", farmRequest(), "it_1"); err == nil ||
		!strings.Contains(err.Error(), "supply unavailable") {
		t.Fatalf("bridge failure must surface, got %v", err)
	}
}

func TestFarmInStatusComesFromVerifiedProjection(t *testing.T) {
	fb, store := farmFixtures()
	svc, _ := NewFarmInService(fb, "PT", store)
	if _, err := svc.FarmItem(context.Background(), "t1", farmRequest(), "it_1"); err != nil {
		t.Fatal(err)
	}
	views := svc.ListForRequest("t1", "sr_1")
	if len(views) != 1 || views[0].Status != "created" {
		t.Fatalf("pre-event status must be honest 'created', got %+v", views)
	}
	store.PutFarmIn(&partnerbridge.FarmInProjection{
		BookingID: "bk_1", Tenant: "lisboa_prime", QuoteID: "q_1",
		AmountMinor: 2450, Currency: "EUR",
		Status: partnerbridge.FarmInSettled, InvoiceID: "inv_1",
	})
	views = svc.ListForRequest("t1", "sr_1")
	if views[0].Status != "settled" {
		t.Fatalf("status must fold from verified events, got %q", views[0].Status)
	}
	// other tenants see nothing
	if got := svc.ListForRequest("t2", "sr_1"); len(got) != 0 {
		t.Fatalf("tenant isolation broken: %+v", got)
	}
}

func TestDetailForItemFollowsLiveryOSEvents(t *testing.T) {
	fb, store := farmFixtures()
	svc, _ := NewFarmInService(fb, "PT", store)
	if _, ok := svc.DetailForItem("t1", "sr_1", "it_1"); ok {
		t.Fatal("nothing handed over yet")
	}
	if _, err := svc.FarmItem(context.Background(), "t1", farmRequest(), "it_1"); err != nil {
		t.Fatal(err)
	}
	d, ok := svc.DetailForItem("t1", "sr_1", "it_1")
	if !ok || d.BookingID != "bk_1" || d.Status != "created" || d.AmountMinor != 2450 || d.Currency != "EUR" {
		t.Fatalf("after hand-off: %+v", d)
	}
	store.PutFarmIn(&partnerbridge.FarmInProjection{BookingID: "bk_1", Status: partnerbridge.FarmInSettled,
		VehiclePlate: "AR-07-MZ", InvoiceID: "ACC-SINV-1"})
	d, _ = svc.DetailForItem("t1", "sr_1", "it_1")
	if d.Status != "settled" || d.VehiclePlate != "AR-07-MZ" || d.InvoiceID != "ACC-SINV-1" {
		t.Fatalf("after LiveryOS events: %+v", d)
	}
	if _, ok := svc.DetailForItem("t2", "sr_1", "it_1"); ok {
		t.Fatal("another business must not see it")
	}
}
