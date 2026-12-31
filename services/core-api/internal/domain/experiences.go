package domain

// DDPortugal CON-01..04 (2026-12-30): suppliers of experiences, their experiences and when they run, adding an
// experience to a booking (cross-sell), and what each experience and supplier earns.
//
// An experience added to a booking becomes two money lines on that booking: an extra the client pays (on the
// partner's open statement when the booking is billed to a desk) and a supplier cost. The profit report and
// statements therefore count it with no special case.

import (
	"context"
	"errors"
	"fmt"
	"net/mail"
	"regexp"
	"sort"
	"strings"
	"time"

	"concierge-engine/services/core-api/internal/httpx"
	"concierge-engine/services/core-api/internal/model"
)

type ExperienceService struct{ s *Services }

var hhmm = regexp.MustCompile(`^([01]\d|2[0-3]):[0-5]\d$`)

func (svc *ExperienceService) partnerName(ctx context.Context, tenantID, id string) (string, error) {
	p, err := svc.s.Store.Partners().Get(ctx, tenantID, id)
	if err != nil {
		return "", bad("choose one of your partners as the supplier")
	}
	return p.Name, nil
}

// ---- CON-01 supplier terms ----

func (svc *ExperienceService) PutTerms(ctx context.Context, tenantID, actor string, in model.SupplierTerms) (*model.SupplierTerms, error) {
	name, err := svc.partnerName(ctx, tenantID, in.PartnerID)
	if err != nil {
		return nil, err
	}
	in.TenantID, in.PartnerName, in.UpdatedAt = tenantID, name, svc.s.Now()
	in.ContactName, in.ContactPhone, in.ContactEmail = strings.TrimSpace(in.ContactName), strings.TrimSpace(in.ContactPhone), strings.TrimSpace(in.ContactEmail)
	in.CancellationTerms, in.Notes = strings.TrimSpace(in.CancellationTerms), strings.TrimSpace(in.Notes)
	switch {
	case in.CommissionPct < 0 || in.CommissionPct > 100:
		return nil, bad("the commission is between 0 and 100%%")
	case in.PaymentDays < 0 || in.PaymentDays > 365:
		return nil, bad("payment is due between 0 and 365 days after the experience")
	case len(in.CancellationTerms) > 2000 || len(in.Notes) > 2000:
		return nil, bad("cancellation terms and notes are up to 2,000 characters each")
	case in.ContactEmail != "":
		if _, err := mail.ParseAddress(in.ContactEmail); err != nil {
			return nil, bad("the contact e-mail does not look right")
		}
	}
	if err := svc.s.Store.Experiences().PutTerms(ctx, &in); err != nil {
		return nil, err
	}
	svc.s.Audit.Log(ctx, tenantID, actor, "supplier.terms_saved", "partner", in.PartnerID, map[string]any{"commission_pct": in.CommissionPct, "payment_days": in.PaymentDays})
	return &in, nil
}

func (svc *ExperienceService) Terms(ctx context.Context, tenantID, partnerID string) (*model.SupplierTerms, error) {
	t, err := svc.s.Store.Experiences().Terms(ctx, tenantID, partnerID)
	if errors.Is(err, httpx.ErrNotFound) {
		name, err := svc.partnerName(ctx, tenantID, partnerID)
		if err != nil {
			return nil, httpx.ErrNotFound
		}
		return &model.SupplierTerms{TenantID: tenantID, PartnerID: partnerID, PartnerName: name}, nil
	}
	return t, err
}

func (svc *ExperienceService) Suppliers(ctx context.Context, tenantID string) ([]model.SupplierTerms, error) {
	return svc.s.Store.Experiences().ListTerms(ctx, tenantID)
}

// ---- CON-02 experiences ----

