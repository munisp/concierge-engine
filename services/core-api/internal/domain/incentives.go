package domain

// Partner incentives (INC-01..04): each partner's revenue for a period is
// compared with a baseline (typed in, or the same period last year, or the
// period before). Growth picks a tier from the tenant's own table; the
// tier's credit is applied as a credit note on the partner's issued
// statement once the period is over. Nothing here is fixed in code: the
// period length, baseline rule, minimum baseline and tiers are settings.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"concierge-engine/services/core-api/internal/httpx"
	"concierge-engine/services/core-api/internal/model"
	"concierge-engine/services/core-api/internal/tenantctx"
)

const settingsIncentives = "incentives"

type IncentiveService struct{ s *Services }

var (
	monthRe   = regexp.MustCompile(`^(\d{4})-(0[1-9]|1[0-2])$`)
	quarterRe = regexp.MustCompile(`^(\d{4})-Q([1-4])$`)
)

func defaultIncentiveSettings(tenantID string) *model.IncentiveSettings {
	return &model.IncentiveSettings{
		TenantID: tenantID, PeriodKind: "month", BaselineMethod: "same_period_last_year",
		Tiers: []model.GrowthTier{
			{Key: "bronze", Label: "Bronze", MinGrowthPct: 10, CreditPct: 1},
			{Key: "silver", Label: "Silver", MinGrowthPct: 25, CreditPct: 2},
			{Key: "gold", Label: "Gold", MinGrowthPct: 50, CreditPct: 3},
		},
	}
}

func (svc *IncentiveService) Settings(ctx context.Context, tenantID string) (*model.IncentiveSettings, error) {
	out := defaultIncentiveSettings(tenantID)
	var got model.IncentiveSettings
	ok, err := svc.s.Profit.getJSON(ctx, tenantID, settingsIncentives, &got)
	if err != nil || !ok {
		return out, err
	}
	got.TenantID = tenantID
	return &got, nil
}

func (svc *IncentiveService) PutSettings(ctx context.Context, in *model.IncentiveSettings) (*model.IncentiveSettings, error) {
	switch {
	case in.PeriodKind != "month" && in.PeriodKind != "quarter":
		return nil, bad("period: month or quarter")
	case in.BaselineMethod != "same_period_last_year" && in.BaselineMethod != "previous_period":
		return nil, bad("baseline: same period last year or previous period")
	case in.MinBaselineMinor < 0 || in.MinBaselineMinor > maxMinor:
		return nil, bad("minimum baseline out of range")
	case len(in.Tiers) > 10:
		return nil, bad("up to 10 tiers")
	}
	seen := map[string]bool{}
	for i := range in.Tiers {
		t := &in.Tiers[i]
		t.Key, t.Label = strings.TrimSpace(t.Key), strings.TrimSpace(t.Label)
		switch {
		case !profitKeyRe.MatchString(t.Key) || seen[t.Key]:
			return nil, bad("tier %d: key must be unique, lower case, letters, digits or _", i+1)
		case t.Label == "" || len(t.Label) > 60:
			return nil, bad("tier %d: label 1 to 60 characters", i+1)
		case t.MinGrowthPct < 0 || t.MinGrowthPct > 1000:
			return nil, bad("tier %d: growth 0 to 1000%%", i+1)
		case t.CreditPct <= 0 || t.CreditPct > 50:
			return nil, bad("tier %d: credit above 0 and up to 50%%", i+1)
		}
		seen[t.Key] = true
	}
	sort.SliceStable(in.Tiers, func(i, j int) bool { return in.Tiers[i].MinGrowthPct < in.Tiers[j].MinGrowthPct })
	for i := 1; i < len(in.Tiers); i++ {
		if in.Tiers[i].MinGrowthPct == in.Tiers[i-1].MinGrowthPct {
			return nil, bad("two tiers start at the same growth")
		}
	}
	in.UpdatedAt = svc.s.Now()
	raw, err := json.Marshal(in)
	if err != nil {
		return nil, err
	}
	if err := svc.s.Store.Settings().Put(ctx, in.TenantID, settingsIncentives, raw); err != nil {
		return nil, err
	}
	return in, nil
}

