package domain

// DDPortugal FIN-07 (2026-12-30): getting invoices into certified Portuguese invoicing software.
//
// Concierge is not certified invoicing software (AT), so it does not number invoices itself. Instead it keeps
// who each partner is invoiced as (legal name, NIF, address), lists every statement and direct booking of a
// month with the amounts net, VAT and total — the file the accountant or the certified software imports — and
// records the certified invoice number against each one. A live connection to a provider's API goes on top of
// this once DDPortugal chooses the provider.

import (
	"context"
	"errors"
	"fmt"
	"math"
	"net/mail"
	"net/url"
	"sort"
	"strings"
	"time"

	"concierge-engine/services/core-api/internal/httpx"
	"concierge-engine/services/core-api/internal/model"
)

type InvoicingService struct{ s *Services }

// ValidNIF: a Portuguese tax number — nine digits, a valid first digit and the mod-11 check digit.
func ValidNIF(n string) bool {
	if len(n) != 9 {
		return false
	}
	for _, c := range n {
		if c < '0' || c > '9' {
			return false
		}
	}
	if !strings.ContainsRune("125689", rune(n[0])) && !strings.HasPrefix(n, "45") && !strings.HasPrefix(n, "70") &&
		!strings.HasPrefix(n, "71") && !strings.HasPrefix(n, "72") && !strings.HasPrefix(n, "74") && !strings.HasPrefix(n, "75") &&
		!strings.HasPrefix(n, "77") && !strings.HasPrefix(n, "79") && !strings.HasPrefix(n, "90") && !strings.HasPrefix(n, "91") &&
		!strings.HasPrefix(n, "98") && !strings.HasPrefix(n, "99") && n[0] != '3' {
		return false
	}
	sum := 0
	for i := 0; i < 8; i++ {
		sum += int(n[i]-'0') * (9 - i)
	}
	check := 11 - sum%11
	if check >= 10 {
		check = 0
	}
	return int(n[8]-'0') == check
}

func (svc *InvoicingService) PutBilling(ctx context.Context, tenantID, actor string, in model.BillingDetails) (*model.BillingDetails, error) {
	if _, err := svc.s.Store.Partners().Get(ctx, tenantID, in.PartyID); err != nil {
		return nil, httpx.ErrNotFound
	}
	in.TenantID, in.UpdatedAt = tenantID, svc.s.Now()
	in.LegalName, in.Address, in.Postcode, in.City = strings.TrimSpace(in.LegalName), strings.TrimSpace(in.Address), strings.TrimSpace(in.Postcode), strings.TrimSpace(in.City)
	in.TaxID = strings.ToUpper(strings.ReplaceAll(strings.TrimSpace(in.TaxID), " ", ""))
	in.Country = strings.ToUpper(strings.TrimSpace(in.Country))
	if in.Country == "" {
		in.Country = "PT"
	}
	in.TaxID = strings.TrimPrefix(in.TaxID, in.Country) // "PT123456789" -> "123456789"
	in.Email = strings.TrimSpace(in.Email)
	switch {
	case in.LegalName == "" || len(in.LegalName) > 200:
		return nil, bad("give the legal name invoices are made out to")
	case len(in.Country) != 2:
		return nil, bad("the country is a 2-letter code, e.g. PT")
	case in.Country == "PT" && !ValidNIF(in.TaxID):
		return nil, bad("that is not a valid Portuguese NIF (9 digits)")
	case in.TaxID == "" || len(in.TaxID) > 20:
		return nil, bad("give the tax number")
	case len(in.Address) > 300 || len(in.City) > 100 || len(in.Postcode) > 20:
		return nil, bad("the address is too long")
	case in.Email != "":
		if _, err := mail.ParseAddress(in.Email); err != nil {
			return nil, bad("the invoice e-mail does not look right")
		}
	}
	if err := svc.s.Store.Invoicing().PutBilling(ctx, &in); err != nil {
		return nil, err
	}
	svc.s.Audit.Log(ctx, tenantID, actor, "partner.billing_details_saved", "partner", in.PartyID, map[string]any{"tax_id": in.TaxID, "country": in.Country})
	return &in, nil
}

func (svc *InvoicingService) Billing(ctx context.Context, tenantID, partnerID string) (*model.BillingDetails, error) {
	b, err := svc.s.Store.Invoicing().Billing(ctx, tenantID, partnerID)
	if errors.Is(err, httpx.ErrNotFound) {
		if _, err := svc.s.Store.Partners().Get(ctx, tenantID, partnerID); err != nil {
			return nil, httpx.ErrNotFound
		}
		return &model.BillingDetails{TenantID: tenantID, PartyID: partnerID, Country: "PT"}, nil
	}
	return b, err
}

