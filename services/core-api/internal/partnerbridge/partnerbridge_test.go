package partnerbridge

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
)

// ---- fake transport ----

type fakeHTTP struct {
	status int
	body   string
	reqs   []*http.Request
}

func (f *fakeHTTP) Do(req *http.Request) (*http.Response, error) {
	f.reqs = append(f.reqs, req)
	return &http.Response{
		StatusCode: f.status,
		Body:       io.NopCloser(strings.NewReader(f.body)),
		Header:     make(http.Header),
	}, nil
}

func newClient(t *testing.T, hc HTTPClient) *Client {
	t.Helper()
	c, err := NewClient("https://livery.example", "pk-test", "PT", hc)
	if err != nil {
		t.Fatalf("NewClient: %v", err)
	}
	return c
}

// ---- client construction ----

func TestNewClientFailsClosed(t *testing.T) {
	if _, err := NewClient("http://livery.example", "pk", "PT", nil); err == nil {
		t.Fatal("http base URL accepted — must be https")
	}
	if _, err := NewClient("https://livery.example", "", "PT", nil); err == nil {
		t.Fatal("empty partner key accepted")
	}
	if _, err := NewClient("https://livery.example", "pk", "XX", nil); err == nil {
		t.Fatal("unknown market accepted")
	}
}

// ---- quotes ----

func TestRequestQuoteHappyPath(t *testing.T) {
	fh := &fakeHTTP{status: 200, body: `{"quote_id":"q1","amount_minor":2850,"currency":"EUR","expires_at":"2026-12-12T00:00:00Z","engine":"rate-engine"}`}
	c := newClient(t, fh)
	q, err := c.RequestQuote(context.Background(), &QuoteRequest{
		Pickup: "A", Dropoff: "B", PickupAt: "2026-12-12T10:00:00Z",
		Passengers: 2, ServiceType: "transport", Currency: "EUR",
		CorrelationID: "sr-1"})
	if err != nil {
		t.Fatalf("RequestQuote: %v", err)
	}
	if q.AmountMinor != 2850 || q.Currency != "EUR" {
		t.Fatalf("bad quote: %+v", q)
	}
	if got := fh.reqs[0].Header.Get("X-Api-Key"); got != "pk-test" {
		t.Fatalf("missing partner key header, got %q", got)
	}
}

func TestRequestQuoteCurrencyFence(t *testing.T) {
	c := newClient(t, &fakeHTTP{status: 200, body: `{}`})
	_, err := c.RequestQuote(context.Background(), &QuoteRequest{
		Pickup: "A", Dropoff: "B", PickupAt: "2026-12-12T10:00:00Z",
		Passengers: 1, ServiceType: "transport", Currency: "NGN",
		CorrelationID: "sr-1"})
	if err == nil || !strings.Contains(err.Error(), "fenced") {
		t.Fatalf("expected currency fence, got %v", err)
	}
}

func TestRequestQuoteRejectsNonFarmableService(t *testing.T) {
	c := newClient(t, &fakeHTTP{status: 200, body: `{}`})
	_, err := c.RequestQuote(context.Background(), &QuoteRequest{
		Pickup: "A", Dropoff: "B", PickupAt: "2026-12-12T10:00:00Z",
		Passengers: 1, ServiceType: "helicopter", Currency: "EUR",
		CorrelationID: "sr-1"})
	if err == nil || !strings.Contains(err.Error(), "not farmable") {
		t.Fatalf("expected farm-in fence, got %v", err)
	}
}

func TestRequestQuoteRejectsDriftedCurrencyAndBadAmount(t *testing.T) {
	fh := &fakeHTTP{status: 200, body: `{"quote_id":"q1","amount_minor":100,"currency":"NGN"}`}
	c := newClient(t, fh)
	_, err := c.RequestQuote(context.Background(), &QuoteRequest{
		Pickup: "A", Dropoff: "B", PickupAt: "2026-12-12T10:00:00Z",
		Passengers: 1, ServiceType: "transport", Currency: "EUR",
		CorrelationID: "sr-1"})
	if err == nil || !strings.Contains(err.Error(), "currency drift") {
		t.Fatalf("expected drift refusal, got %v", err)
	}
	fh.body = `{"quote_id":"q2","amount_minor":0,"currency":"EUR"}`
	_, err = c.RequestQuote(context.Background(), &QuoteRequest{
		Pickup: "A", Dropoff: "B", PickupAt: "2026-12-12T10:00:00Z",
		Passengers: 1, ServiceType: "transport", Currency: "EUR",
		CorrelationID: "sr-1"})
	if err == nil || !strings.Contains(err.Error(), "non-positive") {
		t.Fatalf("expected amount refusal, got %v", err)
	}
}