// periodRange: [from, to) in UTC for "2026-12" or "2026-Q4".
func periodRange(p string) (from, to time.Time, err error) {
	if m := monthRe.FindStringSubmatch(p); m != nil {
		y, _ := strconv.Atoi(m[1])
		mo, _ := strconv.Atoi(m[2])
		from = time.Date(y, time.Month(mo), 1, 0, 0, 0, 0, time.UTC)
		return from, from.AddDate(0, 1, 0), nil
	}
	if m := quarterRe.FindStringSubmatch(p); m != nil {
		y, _ := strconv.Atoi(m[1])
		q, _ := strconv.Atoi(m[2])
		from = time.Date(y, time.Month(3*q-2), 1, 0, 0, 0, 0, time.UTC)
		return from, from.AddDate(0, 3, 0), nil
	}
	return from, to, bad("period like 2026-12 or 2026-Q4")
}

func periodOf(kind string, t time.Time) string {
	t = t.UTC()
	if kind == "quarter" {
		return fmt.Sprintf("%d-Q%d", t.Year(), (int(t.Month())-1)/3+1)
	}
	return t.Format("2006-01")
}

func isQuarter(p string) bool { return quarterRe.MatchString(p) }

// baselinePeriod: the period the growth is measured against.
func baselinePeriod(method, p string) string {
	from, _, _ := periodRange(p)
	kind := "month"
	if isQuarter(p) {
		kind = "quarter"
	}
	if method == "previous_period" {
		if kind == "quarter" {
			return periodOf(kind, from.AddDate(0, -3, 0))
		}
		return periodOf(kind, from.AddDate(0, -1, 0))
	}
	return periodOf(kind, from.AddDate(-1, 0, 0))
}

// statementPeriods: the monthly statements a period covers, last first.
func statementPeriods(p string) []string {
	from, to, _ := periodRange(p)
	out := []string{}
	for m := to.AddDate(0, -1, 0); !m.Before(from); m = m.AddDate(0, -1, 0) {
		out = append(out, m.Format("2006-01"))
	}
	return out
}

type revKey struct{ partner, currency string }
type revSum struct {
	minor    int64
	bookings int
	name     string
}

func (svc *IncentiveService) revenue(ctx context.Context, tenantID, p string) (map[revKey]*revSum, error) {
	from, to, err := periodRange(p)
	if err != nil {
		return nil, err
	}
	list, err := svc.s.Profit.Bookings(ctx, tenantID, from, to)
	if err != nil {
		return nil, err
	}
	out := map[revKey]*revSum{}
	for _, b := range list {
		if b.PartnerID == "" || b.RevenueMinor <= 0 {
			continue
		}
		k := revKey{b.PartnerID, b.Currency}
		r := out[k]
		if r == nil {
			r = &revSum{name: b.PartnerName}
			out[k] = r
		}
		r.minor += b.RevenueMinor
		r.bookings++
	}
	return out, nil
}

// tierFor: the highest tier the growth reaches, and the next one up.
func tierFor(tiers []model.GrowthTier, growth float64) (got, next *model.GrowthTier) {
	for i := range tiers {
		if growth >= tiers[i].MinGrowthPct {
			got = &tiers[i]
		} else if next == nil {
			next = &tiers[i]
		}
	}
	return got, next
}

