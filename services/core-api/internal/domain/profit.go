package domain

// DDPortugal Release 2 (2026-12-21): costs and extras per booking (FIN-02, BKG-07), contribution per booking
// (FIN-03), overhead sharing (FIN-04), contribution by channel / partner / vehicle / chauffeur (FIN-05) and
// partner desk limits (PRT-05). The formula's parts are all settings; nothing about DDPortugal is hard-coded.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"regexp"
	"sort"
	"strings"
	"time"

	"concierge-engine/services/core-api/internal/httpx"
	"concierge-engine/services/core-api/internal/model"
)

type ProfitService struct{ s *Services }

const (
	settingsProfit = "profit"
	settingsDesk   = "desk_limits"
	maxMinor       = int64(1_000_000_000)
)

var profitKeyRe = regexp.MustCompile(`^[a-z0-9_]{1,30}$`)

func defaultProfitSettings(tenantID string) *model.ProfitSettings {
	return &model.ProfitSettings{
		TenantID: tenantID,
		CostCategories: []model.CostCategory{
			{Key: "fuel", Label: "Fuel", Counts: true},
			{Key: "tolls", Label: "Tolls", Counts: true},
			{Key: "parking", Label: "Parking", Counts: true},
			{Key: "chauffeur_pay", Label: "Chauffeur pay", Counts: true},
			{Key: "supplier", Label: "Supplier (subcontracted car or service)", Counts: true},
			{Key: "other", Label: "Other", Counts: true},
		},
		ExtraRates: []model.ExtraRate{
			{Key: "waiting", Label: "Waiting time", Unit: "minute"},
			{Key: "extra_hour", Label: "Extra hours", Unit: "hour"},
			{Key: "extra_km", Label: "Extra kilometres", Unit: "km"},
			{Key: "tolls", Label: "Tolls", Unit: "each", AtCost: true},
			{Key: "parking", Label: "Parking", Unit: "each", AtCost: true},
			{Key: "other", Label: "Other", Unit: "each", AtCost: true},
		},
		Overhead: model.Overhead{Method: "none"},
	}
}

func (svc *ProfitService) getJSON(ctx context.Context, tenantID, name string, out any) (bool, error) {
	raw, err := svc.s.Store.Settings().Get(ctx, tenantID, name)
	if errors.Is(err, httpx.ErrNotFound) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return true, json.Unmarshal(raw, out)
}

func (svc *ProfitService) Settings(ctx context.Context, tenantID string) (*model.ProfitSettings, error) {
	out := defaultProfitSettings(tenantID)
	var got model.ProfitSettings
	ok, err := svc.getJSON(ctx, tenantID, settingsProfit, &got)
	if err != nil || !ok {
		return out, err
	}
	got.TenantID = tenantID
	return &got, nil
}

func bad(format string, a ...any) error {
	return fmt.Errorf("%w: %s", httpx.ErrValidation, fmt.Sprintf(format, a...))
}

