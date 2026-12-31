// Chauffeur trip links (chauffeur app v1): token-authenticated, PWA-grade
// web flow. The token carries tenant+assignment and is HMAC-signed with
// CE_TRIP_SECRET, so chauffeurs need no account and no tenant header —
// the magic link IS the credential. Links render trip details, status
// advance buttons and one-tap geostamps.
package domain

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"math"
	"strings"
	"time"

	"concierge-engine/services/core-api/internal/httpx"
	"concierge-engine/services/core-api/internal/model"
)

type TripService struct {
	s      *Services
	secret []byte
}

func NewTripService(s *Services, secret string) *TripService {
	if secret == "" {
		secret = "dev-trip-secret"
	}
	return &TripService{s: s, secret: []byte(secret)}
}

// TripView is the privacy-minimized chauffeur view: no client PII beyond a
// masked name, no pricing, no payment data.
type TripView struct {
	// Acknowledged (DDPortugal DSP-07): the chauffeur has confirmed the job.
	Acknowledged bool     `json:"acknowledged"`
	AssignmentID string   `json:"assignment_id"`
	Status       string   `json:"status"`
	AllowedNext  []string `json:"allowed_next"`
	Pickup       string   `json:"pickup_address"`
	Dropoff      string   `json:"dropoff_address,omitempty"`
	PickupAt     int64    `json:"pickup_at"`
	Passengers   int      `json:"passengers"`
	VehicleClass string   `json:"vehicle_class,omitempty"`
	ClientName   string   `json:"client_name"` // masked: "J. de V***"
	Notes        string   `json:"notes,omitempty"`
	// Phase 58: the rider comfort block — curated ride.* / access / language
	// preferences surfaced to the person delivering the service. Absent
	// when the client has set nothing (never an empty card).
	Preferences map[string]string `json:"preferences,omitempty"`
	// Phase 60: the chauffeur's pre-pickup checklist derived from the
	// comfort block (set cabin to 21°C, install toddler seat…).
	PrepTasks []string `json:"prep_tasks,omitempty"`
	// Phase 61: journey context — the flight this trip meets, when linked.
	Journey *JourneyContext `json:"journey,omitempty"`
	// TimeZone: the business's zone; the page shows every time in it.
	TimeZone string `json:"time_zone"`
}

// JourneyContext (Phase 61): the flight leg chained to this ground trip —
// status, delay, ETA, and the adjusted pickup after a cascade.
type JourneyContext struct {
	FlightNumber   string `json:"flight_number"`
	FlightStatus   string `json:"flight_status"`
	DelayMinutes   int    `json:"delay_minutes,omitempty"`
	ETA            string `json:"eta,omitempty"`
	AdjustedPickup string `json:"adjusted_pickup,omitempty"`
}

// TokenFor mints the chauffeur magic-link token for an assignment.
func (svc *TripService) TokenFor(tenantID, assignmentID string) string {
	payload := tenantID + "/" + assignmentID
	mac := hmac.New(sha256.New, svc.secret)
	mac.Write([]byte(payload))
	return base64.RawURLEncoding.EncodeToString([]byte(payload)) + "." + hex.EncodeToString(mac.Sum(nil))
}

// ParseToken verifies and extracts (tenantID, assignmentID). Client
// tracking tokens (track/ prefix, Phase 25) and quote share tokens
// (quote/ prefix, Phase 35) are rejected here — neither a monitoring link
// nor a priced offer may ever drive the trip.
func (svc *TripService) ParseToken(token string) (string, string, error) {
	_, _, payload, err := svc.parseAny(token)
	if err != nil {
		return "", "", err
	}
	if strings.HasPrefix(payload, clientTokenPrefix) || strings.HasPrefix(payload, bookingTrackPrefix) || strings.HasPrefix(payload, quoteTokenPrefix) ||
		strings.HasPrefix(payload, partnerTokenPrefix) {
		return "", "", httpx.ErrForbidden
	}
	return splitPayload(payload)
}

func (svc *TripService) parseAny(token string) (string, string, string, error) {
	parts := strings.Split(token, ".")
	if len(parts) != 2 {
		return "", "", "", httpx.ErrForbidden
	}
	payload, err := base64.RawURLEncoding.DecodeString(parts[0])
	if err != nil {
		return "", "", "", httpx.ErrForbidden
	}
	mac := hmac.New(sha256.New, svc.secret)
	mac.Write(payload)
	want := hex.EncodeToString(mac.Sum(nil))
	if subtle.ConstantTimeCompare([]byte(want), []byte(parts[1])) != 1 {
		return "", "", "", httpx.ErrForbidden
	}
	return "", "", string(payload), nil
}

