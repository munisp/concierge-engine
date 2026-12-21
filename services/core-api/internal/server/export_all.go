package server

// Full business export (DDPortugal NFR-11, 2026-12-21): everything the business keeps here, one CSV per list
// in a zip, so it can leave the platform with its data or keep its own copy.
//
//	GET /v1/export/all    owner only (tenantctx.ownerOnly)
//
// Not included: API keys, webhook secrets and payment-provider settings (secrets), and uploaded files
// (photos, documents) — their list is included as media.csv.

import (
	"archive/zip"
	"context"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"net/http"
	"time"

	"concierge-engine/services/core-api/internal/model"
)

type exportPart struct {
	name string
	get  func(ctx context.Context, tenantID string) (any, error)
}

func (h *handlers) exportParts() []exportPart {
	st := h.svc.Store
	allStates := []model.RequestState{model.StateNew, model.StateCapturing, model.StateQuoting, model.StateNegotiating,
		model.StateAwaitingPayment, model.StateConfirmed, model.StateInService, model.StateCompleted,
		model.StateFollowUp, model.StateEscalated, model.StateCancelled}
	return []exportPart{
		{"clients", func(ctx context.Context, t string) (any, error) { return st.Clients().List(ctx, t, exportRowLimit) }},
		{"requests", func(ctx context.Context, t string) (any, error) {
			return st.Requests().InStates(ctx, t, allStates, exportRowLimit)
		}},
		{"bookings", func(ctx context.Context, t string) (any, error) {
			rows, _, err := h.svc.Dispatch.Bookings(ctx, t, exportRowLimit, 0)
			return rows, err
		}},
		{"assignments", func(ctx context.Context, t string) (any, error) { return st.Dispatch().ListAssignments(ctx, t) }},
		{"fleet", func(ctx context.Context, t string) (any, error) { return st.Dispatch().ListFleet(ctx, t) }},
		{"crew", func(ctx context.Context, t string) (any, error) { return st.Dispatch().ListCrew(ctx, t) }},
		{"catalog", func(ctx context.Context, t string) (any, error) { return st.Catalog().List(ctx, t) }},
		{"partners", func(ctx context.Context, t string) (any, error) { return st.Partners().List(ctx, t) }},
		{"rate_cards", func(ctx context.Context, t string) (any, error) {
			ps, err := st.Partners().List(ctx, t)
			if err != nil {
				return nil, err
			}
			out := []model.RateCard{}
			for _, p := range ps {
				cards, err := st.RateCards().ListForPartner(ctx, t, p.ID)
				if err != nil {
					return nil, err
				}
				out = append(out, cards...)
			}
			return out, nil
		}},
		{"partner_statements", func(ctx context.Context, t string) (any, error) {
			ps, err := st.Partners().List(ctx, t)
			if err != nil {
				return nil, err
			}
			out := []model.Folio{}
			for _, p := range ps {
				fs, err := st.Folios().ListForPartner(ctx, t, p.ID)
				if err != nil {
					return nil, err
				}
				out = append(out, fs...)
			}
			return out, nil
		}},
		{"corporate_accounts", func(ctx context.Context, t string) (any, error) { return st.Corporate().ListAccounts(ctx, t) }},
		{"payouts", func(ctx context.Context, t string) (any, error) { return st.Payouts().List(ctx, t) }},
		{"settlements", func(ctx context.Context, t string) (any, error) { return st.Settlements().List(ctx, t) }},
		{"ledger_postings", func(ctx context.Context, t string) (any, error) { return st.Payments().Postings(ctx, t) }},
		{"leads", func(ctx context.Context, t string) (any, error) {
			return h.svc.Leads.List(ctx, t, "", "", exportRowLimit)
		}},
		{"referrals", func(ctx context.Context, t string) (any, error) { return st.Referrals().List(ctx, t) }},
		{"reviews", func(ctx context.Context, t string) (any, error) { return st.Reviews().ListAll(ctx, t, exportRowLimit) }},
		{"cases", func(ctx context.Context, t string) (any, error) { return st.Cases().List(ctx, t, "", "") }},
		{"cancellation_charges", func(ctx context.Context, t string) (any, error) { return st.Cancellations().List(ctx, t) }},
		{"booking_costs_and_extras", func(ctx context.Context, t string) (any, error) { return st.Money().List(ctx, t, "") }},
		{"fleet_records", func(ctx context.Context, t string) (any, error) { return st.Fleet().Records(ctx, t, "", "") }},
		{"chauffeur_shifts", func(ctx context.Context, t string) (any, error) {
			return st.Fleet().Shifts(ctx, t, "", time.Time{}, time.Time{})
		}},
		{"trip_log", func(ctx context.Context, t string) (any, error) { return st.Fleet().Log(ctx, t, nil) }},
		{"partner_targets", func(ctx context.Context, t string) (any, error) { return st.Incentives().Targets(ctx, t, "") }},
		{"incentive_awards", func(ctx context.Context, t string) (any, error) { return st.Incentives().Awards(ctx, t, "") }},
		{"chauffeur_confirmations", func(ctx context.Context, t string) (any, error) { return st.TripAcks().List(ctx, t) }},
		{"price_changes", func(ctx context.Context, t string) (any, error) { return h.svc.PriceChanges(ctx, t) }},
		{"message_templates", func(ctx context.Context, t string) (any, error) { return st.Templates().List(ctx, t) }},
		{"media", func(ctx context.Context, t string) (any, error) { return st.Media().List(ctx, t) }},
	}
}

