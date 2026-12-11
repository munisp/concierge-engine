package partnerbridge

// Jev triage hook — the Go-side call into the LiveryOS Jev intake for
// concierge conversations that involve chauffeur demand. The routing
// discipline is identical to the LiveryOS guardrail: a decision is
// only as trustworthy as its provenance.
//
//   - engine "jev" with confidence >= threshold  -> may act (auto route)
//   - engine "fallback-rules"                     -> NEVER auto-acts,
//     regardless of what confidence-shaped number arrives; fallback
//     provenance means the cheap model was unavailable and keyword
//     rules answered. Keyword rules do not get to spend money.
//   - engine anything else                        -> rejected as unknown
//     provenance; the platform labels its engines.
//
// The payload sent to LiveryOS is pseudonymized by construction: a
// redact map replaces message text with a hashed reference before any
// wire call (mirrors the PII fence in the LiveryOS Jev client).

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
)

// TriageRequest is what CE sends for an inbound concierge message.
type TriageRequest struct {
	Tenant     string            `json:"tenant"`
	Channel    string            `json:"channel"`     // whatsapp | voice | portal | widget
	MessageRef string            `json:"message_ref"` // sha256 of the message, NOT the message
	Metadata   map[string]string `json:"metadata"`    // pseudonymized only
}

// TriageResponse mirrors the LiveryOS intake event payload.
type TriageResponse struct {
	Intent     string   `json:"intent"`
	Confidence *float64 `json:"confidence"` // nil = fallback provenance
	Complexity int      `json:"complexity"`
	Action     string   `json:"action"` // auto_quote | llm_assist | human
	Engine     string   `json:"engine"` // jev | fallback-rules
}

// Routing is what CE does with the triage answer.
type Routing string

const (
	RouteAuto      Routing = "auto_quote"
	RouteAssist    Routing = "llm_assist"
	RouteHuman     Routing = "human"
	RouteUntrusted Routing = "untrusted_provenance"
)

// TriageHook calls the LiveryOS Jev intake and applies the routing
// discipline. Transport is the shared partner Client.
type TriageHook struct {
	client           *Client
	autoMinThreshold float64
}

func NewTriageHook(c *Client, autoMinThreshold float64) (*TriageHook, error) {
	if c == nil {
		return nil, fmt.Errorf("%w: partner client required", ErrNotConfigured)
	}
	if autoMinThreshold <= 0 || autoMinThreshold > 1 {
		return nil, fmt.Errorf("%w: auto threshold must be in (0, 1]", ErrNotConfigured)
	}
	return &TriageHook{client: c, autoMinThreshold: autoMinThreshold}, nil
}

// RedactMessage hashes the raw message before any wire call — the
// concierge text never leaves CE for triage, only its reference does.
func RedactMessage(raw string) string {
	sum := sha256.Sum256([]byte(raw))
	return "sha256:" + hex.EncodeToString(sum[:])
}

// Route fetches a triage decision and maps it to a CE routing action
// with the provenance rules enforced.
func (h *TriageHook) Route(ctx context.Context, req *TriageRequest) (Routing, *TriageResponse, error) {
	if req.Tenant == "" || req.Channel == "" || req.MessageRef == "" {
		return RouteUntrusted, nil, fmt.Errorf("partnerbridge: tenant, channel and message_ref are required")
	}
	var out TriageResponse
	if err := h.client.post(ctx, "/api/partner/jev/triage", req, "", req.MessageRef, &out); err != nil {
		return RouteUntrusted, nil, err
	}
	r, err := h.routeLocal(&out)
	return r, &out, err
}

// RouteLocal applies the routing discipline to an already-fetched
// response (also used for cached decisions). Exported for auditability:
// the routing of any historical decision can be recomputed by hand.
func (h *TriageHook) RouteLocal(resp *TriageResponse) (Routing, error) {
	r, err := h.routeLocal(resp)
	return r, err
}

func (h *TriageHook) routeLocal(resp *TriageResponse) (Routing, error) {
	if resp == nil {
		return RouteUntrusted, fmt.Errorf("partnerbridge: nil triage response")
	}
	switch resp.Engine {
	case "jev":
		if resp.Intent == "unclear" {
			return RouteHuman, nil // "unclear" always goes to a human
		}
		conf := 0.0
		if resp.Confidence != nil {
			conf = *resp.Confidence
		}
		if resp.Action == "auto_quote" && conf >= h.autoMinThreshold {
			return RouteAuto, nil
		}
		if resp.Action == "auto_quote" || resp.Action == "llm_assist" {
			return RouteAssist, nil
		}
		return RouteHuman, nil
	case "fallback-rules":
		// Keyword rules NEVER auto-quote, no matter the action field.
		if resp.Action == "auto_quote" {
			return RouteAssist, nil // downgrade, loudly labeled
		}
		return RouteHuman, nil
	default:
		return RouteUntrusted, fmt.Errorf("partnerbridge: unknown engine provenance %q", resp.Engine)
	}
}

// MarshalRouting is a debug/audit helper producing the decision record
// CE logs into its decision log.
func MarshalRouting(r Routing, resp *TriageResponse) ([]byte, error) {
	return json.Marshal(map[string]any{
		"routing": r, "engine": resp.Engine, "action": resp.Action,
		"intent": resp.Intent, "confidence": resp.Confidence,
	})
}
