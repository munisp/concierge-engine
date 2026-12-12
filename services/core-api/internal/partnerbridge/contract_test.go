package partnerbridge

// Cross-repo contract tests: the fixtures under contracts/ce-liveryos/
// are checked into BOTH repos (concierge-engine and LiveryOS). Go-produced
// fixtures (quote/booking/triage requests) are verified byte-for-byte here
// and consumed by LiveryOS's tests/test_contract_ce.py; Python-produced
// fixtures (signed webhook envelopes, quote/triage responses) are consumed
// here and verified by LiveryOS's suite. A wire-format change must break
// one repo's CI — that is the point of the pack.
//
// Regenerate the Go-produced fixtures after a deliberate contract change:
//
//	REGEN=1 go test ./internal/partnerbridge -run TestWriteContractFixtures

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const fixtureDir = "../../../../contracts/ce-liveryos"

type fixtureFile struct {
	Note string `json:"note"`
	Body string `json:"body"`
	// booking fixture only: the Idempotency-Key header value (header, not body).
	IdempotencyKey string `json:"idempotency_key,omitempty"`
	// webhook fixtures only.
	Secret    string `json:"secret,omitempty"`
	Signature string `json:"signature,omitempty"`
}

func readFixture(t *testing.T, name string) fixtureFile {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(fixtureDir, name))
	if err != nil {
		t.Fatalf("read fixture %s: %v", name, err)
	}
	var f fixtureFile
	if err := json.Unmarshal(data, &f); err != nil {
		t.Fatalf("parse fixture %s: %v", name, err)
	}
	return f
}

func writeFixture(t *testing.T, name string, f fixtureFile) {
	t.Helper()
	data, err := json.MarshalIndent(f, "", "  ")
	if err != nil {
		t.Fatalf("marshal fixture %s: %v", name, err)
	}
	if err := os.WriteFile(filepath.Join(fixtureDir, name), append(data, '\n'), 0o644); err != nil {
		t.Fatalf("write fixture %s: %v", name, err)
	}
}

// canonical request values — LiveryOS's Python tests assert against the
// same literals, so they are the cross-language contract.
var (
	contractQuoteRequest = &QuoteRequest{
		Pickup:        "R. Augusta 120, Lisboa",
		Dropoff:       "Aeroporto Humberto Delgado",
		PickupAt:      "2026-12-12T09:30:00Z",
		Passengers:    2,
		ServiceType:   "transport",
		Currency:      "EUR",
		CorrelationID: "sr_00000000-0000-4000-8000-000000000001",
	}
	contractBookingRequest = &BookingRequest{
		QuoteID:       "q_0001",
		CorrelationID: "sr_00000000-0000-4000-8000-000000000001",
		Notes:         "VIP - meet & greet",
	}
	contractIdempotencyKey = "idem-00000000-0000-4000-8000-000000000001"
	contractTriageRequest  = &TriageRequest{
		Tenant:     "lisboa_prime",
		Channel:    "whatsapp",
		MessageRef: RedactMessage("bom dia, preciso de um carro amanha 9h30"),
		Metadata:   map[string]string{"lang": "pt"},
	}
)

func marshalFixture(t *testing.T, note string, v any) fixtureFile {
	t.Helper()
	body, err := json.Marshal(v)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	return fixtureFile{Note: note, Body: string(body)}
}

// TestWriteContractFixtures regenerates Go-produced fixtures. Gated on
// REGEN=1 so a normal test run only VERIFIES, never mutates the repo.
func TestWriteContractFixtures(t *testing.T) {
	if os.Getenv("REGEN") != "1" {
		t.Skip("set REGEN=1 to regenerate Go-produced contract fixtures")
	}
	writeFixture(t, "quote_request_pt.json",
		marshalFixture(t, "CE -> LiveryOS POST /api/partner/quotes (Go client marshal)", contractQuoteRequest))
	bf := marshalFixture(t, "CE -> LiveryOS POST /api/partner/bookings (Go client marshal); key travels in the Idempotency-Key header", contractBookingRequest)
	bf.IdempotencyKey = contractIdempotencyKey
	writeFixture(t, "booking_request.json", bf)
	writeFixture(t, "triage_request.json",
		marshalFixture(t, "CE -> LiveryOS POST /api/partner/jev/triage (Go TriageHook marshal)", contractTriageRequest))
}

