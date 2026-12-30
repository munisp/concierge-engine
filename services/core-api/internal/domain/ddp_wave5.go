package domain

// DDPortugal, the rows that were partly done (2026-12-30):
//   - KPI-01: share of bookings captured in the platform, against the business's own baseline and target;
//   - NFR-03: the business's own privacy notice on its website, with the keeping periods it has set;
//   - NFR-10: every connected service's state in one place, with what staff do by hand when one is down;
//   - FIN-07: issue the certified invoice in InvoiceXpress (Portuguese certified invoicing) and record its
//     number, ATCUD and link against the statement or booking.

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"sync"
	"time"

	"concierge-engine/services/core-api/internal/httpx"
	"concierge-engine/services/core-api/internal/model"
)

const (
	settingsKPI       = "kpi_capture"
	settingsPrivacy   = "privacy_notice"
	settingsFallbacks = "fallbacks"
)

func (s *Services) getSettingsJSON(ctx context.Context, tenantID, name string, out any) (bool, error) {
	raw, err := s.Store.Settings().Get(ctx, tenantID, name)
	if errors.Is(err, httpx.ErrNotFound) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return true, json.Unmarshal(raw, out)
}

func (s *Services) putSettingsJSON(ctx context.Context, tenantID, name string, v any) error {
	raw, err := json.Marshal(v)
	if err != nil {
		return err
	}
	return s.Store.Settings().Put(ctx, tenantID, name, raw)
}

// ------------------------------------------------------------------ KPI-01

// KPISettings: the business's starting point and goal for bookings captured in the platform, and the bookings
// it still took outside the platform each month (phone notes, spreadsheets), so the share can be measured.
type KPISettings struct {
	BaselinePct float64        `json:"baseline_pct"`
	TargetPct   float64        `json:"target_pct"`
	Outside     map[string]int `json:"outside"` // "YYYY-MM" -> bookings handled outside the platform
	UpdatedAt   time.Time      `json:"updated_at"`
}

type KPIMonth struct {
	Month       string  `json:"month"`
	InPlatform  int     `json:"in_platform"`
	Outside     int     `json:"outside"`
	SharePct    float64 `json:"share_pct"` // -1 = no bookings that month
	MeetsTarget bool    `json:"meets_target"`
}

type KPICapture struct {
	KPISettings
	Months []KPIMonth `json:"months"`
}

func (s *Services) KPISettingsGet(ctx context.Context, tenantID string) (*KPISettings, error) {
	out := &KPISettings{Outside: map[string]int{}}
	if _, err := s.getSettingsJSON(ctx, tenantID, settingsKPI, out); err != nil {
		return nil, err
	}
	if out.Outside == nil {
		out.Outside = map[string]int{}
	}
	return out, nil
}

func (s *Services) KPISettingsPut(ctx context.Context, tenantID, actor string, in *KPISettings) (*KPISettings, error) {
	if in.BaselinePct < 0 || in.BaselinePct > 100 || in.TargetPct < 0 || in.TargetPct > 100 || len(in.Outside) > 120 {
		return nil, httpx.ErrValidation
	}
	for m, n := range in.Outside {
		if _, err := time.Parse("2006-01", m); err != nil || n < 0 || n > 1_000_000 {
			return nil, httpx.ErrValidation
		}
	}
	in.UpdatedAt = s.Now()
	if err := s.putSettingsJSON(ctx, tenantID, settingsKPI, in); err != nil {
		return nil, err
	}
	s.Audit.Log(ctx, tenantID, actor, "kpi.settings_updated", "tenant", tenantID, map[string]any{"baseline_pct": in.BaselinePct, "target_pct": in.TargetPct})
	return in, nil
}