func splitPayload(payload string) (string, string, error) {
	kv := strings.SplitN(payload, "/", 2)
	if len(kv) != 2 || kv[0] == "" || kv[1] == "" {
		return "", "", httpx.ErrForbidden
	}
	return kv[0], kv[1], nil
}

// View renders the privacy-minimized trip for a verified token.
func (svc *TripService) View(ctx context.Context, token string) (*TripView, error) {
	tenantID, assignmentID, err := svc.ParseToken(token)
	if err != nil {
		return nil, err
	}
	assignments, err := svc.s.Store.Dispatch().ListAssignments(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	var a *model.Assignment
	for i := range assignments {
		if assignments[i].ID == assignmentID {
			a = &assignments[i]
			break
		}
	}
	if a == nil {
		return nil, httpx.ErrNotFound
	}
	view := &TripView{
		AssignmentID: a.ID, Status: a.Status, AllowedNext: chauffeurNext(a.Status),
		TimeZone: svc.s.ZoneName(ctx, tenantID),
	}
	if _, err := svc.s.Store.TripAcks().Get(ctx, tenantID, a.ID); err == nil || a.Status != "ASSIGNED" {
		view.Acknowledged = true
	}
	// Join booking -> request -> first item for addresses/timing, client for
	// the masked name. All best-effort: the trip renders even if a join fails.
	if b, err := svc.s.Store.Bookings().Get(ctx, tenantID, a.BookingID); err == nil {
		if sr, err := svc.s.Store.Requests().Get(ctx, tenantID, b.RequestID); err == nil {
			if len(sr.Items) > 0 {
				it := sr.Items[0]
				view.Pickup = it.PickupAddress
				view.Dropoff = it.DropoffAddress
				view.PickupAt = it.PickupAt
				view.Passengers = it.Passengers
				view.VehicleClass = it.VehicleClass
				view.Notes = it.Notes
			}
			if c, err := svc.s.Store.Clients().Get(ctx, tenantID, sr.ClientID); err == nil {
				view.ClientName = maskName(c.FullName)
				// Phase 58: rider comfort block, best-effort like the rest
				// of the join — the trip renders regardless.
				if prefs, err := svc.s.Clients.RidePreferenceMap(ctx, tenantID, sr.ClientID); err == nil {
					view.Preferences = prefs
					view.PrepTasks = PrepTasks(prefs)
				}
				// Phase 61: journey context — the flight this trip meets.
				if legs, err := svc.s.Store.Itineraries().ForBooking(ctx, tenantID, b.ID); err == nil {
					for _, gl := range legs {
						if gl.LinkedLegID == "" {
							continue
						}
						if fl, err := svc.s.Store.Itineraries().Get(ctx, tenantID, gl.LinkedLegID); err == nil {
							jc := &JourneyContext{FlightNumber: fl.FlightNumber, FlightStatus: fl.Status,
								DelayMinutes: fl.DelayMinutes}
							if !fl.ActualStart.IsZero() {
								jc.ETA = fl.ActualStart.UTC().Format("2006-01-02T15:04:05Z")
							}
							if !gl.ActualStart.IsZero() {
								jc.AdjustedPickup = gl.ActualStart.UTC().Format("2006-01-02T15:04:05Z")
							}
							view.Journey = jc
						}
					}
				}
			}
		}
	}
	return view, nil
}

// Advance moves the trip status machine via token (same transition rules as
// the dispatcher path; events and SSE broadcast included).
func (svc *TripService) Advance(ctx context.Context, token, status string) error {
	tenantID, assignmentID, err := svc.ParseToken(token)
	if err != nil {
		return err
	}
	if err := svc.s.Dispatch.UpdateStatus(ctx, tenantID, assignmentID, status); err != nil {
		return err
	}
	if status == "EN_ROUTE_TO_PICKUP" { // starting the trip confirms it (DDPortugal DSP-07)
		_, _ = svc.s.Dispatch.acknowledge(ctx, tenantID, assignmentID, "trip_started")
	}
	return nil
}

// Stamp records a chauffeur geostamp via token.
func (svc *TripService) Stamp(ctx context.Context, token, kind string, lat, lng, accuracy float64) error {
	tenantID, assignmentID, err := svc.ParseToken(token)
	if err != nil {
		return err
	}
	if kind == "" {
		kind = "PING"
	}
	_, err = svc.s.Dispatch.GeoStamp(ctx, &model.GeoStamp{
		TenantID: tenantID, AssignmentID: assignmentID, Kind: strings.ToUpper(kind),
		Lat: lat, Lng: lng, AccuracyM: accuracy, At: svc.s.Now(),
	})
	return err
}

// maskName: "James de Vries" -> "James d. V***" — chauffeurs need to
// recognize, not to identify.
func maskName(full string) string {
	full = strings.TrimSpace(full)
	if full == "" {
		return "client"
	}
	parts := strings.Fields(full)
	if len(parts) == 1 {
		return parts[0]
	}
	last := parts[len(parts)-1]
	if len(last) > 2 {
		last = last[:1] + "***"
	}
	return strings.Join(append(parts[:len(parts)-1], last), " ")
}

// ------------------------------------------------------------- client tracking (Phase 25)
//
// The client side of the trip: the same HMAC token discipline as the
// chauffeur link, but a distinct "track/" payload prefix — a monitoring
// link can never advance status or stamp positions (ParseToken rejects it).

const clientTokenPrefix = "track/"

// bookingTrackPrefix (2026-12-30): a tracking link for the whole booking, sent in the confirmation and
// chauffeur e-mails. Before dispatch it shows the confirmed booking; once a trip is assigned it shows that trip,
// and it follows the booking to a new chauffeur. Like the client link it can never drive a trip.
const bookingTrackPrefix = "trackb/"

// BookingTrackTokenFor mints the booking-level tracking token.
func (svc *TripService) BookingTrackTokenFor(tenantID, bookingID string) string {
	payload := bookingTrackPrefix + tenantID + "/" + bookingID
	mac := hmac.New(sha256.New, svc.secret)
	mac.Write([]byte(payload))
	return base64.RawURLEncoding.EncodeToString([]byte(payload)) + "." + hex.EncodeToString(mac.Sum(nil))
}

// resolveClientToken: (tenant, assignment, booking) for a trip or booking tracking link. A booking link gives the
// booking's current trip (the newest one not cancelled), or no assignment before dispatch.
func (svc *TripService) resolveClientToken(ctx context.Context, token string) (string, string, string, error) {
	_, _, payload, err := svc.parseAny(token)
	if err != nil {
		return "", "", "", err
	}
	if rest, ok := strings.CutPrefix(payload, clientTokenPrefix); ok {
		t, a, err := splitPayload(rest)
		return t, a, "", err
	}
	rest, ok := strings.CutPrefix(payload, bookingTrackPrefix)
	if !ok {
		return "", "", "", httpx.ErrForbidden
	}
	t, b, err := splitPayload(rest)
	if err != nil {
		return "", "", "", err
	}
	list, err := svc.s.Store.Dispatch().AssignmentsForBookings(ctx, t, []string{b})
	if err != nil {
		return "", "", "", err
	}
	var best *model.Assignment
	for i := range list {
		if list[i].Status == "CANCELLED_TRIP" {
			continue
		}
		if best == nil || list[i].CreatedAt.After(best.CreatedAt) {
			best = &list[i]
		}
	}
	if best == nil {
		return t, "", b, nil
	}
	return t, best.ID, b, nil
}

// ClientAssignment: the trip behind a tracking link (trip or booking link), for the tracking page's actions
// (review, preferences, music). Not found before a trip is assigned.
func (svc *TripService) ClientAssignment(ctx context.Context, token string) (string, string, error) {
	t, a, _, err := svc.resolveClientToken(ctx, token)
	if err != nil {
		return "", "", err
	}
	if a == "" {
		return "", "", httpx.ErrNotFound
	}
	return t, a, nil
}

// bookingOnlyView: what a booking link shows before any trip is assigned — the booking itself.
func (svc *TripService) bookingOnlyView(ctx context.Context, tenantID, bookingID string) (*TrackView, error) {
	b, err := svc.s.Store.Bookings().Get(ctx, tenantID, bookingID)
	if err != nil {
		return nil, httpx.ErrNotFound
	}
	view := &TrackView{Status: "CONFIRMED", TimeZone: svc.s.ZoneName(ctx, tenantID)}
	if sr, err := svc.s.Store.Requests().Get(ctx, tenantID, b.RequestID); err == nil {
		if sr.State == model.StateCancelled {
			view.Status = "CANCELLED_TRIP"
		}
		if len(sr.Items) > 0 {
			it := sr.Items[0]
			view.Pickup, view.Dropoff, view.PickupAt, view.VehicleClass = it.PickupAddress, it.DropoffAddress, it.PickupAt, it.VehicleClass
		}
	}
	if b.State == "CANCELLED" {
		view.Status = "CANCELLED_TRIP"
	}
	if view.PickupAt > 0 {
		hours := DefaultTrackingLinkHours
		if t, err := svc.s.Store.Tenants().Get(ctx, tenantID); err == nil && t.DispatchConfig.TrackingLinkHours > 0 {
			hours = t.DispatchConfig.TrackingLinkHours
		}
		view.ExpiresAt = time.Unix(view.PickupAt, 0).Add(time.Duration(hours) * time.Hour)
		if svc.s.Now().After(view.ExpiresAt) {
			return &TrackView{Status: view.Status, TimeZone: view.TimeZone, Expired: true, ExpiresAt: view.ExpiresAt}, nil
		}
	}
	return view, nil
}

// ------------------------------------------------------------- partner portal (Phase 57)
//
// The partner side of the network: the same HMAC token discipline as the
// chauffeur and client links, with a distinct "partner/" payload prefix —
// a partner portal token can never drive a trip or monitor one, and
// neither of those can open the partner portal (ParseToken/ParseClientToken
// reject it below).

const partnerTokenPrefix = "partner/"

// PartnerTokenFor mints the partner portal magic-link token. Stateless HMAC,
// no expiry — revocation is operational: suspending the partner closes the
// portal (the portal view checks partner status on every request).
func (svc *TripService) PartnerTokenFor(tenantID, partnerID string) string {
	payload := partnerTokenPrefix + tenantID + "/" + partnerID
	mac := hmac.New(sha256.New, svc.secret)
	mac.Write([]byte(payload))
	return base64.RawURLEncoding.EncodeToString([]byte(payload)) + "." + hex.EncodeToString(mac.Sum(nil))
}

// ParsePartnerToken verifies a portal token and extracts
// (tenantID, partnerID). Chauffeur and client tokens are rejected here.
func (svc *TripService) ParsePartnerToken(token string) (string, string, error) {
	_, _, payload, err := svc.parseAny(token)
	if err != nil {
		return "", "", err
	}
	rest, ok := strings.CutPrefix(payload, partnerTokenPrefix)
	if !ok {
		return "", "", httpx.ErrForbidden
	}
	return splitPayload(rest)
}

// ClientTokenFor mints the client tracking token for an assignment.
func (svc *TripService) ClientTokenFor(tenantID, assignmentID string) string {
	payload := clientTokenPrefix + tenantID + "/" + assignmentID
	mac := hmac.New(sha256.New, svc.secret)
	mac.Write([]byte(payload))
	return base64.RawURLEncoding.EncodeToString([]byte(payload)) + "." + hex.EncodeToString(mac.Sum(nil))
}

// ParseClientToken verifies a tracking token and extracts
// (tenantID, assignmentID). Driver tokens are rejected here.
func (svc *TripService) ParseClientToken(token string) (string, string, error) {
	_, _, payload, err := svc.parseAny(token)
	if err != nil {
		return "", "", err
	}
	rest, ok := strings.CutPrefix(payload, clientTokenPrefix)
	if !ok {
		return "", "", httpx.ErrForbidden
	}
	return splitPayload(rest)
}

// TrackView is what the client sees: their own trip status, the vehicle and
// crew label, and the latest position. Clients get full addresses (it is
// their journey); the crew member is first-name only.
type TrackView struct {
	AssignmentID string    `json:"assignment_id"`
	Status       string    `json:"status"`
	Pickup       string    `json:"pickup_address"`
	Dropoff      string    `json:"dropoff_address,omitempty"`
	PickupAt     int64     `json:"pickup_at"`
	VehicleClass string    `json:"vehicle_class,omitempty"`
	VehicleLabel string    `json:"vehicle_label,omitempty"`
	DriverName   string    `json:"driver_name,omitempty"` // first name only
	WindowStart  time.Time `json:"window_start,omitzero"`
	WindowEnd    time.Time `json:"window_end,omitzero"`
	// Position is nil until the chauffeur's first stamp — the page says
	// "position pending", never invents one.
	Position *TrackPosition `json:"position,omitempty"`
	// Phase 35 (A11): review deep link — the anchor URL of the review form
	// on this very page, plus whether a review already landed (the form
	// hides when one has; one review per assignment structurally).
	ReviewURL       string `json:"review_url,omitempty"`
	ReviewSubmitted bool   `json:"review_submitted"`
	// Phase 62: the rider can mark this chauffeur favorite / blocked
	// from the track page; the current mark round-trips here.
	CrewMemberID  string `json:"crew_member_id,omitempty"`
	ChauffeurLink string `json:"chauffeur_link,omitempty"`
	// Live map: the pick-up point (from the booking, else the geocoder;
	// nil when neither knows it), the straight-line distance from the
	// car's last position while it is coming, and the drive time only when
	// a routing engine measured it (never estimated).
	PickupPoint *TrackPoint `json:"pickup_point,omitempty"`
	DistanceKm  *float64    `json:"distance_km,omitempty"`
	EtaMinutes  *float64    `json:"eta_minutes,omitempty"`
	// TimeZone: the business's zone; the page shows every time in it.
	TimeZone string `json:"time_zone"`
	// Expired (DDPortugal TRK-04): the link is past its open period — the page shows only that, no trip details.
	Expired   bool      `json:"expired,omitempty"`
	ExpiresAt time.Time `json:"expires_at,omitzero"`
}

// DefaultTrackingLinkHours: how long a tracking link stays open after the trip window ends, unless the
// business sets its own (dispatch_config.tracking_link_hours).
const DefaultTrackingLinkHours = 48

// trackingExpiry: when the link for this trip closes; zero when the trip has no window to count from.
func (svc *TripService) trackingExpiry(ctx context.Context, tenantID string, a *model.Assignment) time.Time {
	end := a.EndAt
	if end.IsZero() {
		end = a.StartAt
	}
	if end.IsZero() {
		return time.Time{}
	}
	hours := DefaultTrackingLinkHours
	if t, err := svc.s.Store.Tenants().Get(ctx, tenantID); err == nil && t.DispatchConfig.TrackingLinkHours > 0 {
		hours = t.DispatchConfig.TrackingLinkHours
	}
	return end.Add(time.Duration(hours) * time.Hour)
}

func tripOver(status string) bool {
	return status == "COMPLETED_TRIP" || status == "NO_SHOW" || status == "CANCELLED_TRIP"
}

type TrackPoint struct {
	Lat float64 `json:"lat"`
	Lng float64 `json:"lng"`
}

type TrackPosition struct {
	Lat  float64   `json:"lat"`
	Lng  float64   `json:"lng"`
	Kind string    `json:"kind"`
	At   time.Time `json:"at"`
}

// Track renders the client view for a verified tracking token.
func (svc *TripService) Track(ctx context.Context, token string) (*TrackView, error) {
	tenantID, assignmentID, bookingID, err := svc.resolveClientToken(ctx, token)
	if err != nil {
		return nil, err
	}
	if assignmentID == "" {
		return svc.bookingOnlyView(ctx, tenantID, bookingID)
	}
	assignments, err := svc.s.Store.Dispatch().ListAssignments(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	var a *model.Assignment
	for i := range assignments {
		if assignments[i].ID == assignmentID {
			a = &assignments[i]
			break
		}
	}
	if a == nil {
		return nil, httpx.ErrNotFound
	}
	view := &TrackView{
		AssignmentID: a.ID, Status: a.Status, WindowStart: a.StartAt, WindowEnd: a.EndAt,
		TimeZone: svc.s.ZoneName(ctx, tenantID),
	}
	if exp := svc.trackingExpiry(ctx, tenantID, a); !exp.IsZero() {
		view.ExpiresAt = exp
		if svc.s.Now().After(exp) {
			return &TrackView{AssignmentID: a.ID, Status: a.Status, TimeZone: view.TimeZone, Expired: true, ExpiresAt: exp}, nil
		}
	}
	// Join booking -> request -> first item for addresses/timing.
	clientID := ""
	if b, err := svc.s.Store.Bookings().Get(ctx, tenantID, a.BookingID); err == nil {
		if sr, err := svc.s.Store.Requests().Get(ctx, tenantID, b.RequestID); err == nil {
			clientID = sr.ClientID
			if len(sr.Items) > 0 {
				it := sr.Items[0]
				if it.PickupLat != 0 || it.PickupLng != 0 {
					view.PickupPoint = &TrackPoint{Lat: it.PickupLat, Lng: it.PickupLng}
				} else if svc.s.Geo != nil && it.PickupAddress != "" {
					if g, err := svc.s.Geo.Geocode(ctx, it.PickupAddress); err == nil {
						view.PickupPoint = &TrackPoint{Lat: g.Lat, Lng: g.Lng}
					}
				}
				view.Pickup = it.PickupAddress
				view.Dropoff = it.DropoffAddress
				view.PickupAt = it.PickupAt
				view.VehicleClass = it.VehicleClass
			}
		}
	}
	// Vehicle + crew labels, best-effort.
	if a.FleetResourceID != "" {
		if fleet, err := svc.s.Store.Dispatch().ListFleet(ctx, tenantID); err == nil {
			for _, f := range fleet {
				if f.ID == a.FleetResourceID {
					view.VehicleLabel = f.Label
				}
			}
		}
	}
	if a.CrewMemberID != "" {
		view.CrewMemberID = a.CrewMemberID
		if crew, err := svc.s.Store.Dispatch().ListCrew(ctx, tenantID); err == nil {
			for _, c := range crew {
				if c.ID == a.CrewMemberID {
					view.DriverName = firstName(c.FullName)
				}
			}
		}
		// Phase 62: the rider's current mark on this chauffeur, if any.
		if clientID != "" {
			if links, err := svc.s.Store.ChauffeurLinks().ListForClient(ctx, tenantID, clientID); err == nil {
				for _, l := range links {
					if l.CrewMemberID == a.CrewMemberID {
						view.ChauffeurLink = l.Kind
					}
				}
			}
		}
	}
	// Latest position, best-effort (nil until the first stamp).
	// DDPortugal TRK-04: once the trip is over, the car's position is no longer shared.
	if g, err := svc.s.Store.Dispatch().LatestGeoStamp(ctx, tenantID, a.ID); err == nil && g != nil && !tripOver(a.Status) {
		view.Position = &TrackPosition{Lat: g.Lat, Lng: g.Lng, Kind: g.Kind, At: g.At}
		coming := a.Status == "ASSIGNED" || a.Status == "EN_ROUTE_TO_PICKUP"
		if coming && view.PickupPoint != nil {
			km := math.Round(haversineKm(g.Lat, g.Lng, view.PickupPoint.Lat, view.PickupPoint.Lng)*10) / 10
			view.DistanceKm = &km
			if p := svc.s.ETA; p != nil && p.Enabled() {
				if m, err := p.DriveMinutes(ctx, g.Lat, g.Lng, view.PickupPoint.Lat, view.PickupPoint.Lng); err == nil {
					view.EtaMinutes = &m
				}
			}
		}
	}
	// Phase 35 (A11): review deep link once the trip is reviewable
	// (completed). The URL anchors the review form on this track page.
	if a.Status == "COMPLETED_TRIP" {
		view.ReviewURL = svc.s.ConsoleBase() + "/track?token=" + token + "#review"
		if rv, err := svc.s.Store.Reviews().GetByAssignment(ctx, tenantID, a.ID); err == nil && rv != nil {
			view.ReviewSubmitted = true
		}
	}
	return view, nil
}

func firstName(full string) string {
	if parts := strings.Fields(strings.TrimSpace(full)); len(parts) > 0 {
		return parts[0]
	}
	return ""
}

// chauffeurNext is what the chauffeur may do next. PARTNER_ACCEPTED and
// PARTNER_DECLINED are the partner's answer, given on the partner portal;
// the chauffeur page offered them as raw buttons on every trip.
func chauffeurNext(status string) []string {
	out := []string{}
	for _, s := range tripStatusFlow[status] {
		if !strings.HasPrefix(s, "PARTNER_") {
			out = append(out, s)
		}
	}
	return out
}