func (svc *ProfitService) PutSettings(ctx context.Context, in *model.ProfitSettings) (*model.ProfitSettings, error) {
	if len(in.CostCategories) == 0 || len(in.CostCategories) > 30 || len(in.ExtraRates) > 30 {
		return nil, bad("1 to 30 cost kinds and at most 30 extras")
	}
	seen := map[string]bool{}
	for i := range in.CostCategories {
		c := &in.CostCategories[i]
		c.Key, c.Label = strings.TrimSpace(c.Key), strings.TrimSpace(c.Label)
		if !profitKeyRe.MatchString(c.Key) || seen[c.Key] || c.Label == "" || len(c.Label) > 60 {
			return nil, bad("cost kind %q: a unique short key (a-z, 0-9, _) and a label up to 60 characters", c.Key)
		}
		seen[c.Key] = true
	}
	seen = map[string]bool{}
	for i := range in.ExtraRates {
		e := &in.ExtraRates[i]
		e.Key, e.Label = strings.TrimSpace(e.Key), strings.TrimSpace(e.Label)
		if !profitKeyRe.MatchString(e.Key) || seen[e.Key] || e.Label == "" || len(e.Label) > 60 {
			return nil, bad("extra %q: a unique short key (a-z, 0-9, _) and a label up to 60 characters", e.Key)
		}
		seen[e.Key] = true
		switch e.Unit {
		case "minute", "hour", "km", "each":
		default:
			return nil, bad("extra %q: the unit is minute, hour, km or each", e.Key)
		}
		if e.UnitMinor < 0 || e.UnitMinor > maxMinor || e.FreeUnits < 0 || e.FreeUnits > 10000 {
			return nil, bad("extra %q: price or free allowance out of range", e.Key)
		}
	}
	if in.ChauffeurPayPct < 0 || in.ChauffeurPayPct > 100 {
		return nil, bad("chauffeur pay is 0 to 100%% of the fare")
	}
	switch in.Overhead.Method {
	case "", "none":
		in.Overhead = model.Overhead{Method: "none"}
	case "per_booking", "per_hour":
		if in.Overhead.AmountMinor <= 0 || in.Overhead.AmountMinor > maxMinor {
			return nil, bad("overhead: an amount above zero")
		}
		in.Overhead.Pct = 0
	case "pct_revenue":
		if in.Overhead.Pct <= 0 || in.Overhead.Pct > 100 {
			return nil, bad("overhead: a share of revenue between 0 and 100%%")
		}
		in.Overhead.AmountMinor = 0
	default:
		return nil, bad("overhead: none, per_booking, pct_revenue or per_hour")
	}
	in.UpdatedAt = svc.s.Now()
	raw, err := json.Marshal(in)
	if err != nil {
		return nil, err
	}
	if err := svc.s.Store.Settings().Put(ctx, in.TenantID, settingsProfit, raw); err != nil {
		return nil, err
	}
	return in, nil
}

// ---- partner desk limits (PRT-05) ----

func (svc *ProfitService) DeskLimits(ctx context.Context, tenantID string) (*model.DeskLimits, error) {
	out := &model.DeskLimits{TenantID: tenantID, Partners: []model.PartnerLimit{}}
	if _, err := svc.getJSON(ctx, tenantID, settingsDesk, out); err != nil {
		return nil, err
	}
	out.TenantID = tenantID
	if out.Partners == nil {
		out.Partners = []model.PartnerLimit{}
	}
	return out, nil
}

func (svc *ProfitService) PutDeskLimits(ctx context.Context, in *model.DeskLimits) (*model.DeskLimits, error) {
	if in.DefaultMinNoticeHours < 0 || in.DefaultMinNoticeHours > 720 {
		return nil, bad("notice is 0 to 720 hours")
	}
	if len(in.Partners) > 1000 {
		return nil, bad("too many partners")
	}
	seen := map[string]bool{}
	keep := []model.PartnerLimit{}
	for _, p := range in.Partners {
		if p.PartnerID == "" || seen[p.PartnerID] {
			return nil, bad("each partner once")
		}
		seen[p.PartnerID] = true
		if p.MinNoticeHours < 0 || p.MinNoticeHours > 720 || len(p.ServiceIDs) > 200 {
			return nil, bad("notice is 0 to 720 hours")
		}
		if _, err := svc.s.Store.Partners().Get(ctx, in.TenantID, p.PartnerID); err != nil {
			return nil, bad("partner %s not found", p.PartnerID)
		}
		if p.MinNoticeHours > 0 || len(p.ServiceIDs) > 0 {
			keep = append(keep, p)
		}
	}
	in.Partners = keep
	in.UpdatedAt = svc.s.Now()
	raw, err := json.Marshal(in)
	if err != nil {
		return nil, err
	}
	if err := svc.s.Store.Settings().Put(ctx, in.TenantID, settingsDesk, raw); err != nil {
		return nil, err
	}
	return in, nil
}

// DeskRules: the notice (hours) and the services (nil = all) one partner may book on its desk.
func (svc *ProfitService) DeskRules(ctx context.Context, tenantID, partnerID string) (int, map[string]bool) {
	l, err := svc.DeskLimits(ctx, tenantID)
	if err != nil {
		return 0, nil
	}
	hours := l.DefaultMinNoticeHours
	var allowed map[string]bool
	for _, p := range l.Partners {
		if p.PartnerID != partnerID {
			continue
		}
		if p.MinNoticeHours > 0 {
			hours = p.MinNoticeHours
		}
		if len(p.ServiceIDs) > 0 {
			allowed = map[string]bool{}
			for _, id := range p.ServiceIDs {
				allowed[id] = true
			}
		}
	}
	return hours, allowed
}

