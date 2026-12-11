package partnerbridge

import (
	"encoding/json"
	"errors"
	"testing"
)

func ev(t *testing.T, id, typ, tenant string, payload map[string]any) *Event {
	t.Helper()
	raw, err := json.Marshal(payload)
	if err != nil {
		t.Fatal(err)
	}
	return &Event{EventID: id, Type: typ, Tenant: tenant,
		OccurredAt: "2026-12-11T12:00:00Z", Payload: raw}
}

func createdPayload() map[string]any {
	return map[string]any{"booking_id": "bk_1", "quote_id": "q_1",
		"amount_minor": 2450, "currency": "EUR"}
}

func newProj(t *testing.T) (*Projector, ProjectionStore) {
	t.Helper()
	store := NewMapProjectionStore()
	p, err := NewProjector(store)
	if err != nil {
		t.Fatal(err)
	}
	return p, store
}

func TestProjectorNilStoreRefused(t *testing.T) {
	if _, err := NewProjector(nil); !errors.Is(err, ErrNotConfigured) {
		t.Fatalf("nil store must refuse, got %v", err)
	}
}

func TestProjectorHappyPathFoldsToSettled(t *testing.T) {
	p, store := newProj(t)
	if err := p.Apply(ev(t, "e1", "booking.created", "lisboa_prime", createdPayload())); err != nil {
		t.Fatal(err)
	}
	if err := p.Apply(ev(t, "e2", "trip.assigned", "lisboa_prime",
		map[string]any{"booking_id": "bk_1", "driver_id": "drv_1",
			"vehicle_plate": "12-AB-34"})); err != nil {
		t.Fatal(err)
	}
	if err := p.Apply(ev(t, "e3", "invoice.paid", "lisboa_prime",
		map[string]any{"booking_id": "bk_1", "invoice_id": "inv_1",
			"amount_minor": 2450, "currency": "EUR"})); err != nil {
		t.Fatal(err)
	}
	got, ok := store.GetFarmIn("bk_1")
	if !ok {
		t.Fatal("projection missing")
	}
	if got.Status != FarmInSettled || got.DriverID != "drv_1" ||
		got.InvoiceID != "inv_1" || got.AmountMinor != 2450 {
		t.Fatalf("bad fold: %+v", got)
	}
}

func TestProjectorReplaysAreIdempotent(t *testing.T) {
	p, store := newProj(t)
	e1 := ev(t, "e1", "booking.created", "lisboa_prime", createdPayload())
	// Receiver dedupes by event_id, but a redelivery with a NEW event_id
	// carrying the SAME facts must still be a no-op, not an error.
	e1b := ev(t, "e1b", "booking.created", "lisboa_prime", createdPayload())
	for _, e := range []*Event{e1, e1b} {
		if err := p.Apply(e); err != nil {
			t.Fatalf("same-fact replay must be a no-op: %v", err)
		}
	}
	got, _ := store.GetFarmIn("bk_1")
	if got.Status != FarmInCreated {
		t.Fatalf("replay mutated state: %+v", got)
	}
}

func TestProjectorContradictionRefused(t *testing.T) {
	p, _ := newProj(t)
	if err := p.Apply(ev(t, "e1", "booking.created", "lisboa_prime", createdPayload())); err != nil {
		t.Fatal(err)
	}
	drifted := map[string]any{"booking_id": "bk_1", "quote_id": "q_1",
		"amount_minor": 9999, "currency": "EUR"}
	err := p.Apply(ev(t, "e2", "booking.created", "lisboa_prime", drifted))
	if !errors.Is(err, ErrProjectionConflict) {
		t.Fatalf("contradicting facts must conflict, got %v", err)
	}
}

func TestProjectorOrderEnforced(t *testing.T) {
	p, _ := newProj(t)
	err := p.Apply(ev(t, "e1", "trip.assigned", "lisboa_prime",
		map[string]any{"booking_id": "bk_x", "driver_id": "d"}))
	if !errors.Is(err, ErrProjectionOrder) {
		t.Fatalf("assign before create must be an order violation, got %v", err)
	}
	if err := p.Apply(ev(t, "e2", "booking.created", "lisboa_prime", createdPayload())); err != nil {
		t.Fatal(err)
	}
	err = p.Apply(ev(t, "e3", "invoice.paid", "lisboa_prime",
		map[string]any{"booking_id": "bk_1", "invoice_id": "inv_1",
			"amount_minor": 2450, "currency": "EUR"}))
	if !errors.Is(err, ErrProjectionOrder) {
		t.Fatalf("settle before assign must be an order violation, got %v", err)
	}
}

