package domain

// Phase 62: chauffeur matching — dispatch stops being first-free-slot
// and starts being a scored, explainable decision.
//
// The scorer only consumes signals the platform already holds honestly:
// the rider's validated preference vocabulary (Phase 58), declared crew
// capabilities (languages / conversation styles), the rider's explicit
// favorite / blocked links, and completed-trip history. Every score is
// recorded on the assignment with human-readable reasons — a match is
// never an opaque ranking.

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"

	"concierge-engine/services/core-api/internal/httpx"
	"concierge-engine/services/core-api/internal/ml"
	"concierge-engine/services/core-api/internal/model"
)

// Score weights — additive, deterministic, documented in docs/phase62.md.
const (
	matchFavorite    = 100 // rider asked for this chauffeur by name
	matchLanguage    = 30  // speaks the rider's comms.language
	matchStyle       = 20  // fits the ride.conversation style
	matchPerTrip     = 10  // per completed trip together
	matchTripCap     = 30  // familiarity never outweighs explicit signals
	matchQualityBase = 10  // quality_score normalized onto 0..10
)

// ScoredCrew is one matching candidate with its explanation.
type ScoredCrew struct {
	Crew    model.CrewMember `json:"crew"`
	Score   int              `json:"score"`
	Reasons []string         `json:"reasons"`
	// Traffic-aware pickup proximity (audit-gap tranche). ETAMinutes is set
	// only when the routing engine returned a real drive time; Provenance
	// records "osrm" (or "eta_unavailable" when the provider degraded) so
	// operators can tell a measured ETA from a missing one.
	ETAMinutes    *float64 `json:"eta_minutes,omitempty"`
	ETAProvenance string   `json:"eta_provenance,omitempty"`
}

// MatchScore scores one crew member for one client. Blocked is excluded
// upstream (SuggestCrew) — this function never sees a blocked candidate.
// demandBoost is an optional ML-driven multiplier added to every candidate
// when the demand forecaster is wired.
func (svc *DispatchService) MatchScore(ctx context.Context, tenantID, clientID string,
	c *model.CrewMember, links map[string]string, rp *RideProfile, demandBoost float64) (int, []string) {
	score, reasons := 0, []string{}
	if links[c.ID] == model.LinkFavorite {
		score += matchFavorite
		reasons = append(reasons, "rider's favorite chauffeur")
	}
	if rp != nil {
		if rp.Language != "" && containsFold(c.Languages, rp.Language) {
			score += matchLanguage
			reasons = append(reasons, "speaks "+rp.Language)
		}
		if rp.Conversation != "" && containsFold(c.Styles, rp.Conversation) {
			score += matchStyle
			reasons = append(reasons, rp.Conversation+"-style match")
		}
	}
	if n, err := svc.s.Store.Dispatch().CountClientTrips(ctx, tenantID, clientID, c.ID); err == nil && n > 0 {
		pts := n * matchPerTrip
		if pts > matchTripCap {
			pts = matchTripCap
		}
		score += pts
		reasons = append(reasons, fmt.Sprintf("%d prior trip%s together", n, plural(n)))
	}
	if c.QualityScore > 0 {
		q := int(c.QualityScore / 10.0 * matchQualityBase) // quality 0..10 → 0..10
		if q > matchQualityBase {
			q = matchQualityBase
		}
		score += q
		if q >= matchQualityBase/2 {
			reasons = append(reasons, fmt.Sprintf("quality %.1f", c.QualityScore))
		}
	}
	if demandBoost > 0 {
		boost := int(demandBoost * 10) // scale to integer score space
		if boost > 20 {
			boost = 20 // cap so demand never dominates explicit signals
		}
		score += boost
		reasons = append(reasons, fmt.Sprintf("demand boost +%d", boost))
	}
	return score, reasons
}

func plural(n int) string {
	if n == 1 {
		return ""
	}
	return "s"
}

func containsFold(list []string, v string) bool {
	for _, x := range list {
		if strings.EqualFold(strings.TrimSpace(x), strings.TrimSpace(v)) {
			return true
		}
	}
	return false
}

