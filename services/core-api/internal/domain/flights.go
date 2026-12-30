package domain

// DDPortugal FLTAPI-03 (2026-12-22): configurable pick-up rules by flight status, bookings that follow their
// flight, and the dispatcher's list of flight problems.

import (
	"context"
	"encoding/json"
	"regexp"
	"strings"
	"time"

	"concierge-engine/services/core-api/internal/model"
)

const settingsFlights = "flights"

func defaultFlightRules(tenantID string) *model.FlightRules {
	// The values the platform used before they became settings (Phase 61).
	return &model.FlightRules{TenantID: tenantID, BaseBufferMinutes: 45, HeavyLuggageExtraMinutes: 15, AssistanceExtraMinutes: 15,
		OriginRules: []model.OriginRule{}, MaxBufferMinutes: 90, MinShiftMinutes: 0, FlagDelayMinutes: 60, NotifyGuest: true, MoveEarlier: true}
}

func (svc *JourneyService) Rules(ctx context.Context, tenantID string) (*model.FlightRules, error) {
	out := defaultFlightRules(tenantID)
	var got model.FlightRules
	ok, err := svc.s.Profit.getJSON(ctx, tenantID, settingsFlights, &got)
	if err != nil || !ok {
		return out, err
	}
	got.TenantID = tenantID
	if got.OriginRules == nil {
		got.OriginRules = []model.OriginRule{}
	}
	return &got, nil
}

var iataRe = regexp.MustCompile(`^[A-Z]{3}$`)

func (svc *JourneyService) PutRules(ctx context.Context, in *model.FlightRules) (*model.FlightRules, error) {
	in0 := func(v, max int) bool { return v >= 0 && v <= max }
	switch {
	case !in0(in.BaseBufferMinutes, 240) || !in0(in.HeavyLuggageExtraMinutes, 120) || !in0(in.AssistanceExtraMinutes, 120):
		return nil, bad("buffers are 0 to 240 minutes")
	case in.MaxBufferMinutes < in.BaseBufferMinutes || in.MaxBufferMinutes > 360:
		return nil, bad("the most after landing must be at least the base time, and at most 360 minutes")
	case !in0(in.MinShiftMinutes, 120) || !in0(in.FlagDelayMinutes, 1440):
		return nil, bad("minimum change 0 to 120 minutes; flag after 0 to 1440 minutes")
	case len(in.OriginRules) > 30:
		return nil, bad("at most 30 airport rules")
	}
	for i := range in.OriginRules {
		r := &in.OriginRules[i]
		r.Label = strings.TrimSpace(r.Label)
		if r.Label == "" || len(r.Label) > 60 || !in0(r.ExtraMinutes, 180) || len(r.Airports) == 0 || len(r.Airports) > 300 {
			return nil, bad("airport rule %d: a name, 1 to 300 airports and 0 to 180 extra minutes", i+1)
		}
		for j, a := range r.Airports {
			r.Airports[j] = strings.ToUpper(strings.TrimSpace(a))
			if !iataRe.MatchString(r.Airports[j]) {
				return nil, bad("%q is not a three-letter airport code", a)
			}
		}
	}
	in.UpdatedAt = svc.s.Now()
	raw, err := json.Marshal(in)
	if err != nil {
		return nil, err
	}
	if err := svc.s.Store.Settings().Put(ctx, in.TenantID, settingsFlights, raw); err != nil {
		return nil, err
	}
	return in, nil
}

// bufferFor: minutes from landing to pick-up for this guest and this origin airport.
func (svc *JourneyService) bufferFor(ctx context.Context, tenantID, clientID, origin string) int {
	st, _ := svc.Rules(ctx, tenantID)
	buffer := st.BaseBufferMinutes
	if clientID != "" {
		if rp, err := svc.s.Clients.RideProfile(ctx, tenantID, clientID); err == nil {
			if rp.Luggage == "heavy" {
				buffer += st.HeavyLuggageExtraMinutes
			}
			if rp.Mobility == "assistance" || rp.Mobility == "wheelchair" {
				buffer += st.AssistanceExtraMinutes
			}
		}
	}
	origin = strings.ToUpper(strings.TrimSpace(origin))
	for _, r := range st.OriginRules {
		for _, a := range r.Airports {
			if a == origin {
				buffer += r.ExtraMinutes
			}
		}
	}
	if buffer > st.MaxBufferMinutes {
		buffer = st.MaxBufferMinutes
	}
	return buffer
}

// FollowBooking makes a booking with a flight number follow that flight: a flight leg landing at
// pick-up minus the buffer, and the booking's ground leg linked to it. Once per booking.
func (svc *JourneyService) FollowBooking(ctx context.Context, tenantID, bookingID, origin string) (*model.ItineraryLeg, error) {
	if legs, err := svc.s.Store.Itineraries().ForBooking(ctx, tenantID, bookingID); err == nil && len(legs) > 0 {
		return nil, nil // already followed
	}
	b, err := svc.s.Store.Bookings().Get(ctx, tenantID, bookingID)
	if err != nil {
		return nil, err
	}
	req, err := svc.s.Store.Requests().Get(ctx, tenantID, b.RequestID)
	if err != nil || len(req.Items) == 0 || req.Items[0].FlightNumber == "" {
		return nil, bad("this booking has no flight number")
	}
	it := req.Items[0]
	pickup := time.Unix(it.PickupAt, 0).UTC()
	landing := pickup.Add(-time.Duration(svc.bufferFor(ctx, tenantID, req.ClientID, origin)) * time.Minute)
	flight, err := svc.AddLeg(ctx, tenantID, req.ClientID, LegInput{Kind: model.LegFlight, Title: it.FlightNumber + " arrival",
		FlightNumber: it.FlightNumber, Origin: strings.ToUpper(origin), Destination: it.PickupAddress, SchedStart: landing, SchedEnd: landing})
	if err != nil {
		return nil, err
	}
	if _, err := svc.LinkGroundLeg(ctx, tenantID, bookingID, flight.ID); err != nil {
		return nil, err
	}
	svc.s.Events.Emit(ctx, tenantID, "booking", bookingID, "journey.following_flight",
		map[string]any{"flight": it.FlightNumber, "landing": landing.Format(time.RFC3339)})
	return flight, nil
}

