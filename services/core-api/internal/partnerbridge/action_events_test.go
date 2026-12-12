package partnerbridge

// Phase BF reverse seam: incident.reported -> case hook,
// partnerlead.submitted -> lead hook. Status-code contract: 200
// processed / duplicate_ack on domain idempotency conflict, 400 forged
// or malformed payload, 422 unwired hook, 500 retryable hook failure.

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"testing"
	"time"

	"concierge-engine/services/core-api/internal/httpx"
)

const actionSecret = "phase-bf-test-secret"

func buildActionHandler(t *testing.T, incident IncidentHook, lead PartnerLeadHook) http.Handler {
	t.Helper()
	r, err := NewReceiver(actionSecret, NewMapSeenStore())
	if err != nil {
		t.Fatal(err)
	}
	p, err := NewProjector(NewMapProjectionStore())
	if err != nil {
		t.Fatal(err)
	}
	h, err := NewWebhookHandler(r, p,
		WithIncidentHook(incident), WithPartnerLeadHook(lead))
	if err != nil {
		t.Fatal(err)
	}
	return h
}

func actionBody(t *testing.T, eventID, typ string, payload any) string {
	t.Helper()
	pl, err := json.Marshal(payload)
	if err != nil {
		t.Fatal(err)
	}
	ev := map[string]any{
		"event_id":    eventID,
		"type":        typ,
		"tenant":      "lisboa_prime",
		"occurred_at": time.Now().UTC().Format(time.RFC3339),
		"payload":     json.RawMessage(pl),
	}
	b, err := json.Marshal(ev)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestIncidentReportedOpensCase(t *testing.T) {
	var got IncidentPayload
	var gotTenant, gotIdem string
	calls := 0
	h := buildActionHandler(t,
		func(_ context.Context, tenantID string, pl IncidentPayload, eventID string) error {
			calls++
			got, gotTenant, gotIdem = pl, tenantID, eventID
			return nil
		}, nil)

	body := actionBody(t, "evt_incident_001", "incident.reported", IncidentPayload{
		CaseID: "lf_001", Ride: "ride-9", BookingID: "bk_0001",
		Reporter: "driver", Status: "LOST",
		Description: "black leather wallet left in rear seat"})
	if code := post(t, h, body, sign(actionSecret, body)); code != http.StatusOK {
		t.Fatalf("got %d, want 200", code)
	}
	if calls != 1 || got.CaseID != "lf_001" || got.BookingID != "bk_0001" ||
		gotTenant != "lisboa_prime" || gotIdem != "evt_incident_001" {
		t.Fatalf("hook got wrong args: calls=%d pl=%+v tenant=%s idem=%s",
			calls, got, gotTenant, gotIdem)
	}

	// Redelivery: receiver dedupe acks before the hook ever runs — the
	// outbox stops retrying and no second case opens.
	if code := post(t, h, body, sign(actionSecret, body)); code != http.StatusOK {
		t.Fatalf("redelivery: got %d, want 200 (duplicate_ack)", code)
	}
	if calls != 1 {
		t.Fatalf("hook ran %d times on redelivery, want 1", calls)
	}
}

func TestIncidentUnwiredHookDeadLetters(t *testing.T) {
	h := buildActionHandler(t, nil, nil)
	body := actionBody(t, "evt_incident_002", "incident.reported", IncidentPayload{
		CaseID: "lf_002", Ride: "ride-9", Reporter: "passenger",
		Status: "FOUND", Description: "phone found under seat"})
	if code := post(t, h, body, sign(actionSecret, body)); code != http.StatusUnprocessableEntity {
		t.Fatalf("got %d, want 422 (loud dead-letter, never silent drop)", code)
	}
}

func TestIncidentMalformedPayloadNeverRetries(t *testing.T) {
	h := buildActionHandler(t,
		func(context.Context, string, IncidentPayload, string) error { return nil }, nil)
	// case_id missing — the same bytes can never succeed.
	body := actionBody(t, "evt_incident_003", "incident.reported",
		map[string]string{"ride": "ride-9", "description": "wallet"})
	if code := post(t, h, body, sign(actionSecret, body)); code != http.StatusBadRequest {
		t.Fatalf("got %d, want 400", code)
	}
}

func TestIncidentHookConflictAcksAsDuplicate(t *testing.T) {
	h := buildActionHandler(t,
		func(context.Context, string, IncidentPayload, string) error {
			return httpx.ErrConflict // domain idempotency: already recorded
		}, nil)
	body := actionBody(t, "evt_incident_004", "incident.reported", IncidentPayload{
		CaseID: "lf_004", Ride: "ride-9", Reporter: "driver",
		Status: "LOST", Description: "umbrella"})
	if code := post(t, h, body, sign(actionSecret, body)); code != http.StatusOK {
		t.Fatalf("got %d, want 200 (duplicate_ack)", code)
	}
}

func TestIncidentHookFailureIsRetryable(t *testing.T) {
	h := buildActionHandler(t,
		func(context.Context, string, IncidentPayload, string) error {
			return errors.New("db down")
		}, nil)
	body := actionBody(t, "evt_incident_005", "incident.reported", IncidentPayload{
		CaseID: "lf_005", Ride: "ride-9", Reporter: "driver",
		Status: "LOST", Description: "wallet"})
	if code := post(t, h, body, sign(actionSecret, body)); code != http.StatusInternalServerError {
		t.Fatalf("got %d, want 500 (outbox backs off; idempotent hook absorbs)", code)
	}
}

func TestPartnerLeadSubmittedCapturesLead(t *testing.T) {
	var got PartnerLeadPayload
	var gotTenant, gotIdem string
	h := buildActionHandler(t, nil,
		func(_ context.Context, tenantID string, pl PartnerLeadPayload, eventID string) error {
			got, gotTenant, gotIdem = pl, tenantID, eventID
			return nil
		})
	body := actionBody(t, "evt_lead_001", "partnerlead.submitted", PartnerLeadPayload{
		ApplicationID: "pfa_001", FleetName: "Lagos Executive Rides",
		ContactName: "Adaeze Okafor", Phone: "+2348012345678",
		Market: "NG", FleetSize: 12, Notes: "airport corridor focus"})
	if code := post(t, h, body, sign(actionSecret, body)); code != http.StatusOK {
		t.Fatalf("got %d, want 200", code)
	}
	if got.ApplicationID != "pfa_001" || got.Market != "NG" ||
		got.FleetSize != 12 || gotTenant != "lisboa_prime" ||
		gotIdem != "evt_lead_001" {
		t.Fatalf("hook got wrong args: %+v tenant=%s idem=%s", got, gotTenant, gotIdem)
	}
}

func TestPartnerLeadUnwiredHookDeadLetters(t *testing.T) {
	h := buildActionHandler(t, nil, nil)
	body := actionBody(t, "evt_lead_002", "partnerlead.submitted", PartnerLeadPayload{
		ApplicationID: "pfa_002", FleetName: "Porto Prime",
		ContactName: "João Silva", Email: "joao@portoprime.pt", Market: "PT"})
	if code := post(t, h, body, sign(actionSecret, body)); code != http.StatusUnprocessableEntity {
		t.Fatalf("got %d, want 422", code)
	}
}

func TestPartnerLeadForgedSignatureRejected(t *testing.T) {
	called := false
	h := buildActionHandler(t, nil,
		func(context.Context, string, PartnerLeadPayload, string) error {
			called = true
			return nil
		})
	body := actionBody(t, "evt_lead_003", "partnerlead.submitted", PartnerLeadPayload{
		ApplicationID: "pfa_003", FleetName: "Evil Fleet",
		ContactName: "Mallory", Phone: "+351900000000", Market: "PT"})
	if code := post(t, h, body, sign("wrong-secret", body)); code != http.StatusBadRequest {
		t.Fatalf("got %d, want 400", code)
	}
	if called {
		t.Fatal("hook ran on a forged event")
	}
}

func TestActionEventsNeverReachProjector(t *testing.T) {
	// An action event must not create projection state — the money
	// thread stays pure.
	store := NewMapProjectionStore()
	r, err := NewReceiver(actionSecret, NewMapSeenStore())
	if err != nil {
		t.Fatal(err)
	}
	p, err := NewProjector(store)
	if err != nil {
		t.Fatal(err)
	}
	h, err := NewWebhookHandler(r, p,
		WithIncidentHook(func(context.Context, string, IncidentPayload, string) error { return nil }))
	if err != nil {
		t.Fatal(err)
	}
	body := actionBody(t, "evt_incident_006", "incident.reported", IncidentPayload{
		CaseID: "lf_006", Ride: "ride-9", BookingID: "bk_ghost",
		Reporter: "driver", Status: "LOST", Description: "bag"})
	if code := post(t, h, body, sign(actionSecret, body)); code != http.StatusOK {
		t.Fatalf("got %d, want 200", code)
	}
	if _, ok := store.GetFarmIn("bk_ghost"); ok {
		t.Fatal("action event leaked into the projection store")
	}
}
