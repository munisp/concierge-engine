package partnerbridge

// HTTP surface for the LiveryOS event subscription. LiveryOS's outbox
// POSTs signed envelopes here; delivery is at-least-once with backoff +
// dead-letter on the LiveryOS side, so the status code contract matters:
//
//   - 200: processed, OR duplicate (ack so the outbox stops retrying)
//   - 400: bad signature / malformed / unknown topic / impossible
//     timestamp — retrying the same bytes can never succeed; the outbox
//     exhausts attempts and dead-letters for an operator. Correct: a
//     forged or broken event must not be retried forever.
//   - 422: projection conflict/order — the event is authentic but
//     contradicts CE's recorded state. Also dead-letter territory: a
//     human must reconcile the streams, a retry changes nothing.
//
// Authn is the HMAC signature itself (shared webhook secret); there is
// no bearer token on this route — the signature IS the credential.
//
// Phase AK hardening:
//   - Freshness window: an event claiming to have occurred more than
//     maxFutureSkew in the FUTURE is rejected (a replayed capture can be
//     old and still valid — dedupe handles those — but a future event is
//     a broken or forged producer).
//   - Counters: processed / duplicate_ack / rejected / projection_refused,
//     exposed read-only at GET /webhooks/liveryos/stats.
//
// Phase AL: one structured log line per event — event_id, type, tenant,
// result — so the CE log joins LiveryOS's request log on event ids.

import (
	"errors"
	"io"
	"log"
	"net/http"
	"sync/atomic"
	"time"

	"concierge-engine/services/core-api/internal/httpx"
)

func writeWebhookOK(w http.ResponseWriter, result string) {
	httpx.WriteJSON(w, http.StatusOK, map[string]string{"result": result})
}

func writeWebhookErr(w http.ResponseWriter, status int, code string) {
	httpx.WriteJSON(w, status, map[string]string{"error": code})
}

const maxWebhookBody = 1 << 20 // 1 MiB — events are small; cap abuse

// maxFutureSkew bounds how far an occurred_at may sit ahead of CE's
// clock before the event is refused as impossible.
const maxFutureSkew = 15 * time.Minute

// WebhookStats counts outcomes since boot (atomic; the JSON endpoint is
// the operator's "is the seam flowing" answer).
type WebhookStats struct {
	Processed         atomic.Int64
	DuplicateAck      atomic.Int64
	Rejected          atomic.Int64
	ProjectionRefused atomic.Int64
}

type webhookOptions struct {
	now      func() time.Time
	incident IncidentHook
	lead     PartnerLeadHook
}

// WebhookOption customizes the handler (tests inject a clock).
type WebhookOption func(*webhookOptions)

// WithWebhookClock injects the freshness-window clock (tests).
func WithWebhookClock(now func() time.Time) WebhookOption {
	return func(o *webhookOptions) { o.now = now }
}

// WithIncidentHook wires the Phase BF incident.reported action (usually
// CaseService.Open). Unwired + an authentic incident arrives = 422
// dead-letter, never a silent drop.
func WithIncidentHook(h IncidentHook) WebhookOption {
	return func(o *webhookOptions) { o.incident = h }
}

// WithPartnerLeadHook wires the Phase BF partnerlead.submitted action
// (usually LeadService.Capture with kind=partner).
func WithPartnerLeadHook(h PartnerLeadHook) WebhookOption {
	return func(o *webhookOptions) { o.lead = h }
}

