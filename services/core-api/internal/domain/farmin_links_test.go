package domain

import (
	"context"
	"testing"

	"concierge-engine/services/core-api/internal/partnerbridge"
)

type currencyBridge struct {
	fakeBridge
	asked string
}

func (c *currencyBridge) RequestQuote(ctx context.Context, q *partnerbridge.QuoteRequest) (*partnerbridge.Quote, error) {
	c.asked = q.Currency
	return c.fakeBridge.RequestQuote(ctx, q)
}

// A business with its own link quotes through it, in its market's currency;
// every other business keeps the default connection.
func TestFarmItemUsesTheBusinessOwnLink(t *testing.T) {
	def, store := farmFixtures()
	defB := &currencyBridge{fakeBridge: *def}
	defB.quote = &partnerbridge.Quote{QuoteID: "q_ng", AmountMinor: 4500000, Currency: "NGN"}
	defB.booking = &partnerbridge.Booking{BookingID: "bk_ng"}
	euro := &currencyBridge{fakeBridge: *def}
	euro.quote = &partnerbridge.Quote{QuoteID: "q_pt", AmountMinor: 9500, Currency: "EUR"}
	euro.booking = &partnerbridge.Booking{BookingID: "bk_pt"}

	svc, err := NewFarmInService(defB, "NG", store)
	if err != nil {
		t.Fatal(err)
	}
	if err := svc.AddBusinessLink("tejo", euro, "PT"); err != nil {
		t.Fatal(err)
	}
	if err := svc.AddBusinessLink("x", euro, "XX"); err == nil {
		t.Fatal("unknown market must be refused")
	}
	pt, err := svc.FarmItem(context.Background(), "tejo", farmRequest(), "it_1")
	if err != nil {
		t.Fatal(err)
	}
	if euro.asked != "EUR" || pt.BookingID != "bk_pt" || pt.Currency != "EUR" {
		t.Fatalf("linked business: asked %q, record %+v", euro.asked, pt)
	}
	ng, err := svc.FarmItem(context.Background(), "lagos", farmRequest(), "it_1")
	if err != nil {
		t.Fatal(err)
	}
	if defB.asked != "NGN" || ng.BookingID != "bk_ng" {
		t.Fatalf("default business: asked %q, record %+v", defB.asked, ng)
	}
}