func (svc *ExperienceService) Save(ctx context.Context, tenantID, actor string, in model.Experience) (*model.Experience, error) {
	name, err := svc.partnerName(ctx, tenantID, in.SupplierID)
	if err != nil {
		return nil, err
	}
	t, err := svc.s.Store.Tenants().Get(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	in.Name, in.Description = strings.TrimSpace(in.Name), strings.TrimSpace(in.Description)
	in.Currency = strings.ToUpper(strings.TrimSpace(in.Currency))
	if in.Currency == "" {
		in.Currency = t.PricingRules.Currency
	}
	switch {
	case in.Name == "" || len(in.Name) > 120:
		return nil, bad("give the experience a name (up to 120 characters)")
	case len(in.Description) > 2000:
		return nil, bad("the description is up to 2,000 characters")
	case in.PriceMinor <= 0 || in.PriceMinor > maxMinor:
		return nil, bad("set the price per guest")
	case in.CostMinor < 0 || in.CostMinor > maxMinor:
		return nil, bad("the supplier cost cannot be negative")
	case len(in.Currency) != 3:
		return nil, bad("the currency is a 3-letter code, e.g. EUR")
	case in.Capacity < 1 || in.Capacity > 500:
		return nil, bad("places per start time are between 1 and 500")
	case in.LeadHours < 0 || in.LeadHours > 720:
		return nil, bad("notice needed is between 0 and 720 hours")
	case in.DurationMinutes < 15 || in.DurationMinutes > 1440:
		return nil, bad("the experience lasts between 15 minutes and 24 hours")
	case len(in.StartTimes) == 0 || len(in.StartTimes) > 24:
		return nil, bad("add at least one start time, e.g. 10:00")
	}
	seen := map[string]bool{}
	times := []string{}
	for _, s := range in.StartTimes {
		s = strings.TrimSpace(s)
		if !hhmm.MatchString(s) {
			return nil, bad("start times look like 09:30 (got %q)", s)
		}
		if !seen[s] {
			seen[s] = true
			times = append(times, s)
		}
	}
	sort.Strings(times)
	in.StartTimes = times
	days := map[int]bool{}
	for _, d := range in.Weekdays {
		if d < 0 || d > 6 {
			return nil, bad("days of the week are 0 (Sunday) to 6 (Saturday)")
		}
		days[d] = true
	}
	in.Weekdays = in.Weekdays[:0]
	for d := 0; d < 7; d++ {
		if days[d] {
			in.Weekdays = append(in.Weekdays, d)
		}
	}
	in.TenantID, in.SupplierName = tenantID, name
	if in.ID == "" {
		in.ID, in.CreatedAt = NewID(), svc.s.Now()
	} else {
		old, err := svc.s.Store.Experiences().Get(ctx, tenantID, in.ID)
		if err != nil {
			return nil, err
		}
		in.CreatedAt = old.CreatedAt
	}
	if err := svc.s.Store.Experiences().Put(ctx, &in); err != nil {
		return nil, err
	}
	svc.s.Audit.Log(ctx, tenantID, actor, "experience.saved", "experience", in.ID, map[string]any{"name": in.Name, "price_minor": in.PriceMinor, "cost_minor": in.CostMinor, "active": in.Active})
	return &in, nil
}

func (svc *ExperienceService) List(ctx context.Context, tenantID string) ([]model.Experience, error) {
	return svc.s.Store.Experiences().List(ctx, tenantID)
}

type ExperienceSlot struct {
	At       time.Time `json:"at"`
	Time     string    `json:"time"`
	Left     int       `json:"left"`
	Bookable bool      `json:"bookable"`
	Why      string    `json:"why,omitempty"`
}

func (svc *ExperienceService) zone(ctx context.Context, tenantID string) *time.Location {
	t, err := svc.s.Store.Tenants().Get(ctx, tenantID)
	if err != nil {
		return time.UTC
	}
	return TenantZone(t, "")
}

// Slots: the start times on one day, with places left and whether they can still be booked.
func (svc *ExperienceService) Slots(ctx context.Context, tenantID string, e *model.Experience, day time.Time) ([]ExperienceSlot, error) {
	zone := svc.zone(ctx, tenantID)
	d := day.In(zone)
	start := time.Date(d.Year(), d.Month(), d.Day(), 0, 0, 0, 0, zone)
	out := []ExperienceSlot{}
	if len(e.Weekdays) > 0 {
		ok := false
		for _, w := range e.Weekdays {
			ok = ok || w == int(start.Weekday())
		}
		if !ok {
			return out, nil
		}
	}
	taken, err := svc.s.Store.Experiences().Taken(ctx, tenantID, e.ID, start, start.Add(24*time.Hour))
	if err != nil {
		return nil, err
	}
	now := svc.s.Now()
	for _, hm := range e.StartTimes {
		var h, m int
		fmt.Sscanf(hm, "%d:%d", &h, &m)
		at := time.Date(start.Year(), start.Month(), start.Day(), h, m, 0, 0, zone)
		sl := ExperienceSlot{At: at, Time: hm, Left: max(0, e.Capacity-taken[at.Unix()])}
		switch {
		case !e.Active:
			sl.Why = "not on sale"
		case at.Before(now.Add(time.Duration(e.LeadHours) * time.Hour)):
			sl.Why = fmt.Sprintf("needs %d hours' notice", e.LeadHours)
		case sl.Left == 0:
			sl.Why = "full"
		default:
			sl.Bookable = true
		}
		out = append(out, sl)
	}
	return out, nil
}

func (svc *ExperienceService) Availability(ctx context.Context, tenantID, id, day string) ([]ExperienceSlot, error) {
	e, err := svc.s.Store.Experiences().Get(ctx, tenantID, id)
	if err != nil {
		return nil, err
	}
	d, err := time.ParseInLocation("2006-01-02", day, svc.zone(ctx, tenantID))
	if err != nil {
		return nil, bad("the day looks like 2027-05-14")
	}
	return svc.Slots(ctx, tenantID, e, d)
}

// ---- CON-04 add-ons on a booking ----

type AddonOffer struct {
	Experience model.Experience `json:"experience"`
	Slots      []ExperienceSlot `json:"slots"`
}

type BookingAddons struct {
	Booked []model.ExperienceBooking `json:"booked"`
	Offers []AddonOffer              `json:"offers"`
}

func (svc *ExperienceService) bookingCtx(ctx context.Context, tenantID, bookingID string) (*model.Booking, *model.ServiceRequest, *model.Quote, error) {
	b, err := svc.s.Store.Bookings().Get(ctx, tenantID, bookingID)
	if err != nil {
		return nil, nil, nil, err
	}
	r, err := svc.s.Store.Requests().Get(ctx, tenantID, b.RequestID)
	if err != nil {
		return nil, nil, nil, err
	}
	q, err := svc.s.Store.Quotes().Get(ctx, tenantID, b.QuoteID)
	if err != nil {
		return nil, nil, nil, err
	}
	return b, r, q, nil
}

// Addons: what is already added to the booking, and experiences that can go with it on its pick-up day.
func (svc *ExperienceService) Addons(ctx context.Context, tenantID, bookingID string) (*BookingAddons, error) {
	_, r, q, err := svc.bookingCtx(ctx, tenantID, bookingID)
	if err != nil {
		return nil, err
	}
	out := &BookingAddons{Booked: []model.ExperienceBooking{}, Offers: []AddonOffer{}}
	booked, err := svc.s.Store.Experiences().ForBooking(ctx, tenantID, bookingID)
	if err != nil {
		return nil, err
	}
	list, err := svc.s.Store.Experiences().List(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	names := map[string]string{}
	for _, e := range list {
		names[e.ID] = e.Name
	}
	for _, b := range booked {
		b.ExperienceName = names[b.ExperienceID]
		out.Booked = append(out.Booked, b)
	}
	if len(r.Items) == 0 || r.State == model.StateCancelled {
		return out, nil
	}
	vertical, day := r.Items[0].Vertical, time.Unix(r.Items[0].PickupAt, 0)
	for _, e := range list {
		if !e.Active || e.Currency != q.Currency {
			continue
		}
		if len(e.AddonFor) > 0 {
			ok := false
			for _, v := range e.AddonFor {
				ok = ok || strings.EqualFold(v, vertical)
			}
			if !ok {
				continue
			}
		}
		slots, err := svc.Slots(ctx, tenantID, &e, day)
		if err != nil || len(slots) == 0 {
			continue
		}
		out.Offers = append(out.Offers, AddonOffer{Experience: e, Slots: slots})
	}
	return out, nil
}

type AddonInput struct {
	ExperienceID string `json:"experience_id"`
	SlotAt       int64  `json:"slot_at"` // unix seconds of the start time
	Guests       int    `json:"guests"`
}

func (svc *ExperienceService) AddToBooking(ctx context.Context, tenantID, bookingID, actor string, in AddonInput) (*model.ExperienceBooking, error) {
	b, r, q, err := svc.bookingCtx(ctx, tenantID, bookingID)
	if err != nil {
		return nil, err
	}
	if b.State != "CONFIRMED" || r.State == model.StateCancelled || r.State == model.StateCompleted {
		return nil, bad("experiences can be added to confirmed bookings only")
	}
	e, err := svc.s.Store.Experiences().Get(ctx, tenantID, in.ExperienceID)
	if err != nil {
		return nil, bad("choose one of your experiences")
	}
	if in.Guests < 1 || in.Guests > e.Capacity {
		return nil, bad("guests are between 1 and %d", e.Capacity)
	}
	if e.Currency != q.Currency {
		return nil, bad("this experience is priced in %s and the booking in %s", e.Currency, q.Currency)
	}
	at := time.Unix(in.SlotAt, 0)
	slots, err := svc.Slots(ctx, tenantID, e, at)
	if err != nil {
		return nil, err
	}
	var slot *ExperienceSlot
	for i := range slots {
		if slots[i].At.Equal(at) {
			slot = &slots[i]
		}
	}
	switch {
	case slot == nil:
		return nil, bad("%s does not start at that time", e.Name)
	case !slot.Bookable:
		return nil, fmt.Errorf("%w: that start time cannot be booked: %s", httpx.ErrConflict, slot.Why)
	case slot.Left < in.Guests:
		return nil, fmt.Errorf("%w: only %d places left at %s", httpx.ErrConflict, slot.Left, slot.Time)
	}
	eb := &model.ExperienceBooking{ID: NewID(), TenantID: tenantID, ExperienceID: e.ID, BookingID: b.ID, SlotAt: at.UTC(), Guests: in.Guests,
		Status: model.ExperienceBooked, PriceMinor: e.PriceMinor * int64(in.Guests), CostMinor: e.CostMinor * int64(in.Guests),
		Currency: e.Currency, CreatedBy: actor, CreatedAt: svc.s.Now(), ExperienceName: e.Name}
	if err := svc.s.Store.Experiences().AddBooking(ctx, eb, e.Capacity); err != nil {
		if errors.Is(err, httpx.ErrConflict) {
			return nil, fmt.Errorf("%w: someone has just taken the last places at %s", httpx.ErrConflict, slot.Time)
		}
		return nil, err
	}
	label := fmt.Sprintf("%s, %s, %d guest(s)", e.Name, at.In(svc.zone(ctx, tenantID)).Format("2 Jan 15:04"), in.Guests)
	now := svc.s.Now()
	extra, err := svc.s.Profit.addDirect(ctx, tenantID, b, model.MoneyEntry{ID: NewID(), TenantID: tenantID, BookingID: b.ID, Side: model.EntryExtra,
		Category: "experience", Quantity: float64(in.Guests), UnitMinor: e.PriceMinor, AmountMinor: eb.PriceMinor, Currency: q.Currency, Note: label, CreatedBy: actor, CreatedAt: now})
	if err != nil {
		eb.Status = model.ExperienceFailed // never added: frees the places, not counted as removed
		_ = svc.s.Store.Experiences().UpdateBooking(ctx, eb)
		return nil, err
	}
	eb.ExtraEntryID = extra.ID
	if eb.CostMinor > 0 {
		if cost, err := svc.s.Profit.addDirect(ctx, tenantID, b, model.MoneyEntry{ID: NewID(), TenantID: tenantID, BookingID: b.ID, Side: model.EntryCost,
			Category: "supplier", AmountMinor: eb.CostMinor, Currency: q.Currency, Note: e.SupplierName + ": " + label, CreatedBy: actor, CreatedAt: now}); err == nil {
			eb.CostEntryID = cost.ID
		}
	}
	_ = svc.s.Store.Experiences().UpdateBooking(ctx, eb)
	svc.s.Audit.Log(ctx, tenantID, actor, "booking.experience_added", "booking", b.ID, map[string]any{"experience": e.Name, "slot_at": eb.SlotAt, "guests": in.Guests, "price_minor": eb.PriceMinor})
	return eb, nil
}

func (svc *ExperienceService) RemoveFromBooking(ctx context.Context, tenantID, bookingID, id, actor string) (*model.ExperienceBooking, error) {
	eb, err := svc.s.Store.Experiences().GetBooking(ctx, tenantID, id)
	if err != nil || eb.BookingID != bookingID {
		return nil, httpx.ErrNotFound
	}
	if eb.Status != model.ExperienceBooked {
		return nil, fmt.Errorf("%w: already removed", httpx.ErrConflict)
	}
	if eb.ExtraEntryID != "" {
		if err := svc.s.Profit.DeleteEntry(ctx, tenantID, bookingID, eb.ExtraEntryID); err != nil && !errors.Is(err, httpx.ErrNotFound) {
			return nil, err
		}
	}
	if eb.CostEntryID != "" {
		_ = svc.s.Profit.DeleteEntry(ctx, tenantID, bookingID, eb.CostEntryID)
	}
	eb.Status = model.ExperienceCancelled
	if err := svc.s.Store.Experiences().UpdateBooking(ctx, eb); err != nil {
		return nil, err
	}
	svc.s.Audit.Log(ctx, tenantID, actor, "booking.experience_removed", "booking", bookingID, map[string]any{"experience_booking_id": id})
	return eb, nil
}

// ---- CON-03 what each experience and supplier earns ----

type ExperienceReportRow struct {
	Key          string `json:"key"`
	Label        string `json:"label"`
	Currency     string `json:"currency"`
	Bookings     int    `json:"bookings"`
	Guests       int    `json:"guests"`
	Cancelled    int    `json:"cancelled"`
	RevenueMinor int64  `json:"revenue_minor"`
	CostMinor    int64  `json:"cost_minor"`
	MarginMinor  int64  `json:"margin_minor"`
}

type ExperienceReport struct {
	From        time.Time             `json:"from"`
	To          time.Time             `json:"to"`
	Experiences []ExperienceReportRow `json:"experiences"`
	Suppliers   []ExperienceReportRow `json:"suppliers"`
}

func (svc *ExperienceService) Report(ctx context.Context, tenantID string, from, to time.Time) (*ExperienceReport, error) {
	list, err := svc.s.Store.Experiences().List(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	byID := map[string]model.Experience{}
	for _, e := range list {
		byID[e.ID] = e
	}
	bs, err := svc.s.Store.Experiences().Between(ctx, tenantID, from, to)
	if err != nil {
		return nil, err
	}
	exp, sup := map[string]*ExperienceReportRow{}, map[string]*ExperienceReportRow{}
	bump := func(m map[string]*ExperienceReportRow, key, label string, b model.ExperienceBooking) {
		k := key + "/" + b.Currency
		r := m[k]
		if r == nil {
			r = &ExperienceReportRow{Key: key, Label: label, Currency: b.Currency}
			m[k] = r
		}
		if b.Status != model.ExperienceBooked {
			if b.Status == model.ExperienceCancelled { // removed by staff; a failed add is not counted
				r.Cancelled++
			}
			return
		}
		r.Bookings++
		r.Guests += b.Guests
		r.RevenueMinor += b.PriceMinor
		r.CostMinor += b.CostMinor
		r.MarginMinor = r.RevenueMinor - r.CostMinor
	}
	for _, b := range bs {
		e := byID[b.ExperienceID]
		bump(exp, b.ExperienceID, e.Name, b)
		bump(sup, e.SupplierID, e.SupplierName, b)
	}
	flat := func(m map[string]*ExperienceReportRow) []ExperienceReportRow {
		out := []ExperienceReportRow{}
		for _, r := range m {
			out = append(out, *r)
		}
		sort.Slice(out, func(i, j int) bool { return out[i].MarginMinor > out[j].MarginMinor })
		return out
	}
	return &ExperienceReport{From: from, To: to, Experiences: flat(exp), Suppliers: flat(sup)}, nil
}