// ---- costs and extras ----

func round(x float64) int64 { return int64(math.Round(x)) }

func (svc *ProfitService) Entries(ctx context.Context, tenantID, bookingID string) ([]model.MoneyEntry, error) {
	if _, err := svc.s.Store.Bookings().Get(ctx, tenantID, bookingID); err != nil {
		return nil, err
	}
	return svc.s.Store.Money().List(ctx, tenantID, bookingID)
}

func (svc *ProfitService) AddEntry(ctx context.Context, tenantID, bookingID, actor string, in model.MoneyEntry) (*model.MoneyEntry, error) {
	b, err := svc.s.Store.Bookings().Get(ctx, tenantID, bookingID)
	if err != nil {
		return nil, err
	}
	st, err := svc.Settings(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	e := model.MoneyEntry{ID: NewID(), TenantID: tenantID, BookingID: b.ID, Side: in.Side, Category: in.Category,
		Note: strings.TrimSpace(in.Note), CreatedBy: actor, CreatedAt: svc.s.Now()}
	if len(e.Note) > 300 {
		return nil, bad("the note is up to 300 characters")
	}
	if q, err := svc.s.Store.Quotes().Get(ctx, tenantID, b.QuoteID); err == nil {
		e.Currency = q.Currency
	}
	switch in.Side {
	case model.EntryCost:
		ok := false
		for _, c := range st.CostCategories {
			ok = ok || c.Key == in.Category
		}
		if !ok {
			return nil, bad("choose one of the cost kinds in the profitability settings")
		}
		if in.AmountMinor <= 0 || in.AmountMinor > maxMinor {
			return nil, bad("the amount must be above zero")
		}
		e.AmountMinor = in.AmountMinor
	case model.EntryExtra:
		var rate *model.ExtraRate
		for i := range st.ExtraRates {
			if st.ExtraRates[i].Key == in.Category {
				rate = &st.ExtraRates[i]
			}
		}
		if rate == nil {
			return nil, bad("choose one of the extras in the profitability settings")
		}
		if rate.AtCost || rate.UnitMinor == 0 {
			if in.AmountMinor <= 0 || in.AmountMinor > maxMinor {
				return nil, bad("type the amount to charge")
			}
			e.AmountMinor, e.Quantity = in.AmountMinor, in.Quantity
		} else {
			if in.Quantity <= 0 || in.Quantity > 100000 {
				return nil, bad("how many %ss?", rate.Unit)
			}
			billable := math.Max(0, in.Quantity-rate.FreeUnits)
			e.Quantity, e.UnitMinor, e.AmountMinor = in.Quantity, rate.UnitMinor, round(billable*float64(rate.UnitMinor))
			if e.AmountMinor == 0 {
				return nil, bad("nothing to charge: %g %s(s) are within the free allowance", in.Quantity, rate.Unit)
			}
		}
	default:
		return nil, bad("side is cost or extra")
	}
	return svc.addDirect(ctx, tenantID, b, e)
}

// addDirect saves a money line that is already checked (extras also go on the partner's open statement).
func (svc *ProfitService) addDirect(ctx context.Context, tenantID string, b *model.Booking, e model.MoneyEntry) (*model.MoneyEntry, error) {
	if e.Side == model.EntryExtra {
		e.OnStatement = svc.moveStatement(ctx, tenantID, b, e.AmountMinor)
	}
	if err := svc.s.Store.Money().Add(ctx, &e); err != nil {
		if e.OnStatement {
			svc.moveStatement(ctx, tenantID, b, -e.AmountMinor)
		}
		return nil, err
	}
	svc.s.Events.Emit(ctx, tenantID, "booking", b.ID, "booking."+e.Side+"_added",
		map[string]any{"entry_id": e.ID, "category": e.Category, "amount_minor": e.AmountMinor, "on_statement": e.OnStatement})
	return &e, nil
}

func (svc *ProfitService) DeleteEntry(ctx context.Context, tenantID, bookingID, id string) error {
	e, err := svc.s.Store.Money().Get(ctx, tenantID, id)
	if err != nil {
		return err
	}
	if e.BookingID != bookingID {
		return httpx.ErrNotFound
	}
	if e.OnStatement {
		b, err := svc.s.Store.Bookings().Get(ctx, tenantID, bookingID)
		if err != nil {
			return err
		}
		if !svc.moveStatement(ctx, tenantID, b, -e.AmountMinor) {
			return fmt.Errorf("%w: this extra is on a statement that has been issued; adjust the statement by hand", httpx.ErrConflict)
		}
	}
	if err := svc.s.Store.Money().Delete(ctx, tenantID, id); err != nil {
		return err
	}
	svc.s.Events.Emit(ctx, tenantID, "booking", bookingID, "booking."+e.Side+"_removed",
		map[string]any{"entry_id": e.ID, "category": e.Category, "amount_minor": e.AmountMinor})
	return nil
}

// moveStatement adds delta to the booking's line on its partner's OPEN statement. False = not billed on a
// statement, or the statement is already issued (then an event asks staff to adjust it by hand).
func (svc *ProfitService) moveStatement(ctx context.Context, tenantID string, b *model.Booking, delta int64) bool {
	if b.SourcePartnerID == "" {
		return false
	}
	folios, err := svc.s.Store.Folios().ListForPartner(ctx, tenantID, b.SourcePartnerID)
	if err != nil {
		return false
	}
	for _, f := range folios {
		for _, l := range f.Lines {
			if l.BookingID != b.ID {
				continue
			}
			if f.State != model.FolioOpen {
				svc.s.Events.Emit(ctx, tenantID, "booking", b.ID, "channel.folio_extra_manual",
					map[string]any{"folio_id": f.ID, "delta_minor": delta, "reason": "statement already issued — adjust it by hand"})
				return false
			}
			if l.AmountMinor+delta < 0 {
				return false
			}
			return svc.s.Store.Folios().SetLineAmount(ctx, tenantID, f.ID, b.ID, l.AmountMinor+delta) == nil
		}
	}
	return false
}

// ---- contribution ----

// profitData is everything the sums need, loaded once for a report.
type profitData struct {
	st         *model.ProfitSettings
	partners   map[string]string
	crew       map[string]string
	fleet      map[string]string
	services   map[string]string
	payouts    map[string][]model.Payout
	money      map[string][]model.MoneyEntry
	cancels    map[string]*model.CancellationCharge
	assignment map[string]*model.Assignment
	reqs       map[string]*model.ServiceRequest // read in bulk by Bookings; compute falls back to one read
}

func (svc *ProfitService) load(ctx context.Context, tenantID string, bookingIDs []string) (*profitData, error) {
	d := &profitData{partners: map[string]string{}, crew: map[string]string{}, fleet: map[string]string{},
		services: map[string]string{}, payouts: map[string][]model.Payout{}, money: map[string][]model.MoneyEntry{},
		cancels: map[string]*model.CancellationCharge{}, assignment: map[string]*model.Assignment{}}
	var err error
	if d.st, err = svc.Settings(ctx, tenantID); err != nil {
		return nil, err
	}
	if ps, err := svc.s.Store.Partners().List(ctx, tenantID); err == nil {
		for _, p := range ps {
			d.partners[p.ID] = p.Name
		}
	}
	if cs, err := svc.s.Store.Dispatch().ListCrew(ctx, tenantID); err == nil {
		for _, c := range cs {
			d.crew[c.ID] = c.FullName
		}
	}
	if fs, err := svc.s.Store.Dispatch().ListFleet(ctx, tenantID); err == nil {
		for _, f := range fs {
			d.fleet[f.ID] = strings.TrimSpace(f.Label + " " + f.Plate)
		}
	}
	if cat, err := svc.s.Store.Catalog().List(ctx, tenantID); err == nil {
		for _, c := range cat {
			d.services[c.ID] = c.Name
		}
	}
	pos, err := svc.s.Store.Payouts().List(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	for _, po := range pos {
		if po.BookingID != "" && po.State != model.PayoutFailed && po.State != model.PayoutCompensated {
			d.payouts[po.BookingID] = append(d.payouts[po.BookingID], po)
		}
	}
	bid := ""
	if len(bookingIDs) == 1 {
		bid = bookingIDs[0]
	}
	ms, err := svc.s.Store.Money().List(ctx, tenantID, bid)
	if err != nil {
		return nil, err
	}
	for _, m := range ms {
		d.money[m.BookingID] = append(d.money[m.BookingID], m)
	}
	if cs, err := svc.s.Store.Cancellations().List(ctx, tenantID); err == nil {
		for i := range cs {
			d.cancels[cs[i].BookingID] = &cs[i]
		}
	}
	as, err := svc.s.Store.Dispatch().AssignmentsForBookings(ctx, tenantID, bookingIDs)
	if err != nil {
		return nil, err
	}
	for i := range as {
		a := &as[i]
		if a.Status == "CANCELLED_TRIP" {
			continue
		}
		if cur := d.assignment[a.BookingID]; cur == nil || a.CreatedAt.After(cur.CreatedAt) {
			d.assignment[a.BookingID] = a
		}
	}
	return d, nil
}

func (svc *ProfitService) compute(ctx context.Context, tenantID string, b *model.Booking, d *profitData) *model.BookingProfit {
	p := &model.BookingProfit{BookingID: b.ID, RequestID: b.RequestID, State: b.State, Channel: b.SourceKind,
		PartnerID: b.SourcePartnerID, PartnerName: d.partners[b.SourcePartnerID], Costs: []model.ProfitCostLine{}}
	if p.Channel == "" {
		p.Channel = model.SourceDirect
	}
	r := d.reqs[b.RequestID]
	if r == nil {
		if got, err := svc.s.Store.Requests().Get(ctx, tenantID, b.RequestID); err == nil {
			r = got
		}
	}
	if r != nil {
		p.State = string(r.State)
		if len(r.Items) > 0 {
			p.PickupAt = time.Unix(r.Items[0].PickupAt, 0).UTC()
			p.ServiceName = d.services[r.Items[0].Attributes["catalog_service_id"]]
		}
	}
	if p.PickupAt.IsZero() || p.PickupAt.Unix() == 0 {
		p.PickupAt = b.CreatedAt
	}
	var total, tax int64
	if q, err := svc.s.Store.Quotes().Get(ctx, tenantID, b.QuoteID); err == nil {
		total, tax, p.Currency = q.TotalMinor, q.TaxMinor, q.Currency
	}
	ratio := 0.0
	if total > 0 {
		ratio = float64(tax) / float64(total)
	}
	cancelled := p.State == string(model.StateCancelled)
	fareGross := total
	if cancelled {
		fareGross = 0
		if c := d.cancels[b.ID]; c != nil {
			fareGross = c.FeeMinor
		}
		p.Notes = append(p.Notes, "cancelled: only the cancellation fee counts as revenue")
	}
	var extrasGross int64
	for _, m := range d.money[b.ID] {
		if m.Side == model.EntryExtra {
			extrasGross += m.AmountMinor
		}
	}
	fareVAT, extrasVAT := round(float64(fareGross)*ratio), round(float64(extrasGross)*ratio)
	p.FareMinor, p.ExtrasMinor, p.VATMinor = fareGross-fareVAT, extrasGross-extrasVAT, fareVAT+extrasVAT
	p.RevenueMinor = p.FareMinor + p.ExtrasMinor

	a := d.assignment[b.ID]
	if a != nil {
		p.VehicleID, p.VehicleLabel = a.FleetResourceID, d.fleet[a.FleetResourceID]
		p.ChauffeurID, p.ChauffeurName = a.CrewMemberID, d.crew[a.CrewMemberID]
	}

	labels, counts := map[string]string{}, map[string]bool{}
	order := []string{}
	for _, c := range d.st.CostCategories {
		labels[c.Key], counts[c.Key] = c.Label, c.Counts
		order = append(order, c.Key)
	}
	byCat := map[string]int64{}
	for _, m := range d.money[b.ID] {
		if m.Side != model.EntryCost {
			continue
		}
		if _, known := labels[m.Category]; !known {
			labels[m.Category], counts[m.Category] = m.Category, true
			order = append(order, m.Category)
		}
		byCat[m.Category] += m.AmountMinor
	}
	add := func(l model.ProfitCostLine) {
		p.Costs = append(p.Costs, l)
		if l.Counts {
			p.CostsMinor += l.AmountMinor
		}
	}
	for _, k := range order {
		if byCat[k] > 0 {
			add(model.ProfitCostLine{Category: k, Label: labels[k], AmountMinor: byCat[k], Counts: counts[k]})
		}
	}
	if d.st.ChauffeurPayPct > 0 && !cancelled && a != nil && a.CrewMemberID != "" && a.PartnerID == "" && byCat["chauffeur_pay"] == 0 {
		add(model.ProfitCostLine{Category: "chauffeur_pay", Label: fmt.Sprintf("Chauffeur pay (%g%% of the fare)", d.st.ChauffeurPayPct),
			AmountMinor: round(float64(p.RevenueMinor) * d.st.ChauffeurPayPct / 100), Counts: true, Auto: true})
	}
	var commission, toPartner int64
	for _, po := range d.payouts[b.ID] {
		if po.Currency != "" && p.Currency != "" && po.Currency != p.Currency {
			p.Notes = append(p.Notes, "a payout in another currency is left out")
			continue
		}
		if po.PartnerID == b.SourcePartnerID {
			commission += po.AmountMinor
		} else {
			toPartner += po.AmountMinor
		}
	}
	if commission > 0 {
		add(model.ProfitCostLine{Category: "partner_commission", Label: "Partner commission", AmountMinor: commission, Counts: !d.st.SkipPartnerPayouts, Auto: true})
	}
	if toPartner > 0 {
		add(model.ProfitCostLine{Category: "paid_to_partner", Label: "Paid to the partner who drove", AmountMinor: toPartner, Counts: !d.st.SkipPartnerPayouts, Auto: true})
	}
	p.ContributionMinor = p.RevenueMinor - p.CostsMinor

	switch o := d.st.Overhead; o.Method {
	case "per_booking":
		if !cancelled {
			p.OverheadMinor = o.AmountMinor
		}
	case "pct_revenue":
		p.OverheadMinor = round(float64(p.RevenueMinor) * o.Pct / 100)
	case "per_hour":
		if !cancelled && a != nil && !a.StartAt.IsZero() && a.EndAt.After(a.StartAt) {
			p.OverheadMinor = round(a.EndAt.Sub(a.StartAt).Hours() * float64(o.AmountMinor))
		} else if !cancelled {
			p.Notes = append(p.Notes, "no service hours known yet, so no overhead is shared to it")
		}
	}
	p.NetMinor = p.ContributionMinor - p.OverheadMinor
	p.MarginPct = pct(p.ContributionMinor, p.RevenueMinor)
	return p
}

func pct(part, whole int64) float64 {
	if whole == 0 {
		return 0
	}
	return math.Round(float64(part)*1000/float64(whole)) / 10
}

func (svc *ProfitService) ForBooking(ctx context.Context, tenantID, bookingID string) (*model.BookingProfit, error) {
	b, err := svc.s.Store.Bookings().Get(ctx, tenantID, bookingID)
	if err != nil {
		return nil, err
	}
	d, err := svc.load(ctx, tenantID, []string{b.ID})
	if err != nil {
		return nil, err
	}
	return svc.compute(ctx, tenantID, b, d), nil
}

// Bookings: the contribution of every booking whose pick-up falls in [from, to).
func (svc *ProfitService) Bookings(ctx context.Context, tenantID string, from, to time.Time) ([]model.BookingProfit, error) {
	if !to.After(from) || to.Sub(from) > 400*24*time.Hour {
		return nil, bad("choose a period of up to 400 days")
	}
	all, err := svc.s.Store.Bookings().List(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	// Requests are read in bulk (1,000 at a time) and bookings whose pick-up is outside the window are dropped
	// before anything else is read: the partner incentives report took two minutes reading every booking's
	// request and price one at a time.
	reqIDs := make([]string, 0, len(all))
	for _, b := range all {
		if b.RequestID != "" {
			reqIDs = append(reqIDs, b.RequestID)
		}
	}
	reqs := make(map[string]*model.ServiceRequest, len(reqIDs))
	for i := 0; i < len(reqIDs); i += 1000 {
		got, err := svc.s.Store.Requests().ByIDs(ctx, tenantID, reqIDs[i:min(i+1000, len(reqIDs))])
		if err != nil {
			return nil, err
		}
		for j := range got {
			reqs[got[j].ID] = &got[j]
		}
	}
	keep, ids := []int{}, []string{}
	for i, b := range all {
		at := b.CreatedAt
		if r := reqs[b.RequestID]; r != nil && len(r.Items) > 0 && r.Items[0].PickupAt != 0 {
			at = time.Unix(r.Items[0].PickupAt, 0).UTC()
		}
		if !at.Before(from) && at.Before(to) {
			keep = append(keep, i)
			ids = append(ids, b.ID)
		}
	}
	out := []model.BookingProfit{}
	if len(keep) == 0 {
		return out, nil
	}
	d, err := svc.load(ctx, tenantID, ids)
	if err != nil {
		return nil, err
	}
	d.reqs = reqs
	for _, i := range keep {
		p := svc.compute(ctx, tenantID, &all[i], d)
		if !p.PickupAt.Before(from) && p.PickupAt.Before(to) {
			out = append(out, *p)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].PickupAt.Before(out[j].PickupAt) })
	return out, nil
}

const profitFormula = "Revenue = fare after discounts (or the cancellation fee) + extras, without VAT. " +
	"Contribution = revenue − the direct costs that count (as set in the profitability settings). " +
	"Net = contribution − the overhead share."

func (svc *ProfitService) Report(ctx context.Context, tenantID, group string, from, to time.Time) (*model.ProfitReport, error) {
	switch group {
	case "channel", "partner", "vehicle", "chauffeur", "service":
	case "":
		group = "channel"
	default:
		return nil, bad("group by channel, partner, vehicle, chauffeur or service")
	}
	list, err := svc.Bookings(ctx, tenantID, from, to)
	if err != nil {
		return nil, err
	}
	rep := &model.ProfitReport{Group: group, From: from, To: to, Rows: []model.ProfitRow{}, Totals: []model.ProfitRow{}, Formula: profitFormula}
	rows, totals := map[string]*model.ProfitRow{}, map[string]*model.ProfitRow{}
	keys, curs := []string{}, []string{}
	for _, p := range list {
		key, label := "", ""
		switch group {
		case "channel":
			key, label = p.Channel, p.Channel
		case "partner":
			key, label = p.PartnerID, p.PartnerName
			if key == "" {
				label = "No partner (direct)"
			}
		case "vehicle":
			key, label = p.VehicleID, p.VehicleLabel
			if key == "" {
				label = "No vehicle assigned"
			}
		case "chauffeur":
			key, label = p.ChauffeurID, p.ChauffeurName
			if key == "" {
				label = "No chauffeur assigned"
			}
		case "service":
			key, label = p.ServiceName, p.ServiceName
			if key == "" {
				label = "Point-to-point (no catalogue service)"
			}
		}
		if label == "" {
			label = key
		}
		k := key + "|" + p.Currency
		r := rows[k]
		if r == nil {
			r = &model.ProfitRow{Key: key, Label: label, Currency: p.Currency}
			rows[k] = r
			keys = append(keys, k)
		}
		t := totals[p.Currency]
		if t == nil {
			t = &model.ProfitRow{Key: "total", Label: "Total", Currency: p.Currency}
			totals[p.Currency] = t
			curs = append(curs, p.Currency)
		}
		for _, x := range []*model.ProfitRow{r, t} {
			x.Bookings++
			x.RevenueMinor += p.RevenueMinor
			x.CostsMinor += p.CostsMinor
			x.ContributionMinor += p.ContributionMinor
			x.OverheadMinor += p.OverheadMinor
			x.NetMinor += p.NetMinor
		}
	}
	for _, k := range keys {
		r := rows[k]
		r.MarginPct = pct(r.ContributionMinor, r.RevenueMinor)
		rep.Rows = append(rep.Rows, *r)
	}
	sort.SliceStable(rep.Rows, func(i, j int) bool { return rep.Rows[i].RevenueMinor > rep.Rows[j].RevenueMinor })
	for _, c := range curs {
		t := totals[c]
		t.MarginPct = pct(t.ContributionMinor, t.RevenueMinor)
		rep.Totals = append(rep.Totals, *t)
	}
	return rep, nil
}