// KPICaptureReport: per month, bookings made in the platform (cancelled ones included: they were captured) and
// the bookings the business recorded as handled outside it.
func (s *Services) KPICaptureReport(ctx context.Context, tenantID string, months int) (*KPICapture, error) {
	if months <= 0 || months > 24 {
		months = 6
	}
	st, err := s.KPISettingsGet(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	t, err := s.Store.Tenants().Get(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	zone := TenantZone(t, "")
	now := s.Now().In(zone)
	first := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, zone).AddDate(0, -(months - 1), 0)
	counts := map[string]int{}
	bookings, err := s.Store.Bookings().List(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	for _, b := range bookings {
		if c := b.CreatedAt.In(zone); !c.Before(first) {
			counts[c.Format("2006-01")]++
		}
	}
	rep := &KPICapture{KPISettings: *st}
	for i := 0; i < months; i++ {
		m := first.AddDate(0, i, 0).Format("2006-01")
		row := KPIMonth{Month: m, InPlatform: counts[m], Outside: st.Outside[m], SharePct: -1}
		if tot := row.InPlatform + row.Outside; tot > 0 {
			row.SharePct = float64(int(float64(row.InPlatform)*1000/float64(tot)+0.5)) / 10
			row.MeetsTarget = st.TargetPct > 0 && row.SharePct >= st.TargetPct
		}
		rep.Months = append(rep.Months, row)
	}
	return rep, nil
}

// ------------------------------------------------------------------ NFR-03

// PrivacyNotice: the business's own words for its website's privacy page (lang -> text, blank line = new
// paragraph). The page also lists how long the business keeps each kind of record, from its retention settings.
type PrivacyNotice struct {
	Text      map[string]string `json:"text"`
	UpdatedAt time.Time         `json:"updated_at"`
}

func (s *Services) PrivacyNoticeGet(ctx context.Context, tenantID string) (*PrivacyNotice, error) {
	out := &PrivacyNotice{Text: map[string]string{}}
	if _, err := s.getSettingsJSON(ctx, tenantID, settingsPrivacy, out); err != nil {
		return nil, err
	}
	if out.Text == nil {
		out.Text = map[string]string{}
	}
	return out, nil
}

func (s *Services) PrivacyNoticePut(ctx context.Context, tenantID, actor string, in *PrivacyNotice) (*PrivacyNotice, error) {
	for k, v := range in.Text {
		if (k != "en" && k != "pt") || len(v) > 20000 {
			return nil, httpx.ErrValidation
		}
	}
	in.UpdatedAt = s.Now()
	if err := s.putSettingsJSON(ctx, tenantID, settingsPrivacy, in); err != nil {
		return nil, err
	}
	s.Audit.Log(ctx, tenantID, actor, "privacy.notice_updated", "tenant", tenantID, nil)
	return in, nil
}

// RetentionDays: the keeping periods in force (0 = kept, never removed automatically).
type RetentionDays struct {
	Disabled                 bool `json:"disabled"`
	Locations, Messages, Ads int
}

func RetentionInForce(t *model.Tenant) RetentionDays {
	c := t.RetentionConfig
	pos := func(v int) int {
		if v < 0 {
			return 0
		}
		return v
	}
	return RetentionDays{Disabled: c.Disabled,
		Locations: pos(resolveDays(c.GeoStampsDays, RetentionDefaultGeoStampsDays)),
		Messages:  pos(resolveDays(c.MessageBodiesDays, RetentionDefaultMessageBodiesDays)),
		Ads:       pos(resolveDays(c.AttributionDays, RetentionDefaultAttributionDays))}
}

// ------------------------------------------------------------------ NFR-10

// ServiceHealth: one connected service — reachable, down, or not connected yet — and the manual procedure.
type ServiceHealth struct {
	Key      string `json:"key"`
	Name     string `json:"name"`
	State    string `json:"state"` // ok | down | not_connected
	Detail   string `json:"detail,omitempty"`
	Fallback string `json:"fallback"`
}

var defaultFallbacks = map[string]string{
	"email":     "Guest e-mails are kept as \"not delivered\" and listed under Follow-ups on the Dispatch board. Phone or WhatsApp those guests, then press \"Send again\" on the booking once the e-mail service is back.",
	"whatsapp":  "WhatsApp messages wait in the conversation as not sent. Reply from the business phone and copy the answer into the conversation so the history stays complete.",
	"payments":  "Payment links cannot be made. Take payment by bank transfer or at the office card terminal and record it with \"Record a payment\" on the booking.",
	"flights":   "Flight times show the timetable only. Check the arrivals board or the airline's site for each airport pick-up and move the pick-up time by hand.",
	"invoicing": "Download the invoicing file for the month, issue the invoices in the certified program by hand, then record each invoice number on the Invoicing page.",
	"meta":      "Facebook and Instagram leads are not coming in. Download the leads from Meta Business Suite and import them on the Leads page (bulk import).",
	"ledger":    "Payments and statements cannot be posted. Do not take card payments; note each payment and post it once the service is back.",
	"policy":    "Bookings are held for a person to approve instead of confirming on their own. Approve them from Requests.",
	"files":     "Uploads (pictures, documents) cannot be saved. Keep the files and upload them once the service is back.",
}

func (s *Services) FallbacksGet(ctx context.Context, tenantID string) (map[string]string, error) {
	own := map[string]string{}
	if _, err := s.getSettingsJSON(ctx, tenantID, settingsFallbacks, &own); err != nil {
		return nil, err
	}
	out := map[string]string{}
	for k, v := range defaultFallbacks {
		out[k] = v
	}
	for k, v := range own {
		if strings.TrimSpace(v) != "" {
			out[k] = v
		}
	}
	return out, nil
}

func (s *Services) FallbacksPut(ctx context.Context, tenantID, actor string, in map[string]string) error {
	for k, v := range in {
		if _, ok := defaultFallbacks[k]; !ok || len(v) > 2000 {
			return httpx.ErrValidation
		}
	}
	if err := s.putSettingsJSON(ctx, tenantID, settingsFallbacks, in); err != nil {
		return err
	}
	s.Audit.Log(ctx, tenantID, actor, "integrations.fallbacks_updated", "tenant", tenantID, nil)
	return nil
}

var healthClient = &http.Client{Timeout: 3 * time.Second}

func probe(ctx context.Context, base, path string) (int, []byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimSuffix(base, "/")+path, nil)
	if err != nil {
		return 0, nil, err
	}
	resp, err := healthClient.Do(req)
	if err != nil {
		return 0, nil, err
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
	return resp.StatusCode, body, nil
}

// IntegrationHealth checks every connected service now (in parallel, 3 s each).
func (s *Services) IntegrationHealth(ctx context.Context, tenantID string) ([]ServiceHealth, error) {
	fb, err := s.FallbacksGet(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	d := s.deps
	type check struct {
		key, name string
		run       func() (string, string)
	}
	httpCheck := func(base, path string) func() (string, string) {
		return func() (string, string) {
			if base == "" {
				return "not_connected", "not set up"
			}
			code, _, err := probe(ctx, base, path)
			if err != nil {
				return "down", "cannot be reached"
			}
			if code >= 500 {
				return "down", fmt.Sprintf("answers with an error (%d)", code)
			}
			return "ok", ""
		}
	}
	checks := []check{
		{"email", "Guest e-mails", func() (string, string) {
			if d.EmailURL == "" {
				return "not_connected", "not set up"
			}
			code, body, err := probe(ctx, d.EmailURL, "/healthz")
			if err != nil || code != 200 {
				return "down", "the e-mail service cannot be reached"
			}
			var h struct {
				Sandbox bool `json:"sandbox"`
			}
			_ = json.Unmarshal(body, &h)
			if h.Sandbox {
				return "ok", "test mode: e-mails are recorded, not delivered"
			}
			return "ok", ""
		}},
		{"whatsapp", "WhatsApp", httpCheck(d.WhatsAppURL, "/healthz")},
		{"payments", "Card payments", func() (string, string) {
			base := d.StripeBase
			if base == "" && d.StripeKey != "" {
				base = "https://api.stripe.com"
			}
			if base == "" {
				return "not_connected", "test payment links only"
			}
			code, _, err := probe(ctx, base, "")
			if err != nil || code >= 500 {
				return "down", "the payment service cannot be reached"
			}
			return "ok", ""
		}},
		{"flights", "Flight times", func() (string, string) {
			if d.AmadeusID == "" {
				return "not_connected", "no flight-data account: timetable times only"
			}
			if _, err := s.GDS.live.FlightStatus(ctx, "TP1351", s.Now().Format("2006-01-02")); err != nil {
				return "down", "the flight-data provider does not answer"
			}
			return "ok", ""
		}},
		{"invoicing", "Certified invoicing", func() (string, string) {
			ix := invoiceXpressFromEnv()
			if ix == nil {
				return "not_connected", "no certified invoicing account: invoices are issued by hand"
			}
			code, _, err := probe(ctx, ix.base, "/invoices.json?per_page=1&api_key="+url.QueryEscape(ix.key))
			switch {
			case err != nil || code >= 500:
				return "down", "the invoicing program cannot be reached"
			case code == 401:
				return "down", "the invoicing program refuses the key"
			}
			return "ok", ""
		}},
		{"meta", "Facebook and Instagram leads", func() (string, string) {
			if os.Getenv("META_APP_SECRET") == "" {
				return "not_connected", "no Meta app connected"
			}
			return "ok", "leads arrive when Meta sends them"
		}},
		{"ledger", "Payments ledger", httpCheck(d.LedgerURL, "/healthz")},
		{"policy", "Automatic approvals", httpCheck(d.PolicyURL, "/healthz")},
	}
	out := make([]ServiceHealth, len(checks))
	var wg sync.WaitGroup
	for i, c := range checks {
		wg.Add(1)
		go func(i int, c check) {
			defer wg.Done()
			state, detail := c.run()
			out[i] = ServiceHealth{Key: c.key, Name: c.name, State: state, Detail: detail, Fallback: fb[c.key]}
		}(i, c)
	}
	wg.Wait()
	return out, nil
}

// ------------------------------------------------------------------ FIN-07: InvoiceXpress

// invoiceXpress talks to InvoiceXpress's API v2: create an invoice (draft), finalize it, and read back its
// certified number, ATCUD and link. Account and key come from CE_INVOICEXPRESS_ACCOUNT / CE_INVOICEXPRESS_API_KEY
// (CE_INVOICEXPRESS_BASE_URL overrides the address, e.g. for the test stand-in on dev).
type invoiceXpress struct{ base, key string }

func invoiceXpressFromEnv() *invoiceXpress {
	acct, key := strings.TrimSpace(os.Getenv("CE_INVOICEXPRESS_ACCOUNT")), strings.TrimSpace(os.Getenv("CE_INVOICEXPRESS_API_KEY"))
	if acct == "" || key == "" {
		return nil
	}
	base := strings.TrimSuffix(os.Getenv("CE_INVOICEXPRESS_BASE_URL"), "/")
	if base == "" {
		base = "https://" + acct + ".app.invoicexpress.com"
	}
	return &invoiceXpress{base: base, key: key}
}

var invoiceClient = &http.Client{Timeout: 20 * time.Second}

func (ix *invoiceXpress) call(ctx context.Context, method, path string, body any, out any) (int, error) {
	var rd io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rd = bytes.NewReader(b)
	}
	sep := "?"
	if strings.Contains(path, "?") {
		sep = "&"
	}
	req, err := http.NewRequestWithContext(ctx, method, ix.base+path+sep+"api_key="+url.QueryEscape(ix.key), rd)
	if err != nil {
		return 0, err
	}
	req.Header.Set("Accept", "application/json")
	if body != nil {
		req.Header.Set("Content-Type", "application/json; charset=utf-8")
	}
	resp, err := invoiceClient.Do(req)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if out != nil && len(raw) > 0 && resp.StatusCode < 300 {
		_ = json.Unmarshal(raw, out)
	}
	return resp.StatusCode, nil
}

type ixInvoice struct {
	Invoice struct {
		ID                     int64  `json:"id"`
		Status                 string `json:"status"`
		SequenceNumber         string `json:"sequence_number"`
		InvertedSequenceNumber string `json:"inverted_sequence_number"`
		ATCUD                  string `json:"atcud"`
		Permalink              string `json:"permalink"`
	} `json:"invoice"`
}

func money2(minor int64) string { return fmt.Sprintf("%d.%02d", minor/100, abs64(minor)%100) }

// finalConsumerNIF: the tax number Portuguese invoices use for a customer who gave none.
const finalConsumerNIF = "999999990"

// IssueCertified issues the certified invoice for one row of a month's invoicing list and records it.
func (svc *InvoicingService) IssueCertified(ctx context.Context, tenantID, actor, period, kind, docID string) (*model.InvoiceRef, error) {
	ix := invoiceXpressFromEnv()
	if ix == nil {
		return nil, bad("no certified invoicing program is connected yet; issue the invoice by hand and record its number")
	}
	list, err := svc.List(ctx, tenantID, period)
	if err != nil {
		return nil, err
	}
	var row *InvoiceRow
	for i := range list.Rows {
		if list.Rows[i].Kind == kind && list.Rows[i].DocID == docID {
			row = &list.Rows[i]
		}
	}
	switch {
	case row == nil:
		return nil, httpx.ErrNotFound
	case row.Invoice != "":
		return nil, bad("this already has invoice %s", row.Invoice)
	case row.Problem != "":
		return nil, bad("%s", row.Problem)
	case row.VATRatePct <= 0:
		return nil, bad("this has no VAT; issue it by hand in the certified program with the exemption reason")
	case row.TotalMinor <= 0:
		return nil, bad("nothing to invoice")
	}
	nif, code := row.TaxID, row.TaxID
	if nif == "" {
		nif, code = finalConsumerNIF, "CF"
	}
	what := "Transport service, booking " + row.Reference
	if kind == "statement" {
		what = "Transport services, statement " + row.Reference
	}
	today := svc.s.Now().Format("02/01/2006")
	body := map[string]any{"invoice": map[string]any{
		"date": today, "due_date": today, "reference": row.Reference,
		"proprietary_uid": "concierge-" + kind + "-" + docID,
		"client": map[string]any{"name": row.Customer, "code": code, "fiscal_id": nif, "email": row.Email,
			"address": row.Address, "postal_code": row.Postcode, "city": row.City, "country": ixCountry(row.Country)},
		"items": []map[string]any{{"name": strings.ToUpper(kind[:1]) + kind[1:] + " " + row.Reference, "description": what,
			"unit_price": money2(row.NetMinor), "quantity": "1",
			"tax": map[string]any{"name": fmt.Sprintf("IVA%d", int(row.VATRatePct+0.5))}}},
	}}
	var created ixInvoice
	code201, err := ix.call(ctx, http.MethodPost, "/invoices.json", body, &created)
	if err != nil || code201 != http.StatusCreated || created.Invoice.ID == 0 {
		svc.s.Audit.Log(ctx, tenantID, actor, "invoice.certified_failed", kind, docID, map[string]any{"step": "create", "status": code201})
		return nil, bad("the invoicing program did not create the invoice (%s)", ixProblem(code201, err))
	}
	var final ixInvoice
	codeFin, err := ix.call(ctx, http.MethodPut, fmt.Sprintf("/invoices/%d/change-state.json", created.Invoice.ID),
		map[string]any{"invoice": map[string]any{"state": "finalized"}}, &final)
	if err != nil || codeFin != http.StatusOK {
		svc.s.Audit.Log(ctx, tenantID, actor, "invoice.certified_failed", kind, docID, map[string]any{"step": "finalize", "status": codeFin, "draft_id": created.Invoice.ID})
		return nil, bad("the invoice was created as a draft but not finalized (%s); finalize it in InvoiceXpress", ixProblem(codeFin, err))
	}
	inv := final.Invoice
	if inv.SequenceNumber == "" { // the change-state answer may be empty: read the invoice
		var got ixInvoice
		if c, err := ix.call(ctx, http.MethodGet, fmt.Sprintf("/invoices/%d.json", created.Invoice.ID), nil, &got); err == nil && c == 200 {
			inv = got.Invoice
		}
	}
	number := "FT " + inv.InvertedSequenceNumber
	if inv.InvertedSequenceNumber == "" {
		number = "FT " + inv.SequenceNumber
	}
	if inv.ATCUD != "" && inv.ATCUD != "N/A" && len(number)+len(inv.ATCUD)+8 <= 40 {
		number += " · ATCUD " + inv.ATCUD
	}
	link := ""
	if u, err := url.Parse(inv.Permalink); err == nil && u.Scheme == "https" && u.Host != "" {
		link = inv.Permalink
	}
	return svc.PutRef(ctx, tenantID, actor, model.InvoiceRef{DocKind: kind, DocID: docID, Number: number,
		IssuedOn: svc.s.Now().Format("2006-01-02"), Provider: "InvoiceXpress", URL: link})
}

func ixProblem(code int, err error) string {
	switch {
	case err != nil:
		return "cannot be reached"
	case code == 401:
		return "the key is refused"
	case code == 409:
		return "an invoice for this is already being made"
	case code == 422:
		return "it refused the details; check the customer's NIF and address"
	}
	return fmt.Sprintf("answer %d", code)
}

var ixCountries = map[string]string{"PT": "Portugal", "ES": "Spain", "FR": "France", "GB": "United Kingdom",
	"DE": "Germany", "IT": "Italy", "NL": "Netherlands", "BE": "Belgium", "IE": "Ireland", "CH": "Switzerland", "US": "United States"}

func ixCountry(iso string) string {
	if v, ok := ixCountries[strings.ToUpper(iso)]; ok {
		return v
	}
	if iso == "" {
		return "Portugal"
	}
	return iso
}