// ---- bookings ----

func TestCreateBookingRequiresIdempotencyKey(t *testing.T) {
	c := newClient(t, &fakeHTTP{status: 200, body: `{}`})
	_, err := c.CreateBooking(context.Background(), &BookingRequest{QuoteID: "q1"})
	if err == nil || !strings.Contains(err.Error(), "idempotency") {
		t.Fatalf("expected idempotency refusal, got %v", err)
	}
}

func TestCreateBookingSendsKeyAsHeader(t *testing.T) {
	fh := &fakeHTTP{status: 200, body: `{"booking_id":"bk-1","status":"confirmed","tenant":"acme"}`}
	c := newClient(t, fh)
	b, err := c.CreateBooking(context.Background(), &BookingRequest{
		QuoteID: "q1", CorrelationID: "sr-1", IdempotencyKey: "idem-sr-1-item-1"})
	if err != nil {
		t.Fatalf("CreateBooking: %v", err)
	}
	if b.BookingID != "bk-1" {
		t.Fatalf("bad booking: %+v", b)
	}
	if got := fh.reqs[0].Header.Get("Idempotency-Key"); got != "idem-sr-1-item-1" {
		t.Fatalf("idempotency key not sent as header, got %q", got)
	}
	var payload map[string]any
	if err := json.NewDecoder(fh.reqs[0].Body).Decode(&payload); err != nil {
		t.Fatal(err)
	}
	if _, leaked := payload["IdempotencyKey"]; leaked {
		t.Fatal("idempotency key leaked into body")
	}
}

func TestClientSurfacesAuthFailure(t *testing.T) {
	fh := &fakeHTTP{status: 403, body: `{"error":"scope"}`}
	c := newClient(t, fh)
	_, err := c.CreateBooking(context.Background(), &BookingRequest{
		QuoteID: "q1", IdempotencyKey: "k"})
	if err == nil || !strings.Contains(err.Error(), "rejected") {
		t.Fatalf("expected auth error, got %v", err)
	}
}

// ---- webhook receiver ----

func signBody(secret string, body []byte) string {
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write(body)
	return "sha256=" + hex.EncodeToString(mac.Sum(nil))
}

