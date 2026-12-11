package partnerbridge

// HTTP surface for the LiveryOS event subscription. LiveryOS's outbox
// POSTs signed envelopes here; delivery is at-least-once with backoff +
// dead-letter on the LiveryOS side, so the status code contract matters:
//
//   - 200: processed, OR duplicate (ack so the outbox stops retrying)
//   - 400: bad signature / malformed / unknown topic — retrying the same
//     bytes can never succeed; the outbox exhausts attempts and
//     dead-letters for an operator. Correct: a forged or broken event
//     must not be retried forever.
//   - 422: projection conflict/order — the event is authentic but
//     contradicts CE's recorded state. Also dead-letter territory: a
//     human must reconcile the streams, a retry changes nothing.
//
// Authn is the HMAC signature itself (shared webhook secret); there is
// no bearer token on this route — the signature IS the credential.

import (
	"errors"
	"io"
	"net/http"

	"concierge-engine/services/core-api/internal/httpx"
)

func writeWebhookOK(w http.ResponseWriter, result string) {
	httpx.WriteJSON(w, http.StatusOK, map[string]string{"result": result})
}

func writeWebhookErr(w http.ResponseWriter, status int, code string) {
	httpx.WriteJSON(w, status, map[string]string{"error": code})
}

const maxWebhookBody = 1 << 20 // 1 MiB — events are small; cap abuse

func NewWebhookHandler(receiver *Receiver, projector *Projector) (http.Handler, error) {
	if receiver == nil || projector == nil {
		return nil, errors.New("partnerbridge: webhook handler needs receiver + projector — half-wired is fail-closed")
	}
	mux := http.NewServeMux()
	mux.HandleFunc("POST /webhooks/liveryos", func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(io.LimitReader(r.Body, maxWebhookBody))
		if err != nil {
			writeWebhookErr(w, http.StatusBadRequest, "unreadable_body")
			return
		}
		ev, err := receiver.Accept(r.Header.Get("X-LiveryOS-Signature"), body)
		if errors.Is(err, ErrDuplicate) {
			writeWebhookOK(w, "duplicate_ack")
			return
		}
		if err != nil {
			writeWebhookErr(w, http.StatusBadRequest, "rejected")
			return
		}
		if err := projector.Apply(ev); err != nil {
			if errors.Is(err, ErrProjectionConflict) ||
				errors.Is(err, ErrProjectionOrder) {
				writeWebhookErr(w, http.StatusUnprocessableEntity, "projection_refused")
				return
			}
			writeWebhookErr(w, http.StatusBadRequest, "rejected")
			return
		}
		writeWebhookOK(w, "processed")
	})
	return mux, nil
}