// TestContractFixturesStable pins the Go marshal output to the checked-in
// fixtures — an accidental struct-tag change fails here and in LiveryOS CI.
func TestContractFixturesStable(t *testing.T) {
	cases := map[string]any{
		"quote_request_pt.json": contractQuoteRequest,
		"booking_request.json":  contractBookingRequest,
		"triage_request.json":   contractTriageRequest,
	}
	for name, v := range cases {
		want := readFixture(t, name)
		got := marshalFixture(t, "", v)
		if got.Body != want.Body {
			t.Errorf("%s drifted:\n got %s\nwant %s", name, got.Body, want.Body)
		}
	}
	if f := readFixture(t, "booking_request.json"); f.IdempotencyKey != contractIdempotencyKey {
		t.Errorf("booking fixture idempotency key drifted: %q", f.IdempotencyKey)
	}
}

// TestContractActionFixturesDecode: the Phase BF action fixtures must
// unmarshal into the hook payload structs — a Python-side field rename
// breaks CE's CI here, not production.
func TestContractActionFixturesDecode(t *testing.T) {
	inc := readFixture(t, "webhook_incident_reported.json")
	r, err := NewReceiver(inc.Secret, NewMapSeenStore())
	if err != nil {
		t.Fatal(err)
	}
	ev, err := r.Verify(inc.Signature, []byte(inc.Body))
	if err != nil {
		t.Fatalf("verify: %v", err)
	}
	var ip IncidentPayload
	if err := json.Unmarshal(ev.Payload, &ip); err != nil {
		t.Fatalf("incident payload decode: %v", err)
	}
	if ip.CaseID == "" || ip.Description == "" || ip.Status == "" {
		t.Fatalf("incident payload missing required fields: %+v", ip)
	}

	lead := readFixture(t, "webhook_partnerlead_submitted.json")
	r2, err := NewReceiver(lead.Secret, NewMapSeenStore())
	if err != nil {
		t.Fatal(err)
	}
	ev2, err := r2.Verify(lead.Signature, []byte(lead.Body))
	if err != nil {
		t.Fatalf("verify: %v", err)
	}
	var lp PartnerLeadPayload
	if err := json.Unmarshal(ev2.Payload, &lp); err != nil {
		t.Fatalf("partner lead payload decode: %v", err)
	}
	if lp.ApplicationID == "" || lp.FleetName == "" || lp.ContactName == "" {
		t.Fatalf("partner lead payload missing required fields: %+v", lp)
	}
	if lp.Phone == "" && lp.Email == "" {
		t.Fatal("partner lead payload carries no contact channel")
	}
}

// TestContractWebhookFixtures: Python (LiveryOS outbox) signed these bodies;
// the Go Receiver must verify them — the LiveryOS->CE direction end to end.
func TestContractWebhookFixtures(t *testing.T) {
	for _, name := range []string{
		"webhook_booking_created.json",
		"webhook_trip_assigned.json",
		"webhook_invoice_paid_ng.json",
		"webhook_incident_reported.json",
		"webhook_partnerlead_submitted.json",
	} {
		t.Run(name, func(t *testing.T) {
			f := readFixture(t, name)
			r, err := NewReceiver(f.Secret, NewMapSeenStore())
			if err != nil {
				t.Fatal(err)
			}
			ev, err := r.Verify(f.Signature, []byte(f.Body))
			if err != nil {
				t.Fatalf("verify Python-signed envelope: %v", err)
			}
			if !AllowedTopics[ev.Type] {
				t.Fatalf("fixture topic %q not allowlisted", ev.Type)
			}
			if _, err := r.Accept(f.Signature, []byte(f.Body)); err != nil {
				t.Fatalf("accept: %v", err)
			}
			if _, err := r.Accept(f.Signature, []byte(f.Body)); err != ErrDuplicate {
				t.Fatalf("at-least-once redelivery must dedupe, got %v", err)
			}
			// Tampered body must not verify.
			tampered := strings.Replace(f.Body, ev.EventID, "evt_tampered", 1)
			if _, err := r.Verify(f.Signature, []byte(tampered)); err == nil {
				t.Fatal("tampered body verified — HMAC is not binding")
			}
		})
	}
}

