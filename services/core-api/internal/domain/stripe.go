// Stripe sandbox adapter (FR-P2): hosted Checkout Sessions keep the platform
// PCI SAQ-A — no PAN ever touches our servers. Pure stdlib: form-encoded API
// calls and HMAC-SHA256 webhook verification, no stripe-go dependency.
//
// Sandbox discipline: with CE_STRIPE_KEY unset the client is disabled and
// payment links fall back to the deterministic brand-hosted URL, so dev and
// CI never touch the network.
package domain

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"concierge-engine/services/core-api/internal/httpx"
	"concierge-engine/services/core-api/internal/model"
)

const stripeSignatureTolerance = 300 * time.Second

// ErrStripeDisabled marks calls into Stripe with no key configured (sandbox).
var ErrStripeDisabled = httpx.ErrValidation

type StripeClient struct {
	key           string
	base          string
	webhookSecret string
	hc            *http.Client
	now           func() time.Time
}

func NewStripeClient(key, base, webhookSecret string, now func() time.Time) *StripeClient {
	if base == "" {
		base = "https://api.stripe.com"
	}
	if now == nil {
		now = time.Now
	}
	return &StripeClient{
		key: key, base: strings.TrimSuffix(base, "/"), webhookSecret: webhookSecret,
		hc: &http.Client{Timeout: 10 * time.Second}, now: now,
	}
}

// Enabled reports whether live Stripe calls are configured.
func (c *StripeClient) Enabled() bool { return c != nil && c.key != "" }

// WebhookSecret exposes the endpoint secret for the webhook route.
func (c *StripeClient) WebhookSecret() string {
	if c == nil {
		return ""
	}
	return c.webhookSecret
}