// autoFollow: called when a booking is confirmed.
func (svc *JourneyService) autoFollow(ctx context.Context, tenantID, bookingID string) {
	if st, err := svc.Rules(ctx, tenantID); err == nil && st.AutoFollow {
		_, _ = svc.FollowBooking(ctx, tenantID, bookingID, "")
	}
}

// Attention lists flight problems from the last two days for the dispatcher (from the event log).
func (svc *JourneyService) attention(ctx context.Context, tenantID string, leg *model.ItineraryLeg, ground *model.ItineraryLeg, reason string) {
	svc.s.Events.Emit(ctx, tenantID, "booking", ground.BookingID, "journey.needs_attention",
		map[string]any{"booking_id": ground.BookingID, "flight": leg.FlightNumber, "status": leg.Status,
			"delay_minutes": leg.DelayMinutes, "pickup": ground.ActualStart, "reason": reason})
}

// Attention: flight-linked jobs to look at now — cancelled flights, and delays at or over the flag, for
// flights landing from a day ago to three days ahead.
func (svc *JourneyService) Attention(ctx context.Context, tenantID string) ([]model.FlightAttention, error) {
	rules, err := svc.Rules(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	now := svc.s.Now()
	flights, err := svc.s.Store.Itineraries().FlightLegsBetween(ctx, tenantID, now.Add(-24*time.Hour), now.Add(72*time.Hour))
	if err != nil {
		return nil, err
	}
	out := []model.FlightAttention{}
	for _, f := range flights {
		reason := ""
		switch {
		case f.Status == model.LegCancelled:
			reason = "flight cancelled — confirm with the guest"
		case rules.FlagDelayMinutes > 0 && f.DelayMinutes >= rules.FlagDelayMinutes:
			reason = "long delay — check the chauffeur is still free"
		default:
			continue
		}
		legs, err := svc.s.Store.Itineraries().ListForClient(ctx, tenantID, f.ClientID, 200)
		if err != nil {
			continue
		}
		for _, g := range legs {
			if g.Kind == model.LegGround && g.LinkedLegID == f.ID && g.BookingID != "" {
				pick := g.SchedStart
				if !g.ActualStart.IsZero() {
					pick = g.ActualStart
				}
				out = append(out, model.FlightAttention{BookingID: g.BookingID, FlightNumber: f.FlightNumber, Status: f.Status,
					DelayMinutes: f.DelayMinutes, Pickup: pick, Reason: reason, At: f.UpdatedAt})
			}
		}
	}
	return out, nil
}

// Followed (DDPortugal FLTAPI-04): every flight followed by a job from yesterday to three days ahead, with its
// data source and last update. Data is stale when it is timetable-only, or when a flight landing within the
// next 12 hours was last updated over an hour ago.
func (svc *JourneyService) Followed(ctx context.Context, tenantID string) ([]model.FollowedFlight, error) {
	now := svc.s.Now()
	flights, err := svc.s.Store.Itineraries().FlightLegsBetween(ctx, tenantID, now.Add(-24*time.Hour), now.Add(72*time.Hour))
	if err != nil {
		return nil, err
	}
	out := []model.FollowedFlight{}
	byClient := map[string][]model.ItineraryLeg{}
	for _, f := range flights {
		ff := model.FollowedFlight{FlightNumber: f.FlightNumber, Status: f.Status, DelayMinutes: f.DelayMinutes, Arrival: f.SchedStart,
			Source: f.Source, UpdatedAt: f.UpdatedAt}
		if !f.ActualStart.IsZero() { // the flight's live ETA once known
			ff.Arrival = f.ActualStart
		}
		switch {
		case f.Source == "scheduled" || f.Source == "":
			ff.Stale, ff.Note = true, "timetable only: no live flight data is connected"
		case f.Source == "manual":
			ff.Note = "entered by staff"
		case !ff.Arrival.IsZero() && ff.Arrival.Sub(now) < 12*time.Hour && ff.Arrival.After(now.Add(-time.Hour)) && now.Sub(f.UpdatedAt) > time.Hour:
			ff.Stale, ff.Note = true, "not updated in the last hour"
		}
		legs, ok := byClient[f.ClientID]
		if !ok {
			legs, _ = svc.s.Store.Itineraries().ListForClient(ctx, tenantID, f.ClientID, 200)
			byClient[f.ClientID] = legs
		}
		for _, g := range legs {
			if g.Kind == model.LegGround && g.LinkedLegID == f.ID && g.BookingID != "" {
				ff.BookingID, ff.Pickup = g.BookingID, g.SchedStart
				if !g.ActualStart.IsZero() {
					ff.Pickup = g.ActualStart
				}
			}
		}
		out = append(out, ff)
	}
	return out, nil
}