// TestContractQuoteResponses: Python built these responses from its rate
// engine; the Go client must accept them and keep enforcing its guards.
func TestContractQuoteResponses(t *testing.T) {
	t.Run("pt", func(t *testing.T) {
		f := readFixture(t, "quote_response_pt.json")
		hc := &fakeHTTP{status: 200, body: f.Body}
		c := newClient(t, hc)
		q, err := c.RequestQuote(context.Background(), contractQuoteRequest)
		if err != nil {
			t.Fatalf("quote against Python-built response: %v", err)
		}
		if q.QuoteID != "q_0001" || q.AmountMinor != 2450 || q.Currency != "EUR" {
			t.Fatalf("unexpected quote parse: %+v", q)
		}
	})
	t.Run("ng", func(t *testing.T) {
		f := readFixture(t, "quote_response_ng.json")
		hc := &fakeHTTP{status: 200, body: f.Body}
		c, err := NewClient("https://livery.example", "pk-test", "NG", hc)
		if err != nil {
			t.Fatal(err)
		}
		q, err := c.RequestQuote(context.Background(), &QuoteRequest{
			Pickup: "MMIA, Ikeja", Dropoff: "Eko Hotel, VI",
			PickupAt: "2026-12-12T18:00:00Z", Passengers: 1,
			ServiceType: "transport", Currency: "NGN",
			CorrelationID: "sr_00000000-0000-4000-8000-000000000002",
		})
		if err != nil {
			t.Fatalf("NG quote against Python-built response: %v", err)
		}
		if q.Currency != "NGN" {
			t.Fatalf("currency drift accepted: %+v", q)
		}
	})
	t.Run("drift refused", func(t *testing.T) {
		f := readFixture(t, "quote_response_pt.json")
		drifted := strings.Replace(f.Body, `"currency":"EUR"`, `"currency":"NGN"`, 1)
		hc := &fakeHTTP{status: 200, body: drifted}
		c := newClient(t, hc)
		if _, err := c.RequestQuote(context.Background(), contractQuoteRequest); err == nil {
			t.Fatal("currency drift in quote response accepted")
		}
	})
}

// TestContractTriageResponses: Python serialized these from its Jev intake;
// the Go TriageHook must route them per the provenance rules.
func TestContractTriageResponses(t *testing.T) {
	newHook := func(t *testing.T, body string) *TriageHook {
		t.Helper()
		c := newClient(t, &fakeHTTP{status: 200, body: body})
		h, err := NewTriageHook(c, 0.85)
		if err != nil {
			t.Fatal(err)
		}
		return h
	}
	req := &TriageRequest{Tenant: "lisboa_prime", Channel: "whatsapp", MessageRef: contractTriageRequest.MessageRef}

	t.Run("jev high confidence auto-quotes", func(t *testing.T) {
		f := readFixture(t, "triage_response_auto.json")
		r, _, err := newHook(t, f.Body).Route(context.Background(), req)
		if err != nil {
			t.Fatal(err)
		}
		if r != RouteAuto {
			t.Fatalf("jev 0.93 auto_quote must route auto, got %v", r)
		}
	})
	t.Run("fallback never auto-quotes", func(t *testing.T) {
		f := readFixture(t, "triage_response_fallback.json")
		r, out, err := newHook(t, f.Body).Route(context.Background(), req)
		if err != nil {
			t.Fatal(err)
		}
		if out.Confidence != nil {
			t.Fatal("fallback fixture must carry null confidence")
		}
		if r == RouteAuto {
			t.Fatal("fallback-rules auto_quote routed to AUTO — provenance rule broken")
		}
		if r != RouteAssist {
			t.Fatalf("fallback auto_quote must downgrade to assist, got %v", r)
		}
	})
}