func (h *handlers) exportAll(w http.ResponseWriter, r *http.Request) {
	ctx, tenantID := r.Context(), tenantOf(r)
	t, err := h.svc.Store.Tenants().Get(ctx, tenantID)
	if err != nil {
		http.Error(w, "not found", http.StatusNotFound)
		return
	}
	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s-export-%s.zip"`, t.Slug, time.Now().UTC().Format("2006-01-02")))
	w.Header().Set("Cache-Control", "no-store")
	zw := zip.NewWriter(w)
	defer zw.Close()

	// business.json: the settings that are not secrets.
	if f, err := zw.Create("business.json"); err == nil {
		enc := json.NewEncoder(f)
		enc.SetIndent("", "  ")
		_ = enc.Encode(map[string]any{
			"name": t.Name, "slug": t.Slug, "time_zone": t.TimeZone, "region": t.Region,
			"pricing_rules": t.PricingRules, "dispatch_config": t.DispatchConfig, "sla_config": t.SLAConfig,
			"tax_config": t.TaxConfig, "reward_program": t.RewardProgram, "lifecycle_config": t.LifecycleConfig,
			"retention_config": t.RetentionConfig, "site_config": t.SiteConfig, "exported_at": time.Now().UTC(),
		})
	}
	problems := []string{}
	for _, p := range h.exportParts() {
		rows, err := p.get(ctx, tenantID)
		if err != nil {
			problems = append(problems, p.name+": "+err.Error())
			continue
		}
		header, recs, err := toRecords(rows)
		if err != nil {
			problems = append(problems, p.name+": "+err.Error())
			continue
		}
		f, err := zw.Create(p.name + ".csv")
		if err != nil {
			return
		}
		_, _ = f.Write([]byte("\ufeff"))
		cw := csv.NewWriter(f)
		if len(header) > 0 {
			_ = cw.Write(header)
		}
		_ = cw.WriteAll(recs)
	}
	if len(problems) > 0 { // said in the file, never silently missing
		if f, err := zw.Create("NOT_EXPORTED.txt"); err == nil {
			for _, p := range problems {
				fmt.Fprintln(f, p)
			}
		}
	}
	h.svc.Audit.Log(ctx, tenantID, actorOf(r), "business.exported", "tenant", tenantID, map[string]any{"problems": len(problems)})
}