// PutRef records the certified invoice made for an issued statement or a booking.
func (svc *InvoicingService) PutRef(ctx context.Context, tenantID, actor string, in model.InvoiceRef) (*model.InvoiceRef, error) {
	switch in.DocKind {
	case "statement":
		f, err := svc.s.Store.Folios().Get(ctx, tenantID, in.DocID)
		if err != nil {
			return nil, httpx.ErrNotFound
		}
		if f.State == model.FolioOpen {
			return nil, bad("issue the statement before recording its invoice")
		}
	case "booking":
		if _, err := svc.s.Store.Bookings().Get(ctx, tenantID, in.DocID); err != nil {
			return nil, httpx.ErrNotFound
		}
	default:
		return nil, bad("an invoice belongs to a statement or a booking")
	}
	in.Number, in.Provider, in.URL = strings.TrimSpace(in.Number), strings.TrimSpace(in.Provider), strings.TrimSpace(in.URL)
	if in.Number == "" || len(in.Number) > 40 {
		return nil, bad("give the invoice number, e.g. FT 2027/41")
	}
	if _, err := time.Parse("2006-01-02", in.IssuedOn); err != nil {
		return nil, bad("give the invoice date")
	}
	if in.URL != "" {
		if u, err := url.Parse(in.URL); err != nil || u.Scheme != "https" || u.Host == "" {
			return nil, bad("the invoice link must start with https://")
		}
	}
	in.TenantID, in.RecordedBy, in.RecordedAt = tenantID, actor, svc.s.Now()
	if err := svc.s.Store.Invoicing().PutRef(ctx, &in); err != nil {
		return nil, err
	}
	svc.s.Audit.Log(ctx, tenantID, actor, "invoice.recorded", in.DocKind, in.DocID, map[string]any{"number": in.Number, "issued_on": in.IssuedOn})
	return &in, nil
}

type InvoiceRow struct {
	Kind       string  `json:"kind"` // statement | booking
	DocID      string  `json:"doc_id"`
	Reference  string  `json:"reference"` // statement period or booking reference
	Customer   string  `json:"customer"`  // legal name, or the billing name / guest
	TaxID      string  `json:"tax_id"`    // empty = final consumer (consumidor final)
	Country    string  `json:"country,omitempty"`
	Address    string  `json:"address,omitempty"`
	Postcode   string  `json:"postcode,omitempty"`
	City       string  `json:"city,omitempty"`
	Email      string  `json:"email,omitempty"`
	Date       string  `json:"date"` // issue date of the statement, or the trip date
	Currency   string  `json:"currency"`
	NetMinor   int64   `json:"net_minor"`
	VATMinor   int64   `json:"vat_minor"`
	TotalMinor int64   `json:"total_minor"`
	VATRatePct float64 `json:"vat_rate_pct"`
	Invoice    string  `json:"invoice,omitempty"` // certified invoice number, once recorded
	InvoicedOn string  `json:"invoiced_on,omitempty"`
	Problem    string  `json:"problem,omitempty"` // what to fix before invoicing
}

type InvoiceList struct {
	Period string       `json:"period"`
	Rows   []InvoiceRow `json:"rows"`
}