// Flow-sequence fixtures (Phase AB): LiveryOS generated these by driving a
// REAL PartnerFlow lifecycle (quote -> booking -> trip.assigned ->
// invoice.paid) and signing every outbox row with the real webhook_deliver.
// Here we replay the envelopes through the real Receiver — the LiveryOS->CE
// direction of the seam, end to end, byte-for-byte.
type flowFixture struct {
	Secret         string `json:"secret"`
	Tenant         string `json:"tenant"`
	IdempotencyKey string `json:"idempotency_key"`
	QuoteResponse  struct {
		QuoteID     string `json:"quote_id"`
		AmountMinor int64  `json:"amount_minor"`
		Currency    string `json:"currency"`
	} `json:"quote_response"`
	BookingResponse struct {
		BookingID string `json:"booking_id"`
		Status    string `json:"status"`
		Tenant    string `json:"tenant"`
	} `json:"booking_response"`
	Events []struct {
		Type      string `json:"type"`
		Body      string `json:"body"`
		Signature string `json:"signature"`
	} `json:"events"`
}

func readFlowFixture(t *testing.T, name string) flowFixture {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(fixtureDir, name))
	if err != nil {
		t.Fatalf("read fixture %s: %v", name, err)
	}
	var f flowFixture
	if err := json.Unmarshal(data, &f); err != nil {
		t.Fatalf("parse fixture %s: %v", name, err)
	}
	return f
}

func TestContractFlowSequence(t *testing.T) {
	for _, name := range []string{"flow_pt_sequence.json", "flow_ng_sequence.json"} {
		t.Run(name, func(t *testing.T) {
			f := readFlowFixture(t, name)
			if len(f.Events) != 3 {
				t.Fatalf("sequence must have 3 events, got %d", len(f.Events))
			}
			r, err := NewReceiver(f.Secret, NewMapSeenStore())
			if err != nil {
				t.Fatal(err)
			}
			wantTypes := []string{"booking.created", "trip.assigned", "invoice.paid"}
			seenIDs := map[string]bool{}
			var bookingID string
			for i, fe := range f.Events {
				if fe.Type != wantTypes[i] {
					t.Fatalf("event %d type %q, want %q", i, fe.Type, wantTypes[i])
				}
				ev, err := r.Accept(fe.Signature, []byte(fe.Body))
				if err != nil {
					t.Fatalf("accept %s: %v", fe.Type, err)
				}
				if ev.Tenant != f.Tenant {
					t.Fatalf("tenant drift: %q vs %q", ev.Tenant, f.Tenant)
				}
				if seenIDs[ev.EventID] {
					t.Fatalf("duplicate event_id %s inside one sequence", ev.EventID)
				}
				seenIDs[ev.EventID] = true
				// at-least-once redelivery of the same envelope dedupes
				if _, err := r.Accept(fe.Signature, []byte(fe.Body)); err != ErrDuplicate {
					t.Fatalf("redelivery of %s must dedupe, got %v", fe.Type, err)
				}
				// tampered body must not verify
				tampered := strings.Replace(fe.Body, ev.EventID, "evt_tampered", 1)
				if _, err := r.Verify(fe.Signature, []byte(tampered)); err == nil {
					t.Fatalf("tampered %s body verified — HMAC is not binding", fe.Type)
				}
				// money/coherence thread
				var p struct {
					BookingID   string `json:"booking_id"`
					QuoteID     string `json:"quote_id"`
					AmountMinor int64  `json:"amount_minor"`
					Currency    string `json:"currency"`
				}
				if err := json.Unmarshal(ev.Payload, &p); err != nil {
					t.Fatalf("payload %s: %v", fe.Type, err)
				}
				if p.BookingID != f.BookingResponse.BookingID {
					t.Fatalf("%s payload booking %q != booking response %q",
						fe.Type, p.BookingID, f.BookingResponse.BookingID)
				}
				if i == 0 {
					bookingID = p.BookingID
					if p.QuoteID != f.QuoteResponse.QuoteID {
						t.Fatalf("booking.created quote %q != quote response %q",
							p.QuoteID, f.QuoteResponse.QuoteID)
					}
				}
				if fe.Type == "invoice.paid" {
					if p.AmountMinor != f.QuoteResponse.AmountMinor ||
						p.Currency != f.QuoteResponse.Currency {
						t.Fatalf("invoice settles %d %s, quote was %d %s — money thread broken",
							p.AmountMinor, p.Currency,
							f.QuoteResponse.AmountMinor, f.QuoteResponse.Currency)
					}
				}
			}
			if bookingID == "" {
				t.Fatal("booking.created carried no booking_id")
			}
		})
	}
}