func webhookBody(t *testing.T, id, typ, tenant string) []byte {
	t.Helper()
	b, err := json.Marshal(map[string]any{
		"event_id": id, "type": typ, "tenant": tenant,
		"occurred_at": "2026-12-11T12:00:00Z",
		"payload":     map[string]any{"booking_id": "bk-1"}})
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestReceiverVerifiesSignature(t *testing.T) {
	r, err := NewReceiver("s3cret", NewMapSeenStore())
	if err != nil {
		t.Fatal(err)
	}
	body := webhookBody(t, "ev-1", "booking.created", "acme")
	ev, err := r.Accept(signBody("s3cret", body), body)
	if err != nil {
		t.Fatalf("Accept: %v", err)
	}
	if ev.EventID != "ev-1" || ev.Type != "booking.created" {
		t.Fatalf("bad event: %+v", ev)
	}
}

func TestReceiverRejectsTamperedBody(t *testing.T) {
	r, _ := NewReceiver("s3cret", NewMapSeenStore())
	body := webhookBody(t, "ev-1", "booking.created", "acme")
	sig := signBody("s3cret", body)
	tampered := webhookBody(t, "ev-1", "invoice.paid", "acme")
	if _, err := r.Accept(sig, tampered); !errors.Is(err, ErrBadSignature) {
		t.Fatalf("expected bad signature, got %v", err)
	}
}

func TestReceiverDedupesAtLeastOnceDelivery(t *testing.T) {
	r, _ := NewReceiver("s3cret", NewMapSeenStore())
	body := webhookBody(t, "ev-1", "booking.created", "acme")
	sig := signBody("s3cret", body)
	if _, err := r.Accept(sig, body); err != nil {
		t.Fatal(err)
	}
	if _, err := r.Accept(sig, body); !errors.Is(err, ErrDuplicate) {
		t.Fatalf("expected duplicate, got %v", err)
	}
}

func TestReceiverDropsUnknownTopicsAndMissingIds(t *testing.T) {
	r, _ := NewReceiver("s3cret", NewMapSeenStore())
	body := webhookBody(t, "ev-2", "admin.backdoor", "acme")
	if _, err := r.Accept(signBody("s3cret", body), body); !errors.Is(err, ErrUnknownTopic) {
		t.Fatalf("expected unknown topic, got %v", err)
	}
	noID := webhookBody(t, "", "booking.created", "acme")
	if _, err := r.Accept(signBody("s3cret", noID), noID); err == nil {
		t.Fatal("event without id accepted")
	}
}

func TestReceiverRequiresSecret(t *testing.T) {
	if _, err := NewReceiver("", NewMapSeenStore()); err == nil {
		t.Fatal("empty secret accepted")
	}
}

// ---- triage hook ----

func triageClient(t *testing.T, body string) *TriageHook {
	t.Helper()
	fh := &fakeHTTP{status: 200, body: body}
	h, err := NewTriageHook(newClient(t, fh), 0.80)
	if err != nil {
		t.Fatal(err)
	}
	return h
}

func TestTriageAutoQuoteOnlyWithJevAndConfidence(t *testing.T) {
	conf := 0.92
	resp := &TriageResponse{Intent: "transport", Confidence: &conf,
		Complexity: 1, Action: "auto_quote", Engine: "jev"}
	h := triageClient(t, `{}`)
	r, err := h.RouteLocal(resp)
	if err != nil || r != RouteAuto {
		t.Fatalf("expected auto, got %v %v", r, err)
	}
}

func TestTriageLowConfidenceDowngrades(t *testing.T) {
	conf := 0.50
	resp := &TriageResponse{Intent: "transport", Confidence: &conf,
		Complexity: 1, Action: "auto_quote", Engine: "jev"}
	h := triageClient(t, `{}`)
	r, _ := h.RouteLocal(resp)
	if r != RouteAssist {
		t.Fatalf("expected assist, got %v", r)
	}
}

func TestTriageFallbackNeverAutoQuotes(t *testing.T) {
	conf := 0.99 // even a fake-high number must not help
	resp := &TriageResponse{Intent: "transport", Confidence: &conf,
		Complexity: 1, Action: "auto_quote", Engine: "fallback-rules"}
	h := triageClient(t, `{}`)
	r, _ := h.RouteLocal(resp)
	if r == RouteAuto {
		t.Fatal("fallback-rules auto-quoted — provenance violation")
	}
	if r != RouteAssist {
		t.Fatalf("expected downgrade to assist, got %v", r)
	}
}

func TestTriageUnknownEngineRejected(t *testing.T) {
	resp := &TriageResponse{Intent: "transport", Action: "auto_quote",
		Engine: "gpt-guessed"}
	h := triageClient(t, `{}`)
	r, err := h.RouteLocal(resp)
	if r != RouteUntrusted || err == nil {
		t.Fatalf("expected untrusted, got %v %v", r, err)
	}
}

func TestTriageUnclearAlwaysHuman(t *testing.T) {
	conf := 0.99
	resp := &TriageResponse{Intent: "unclear", Confidence: &conf,
		Action: "auto_quote", Engine: "jev"}
	h := triageClient(t, `{}`)
	r, _ := h.RouteLocal(resp)
	if r != RouteHuman {
		t.Fatalf("expected human, got %v", r)
	}
}

func TestTriageRouteOverWire(t *testing.T) {
	h := triageClient(t, `{"intent":"transport","confidence":0.91,"complexity":1,"action":"auto_quote","engine":"jev"}`)
	r, resp, err := h.Route(context.Background(), &TriageRequest{
		Tenant: "acme", Channel: "whatsapp", MessageRef: RedactMessage("need a car")})
	if err != nil || r != RouteAuto || resp.Engine != "jev" {
		t.Fatalf("expected auto over wire, got %v %+v %v", r, resp, err)
	}
}

func TestRedactMessageIsOneWay(t *testing.T) {
	ref := RedactMessage("pick me up at the Ritz")
	if !strings.HasPrefix(ref, "sha256:") || strings.Contains(ref, "Ritz") {
		t.Fatalf("redaction leaks message: %q", ref)
	}
	if RedactMessage("pick me up at the Ritz") != ref {
		t.Fatal("redaction not deterministic")
	}
}

// Phase AL: the CE correlation id rides as X-Correlation-Id so logs on
// both sides of the seam join on one value.
func TestClientSendsCorrelationHeader(t *testing.T) {
	fh := &fakeHTTP{status: 200, body: `{"quote_id":"q1","amount_minor":2850,"currency":"EUR","expires_at":"2026-12-12T00:00:00Z","engine":"rate-engine"}`}
	c := newClient(t, fh)
	if _, err := c.RequestQuote(context.Background(), &QuoteRequest{
		Pickup: "A", Dropoff: "B", PickupAt: "2026-12-12T10:00:00Z",
		Passengers: 2, ServiceType: "transport", Currency: "EUR",
		CorrelationID: "sr-corr-1"}); err != nil {
		t.Fatal(err)
	}
	if got := fh.reqs[0].Header.Get("X-Correlation-Id"); got != "sr-corr-1" {
		t.Fatalf("correlation header: got %q", got)
	}
}