// SuggestCrew ranks active crew for a booking's client. Blocked
// chauffeurs are hard-excluded; the rest sort by score desc, then
// quality desc, then name — deterministic on ties.
// When the ML demand forecaster is wired, a per-zone-hour boost is
// fetched once per call (cached 5 min) and applied uniformly.
func (svc *DispatchService) SuggestCrew(ctx context.Context, tenantID, bookingID string) ([]ScoredCrew, error) {
	b, err := svc.s.Store.Bookings().Get(ctx, tenantID, bookingID)
	if err != nil {
		return nil, err
	}
	r, err := svc.s.Store.Requests().Get(ctx, tenantID, b.RequestID)
	if err != nil {
		return nil, err
	}
	crew, err := svc.s.Store.Dispatch().ListCrew(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	linksList, err := svc.s.Store.ChauffeurLinks().ListForClient(ctx, tenantID, r.ClientID)
	if err != nil {
		return nil, err
	}
	links := map[string]string{}
	for _, l := range linksList {
		links[l.CrewMemberID] = l.Kind
	}
	rp, err := svc.s.Clients.RideProfile(ctx, tenantID, r.ClientID)
	if err != nil {
		rp = nil // profile is a bonus signal, never a blocker
	}
	// Phase ML: demand hint for the pickup zone + hour.
	demandBoost, _ := svc.demandHint(ctx, tenantID, b, r)
	out := []ScoredCrew{}
	for i := range crew {
		c := &crew[i]
		if !c.Active || !c.Vetted || links[c.ID] == model.LinkBlocked {
			continue
		}
		score, reasons := svc.MatchScore(ctx, tenantID, r.ClientID, c, links, rp, demandBoost)
		etaMin, etaProv := svc.pickupETA(ctx, tenantID, c.ID, r)
		if etaMin != nil {
			// Proximity is a real signal but never dominates: 0..10 points,
			// decaying one point per 3 drive minutes, nothing beyond 30 min.
			pts := 10 - int(*etaMin)/3
			if pts < 0 {
				pts = 0
			}
			score += pts
			reasons = append(reasons, fmt.Sprintf("≈%.0f min from pickup (traffic)", *etaMin))
		}
		if len(reasons) == 0 {
			reasons = []string{"available — no specific match signals"}
		}
		out = append(out, ScoredCrew{Crew: *c, Score: score, Reasons: reasons,
			ETAMinutes: etaMin, ETAProvenance: etaProv})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Score != out[j].Score {
			return out[i].Score > out[j].Score
		}
		if out[i].Crew.QualityScore != out[j].Crew.QualityScore {
			return out[i].Crew.QualityScore > out[j].Crew.QualityScore
		}
		return out[i].Crew.FullName < out[j].Crew.FullName
	})
	return out, nil
}

// demandHint fetches the ML demand score for the booking's pickup zone and
// hour, using a 5-minute in-memory cache. Returns (0, "ml_unavailable") when
// the service is down or unconfigured — identical behavior to today.
func (svc *DispatchService) demandHint(ctx context.Context, tenantID string, b *model.Booking, r *model.ServiceRequest) (float64, string) {
	mlc := svc.s.ML
	if mlc == nil || !mlc.Available() {
		return 0, "ml_unavailable"
	}
	zoneID := "unknown"
	var pickupAt time.Time
	if len(r.Items) > 0 {
		item := r.Items[0]
		zoneID = item.Attributes["zone_id"]
		if zoneID == "" {
			zoneID = "unknown"
		}
		if item.PickupAt > 0 {
			pickupAt = time.Unix(item.PickupAt, 0).UTC()
		}
	}
	if pickupAt.IsZero() {
		pickupAt = svc.s.Now()
	}
	key := fmt.Sprintf("%s:%s:%d:%d", tenantID, zoneID, pickupAt.Hour(), int(pickupAt.Weekday()))

	svc.demandCacheMu.Lock()
	entry, ok := svc.demandCache[key]
	svc.demandCacheMu.Unlock()
	if ok && svc.s.Now().Sub(entry.at) < 5*time.Minute {
		return entry.score, entry.modelVersion
	}

	rec := ml.DemandRecord{
		ZoneID:    zoneID,
		Hour:      pickupAt.Hour(),
		DayOfWeek: int(pickupAt.Weekday()),
		Month:     int(pickupAt.Month()),
	}
	resp, err := mlc.ScoreDemand(ctx, tenantID, b.ID, rec, false)
	if err != nil {
		return 0, "ml_unavailable"
	}

	svc.demandCacheMu.Lock()
	svc.demandCache[key] = demandCacheEntry{
		score:        resp.Score,
		modelVersion: resp.ModelVersion,
		at:           svc.s.Now(),
	}
	svc.demandCacheMu.Unlock()
	return resp.Score, resp.ModelVersion
}

// pickupETA returns the traffic-aware drive minutes from the crew member's
// last known position (latest geostamp on their most recent assignment) to
// the request's first pickup, plus provenance: "osrm" when the routing
// engine measured it, "eta_unavailable" on every honest degrade — provider
// unconfigured, no crew position, no pickup coordinates, or no route.
func (svc *DispatchService) pickupETA(ctx context.Context, tenantID, crewID string, r *model.ServiceRequest) (*float64, string) {
	p := svc.s.ETA
	if p == nil || !p.Enabled() {
		return nil, "eta_unavailable"
	}
	if len(r.Items) == 0 || (r.Items[0].PickupLat == 0 && r.Items[0].PickupLng == 0) {
		return nil, "eta_unavailable"
	}
	assignments, err := svc.s.Store.Dispatch().ListAssignments(ctx, tenantID)
	if err != nil {
		return nil, "eta_unavailable"
	}
	var stamp *model.GeoStamp
	for i := len(assignments) - 1; i >= 0; i-- {
		if assignments[i].CrewMemberID != crewID {
			continue
		}
		if g, err := svc.s.Store.Dispatch().LatestGeoStamp(ctx, tenantID, assignments[i].ID); err == nil {
			stamp = g
		}
		break
	}
	if stamp == nil {
		return nil, "eta_unavailable" // no position fix for this crew member
	}
	minutes, err := p.DriveMinutes(ctx, stamp.Lat, stamp.Lng, r.Items[0].PickupLat, r.Items[0].PickupLng)
	if err != nil {
		return nil, "eta_unavailable"
	}
	return &minutes, "osrm"
}