// List: every issued statement and every direct booking of a month (YYYY-MM), with the amounts to invoice.
func (svc *InvoicingService) List(ctx context.Context, tenantID, period string) (*InvoiceList, error) {
	t, err := svc.s.Store.Tenants().Get(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	zone := TenantZone(t, "")
	start, err := time.ParseInLocation("2006-01", period, zone)
	if err != nil {
		return nil, bad("the month looks like 2027-01")
	}
	end := start.AddDate(0, 1, 0)
	st := svc.s.Store
	refs := map[string]model.InvoiceRef{}
	if rs, err := st.Invoicing().Refs(ctx, tenantID, ""); err == nil {
		for _, r := range rs {
			refs[r.DocKind+"/"+r.DocID] = r
		}
	}
	bills := map[string]model.BillingDetails{}
	if bs, err := st.Invoicing().ListBilling(ctx, tenantID); err == nil {
		for _, b := range bs {
			bills[b.PartyID] = b
		}
	}
	quotes := map[string]*model.Quote{}
	quote := func(id string) *model.Quote {
		if q, ok := quotes[id]; ok {
			return q
		}
		q, _ := st.Quotes().Get(ctx, tenantID, id)
		quotes[id] = q
		return q
	}
	split := func(gross int64, q *model.Quote) (net, vat int64, rate float64) {
		if q == nil || q.TotalMinor <= 0 || q.TaxMinor <= 0 {
			return gross, 0, 0
		}
		ratio := float64(q.TaxMinor) / float64(q.TotalMinor)
		vat = int64(math.Round(float64(gross) * ratio))
		return gross - vat, vat, math.Round(float64(q.TaxMinor)/float64(q.TotalMinor-q.TaxMinor)*1000) / 10
	}
	out := &InvoiceList{Period: start.Format("2006-01"), Rows: []InvoiceRow{}}
	onStatement := map[string]bool{}
	partners, err := st.Partners().List(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	for _, p := range partners {
		fs, err := st.Folios().ListForPartner(ctx, tenantID, p.ID)
		if err != nil {
			continue
		}
		for _, f := range fs {
			for _, l := range f.Lines {
				onStatement[l.BookingID] = true
			}
			if f.Period != out.Period || f.State == model.FolioOpen {
				continue
			}
			row := InvoiceRow{Kind: "statement", DocID: f.ID, Reference: p.Name + " " + f.Period, Customer: p.Name, Currency: f.Currency,
				Date: f.IssuedAt.In(zone).Format("2006-01-02"), TotalMinor: f.TotalMinor}
			for _, l := range f.Lines {
				n, v, r := split(l.AmountMinor, quote(l.QuoteID))
				row.NetMinor, row.VATMinor = row.NetMinor+n, row.VATMinor+v
				row.VATRatePct = math.Max(row.VATRatePct, r)
			}
			if d := row.TotalMinor - row.NetMinor - row.VATMinor; d != 0 { // extras or credits not tied to a quote
				row.NetMinor += d
			}
			if b, ok := bills[p.ID]; ok {
				row.Customer, row.TaxID, row.Country, row.Address, row.Postcode, row.City, row.Email = b.LegalName, b.TaxID, b.Country, b.Address, b.Postcode, b.City, b.Email
			} else {
				row.Problem = "add this partner's legal name and NIF"
			}
			if r, ok := refs["statement/"+f.ID]; ok {
				row.Invoice, row.InvoicedOn = r.Number, r.IssuedOn
			}
			out.Rows = append(out.Rows, row)
		}
	}
	// Direct bookings: paid by the guest or client, not on a partner's statement.
	bookings, err := st.Bookings().List(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	reqIDs := []string{}
	for _, b := range bookings {
		if b.State == "CONFIRMED" && !onStatement[b.ID] && b.RequestID != "" {
			reqIDs = append(reqIDs, b.RequestID)
		}
	}
	reqs := map[string]model.ServiceRequest{}
	for i := 0; i < len(reqIDs); i += 1000 {
		got, err := st.Requests().ByIDs(ctx, tenantID, reqIDs[i:min(i+1000, len(reqIDs))])
		if err != nil {
			return nil, err
		}
		for _, r := range got {
			reqs[r.ID] = r
		}
	}
	for _, b := range bookings {
		r, ok := reqs[b.RequestID]
		if !ok || b.State != "CONFIRMED" || onStatement[b.ID] || r.State == model.StateCancelled || len(r.Items) == 0 {
			continue
		}
		at := time.Unix(r.Items[0].PickupAt, 0).In(zone)
		if at.Before(start) || !at.Before(end) {
			continue
		}
		q := quote(b.QuoteID)
		if q == nil {
			continue
		}
		var extras int64
		if ms, err := st.Money().List(ctx, tenantID, b.ID); err == nil {
			for _, m := range ms {
				if m.Side == model.EntryExtra {
					extras += m.AmountMinor
				}
			}
		}
		gross := q.TotalMinor + extras
		n, v, rate := split(gross, q)
		it := r.Items[0]
		name := it.BillingName
		if name == "" {
			if c, err := st.Clients().Get(ctx, tenantID, r.ClientID); err == nil {
				name = c.FullName
			}
		}
		row := InvoiceRow{Kind: "booking", DocID: b.ID, Reference: b.ID[:8], Customer: name, Email: it.BillingEmail, Date: at.Format("2006-01-02"),
			Currency: q.Currency, NetMinor: n, VATMinor: v, TotalMinor: gross, VATRatePct: rate}
		if ref, ok := refs["booking/"+b.ID]; ok {
			row.Invoice, row.InvoicedOn = ref.Number, ref.IssuedOn
		}
		out.Rows = append(out.Rows, row)
	}
	sort.SliceStable(out.Rows, func(i, j int) bool {
		if out.Rows[i].Kind != out.Rows[j].Kind {
			return out.Rows[i].Kind > out.Rows[j].Kind // statements first
		}
		return out.Rows[i].Date < out.Rows[j].Date
	})
	return out, nil
}

// CSV: the same list as a file for the accountant or the certified software (amounts in units, two decimals).
func (svc *InvoicingService) CSV(ctx context.Context, tenantID, period string) ([][]string, error) {
	l, err := svc.List(ctx, tenantID, period)
	if err != nil {
		return nil, err
	}
	m := func(v int64) string { return fmt.Sprintf("%.2f", float64(v)/100) }
	rows := [][]string{{"type", "reference", "customer", "nif", "country", "address", "postcode", "city", "email", "date", "currency",
		"net", "vat", "total", "vat_rate_pct", "certified_invoice", "invoice_date", "to_fix", "concierge_id"}}
	for _, r := range l.Rows {
		nif := r.TaxID
		if nif == "" && r.Kind == "booking" {
			nif = "999999990" // the NIF AT uses for a final consumer
		}
		rows = append(rows, []string{r.Kind, r.Reference, r.Customer, nif, r.Country, r.Address, r.Postcode, r.City, r.Email, r.Date, r.Currency,
			m(r.NetMinor), m(r.VATMinor), m(r.TotalMinor), fmt.Sprintf("%g", r.VATRatePct), r.Invoice, r.InvoicedOn, r.Problem, r.DocID})
	}
	return rows, nil
}