func NewWebhookHandler(receiver *Receiver, projector *Projector, opts ...WebhookOption) (http.Handler, error) {
	if receiver == nil || projector == nil {
		return nil, errors.New("partnerbridge: webhook handler needs receiver + projector — half-wired is fail-closed")
	}
	cfg := webhookOptions{now: time.Now}
	for _, opt := range opts {
		opt(&cfg)
	}
	stats := &WebhookStats{}
	mux := http.NewServeMux()
	mux.HandleFunc("POST /webhooks/liveryos", func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(io.LimitReader(r.Body, maxWebhookBody))
		if err != nil {
			stats.Rejected.Add(1)
			writeWebhookErr(w, http.StatusBadRequest, "unreadable_body")
			return
		}
		ev, err := receiver.Accept(r.Header.Get("X-LiveryOS-Signature"), body)
		if errors.Is(err, ErrDuplicate) {
			stats.DuplicateAck.Add(1)
			writeWebhookOK(w, "duplicate_ack")
			return
		}
		if err != nil {
			stats.Rejected.Add(1)
			log.Printf("partnerbridge: event rejected: %v", err)
			writeWebhookErr(w, http.StatusBadRequest, "rejected")
			return
		}
		// Accept marked the event seen; any error answer below must undo
		// that, or LiveryOS's retry is acked as a duplicate and lost.
		fail := func(w http.ResponseWriter, id string, code int, msg string) {
			receiver.Forget(id)
			writeWebhookErr(w, code, msg)
		}
		// Freshness window (Phase AK): future-dated events are refused;
		// malformed timestamps can never succeed on retry either.
		occ, perr := time.Parse(time.RFC3339, ev.OccurredAt)
		if perr != nil || occ.After(cfg.now().Add(maxFutureSkew)) {
			stats.Rejected.Add(1)
			log.Printf("partnerbridge: event %s rejected: occurred_at %q out of window", ev.EventID, ev.OccurredAt)
			fail(w, ev.EventID, http.StatusBadRequest, "rejected")
			return
		}
		// Phase BF: action events route to domain hooks, never to the
		// projector — the projection thread stays pure (facts about
		// farmed-in bookings only).
		if handled, herr := handleAction(ev, cfg.incident, cfg.lead); handled {
			switch {
			case herr == nil:
				stats.Processed.Add(1)
				log.Printf("partnerbridge: event %s type=%s tenant=%s processed",
					ev.EventID, ev.Type, ev.Tenant)
				writeWebhookOK(w, "processed")
			case errors.Is(herr, errActionHookUnwired):
				stats.ProjectionRefused.Add(1)
				log.Printf("partnerbridge: event %s type=%s tenant=%s projection_refused: %v",
					ev.EventID, ev.Type, ev.Tenant, herr)
				fail(w, ev.EventID, http.StatusUnprocessableEntity, "projection_refused")
			case errors.Is(herr, httpx.ErrValidation):
				// Malformed payload: retrying the same bytes can never
				// succeed — dead-letter via 400.
				stats.Rejected.Add(1)
				log.Printf("partnerbridge: event %s type=%s tenant=%s rejected: %v",
					ev.EventID, ev.Type, ev.Tenant, herr)
				fail(w, ev.EventID, http.StatusBadRequest, "rejected")
			case errors.Is(herr, httpx.ErrConflict):
				// Domain idempotency: the fact is already recorded —
				// ack so the outbox stops retrying.
				stats.DuplicateAck.Add(1)
				writeWebhookOK(w, "duplicate_ack")
			default:
				// Internal failure: retryable. The hook is idempotent
				// on the event id, so a redelivery is safe.
				stats.Rejected.Add(1)
				log.Printf("partnerbridge: event %s type=%s tenant=%s hook_error: %v",
					ev.EventID, ev.Type, ev.Tenant, herr)
				fail(w, ev.EventID, http.StatusInternalServerError, "hook_error")
			}
			return
		}
		if err := projector.Apply(ev); err != nil {
			if errors.Is(err, ErrProjectionConflict) ||
				errors.Is(err, ErrProjectionOrder) {
				stats.ProjectionRefused.Add(1)
				log.Printf("partnerbridge: event %s type=%s tenant=%s projection_refused: %v",
					ev.EventID, ev.Type, ev.Tenant, err)
				fail(w, ev.EventID, http.StatusUnprocessableEntity, "projection_refused")
				return
			}
			stats.Rejected.Add(1)
			log.Printf("partnerbridge: event %s type=%s tenant=%s rejected: %v",
				ev.EventID, ev.Type, ev.Tenant, err)
			fail(w, ev.EventID, http.StatusBadRequest, "rejected")
			return
		}
		stats.Processed.Add(1)
		log.Printf("partnerbridge: event %s type=%s tenant=%s processed",
			ev.EventID, ev.Type, ev.Tenant)
		writeWebhookOK(w, "processed")
	})
	mux.HandleFunc("GET /webhooks/liveryos/stats", func(w http.ResponseWriter, r *http.Request) {
		httpx.WriteJSON(w, http.StatusOK, map[string]int64{
			"processed":          stats.Processed.Load(),
			"duplicate_ack":      stats.DuplicateAck.Load(),
			"rejected":           stats.Rejected.Load(),
			"projection_refused": stats.ProjectionRefused.Load(),
		})
	})
	return mux, nil
}