// AssignMatched assigns the top-ranked crew member to the booking. The
// recorded score/reasons are the decision's provenance. No candidates →
// 422 with an honest explanation, never a silent random pick.
func (svc *DispatchService) AssignMatched(ctx context.Context, tenantID, bookingID string) (*model.Assignment, error) {
	ranked, err := svc.SuggestCrew(ctx, tenantID, bookingID)
	if err != nil {
		return nil, err
	}
	if len(ranked) == 0 {
		return nil, httpx.ErrValidation
	}
	top := ranked[0]
	a := &model.Assignment{
		TenantID:     tenantID,
		BookingID:    bookingID,
		CrewMemberID: top.Crew.ID,
	}
	return svc.Assign(ctx, a)
}

// recordMatch stamps the match decision on crew assignments. Manual
// picks get score 0 with an explicit reason — the record always says
// how the chauffeur was chosen.
func (svc *DispatchService) recordMatch(ctx context.Context, a *model.Assignment) {
	if a.CrewMemberID == "" {
		return
	}
	b, err := svc.s.Store.Bookings().Get(ctx, a.TenantID, a.BookingID)
	if err != nil {
		return
	}
	r, err := svc.s.Store.Requests().Get(ctx, a.TenantID, b.RequestID)
	if err != nil {
		return
	}
	c, err := svc.crewMember(ctx, a.TenantID, a.CrewMemberID)
	if err != nil {
		return
	}
	linksList, err := svc.s.Store.ChauffeurLinks().ListForClient(ctx, a.TenantID, r.ClientID)
	if err != nil {
		return
	}
	links := map[string]string{}
	for _, l := range linksList {
		links[l.CrewMemberID] = l.Kind
	}
	if links[a.CrewMemberID] == model.LinkBlocked {
		a.MatchScore = -1
		a.MatchReasons = []string{"manual override — rider has this chauffeur blocked"}
		return
	}
	rp, err := svc.s.Clients.RideProfile(ctx, a.TenantID, r.ClientID)
	if err != nil {
		rp = nil
	}
	// Phase ML: demand hint is part of the match provenance.
	demandBoost, demandProv := svc.demandHint(ctx, a.TenantID, b, r)
	score, reasons := svc.MatchScore(ctx, a.TenantID, r.ClientID, c, links, rp, demandBoost)
	a.MatchScore = score
	if len(reasons) == 0 {
		reasons = []string{"manual pick — no specific match signals"}
	}
	a.MatchReasons = reasons
	a.DemandBoost = demandBoost
	a.DemandProvenance = demandProv
}

// crewMember finds one active-or-not crew member by id (ListCrew is the
// only read path the store exposes).
func (svc *DispatchService) crewMember(ctx context.Context, tenantID, id string) (*model.CrewMember, error) {
	crew, err := svc.s.Store.Dispatch().ListCrew(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	for i := range crew {
		if crew[i].ID == id {
			return &crew[i], nil
		}
	}
	return nil, httpx.ErrNotFound
}

// SetChauffeurLink records / clears a rider's favorite or blocked mark.
func (svc *DispatchService) SetChauffeurLink(ctx context.Context, tenantID, clientID, crewID, kind string) (*model.ChauffeurLink, error) {
	if kind == "" || kind == "none" {
		if err := svc.s.Store.ChauffeurLinks().Clear(ctx, tenantID, clientID, crewID); err != nil {
			return nil, err
		}
		return &model.ChauffeurLink{TenantID: tenantID, ClientID: clientID, CrewMemberID: crewID, Kind: ""}, nil
	}
	if !model.ValidLinkKind(kind) {
		return nil, httpx.ErrValidation
	}
	if _, err := svc.crewMember(ctx, tenantID, crewID); err != nil {
		return nil, err
	}
	l := &model.ChauffeurLink{
		TenantID: tenantID, ClientID: clientID, CrewMemberID: crewID,
		Kind: kind, CreatedAt: time.Now().UTC(),
	}
	if err := svc.s.Store.ChauffeurLinks().Set(ctx, l); err != nil {
		return nil, err
	}
	svc.s.Events.Emit(ctx, tenantID, "client", clientID, "chauffeur.link_set",
		map[string]any{"crew_member_id": crewID, "kind": kind})
	return l, nil
}

// ChauffeurLinks lists a rider's favorite/blocked marks (client 360).
func (svc *DispatchService) ChauffeurLinks(ctx context.Context, tenantID, clientID string) ([]model.ChauffeurLink, error) {
	return svc.s.Store.ChauffeurLinks().ListForClient(ctx, tenantID, clientID)
}