// Report: one row per partner (and currency) with revenue, a target or a
// baseline in the period.
func (svc *IncentiveService) Report(ctx context.Context, tenantID, p string) ([]model.IncentiveRow, error) {
	set, err := svc.Settings(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	if p == "" {
		p = periodOf(set.PeriodKind, svc.s.Now())
	}
	_, to, err := periodRange(p)
	if err != nil {
		return nil, err
	}
	actual, err := svc.revenue(ctx, tenantID, p)
	if err != nil {
		return nil, err
	}
	basePeriod := baselinePeriod(set.BaselineMethod, p)
	base, err := svc.revenue(ctx, tenantID, basePeriod)
	if err != nil {
		return nil, err
	}
	targets, err := svc.s.Store.Incentives().Targets(ctx, tenantID, p)
	if err != nil {
		return nil, err
	}
	awards, err := svc.s.Store.Incentives().Awards(ctx, tenantID, p)
	if err != nil {
		return nil, err
	}
	names := map[string]string{}
	if parts, err := svc.s.Store.Partners().List(ctx, tenantID); err == nil {
		for _, x := range parts {
			names[x.ID] = x.Name
		}
	}
	tgt := map[revKey]*model.PartnerTarget{}
	keys := map[revKey]bool{}
	for k := range actual {
		keys[k] = true
	}
	for k := range base {
		keys[k] = true
	}
	for i := range targets {
		k := revKey{targets[i].PartnerID, targets[i].Currency}
		tgt[k] = &targets[i]
		keys[k] = true
	}
	over := !svc.s.Now().Before(to)
	rows := []model.IncentiveRow{}
	for k := range keys {
		r := model.IncentiveRow{PartnerID: k.partner, PartnerName: names[k.partner], Period: p, Currency: k.currency, PeriodOver: over}
		if a := actual[k]; a != nil {
			r.ActualMinor, r.Bookings = a.minor, a.bookings
			if r.PartnerName == "" {
				r.PartnerName = a.name
			}
		}
		r.BaselineSource = set.BaselineMethod
		if b := base[k]; b != nil {
			r.BaselineMinor = b.minor
		}
		if t := tgt[k]; t != nil {
			r.TargetMinor = t.TargetMinor
			r.TargetPct = pct(r.ActualMinor, t.TargetMinor)
			if t.BaselineMinor != nil {
				r.BaselineMinor, r.BaselineSource = *t.BaselineMinor, "typed_in"
			}
		}
		r.Eligible = r.BaselineMinor > 0 && r.BaselineMinor >= set.MinBaselineMinor
		if r.BaselineMinor > 0 {
			r.GrowthPct = pct(r.ActualMinor-r.BaselineMinor, r.BaselineMinor)
		}
		if r.Eligible {
			got, next := tierFor(set.Tiers, r.GrowthPct)
			if got != nil {
				r.Tier, r.TierLabel = got.Key, got.Label
				r.CreditMinor = round(float64(r.ActualMinor) * got.CreditPct / 100)
			}
			if next != nil {
				r.NextTierLabel = next.Label
				need := round(float64(r.BaselineMinor) * (1 + next.MinGrowthPct/100))
				if gap := need - r.ActualMinor; gap > 0 {
					r.NextTierGapMinor = gap
				}
			}
		}
		for i := range awards {
			if awards[i].PartnerID == k.partner && awards[i].Currency == k.currency {
				a := awards[i]
				r.Award = &a
			}
		}
		rows = append(rows, r)
	}
	sort.Slice(rows, func(i, j int) bool {
		if rows[i].ActualMinor != rows[j].ActualMinor {
			return rows[i].ActualMinor > rows[j].ActualMinor
		}
		return rows[i].PartnerID+rows[i].Currency < rows[j].PartnerID+rows[j].Currency
	})
	return rows, nil
}

func (svc *IncentiveService) Targets(ctx context.Context, tenantID, p string) ([]model.PartnerTarget, error) {
	return svc.s.Store.Incentives().Targets(ctx, tenantID, p)
}

func (svc *IncentiveService) PutTarget(ctx context.Context, t *model.PartnerTarget) (*model.PartnerTarget, error) {
	if _, _, err := periodRange(t.Period); err != nil {
		return nil, err
	}
	t.Currency = strings.ToUpper(strings.TrimSpace(t.Currency))
	t.Note = strings.TrimSpace(t.Note)
	switch {
	case t.PartnerID == "":
		return nil, bad("choose a partner")
	case len(t.Currency) != 3:
		return nil, bad("currency like EUR")
	case t.TargetMinor < 0 || t.TargetMinor > maxMinor:
		return nil, bad("target out of range")
	case t.BaselineMinor != nil && (*t.BaselineMinor < 0 || *t.BaselineMinor > maxMinor):
		return nil, bad("baseline out of range")
	case len(t.Note) > 200:
		return nil, bad("note up to 200 characters")
	}
	if _, err := svc.s.Store.Partners().Get(ctx, t.TenantID, t.PartnerID); err != nil {
		return nil, err
	}
	t.UpdatedAt = svc.s.Now()
	if err := svc.s.Store.Incentives().PutTarget(ctx, t); err != nil {
		return nil, err
	}
	return t, nil
}

func (svc *IncentiveService) DeleteTarget(ctx context.Context, tenantID, partnerID, p string) error {
	return svc.s.Store.Incentives().DeleteTarget(ctx, tenantID, partnerID, p)
}

// Award: grant the earned tier once the period is over, then try to apply it.
func (svc *IncentiveService) Award(ctx context.Context, tenantID, partnerID, p, currency string) (*model.IncentiveAward, error) {
	rows, err := svc.Report(ctx, tenantID, p)
	if err != nil {
		return nil, err
	}
	var row *model.IncentiveRow
	for i := range rows {
		if rows[i].PartnerID == partnerID && (currency == "" || rows[i].Currency == currency) {
			row = &rows[i]
			break
		}
	}
	switch {
	case row == nil:
		return nil, httpx.ErrNotFound
	case !row.PeriodOver:
		return nil, bad("the period is not over yet")
	case row.Award != nil:
		return nil, httpx.ErrConflict
	case row.Tier == "" || row.CreditMinor <= 0:
		return nil, bad("no tier reached in this period")
	}
	a := &model.IncentiveAward{
		ID: NewID(), TenantID: tenantID, PartnerID: partnerID, Period: p, Tier: row.Tier,
		ActualMinor: row.ActualMinor, BaselineMinor: row.BaselineMinor, GrowthPct: row.GrowthPct,
		CreditMinor: row.CreditMinor, Currency: row.Currency, Status: "pending",
		CreatedBy: tenantctx.Actor(ctx), CreatedAt: svc.s.Now(),
	}
	if err := svc.s.Store.Incentives().AddAward(ctx, a); err != nil {
		return nil, err
	}
	svc.s.Events.Emit(ctx, tenantID, "partner", partnerID, "incentive.awarded", map[string]any{
		"award_id": a.ID, "period": p, "tier": a.Tier, "credit_minor": a.CreditMinor, "currency": a.Currency})
	return svc.apply(ctx, a)
}

// ApplyAward: retry a pending award (e.g. once the statement is issued).
func (svc *IncentiveService) ApplyAward(ctx context.Context, tenantID, id string) (*model.IncentiveAward, error) {
	list, err := svc.s.Store.Incentives().Awards(ctx, tenantID, "")
	if err != nil {
		return nil, err
	}
	for i := range list {
		if list[i].ID == id {
			if list[i].Status == "applied" {
				return nil, httpx.ErrConflict
			}
			return svc.apply(ctx, &list[i])
		}
	}
	return nil, httpx.ErrNotFound
}

// apply: credit note on the partner's issued statement for the period (the
// latest month for a quarter) with enough left to pay. If there is none
// yet, the award stays pending; nothing is lost.
func (svc *IncentiveService) apply(ctx context.Context, a *model.IncentiveAward) (*model.IncentiveAward, error) {
	folios, err := svc.s.Store.Folios().ListForPartner(ctx, a.TenantID, a.PartnerID)
	if err != nil {
		return nil, err
	}
	for _, month := range statementPeriods(a.Period) {
		for _, f := range folios {
			if f.Period != month || f.Currency != a.Currency || f.State != model.FolioIssued || f.OutstandingMinor() < a.CreditMinor {
				continue
			}
			reason := fmt.Sprintf("Partner incentive %s, %s (+%.1f%%)", a.Tier, a.Period, a.GrowthPct)
			if _, err := svc.s.Folios.RecordCredit(ctx, a.TenantID, f.ID, a.CreditMinor, reason); err != nil {
				if errors.Is(err, httpx.ErrConflict) {
					continue
				}
				return nil, err
			}
			a.FolioID, a.Status, a.AppliedAt = f.ID, "applied", svc.s.Now()
			if err := svc.s.Store.Incentives().UpdateAward(ctx, a); err != nil {
				return nil, err
			}
			svc.s.Events.Emit(ctx, a.TenantID, "partner", a.PartnerID, "incentive.applied", map[string]any{
				"award_id": a.ID, "folio_id": f.ID, "credit_minor": a.CreditMinor})
			return a, nil
		}
	}
	return a, nil
}

func (svc *IncentiveService) Awards(ctx context.Context, tenantID, p string) ([]model.IncentiveAward, error) {
	return svc.s.Store.Incentives().Awards(ctx, tenantID, p)
}
