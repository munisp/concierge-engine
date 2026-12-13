package partnerbridge

// Webhook receiver for LiveryOS outbox events (the CE subscriber the
// integration seam requires). LiveryOS delivers:
//
//	POST {event_id, type, tenant, occurred_at, payload}
//	X-LiveryOS-Signature: sha256=<hex hmac of raw body>
//
// Subscriber contract mirrored from the LiveryOS outbox: verify the
// HMAC signature over the RAW body, then dedupe on event_id — delivery
// is at-least-once, so the handler must see each event exactly once.
// Unknown topics are dropped, not processed: the allowlist is the
// contract.

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
)

// Topics CE subscribes to (must match LiveryOS CE_EVENT_TOPICS). The
// first five are projections (CE folds facts about bookings it farmed
// in); the last two are ACTION events (Phase BF reverse seam) routed to
// hooks — incidents open CE cases, fleet applications enter partner
// vetting. The projector never sees action events.
var AllowedTopics = map[string]bool{
	"booking.created":           true,
	"trip.assigned":             true,
	"trip.status_changed":       true,
	"invoice.paid":              true,
	"affiliate.statement_ready": true,
	"incident.reported":         true,
	"partnerlead.submitted":     true,
}

// ActionTopics are handled by hooks, not the projector.
var ActionTopics = map[string]bool{
	"incident.reported":     true,
	"partnerlead.submitted": true,
}

var (
	ErrBadSignature = errors.New("partnerbridge: bad webhook signature")
	ErrUnknownTopic = errors.New("partnerbridge: unknown event topic")
	ErrDuplicate    = errors.New("partnerbridge: duplicate event id")
)

// Event is a verified, deduplicated LiveryOS webhook.
type Event struct {
	EventID    string          `json:"event_id"`
	Type       string          `json:"type"`
	Tenant     string          `json:"tenant"`
	OccurredAt string          `json:"occurred_at"`
	Payload    json.RawMessage `json:"payload"`
}

// SeenStore dedupes event ids (Redis SET NX in prod, map in tests).
type SeenStore interface {
	// SeenAndMark returns true if the id was already seen.
	SeenAndMark(eventID string) bool
}

// SeenForgetter is the optional store capability that un-marks an event
// CE answered with an error, so LiveryOS's retry is processed again
// instead of being acked as a duplicate (and silently lost).
type SeenForgetter interface {
	Forget(eventID string)
}

// MapSeenStore is an in-memory SeenStore for tests/dev.
type MapSeenStore struct{ seen map[string]bool }

func NewMapSeenStore() *MapSeenStore { return &MapSeenStore{seen: map[string]bool{}} }

func (m *MapSeenStore) Forget(id string) { delete(m.seen, id) }

func (m *MapSeenStore) SeenAndMark(id string) bool {
	if m.seen[id] {
		return true
	}
	m.seen[id] = true
	return false
}

// Receiver verifies and routes LiveryOS webhooks.
type Receiver struct {
	secret string
	seen   SeenStore
}

func NewReceiver(secret string, seen SeenStore) (*Receiver, error) {
	if secret == "" {
		return nil, fmt.Errorf("%w: webhook secret required — an unverified event stream is an attack surface", ErrNotConfigured)
	}
	if seen == nil {
		return nil, fmt.Errorf("%w: seen store required for exactly-once delivery", ErrNotConfigured)
	}
	return &Receiver{secret: secret, seen: seen}, nil
}

// Verify checks the signature and returns the parsed event. The body
// must be the RAW request body — reserialization breaks the HMAC.
func (r *Receiver) Verify(signatureHeader string, body []byte) (*Event, error) {
	const prefix = "sha256="
	if !strings.HasPrefix(signatureHeader, prefix) {
		return nil, fmt.Errorf("%w: missing sha256 prefix", ErrBadSignature)
	}
	got, err := hex.DecodeString(strings.TrimPrefix(signatureHeader, prefix))
	if err != nil {
		return nil, fmt.Errorf("%w: undecodable signature", ErrBadSignature)
	}
	mac := hmac.New(sha256.New, []byte(r.secret))
	mac.Write(body)
	if !hmac.Equal(got, mac.Sum(nil)) {
		return nil, ErrBadSignature
	}
	var ev Event
	if err := json.Unmarshal(body, &ev); err != nil {
		return nil, fmt.Errorf("partnerbridge: malformed event: %w", err)
	}
	if ev.EventID == "" {
		return nil, fmt.Errorf("partnerbridge: event without event_id cannot be deduped — rejected")
	}
	if !AllowedTopics[ev.Type] {
		return nil, fmt.Errorf("%w: %q", ErrUnknownTopic, ev.Type)
	}
	if ev.Tenant == "" {
		return nil, fmt.Errorf("partnerbridge: event without tenant is unroutable")
	}
	return &ev, nil
}

// Forget un-marks an event that was accepted but not processed (CE
// answered 4xx/5xx), so its redelivery is handled rather than acked.
func (r *Receiver) Forget(eventID string) {
	if f, ok := r.seen.(SeenForgetter); ok && eventID != "" {
		f.Forget(eventID)
	}
}

// Accept verifies + dedupes. Returns ErrDuplicate for replays — the
// caller answers 200 (ack) without reprocessing.
func (r *Receiver) Accept(signatureHeader string, body []byte) (*Event, error) {
	ev, err := r.Verify(signatureHeader, body)
	if err != nil {
		return nil, err
	}
	if r.seen.SeenAndMark(ev.EventID) {
		return nil, ErrDuplicate
	}
	return ev, nil
}