// CreateCheckoutSession creates a hosted checkout session for an intent.
// Metadata carries tenant/quote/intent so the signed webhook can route back
// without trusting caller-supplied tenant headers. Idempotent on the intent's
// idempotency key via Stripe's Idempotency-Key header. Phase 15: locale
// (BCP-47 from the client profile) localizes the checkout page;
// customer_email pre-fills and feeds Stripe receipts. Phase 16: methods
// selects the market rails (iDEAL/SEPA/ACH/...); empty means card only.
// SCA/3DS2 for EU cards is enforced by Checkout itself.
// returnURL is where the guest lands after paying or cancelling (the tenant's public site); empty keeps the
// historical placeholder so offline tests stay network-free.
func (c *StripeClient) CreateCheckoutSession(ctx context.Context, intent *model.PaymentIntent, locale, customerEmail string, methods []string, returnURL string) (hostedURL, sessionID string, err error) {
	if !c.Enabled() {
		return "", "", ErrStripeDisabled
	}
	form := url.Values{
		"mode":                                   {"payment"},
		"success_url":                            {returnWith(returnURL, "https://pay.concierge.engine/success", "payment=received&session_id={CHECKOUT_SESSION_ID}")},
		"cancel_url":                             {returnWith(returnURL, "https://pay.concierge.engine/cancel", "payment=cancelled")},
		"line_items[0][quantity]":                {"1"},
		"line_items[0][price_data][currency]":    {strings.ToLower(intent.Currency)},
		"line_items[0][price_data][unit_amount]": {strconv.FormatInt(intent.AmountMinor, 10)},
		"line_items[0][price_data][product_data][name]": {"Concierge service — " + intent.Mode},
		"line_items[0][price_data][tax_behavior]":       {"inclusive"},
		"metadata[tenant_id]":                           {intent.TenantID},
		"metadata[quote_id]":                            {intent.QuoteID},
		"metadata[intent_id]":                           {intent.ID},
	}
	for i, m := range methods {
		form.Set("payment_method_types["+strconv.Itoa(i)+"]", m)
	}
	if locale != "" {
		form.Set("locale", locale)
	}
	if customerEmail != "" {
		form.Set("customer_email", customerEmail)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost,
		c.base+"/v1/checkout/sessions", strings.NewReader(form.Encode()))
	if err != nil {
		return "", "", err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Authorization", "Bearer "+c.key)
	req.Header.Set("Idempotency-Key", intent.IdempotencyKey)
	resp, err := c.hc.Do(req)
	if err != nil {
		return "", "", fmt.Errorf("stripe unreachable: %w", err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode != http.StatusOK {
		return "", "", fmt.Errorf("stripe %d: %s", resp.StatusCode, string(body[:min(len(body), 300)]))
	}
	var session struct {
		ID  string `json:"id"`
		URL string `json:"url"`
	}
	if err := json.Unmarshal(body, &session); err != nil || session.ID == "" || session.URL == "" {
		return "", "", fmt.Errorf("stripe: malformed session response")
	}
	return session.URL, session.ID, nil
}

// CreateFolioCheckoutSession (Phase 74) mints a hosted checkout for a
// partner folio's outstanding balance. Same PCI SAQ-A discipline as the
// guest flow; the metadata carries folio_id so the signed webhook routes
// the capture onto the folio's payment ledger, and success/cancel return
// to the folio's own public pay page.
func (c *StripeClient) CreateFolioCheckoutSession(ctx context.Context, intent *model.PaymentIntent, folioID, period, customerEmail, returnURL string) (hostedURL, sessionID string, err error) {
	if !c.Enabled() {
		return "", "", ErrStripeDisabled
	}
	form := url.Values{
		"mode":                                   {"payment"},
		"success_url":                            {returnURL},
		"cancel_url":                             {returnURL},
		"line_items[0][quantity]":                {"1"},
		"line_items[0][price_data][currency]":    {strings.ToLower(intent.Currency)},
		"line_items[0][price_data][unit_amount]": {strconv.FormatInt(intent.AmountMinor, 10)},
		"line_items[0][price_data][product_data][name]": {"Partner statement — " + period},
		"line_items[0][price_data][tax_behavior]":       {"inclusive"},
		"metadata[tenant_id]":                           {intent.TenantID},
		"metadata[intent_id]":                           {intent.ID},
		"metadata[folio_id]":                            {folioID},
	}
	if customerEmail != "" {
		form.Set("customer_email", customerEmail)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost,
		c.base+"/v1/checkout/sessions", strings.NewReader(form.Encode()))
	if err != nil {
		return "", "", err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Authorization", "Bearer "+c.key)
	req.Header.Set("Idempotency-Key", intent.IdempotencyKey)
	resp, err := c.hc.Do(req)
	if err != nil {
		return "", "", fmt.Errorf("stripe unreachable: %w", err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode != http.StatusOK {
		return "", "", fmt.Errorf("stripe %d: %s", resp.StatusCode, string(body[:min(len(body), 300)]))
	}
	var session struct {
		ID  string `json:"id"`
		URL string `json:"url"`
	}
	if err := json.Unmarshal(body, &session); err != nil || session.ID == "" || session.URL == "" {
		return "", "", fmt.Errorf("stripe: malformed session response")
	}
	return session.URL, session.ID, nil
}

// VerifyStripeSignature validates the Stripe-Signature header
// (t=<unix>,v1=<hex hmac-sha256 of "t.payload">) with a 5-minute tolerance.
// Constant-time compare; unsigned or stale payloads are rejected.
func VerifyStripeSignature(header string, payload []byte, secret string, now time.Time) bool {
	if secret == "" || header == "" {
		return false
	}
	var ts string
	var sigs []string
	for _, part := range strings.Split(header, ",") {
		kv := strings.SplitN(part, "=", 2)
		if len(kv) != 2 {
			continue
		}
		switch kv[0] {
		case "t":
			ts = kv[1]
		case "v1":
			sigs = append(sigs, kv[1])
		}
	}
	if ts == "" || len(sigs) == 0 {
		return false
	}
	tsUnix, err := strconv.ParseInt(ts, 10, 64)
	if err != nil {
		return false
	}
	if now.Unix()-tsUnix > int64(stripeSignatureTolerance/time.Second) ||
		tsUnix-now.Unix() > int64(stripeSignatureTolerance/time.Second) {
		return false // stale or future-dated: replay guard
	}
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(ts))
	mac.Write([]byte("."))
	mac.Write(payload)
	expected := mac.Sum(nil)
	for _, sig := range sigs {
		got, err := hex.DecodeString(sig)
		if err == nil && hmac.Equal(got, expected) {
			return true
		}
	}
	return false
}

// StripeEvent is the subset of a Stripe event the platform routes on.
type StripeEvent struct {
	Type      string
	SessionID string
	TenantID  string
	IntentID  string
	QuoteID   string
	FolioID   string // Phase 74: set on folio pay-page checkouts
}

// ParseStripeEvent extracts routing fields from a checkout.session event.
// Metadata comes from what CreateCheckoutSession attached — never from the
// client's request headers.
func ParseStripeEvent(payload []byte) (*StripeEvent, error) {
	var ev struct {
		Type string `json:"type"`
		Data struct {
			Object struct {
				ID       string `json:"id"`
				Metadata struct {
					TenantID string `json:"tenant_id"`
					IntentID string `json:"intent_id"`
					QuoteID  string `json:"quote_id"`
					FolioID  string `json:"folio_id"`
				} `json:"metadata"`
			} `json:"object"`
		} `json:"data"`
	}
	if err := json.Unmarshal(payload, &ev); err != nil {
		return nil, httpx.ErrValidation
	}
	out := &StripeEvent{
		Type: ev.Type, SessionID: ev.Data.Object.ID,
		TenantID: ev.Data.Object.Metadata.TenantID,
		IntentID: ev.Data.Object.Metadata.IntentID,
		QuoteID:  ev.Data.Object.Metadata.QuoteID,
		FolioID:  ev.Data.Object.Metadata.FolioID,
	}
	if out.Type == "" {
		return nil, httpx.ErrValidation
	}
	return out, nil
}

// CalculateTax estimates the tax on a net amount via Stripe Tax
// (Phase 17). Requires tax registrations in the tenant's Stripe dashboard;
// callers fall back to their flat rate on any failure. country is the
// customer country (ISO alpha-2); empty is accepted by Stripe only when
// the account has a default origin — callers should pass one.
func (c *StripeClient) CalculateTax(ctx context.Context, currency string, subtotalMinor int64, country string) (int64, error) {
	if !c.Enabled() {
		return 0, ErrStripeDisabled
	}
	form := url.Values{
		"currency":                         {strings.ToLower(currency)},
		"line_items[0][amount]":            {strconv.FormatInt(subtotalMinor, 10)},
		"line_items[0][reference]":         {"concierge-service"},
		"line_items[0][tax_behavior]":      {"exclusive"},
		"customer_details[address_source]": {"shipping"},
	}
	if country != "" {
		form.Set("customer_details[address][country]", country)
		form.Set("customer_details[address_source]", "billing")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost,
		c.base+"/v1/tax/calculations", strings.NewReader(form.Encode()))
	if err != nil {
		return 0, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Authorization", "Bearer "+c.key)
	req.Header.Set("Idempotency-Key", fmt.Sprintf("tax:%s:%d:%s", currency, subtotalMinor, country))
	resp, err := c.hc.Do(req)
	if err != nil {
		return 0, fmt.Errorf("stripe unreachable: %w", err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode != http.StatusOK {
		return 0, fmt.Errorf("stripe %d: %s", resp.StatusCode, string(body[:min(len(body), 300)]))
	}
	var calc struct {
		TaxAmountExclusive int64 `json:"tax_amount_exclusive"`
	}
	if err := json.Unmarshal(body, &calc); err != nil {
		return 0, fmt.Errorf("stripe: malformed calculation response")
	}
	return calc.TaxAmountExclusive, nil
}

// Refund initiates a full refund for a captured Checkout Session (Phase 15).
// The session id is expanded to its payment_intent, then refunded; Stripe
// confirms asynchronously via the charge.refunded webhook.
func (c *StripeClient) Refund(ctx context.Context, sessionID string) error {
	if !c.Enabled() {
		return ErrStripeDisabled
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet,
		c.base+"/v1/checkout/sessions/"+sessionID, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+c.key)
	resp, err := c.hc.Do(req)
	if err != nil {
		return fmt.Errorf("stripe unreachable: %w", err)
	}
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("stripe %d: %s", resp.StatusCode, string(raw[:min(len(raw), 300)]))
	}
	var session struct {
		PaymentIntent string `json:"payment_intent"`
	}
	if err := json.Unmarshal(raw, &session); err != nil || session.PaymentIntent == "" {
		return fmt.Errorf("stripe: session carries no payment_intent (not captured?)")
	}
	form := url.Values{"payment_intent": {session.PaymentIntent}}
	req, err = http.NewRequestWithContext(ctx, http.MethodPost,
		c.base+"/v1/refunds", strings.NewReader(form.Encode()))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Authorization", "Bearer "+c.key)
	req.Header.Set("Idempotency-Key", "refund:"+sessionID)
	resp, err = c.hc.Do(req)
	if err != nil {
		return fmt.Errorf("stripe unreachable: %w", err)
	}
	defer resp.Body.Close()
	raw, _ = io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("stripe %d: %s", resp.StatusCode, string(raw[:min(len(raw), 300)]))
	}
	return nil
}

// returnWith appends query to returnURL, or returns fallback (the historical placeholder) when no return URL is known.
func returnWith(returnURL, fallback, query string) string {
	if returnURL == "" {
		if strings.Contains(fallback, "/success") {
			return fallback + "?session_id={CHECKOUT_SESSION_ID}"
		}
		return fallback
	}
	sep := "?"
	if strings.Contains(returnURL, "?") {
		sep = "&"
	}
	return returnURL + sep + query
}