func TestProjectorMoneyThreadChecked(t *testing.T) {
	p, _ := newProj(t)
	_ = p.Apply(ev(t, "e1", "booking.created", "lisboa_prime", createdPayload()))
	_ = p.Apply(ev(t, "e2", "trip.assigned", "lisboa_prime",
		map[string]any{"booking_id": "bk_1", "driver_id": "d",
			"vehicle_plate": "P"}))
	err := p.Apply(ev(t, "e3", "invoice.paid", "lisboa_prime",
		map[string]any{"booking_id": "bk_1", "invoice_id": "inv_1",
			"amount_minor": 2451, "currency": "EUR"}))
	if !errors.Is(err, ErrProjectionConflict) {
		t.Fatalf("settlement != booked amount must conflict, got %v", err)
	}
	err = p.Apply(ev(t, "e4", "invoice.paid", "lisboa_prime",
		map[string]any{"booking_id": "bk_1", "invoice_id": "inv_1",
			"amount_minor": 2450, "currency": "USD"}))
	if !errors.Is(err, ErrProjectionConflict) {
		t.Fatalf("currency drift must conflict, got %v", err)
	}
}

func TestProjectorReassignmentConflict(t *testing.T) {
	p, _ := newProj(t)
	_ = p.Apply(ev(t, "e1", "booking.created", "lisboa_prime", createdPayload()))
	assign := func(driver string) error {
		return p.Apply(ev(t, "e2", "trip.assigned", "lisboa_prime",
			map[string]any{"booking_id": "bk_1", "driver_id": driver,
				"vehicle_plate": "P"}))
	}
	if err := assign("drv_1"); err != nil {
		t.Fatal(err)
	}
	if err := assign("drv_1"); err != nil {
		t.Fatalf("same-driver replay must be a no-op: %v", err)
	}
	if err := assign("drv_2"); !errors.Is(err, ErrProjectionConflict) {
		t.Fatalf("different-driver reassignment must conflict, got %v", err)
	}
}

func TestProjectorMalformedPayload(t *testing.T) {
	p, _ := newProj(t)
	e := &Event{EventID: "e1", Type: "booking.created",
		Tenant: "lisboa_prime", Payload: json.RawMessage(`{"oops": true}`)}
	if err := p.Apply(e); !errors.Is(err, ErrProjectionConflict) {
		t.Fatalf("missing fields must conflict, got %v", err)
	}
	e2 := &Event{EventID: "e2", Type: "booking.created",
		Tenant: "lisboa_prime", Payload: json.RawMessage(`not json`)}
	if err := p.Apply(e2); !errors.Is(err, ErrProjectionConflict) {
		t.Fatalf("malformed payload must conflict, got %v", err)
	}
}

func TestProjectorUnknownTopic(t *testing.T) {
	p, _ := newProj(t)
	err := p.Apply(ev(t, "e1", "trip.status_changed", "lisboa_prime",
		map[string]any{"booking_id": "bk_1"}))
	if !errors.Is(err, ErrUnknownTopic) {
		t.Fatalf("unprojectable topic must be refused, got %v", err)
	}
}

func stmtPayload() map[string]any {
	return map[string]any{
		"partner_ref": "aff-01", "statement_id": "stmt_abc123",
		"line_count": 3, "unpriced_lines": []string{"B-9"},
		"nets":     map[string]any{"EUR": -2200, "NGN": 3500},
		"markdown": "# Affiliate Settlement Statement",
	}
}

func TestProjectorStatementFoldsAndReplays(t *testing.T) {
	p, store := newProj(t)
	if err := p.Apply(ev(t, "e1", "affiliate.statement_ready", "lisboa_prime", stmtPayload())); err != nil {
		t.Fatal(err)
	}
	sp, ok := store.GetStatement("stmt_abc123")
	if !ok {
		t.Fatal("statement not projected")
	}
	if sp.PartnerRef != "aff-01" || sp.LineCount != 3 || sp.UnpricedCount != 1 {
		t.Fatalf("bad projection: %+v", sp)
	}
	if sp.Nets["EUR"] != -2200 || sp.Nets["NGN"] != 3500 {
		t.Fatalf("nets must be per-currency, got %+v", sp.Nets)
	}
	// identical replay = idempotent no-op
	if err := p.Apply(ev(t, "e2", "affiliate.statement_ready", "lisboa_prime", stmtPayload())); err != nil {
		t.Fatalf("replay must be a no-op, got %v", err)
	}
}

func TestProjectorStatementContradictionRefused(t *testing.T) {
	p, _ := newProj(t)
	if err := p.Apply(ev(t, "e1", "affiliate.statement_ready", "lisboa_prime", stmtPayload())); err != nil {
		t.Fatal(err)
	}
	bad := stmtPayload()
	bad["nets"] = map[string]any{"EUR": -9999} // same id, different money
	err := p.Apply(ev(t, "e2", "affiliate.statement_ready", "lisboa_prime", bad))
	if !errors.Is(err, ErrProjectionConflict) {
		t.Fatalf("money drift on same statement id must conflict, got %v", err)
	}
}

func TestProjectorStatementMissingFieldsRefused(t *testing.T) {
	p, _ := newProj(t)
	err := p.Apply(ev(t, "e1", "affiliate.statement_ready", "lisboa_prime",
		map[string]any{"partner_ref": "aff-01"}))
	if !errors.Is(err, ErrProjectionConflict) {
		t.Fatalf("missing statement_id must refuse, got %v", err)
	}
}
