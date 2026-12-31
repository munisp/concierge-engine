package domain

// DDPortugal fleet release (2026-12-22): vehicle and chauffeur records with expiries and downtime (FLT-03/04),
// chauffeur shifts and working limits (FLT-05), checks when assigning, trip times and problems (DSP-08),
// punctuality (FLT-06), utilisation (FLT-04) and the week calendar (DSP-04). Every rule is a setting.

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"
	"time"

	"concierge-engine/services/core-api/internal/httpx"
	"concierge-engine/services/core-api/internal/model"
)

type FleetService struct{ s *Services }

const settingsFleet = "fleet"

func defaultFleetSettings(tenantID string) *model.FleetSettings {
	v, c := model.SubjectVehicle, model.SubjectChauffeur
	return &model.FleetSettings{
		TenantID: tenantID,
		RecordKinds: []model.RecordKind{
			{Key: "insurance", Label: "Insurance", Subject: v, Expires: true},
			{Key: "inspection", Label: "Inspection", Subject: v, Expires: true},
			{Key: "vehicle_licence", Label: "Vehicle licence", Subject: v, Expires: true},
			{Key: "service", Label: "Service / maintenance", Subject: v},
			{Key: "repair", Label: "Repair", Subject: v},
			{Key: "driving_licence", Label: "Driving licence", Subject: c, Expires: true},
			{Key: "professional_certificate", Label: "Professional driver certificate", Subject: c, Expires: true},
			{Key: "medical", Label: "Medical certificate", Subject: c, Expires: true},
			{Key: "training", Label: "Training", Subject: c},
		},
		ExceptionKinds: []model.RecordKind{
			{Key: "delay", Label: "Running late"}, {Key: "guest_late", Label: "Guest late"},
			{Key: "traffic", Label: "Traffic or road closure"}, {Key: "vehicle_problem", Label: "Vehicle problem"},
			{Key: "damage", Label: "Damage"}, {Key: "incident", Label: "Incident"},
			{Key: "complaint", Label: "Guest complaint"}, {Key: "other", Label: "Other"},
		},
		ExpiryWarnDays: 30, GateMode: "warn", PunctualityGraceMinutes: 5, OperatingHoursPerDay: 24,
	}
}

func (svc *FleetService) Settings(ctx context.Context, tenantID string) (*model.FleetSettings, error) {
	out := defaultFleetSettings(tenantID)
	var got model.FleetSettings
	ok, err := svc.s.Profit.getJSON(ctx, tenantID, settingsFleet, &got)
	if err != nil || !ok {
		return out, err
	}
	got.TenantID = tenantID
	if got.OperatingHoursPerDay == 0 {
		got.OperatingHoursPerDay = 24
	}
	return &got, nil
}

func checkKinds(list []model.RecordKind, subjects bool) error {
	if len(list) == 0 || len(list) > 40 {
		return bad("1 to 40 kinds")
	}
	seen := map[string]bool{}
	for i := range list {
		k := &list[i]
		k.Key, k.Label = strings.TrimSpace(k.Key), strings.TrimSpace(k.Label)
		if !profitKeyRe.MatchString(k.Key) || seen[k.Key] || k.Label == "" || len(k.Label) > 60 {
			return bad("kind %q: a unique short key (a-z, 0-9, _) and a label up to 60 characters", k.Key)
		}
		seen[k.Key] = true
		if subjects && k.Subject != model.SubjectVehicle && k.Subject != model.SubjectChauffeur {
			return bad("kind %q: for a vehicle or a chauffeur", k.Key)
		}
	}
	return nil
}

func (svc *FleetService) PutSettings(ctx context.Context, in *model.FleetSettings) (*model.FleetSettings, error) {
	if err := checkKinds(in.RecordKinds, true); err != nil {
		return nil, err
	}
	if err := checkKinds(in.ExceptionKinds, false); err != nil {
		return nil, err
	}
	switch {
	case in.ExpiryWarnDays < 0 || in.ExpiryWarnDays > 365:
		return nil, bad("warn 0 to 365 days ahead")
	case in.MaxDayHours < 0 || in.MaxDayHours > 24 || in.MaxWeekHours < 0 || in.MaxWeekHours > 168:
		return nil, bad("limits: up to 24 hours a day and 168 a week")
	case in.GateMode != "warn" && in.GateMode != "block":
		return nil, bad("when a rule is broken: warn or block")
	case in.PunctualityGraceMinutes < 0 || in.PunctualityGraceMinutes > 120:
		return nil, bad("grace 0 to 120 minutes")
	case in.OperatingHoursPerDay <= 0 || in.OperatingHoursPerDay > 24:
		return nil, bad("operating hours 1 to 24 a day")
	}
	in.UpdatedAt = svc.s.Now()
	raw, err := json.Marshal(in)
	if err != nil {
		return nil, err
	}
	if err := svc.s.Store.Settings().Put(ctx, in.TenantID, settingsFleet, raw); err != nil {
		return nil, err
	}
	return in, nil
}

// names: vehicle and chauffeur names by id (active ones in the order lists).
type fleetNames struct {
	vehicles, crew map[string]string
	vOrder, cOrder []string
}

func (svc *FleetService) names(ctx context.Context, tenantID string) fleetNames {
	n := fleetNames{vehicles: map[string]string{}, crew: map[string]string{}}
	if fs, err := svc.s.Store.Dispatch().ListFleet(ctx, tenantID); err == nil {
		for _, f := range fs {
			n.vehicles[f.ID] = strings.TrimSpace(f.Label + " " + f.Plate)
			if f.Active {
				n.vOrder = append(n.vOrder, f.ID)
			}
		}
	}
	if cs, err := svc.s.Store.Dispatch().ListCrew(ctx, tenantID); err == nil {
		for _, c := range cs {
			n.crew[c.ID] = c.FullName
			if c.Active {
				n.cOrder = append(n.cOrder, c.ID)
			}
		}
	}
	return n
}

func (n fleetNames) name(kind, id string) (string, bool) {
	if kind == model.SubjectVehicle {
		v, ok := n.vehicles[id]
		return v, ok
	}
	v, ok := n.crew[id]
	return v, ok
}

// ---- records (FLT-03, FLT-04 downtime) ----

func (svc *FleetService) AddRecord(ctx context.Context, in model.FleetRecord) (*model.FleetRecord, error) {
	st, err := svc.Settings(ctx, in.TenantID)
	if err != nil {
		return nil, err
	}
	if _, ok := svc.names(ctx, in.TenantID).name(in.SubjectKind, in.SubjectID); !ok {
		return nil, bad("choose one of your vehicles or chauffeurs")
	}
	var kind *model.RecordKind
	for i := range st.RecordKinds {
		if st.RecordKinds[i].Key == in.Kind && st.RecordKinds[i].Subject == in.SubjectKind {
			kind = &st.RecordKinds[i]
		}
	}
	if kind == nil {
		return nil, bad("choose one of the record kinds in the fleet settings")
	}
	in.Title, in.Reference, in.Note = strings.TrimSpace(in.Title), strings.TrimSpace(in.Reference), strings.TrimSpace(in.Note)
	switch {
	case len(in.Title) > 120 || len(in.Reference) > 80 || len(in.Note) > 500:
		return nil, bad("title up to 120, reference up to 80, note up to 500 characters")
	case kind.Expires && in.ExpiresAt.IsZero():
		return nil, bad("%s needs an expiry date", kind.Label)
	case in.Downtime && (in.StartAt.IsZero() || in.EndAt.IsZero()):
		return nil, bad("time off the road needs a start and an end")
	case !in.StartAt.IsZero() && !in.EndAt.IsZero() && !in.EndAt.After(in.StartAt):
		return nil, bad("the end must be after the start")
	case in.CostMinor < 0 || in.CostMinor > maxMinor:
		return nil, bad("cost out of range")
	}
	in.ID, in.CreatedAt = NewID(), svc.s.Now()
	if err := svc.s.Store.Fleet().AddRecord(ctx, &in); err != nil {
		return nil, err
	}
	svc.s.Events.Emit(ctx, in.TenantID, in.SubjectKind, in.SubjectID, "fleet.record_added",
		map[string]any{"record_id": in.ID, "kind": in.Kind, "expires_at": in.ExpiresAt, "downtime": in.Downtime})
	return &in, nil
}

func (svc *FleetService) Records(ctx context.Context, tenantID, subjectKind, subjectID string) ([]model.FleetRecord, error) {
	return svc.s.Store.Fleet().Records(ctx, tenantID, subjectKind, subjectID)
}

func (svc *FleetService) DeleteRecord(ctx context.Context, tenantID, id string) error {
	return svc.s.Store.Fleet().DeleteRecord(ctx, tenantID, id)
}

// latestExpiry: per subject and kind, the furthest expiry on record (a renewal supersedes the old one).
func latestExpiry(recs []model.FleetRecord) map[string]model.FleetRecord {
	out := map[string]model.FleetRecord{}
	for _, r := range recs {
		if r.ExpiresAt.IsZero() {
			continue
		}
		k := r.SubjectKind + "/" + r.SubjectID + "/" + r.Kind
		if cur, ok := out[k]; !ok || r.ExpiresAt.After(cur.ExpiresAt) {
			out[k] = r
		}
	}
	return out
}

// Alerts: expiries that have passed or fall within the warning window, and expiring kinds never recorded.
func (svc *FleetService) Alerts(ctx context.Context, tenantID string) ([]model.FleetAlert, error) {
	st, err := svc.Settings(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	recs, err := svc.s.Store.Fleet().Records(ctx, tenantID, "", "")
	if err != nil {
		return nil, err
	}
	latest := latestExpiry(recs)
	n := svc.names(ctx, tenantID)
	now := svc.s.Now()
	out := []model.FleetAlert{}
	for _, k := range st.RecordKinds {
		if !k.Expires {
			continue
		}
		ids := n.vOrder
		if k.Subject == model.SubjectChauffeur {
			ids = n.cOrder
		}
		for _, id := range ids {
			name, _ := n.name(k.Subject, id)
			a := model.FleetAlert{SubjectKind: k.Subject, SubjectID: id, SubjectName: name, Kind: k.Key, KindLabel: k.Label}
			r, ok := latest[k.Subject+"/"+id+"/"+k.Key]
			if !ok {
				a.State = "missing"
				out = append(out, a)
				continue
			}
			a.RecordID, a.ExpiresAt = r.ID, r.ExpiresAt
			a.Days = int(math.Floor(r.ExpiresAt.Sub(now).Hours() / 24))
			switch {
			case !r.ExpiresAt.After(now):
				a.State = "expired"
			case a.Days < st.ExpiryWarnDays:
				a.State = "due_soon"
			default:
				continue
			}
			out = append(out, a)
		}
	}
	rank := map[string]int{"expired": 0, "due_soon": 1, "missing": 2}
	sort.SliceStable(out, func(i, j int) bool {
		if rank[out[i].State] != rank[out[j].State] {
			return rank[out[i].State] < rank[out[j].State]
		}
		return out[i].ExpiresAt.Before(out[j].ExpiresAt)
	})
	return out, nil
}

// ---- shifts (FLT-05) ----

func (svc *FleetService) AddShifts(ctx context.Context, in model.Shift, repeatWeeks int) ([]model.Shift, error) {
	if _, ok := svc.names(ctx, in.TenantID).crew[in.CrewID]; !ok {
		return nil, bad("choose one of your chauffeurs")
	}
	switch {
	case in.Kind != "shift" && in.Kind != "off" && in.Kind != "leave":
		return nil, bad("a shift, time off or leave")
	case in.StartAt.IsZero() || !in.EndAt.After(in.StartAt):
		return nil, bad("the end must be after the start")
	case in.EndAt.Sub(in.StartAt) > 31*24*time.Hour:
		return nil, bad("up to 31 days at a time")
	case repeatWeeks < 0 || repeatWeeks > 26:
		return nil, bad("repeat for up to 26 weeks")
	case len(in.Note) > 300:
		return nil, bad("the note is up to 300 characters")
	}
	out := []model.Shift{}
	for w := 0; w <= repeatWeeks; w++ {
		sh := in
		sh.ID, sh.CreatedAt = NewID(), svc.s.Now()
		sh.StartAt, sh.EndAt = in.StartAt.AddDate(0, 0, 7*w), in.EndAt.AddDate(0, 0, 7*w)
		if err := svc.s.Store.Fleet().AddShift(ctx, &sh); err != nil {
			return out, err
		}
		out = append(out, sh)
	}
	return out, nil
}

func (svc *FleetService) Shifts(ctx context.Context, tenantID, crewID string, from, to time.Time) ([]model.Shift, error) {
	return svc.s.Store.Fleet().Shifts(ctx, tenantID, crewID, from, to)
}

func (svc *FleetService) DeleteShift(ctx context.Context, tenantID, id string) error {
	return svc.s.Store.Fleet().DeleteShift(ctx, tenantID, id)
}

// ---- the check when assigning ----

func overlap(aStart, aEnd, bStart, bEnd time.Time) time.Duration {
	s, e := aStart, aEnd
	if bStart.After(s) {
		s = bStart
	}
	if bEnd.Before(e) {
		e = bEnd
	}
	if !e.After(s) {
		return 0
	}
	return e.Sub(s)
}

// worked: assignments that use the chauffeur's or vehicle's time (not cancelled or declined).
func worked(a *model.Assignment) bool {
	return a.Status != "CANCELLED_TRIP" && a.Status != "PARTNER_DECLINED" && !a.StartAt.IsZero() && a.EndAt.After(a.StartAt)
}

// CheckAssign lists the rules this assignment breaks; Assign blocks or warns per FleetSettings.GateMode.
func (svc *FleetService) CheckAssign(ctx context.Context, a *model.Assignment) (warnings []string, block bool) {
	if a.StartAt.IsZero() || !a.EndAt.After(a.StartAt) || (a.FleetResourceID == "" && a.CrewMemberID == "") {
		return nil, false
	}
	st, err := svc.Settings(ctx, a.TenantID)
	if err != nil {
		return nil, false
	}
	recs, _ := svc.s.Store.Fleet().Records(ctx, a.TenantID, "", "")
	latest := latestExpiry(recs)
	labels := map[string]string{}
	for _, k := range st.RecordKinds {
		labels[k.Subject+"/"+k.Key] = k.Label
	}
	day := func(t time.Time) string { return t.Format("2 Jan 2006") }
	subjects := [][2]string{}
	if a.FleetResourceID != "" {
		subjects = append(subjects, [2]string{model.SubjectVehicle, a.FleetResourceID})
	}
	if a.CrewMemberID != "" {
		subjects = append(subjects, [2]string{model.SubjectChauffeur, a.CrewMemberID})
	}
	who := map[string]string{model.SubjectVehicle: "the vehicle's", model.SubjectChauffeur: "the chauffeur's"}
	for _, sub := range subjects {
		for k, r := range latest {
			if strings.HasPrefix(k, sub[0]+"/"+sub[1]+"/") && r.ExpiresAt.Before(a.EndAt) {
				warnings = append(warnings, fmt.Sprintf("%s %s expires %s, before this trip ends", who[sub[0]],
					strings.ToLower(labels[sub[0]+"/"+r.Kind]), day(r.ExpiresAt)))
			}
		}
		for _, r := range recs {
			if r.Downtime && r.SubjectKind == sub[0] && r.SubjectID == sub[1] && overlap(a.StartAt, a.EndAt, r.StartAt, r.EndAt) > 0 {
				what := "the vehicle is off the road"
				if sub[0] == model.SubjectChauffeur {
					what = "the chauffeur is unavailable"
				}
				warnings = append(warnings, fmt.Sprintf("%s %s – %s (%s)", what, day(r.StartAt), day(r.EndAt), labels[sub[0]+"/"+r.Kind]))
			}
		}
	}
	if a.CrewMemberID != "" {
		shifts, _ := svc.s.Store.Fleet().Shifts(ctx, a.TenantID, a.CrewMemberID, a.StartAt.Add(-8*24*time.Hour), a.EndAt.Add(8*24*time.Hour))
		var covered time.Duration
		for _, sh := range shifts {
			o := overlap(a.StartAt, a.EndAt, sh.StartAt, sh.EndAt)
			if sh.Kind == "shift" {
				covered += o
			} else if o > 0 {
				warnings = append(warnings, fmt.Sprintf("the chauffeur is on %s then", map[string]string{"off": "time off", "leave": "leave"}[sh.Kind]))
			}
		}
		if st.RequireShift && covered < a.EndAt.Sub(a.StartAt) {
			warnings = append(warnings, "the trip is outside the chauffeur's shifts")
		}
		if st.MaxDayHours > 0 || st.MaxWeekHours > 0 {
			all, _ := svc.s.Store.Dispatch().ListAssignments(ctx, a.TenantID)
			dayStart := time.Date(a.StartAt.Year(), a.StartAt.Month(), a.StartAt.Day(), 0, 0, 0, 0, a.StartAt.Location())
			wd := (int(dayStart.Weekday()) + 6) % 7
			weekStart := dayStart.AddDate(0, 0, -wd)
			dayH := a.EndAt.Sub(a.StartAt).Hours()
			weekH := dayH
			for i := range all {
				e := &all[i]
				if e.ID == a.ID || e.CrewMemberID != a.CrewMemberID || !worked(e) {
					continue
				}
				dayH += overlap(e.StartAt, e.EndAt, dayStart, dayStart.AddDate(0, 0, 1)).Hours()
				weekH += overlap(e.StartAt, e.EndAt, weekStart, weekStart.AddDate(0, 0, 7)).Hours()
			}
			if st.MaxDayHours > 0 && dayH > st.MaxDayHours {
				warnings = append(warnings, fmt.Sprintf("the chauffeur would work %.1f hours that day (limit %g)", dayH, st.MaxDayHours))
			}
			if st.MaxWeekHours > 0 && weekH > st.MaxWeekHours {
				warnings = append(warnings, fmt.Sprintf("the chauffeur would work %.1f hours that week (limit %g)", weekH, st.MaxWeekHours))
			}
		}
	}
	warnings = append(warnings, svc.vehicleFit(ctx, a)...)
	sort.Strings(warnings)
	return warnings, len(warnings) > 0 && st.GateMode == "block"
}

// vehicleFit (DDPortugal FLT-01/02): the vehicle has seats for the passengers and the features the booking
// needs, and the chauffeur is cleared to drive it.
func (svc *FleetService) vehicleFit(ctx context.Context, a *model.Assignment) []string {
	if a.FleetResourceID == "" {
		return nil
	}
	var car *model.FleetResource
	if fleet, err := svc.s.Store.Dispatch().ListFleet(ctx, a.TenantID); err == nil {
		for i := range fleet {
			if fleet[i].ID == a.FleetResourceID {
				car = &fleet[i]
			}
		}
	}
	if car == nil {
		return nil
	}
	out := []string{}
	if b, err := svc.s.Store.Bookings().Get(ctx, a.TenantID, a.BookingID); err == nil {
		if r, err := svc.s.Store.Requests().Get(ctx, a.TenantID, b.RequestID); err == nil && len(r.Items) > 0 {
			it := r.Items[0]
			if car.Capacity > 0 && it.Passengers > car.Capacity {
				out = append(out, fmt.Sprintf("the vehicle seats %d, the booking has %d passengers", car.Capacity, it.Passengers))
			}
			if strings.TrimSpace(it.ChildSeat) != "" && !hasFeature(car.Features, "child seat") {
				out = append(out, "the booking needs a child seat and the vehicle has none listed")
			}
		}
	}
	if a.CrewMemberID != "" {
		if crew, err := svc.s.Store.Dispatch().ListCrew(ctx, a.TenantID); err == nil {
			for _, c := range crew {
				if c.ID == a.CrewMemberID && len(c.VehicleIDs) > 0 && !hasFeature(c.VehicleIDs, a.FleetResourceID) {
					out = append(out, "the chauffeur is not cleared to drive this vehicle")
				}
			}
		}
	}
	return out
}

func hasFeature(list []string, want string) bool {
	for _, x := range list {
		if strings.EqualFold(strings.TrimSpace(x), want) {
			return true
		}
	}
	return false
}

// ---- trip log (DSP-08) ----

// LogStatus records when a trip changed status; on boarding it can charge waiting time.
func (svc *FleetService) LogStatus(ctx context.Context, tenantID string, a *model.Assignment, status string) {
	now := svc.s.Now()
	_ = svc.s.Store.Fleet().AddLog(ctx, &model.TripLogEntry{ID: NewID(), TenantID: tenantID, AssignmentID: a.ID,
		Kind: "status", Value: status, At: now})
	if status != "PASSENGER_ON_BOARD" {
		return
	}
	st, err := svc.Settings(ctx, tenantID)
	if err != nil || !st.AutoWaitingExtra {
		return
	}
	act, err := svc.Actuals(ctx, tenantID, a.ID)
	if err != nil || act.WaitingMinutes <= 0 {
		return
	}
	if _, err := svc.s.Profit.AddEntry(ctx, tenantID, a.BookingID, "automatic", model.MoneyEntry{Side: model.EntryExtra,
		Category: "waiting", Quantity: float64(act.WaitingMinutes), Note: "worked out from the trip times"}); err == nil {
		svc.s.Events.Emit(ctx, tenantID, "booking", a.BookingID, "trip.waiting_charged", map[string]any{"minutes": act.WaitingMinutes})
	}
}

// Report records a problem on a trip (by the chauffeur's link or by staff) or the distance driven.
func (svc *FleetService) Report(ctx context.Context, tenantID, assignmentID, kind, value, note, by string) (*model.TripLogEntry, error) {
	if _, err := svc.assignment(ctx, tenantID, assignmentID); err != nil {
		return nil, err
	}
	note = strings.TrimSpace(note)
	if len(note) > 500 {
		return nil, bad("the note is up to 500 characters")
	}
	switch kind {
	case "exception":
		st, err := svc.Settings(ctx, tenantID)
		if err != nil {
			return nil, err
		}
		ok := false
		for _, k := range st.ExceptionKinds {
			ok = ok || k.Key == value
		}
		if !ok {
			return nil, bad("choose one of the problem kinds")
		}
	case "distance":
		km, err := strconv.ParseFloat(value, 64)
		if err != nil || km <= 0 || km > 5000 {
			return nil, bad("the distance is 0 to 5000 km")
		}
		value = strconv.FormatFloat(km, 'f', 1, 64)
	default:
		return nil, bad("a problem or a distance")
	}
	e := &model.TripLogEntry{ID: NewID(), TenantID: tenantID, AssignmentID: assignmentID, Kind: kind, Value: value, Note: note, By: by, At: svc.s.Now()}
	if err := svc.s.Store.Fleet().AddLog(ctx, e); err != nil {
		return nil, err
	}
	if kind == "exception" {
		svc.s.Events.Emit(ctx, tenantID, "assignment", assignmentID, "trip.exception", map[string]any{"kind": value, "note": note, "by": by})
		svc.s.Dispatch.broadcast(tenantID, "trip_exception", e)
	}
	return e, nil
}

func (svc *FleetService) assignment(ctx context.Context, tenantID, id string) (*model.Assignment, error) {
	bid, err := svc.s.Store.Dispatch().AssignmentBooking(ctx, tenantID, id)
	if err != nil {
		return nil, err
	}
	list, err := svc.s.Store.Dispatch().AssignmentsForBookings(ctx, tenantID, []string{bid})
	if err != nil {
		return nil, err
	}
	for i := range list {
		if list[i].ID == id {
			return &list[i], nil
		}
	}
	return nil, httpx.ErrNotFound
}

// actualsFrom: pickup is the booking's pick-up time. The assignment's StartAt is when the chauffeur's block
// starts, which may be before the pick-up (time to drive there); lateness was measured from it, so a chauffeur
// who arrived 9 minutes early counted 26 minutes late (manual bug #21). StartAt is used only when the pick-up
// time is unknown.
func actualsFrom(a *model.Assignment, log []model.TripLogEntry, grace int, pickup time.Time) *model.TripActuals {
	if pickup.IsZero() {
		pickup = a.StartAt
	}
	act := &model.TripActuals{AssignmentID: a.ID, BookingID: a.BookingID, ScheduledPickup: pickup,
		Exceptions: []model.TripLogEntry{}, Log: []model.TripLogEntry{}}
	for _, e := range log {
		if e.AssignmentID != a.ID {
			continue
		}
		act.Log = append(act.Log, e)
		switch e.Kind {
		case "exception":
			act.Exceptions = append(act.Exceptions, e)
		case "distance":
			act.DistanceKm, _ = strconv.ParseFloat(e.Value, 64)
		case "status":
			switch e.Value {
			case "EN_ROUTE_TO_PICKUP":
				act.StartedAt = e.At
			case "ARRIVED":
				act.ArrivedAt = e.At
			case "PASSENGER_ON_BOARD":
				act.OnBoardAt = e.At
			case "COMPLETED_TRIP":
				act.CompletedAt = e.At
			}
		}
	}
	if !act.ArrivedAt.IsZero() && !pickup.IsZero() {
		if late := act.ArrivedAt.Sub(pickup); late > 0 {
			act.LateMinutes = int(math.Round(late.Minutes()))
		}
		on := act.LateMinutes <= grace
		act.OnTime = &on
	}
	if !act.OnBoardAt.IsZero() {
		from := act.ArrivedAt
		if pickup.After(from) {
			from = pickup
		}
		if !from.IsZero() && act.OnBoardAt.After(from) {
			act.WaitingMinutes = int(math.Floor(act.OnBoardAt.Sub(from).Minutes()))
		}
		if act.CompletedAt.After(act.OnBoardAt) {
			act.TripMinutes = int(math.Round(act.CompletedAt.Sub(act.OnBoardAt).Minutes()))
		}
	}
	return act
}

// pickupTimes: each assignment's booking pick-up time (first item), by booking id. Missing ones are left out.
func (svc *FleetService) pickupTimes(ctx context.Context, tenantID string, as []model.Assignment) map[string]time.Time {
	out := map[string]time.Time{}
	st := svc.s.Store
	reqOf := map[string]string{} // request id -> booking id
	ids := []string{}
	want := map[string]bool{}
	for _, a := range as {
		want[a.BookingID] = true
	}
	var bookings []model.Booking
	if len(as) == 1 { // one trip's actuals: one read, not the whole list
		if b, err := st.Bookings().Get(ctx, tenantID, as[0].BookingID); err == nil {
			bookings = []model.Booking{*b}
		}
	} else if all, err := st.Bookings().List(ctx, tenantID); err == nil {
		bookings = all
	}
	for _, b := range bookings {
		if !want[b.ID] || b.RequestID == "" {
			continue
		}
		if _, seen := reqOf[b.RequestID]; !seen {
			reqOf[b.RequestID] = b.ID
			ids = append(ids, b.RequestID)
		}
	}
	for start := 0; start < len(ids); start += 1000 {
		got, err := st.Requests().ByIDs(ctx, tenantID, ids[start:min(start+1000, len(ids))])
		if err != nil {
			break
		}
		for _, r := range got {
			if len(r.Items) > 0 && r.Items[0].PickupAt > 0 {
				out[reqOf[r.ID]] = time.Unix(r.Items[0].PickupAt, 0).UTC()
			}
		}
	}
	return out
}

func (svc *FleetService) Actuals(ctx context.Context, tenantID, assignmentID string) (*model.TripActuals, error) {
	a, err := svc.assignment(ctx, tenantID, assignmentID)
	if err != nil {
		return nil, err
	}
	st, err := svc.Settings(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	log, err := svc.s.Store.Fleet().Log(ctx, tenantID, []string{a.ID})
	if err != nil {
		return nil, err
	}
	return actualsFrom(a, log, st.PunctualityGraceMinutes, svc.pickupTimes(ctx, tenantID, []model.Assignment{*a})[a.BookingID]), nil
}

// ---- reports ----

func checkPeriod(from, to time.Time) error {
	if !to.After(from) || to.Sub(from) > 400*24*time.Hour {
		return bad("choose a period of up to 400 days")
	}
	return nil
}

func hrs(d time.Duration) float64 { return math.Round(d.Hours()*10) / 10 }

// Utilisation (FLT-04): per vehicle, hours on jobs and off the road against the hours it could work.
func (svc *FleetService) Utilisation(ctx context.Context, tenantID string, from, to time.Time) ([]model.UtilisationRow, error) {
	if err := checkPeriod(from, to); err != nil {
		return nil, err
	}
	st, err := svc.Settings(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	n := svc.names(ctx, tenantID)
	all, err := svc.s.Store.Dispatch().ListAssignments(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	recs, err := svc.s.Store.Fleet().Records(ctx, tenantID, model.SubjectVehicle, "")
	if err != nil {
		return nil, err
	}
	days := to.Sub(from).Hours() / 24
	out := []model.UtilisationRow{}
	for _, id := range n.vOrder {
		r := model.UtilisationRow{VehicleID: id, Label: n.vehicles[id]}
		var busy, down time.Duration
		for i := range all {
			a := &all[i]
			if a.FleetResourceID == id && worked(a) {
				if o := overlap(a.StartAt, a.EndAt, from, to); o > 0 {
					busy += o
					r.Trips++
				}
			}
		}
		for _, rec := range recs {
			if rec.SubjectID == id && rec.Downtime {
				down += overlap(rec.StartAt, rec.EndAt, from, to)
			}
		}
		r.BusyHours, r.DowntimeHours = hrs(busy), hrs(down)
		// Downtime is counted against the operating hours in proportion, so an overnight repair does not
		// take a whole day's working hours off a vehicle that works days only.
		r.AvailableHours = math.Round(days*st.OperatingHoursPerDay*(1-math.Min(1, down.Hours()/(days*24)))*10) / 10
		r.UtilisationPct = pct(int64(busy/time.Minute), int64(r.AvailableHours*60))
		out = append(out, r)
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].UtilisationPct > out[j].UtilisationPct })
	return out, nil
}

func isoWeek(t time.Time) string {
	y, w := t.ISOWeek()
	return fmt.Sprintf("%d-W%02d", y, w)
}

// Hours (FLT-05): per chauffeur and week, shift hours and hours on jobs, against the limits.
func (svc *FleetService) Hours(ctx context.Context, tenantID string, from, to time.Time) ([]model.HoursRow, error) {
	if err := checkPeriod(from, to); err != nil {
		return nil, err
	}
	st, err := svc.Settings(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	n := svc.names(ctx, tenantID)
	all, err := svc.s.Store.Dispatch().ListAssignments(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	shifts, err := svc.s.Store.Fleet().Shifts(ctx, tenantID, "", from, to)
	if err != nil {
		return nil, err
	}
	type acc struct {
		row  *model.HoursRow
		days map[string]float64
	}
	rows := map[string]*acc{}
	order := []string{}
	get := func(crew string, t time.Time) *acc {
		k := crew + "|" + isoWeek(t)
		if rows[k] == nil {
			rows[k] = &acc{row: &model.HoursRow{CrewID: crew, Name: n.crew[crew], Week: isoWeek(t)}, days: map[string]float64{}}
			order = append(order, k)
		}
		return rows[k]
	}
	// Split by day so a night job counts on the right days and weeks.
	each := func(start, end time.Time, fn func(dayStart time.Time, h float64)) {
		s, e := start, end
		if s.Before(from) {
			s = from
		}
		if e.After(to) {
			e = to
		}
		for d := time.Date(s.Year(), s.Month(), s.Day(), 0, 0, 0, 0, s.Location()); d.Before(e); d = d.AddDate(0, 0, 1) {
			if h := overlap(s, e, d, d.AddDate(0, 0, 1)).Hours(); h > 0 {
				fn(d, h)
			}
		}
	}
	for _, sh := range shifts {
		if sh.Kind == "shift" {
			each(sh.StartAt, sh.EndAt, func(d time.Time, h float64) { get(sh.CrewID, d).row.ShiftHours += h })
		}
	}
	for i := range all {
		a := &all[i]
		if a.CrewMemberID == "" || !worked(a) {
			continue
		}
		each(a.StartAt, a.EndAt, func(d time.Time, h float64) {
			x := get(a.CrewMemberID, d)
			x.row.AssignedHours += h
			x.days[d.Format("2006-01-02")] += h
		})
	}
	out := []model.HoursRow{}
	for _, k := range order {
		x := rows[k]
		for _, h := range x.days {
			x.row.MaxDayHours = math.Max(x.row.MaxDayHours, h)
		}
		x.row.ShiftHours, x.row.AssignedHours = math.Round(x.row.ShiftHours*10)/10, math.Round(x.row.AssignedHours*10)/10
		x.row.MaxDayHours = math.Round(x.row.MaxDayHours*10) / 10
		x.row.OverDay = st.MaxDayHours > 0 && x.row.MaxDayHours > st.MaxDayHours
		x.row.OverWeek = st.MaxWeekHours > 0 && x.row.AssignedHours > st.MaxWeekHours
		out = append(out, *x.row)
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Week != out[j].Week {
			return out[i].Week < out[j].Week
		}
		return out[i].Name < out[j].Name
	})
	return out, nil
}

// Punctuality (FLT-06): per chauffeur, arrivals on time against the pick-up time, and problems reported.
func (svc *FleetService) Punctuality(ctx context.Context, tenantID string, from, to time.Time) ([]model.PunctualityRow, error) {
	if err := checkPeriod(from, to); err != nil {
		return nil, err
	}
	st, err := svc.Settings(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	n := svc.names(ctx, tenantID)
	all, err := svc.s.Store.Dispatch().ListAssignments(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	ids := []string{}
	for i := range all {
		if all[i].CrewMemberID != "" && !all[i].StartAt.Before(from) && all[i].StartAt.Before(to) {
			ids = append(ids, all[i].ID)
		}
	}
	log, err := svc.s.Store.Fleet().Log(ctx, tenantID, ids)
	if err != nil {
		return nil, err
	}
	inPeriod := []model.Assignment{}
	for i := range all {
		if all[i].CrewMemberID != "" && !all[i].StartAt.Before(from) && all[i].StartAt.Before(to) {
			inPeriod = append(inPeriod, all[i])
		}
	}
	pickups := svc.pickupTimes(ctx, tenantID, inPeriod)
	rows := map[string]*model.PunctualityRow{}
	late := map[string]int{}
	for i := range all {
		a := &all[i]
		if a.CrewMemberID == "" || a.StartAt.Before(from) || !a.StartAt.Before(to) {
			continue
		}
		act := actualsFrom(a, log, st.PunctualityGraceMinutes, pickups[a.BookingID])
		r := rows[a.CrewMemberID]
		if r == nil {
			r = &model.PunctualityRow{CrewID: a.CrewMemberID, Name: n.crew[a.CrewMemberID]}
			rows[a.CrewMemberID] = r
		}
		r.Exceptions += len(act.Exceptions)
		if act.OnTime == nil {
			continue
		}
		r.Trips++
		if *act.OnTime {
			r.OnTime++
		} else {
			r.Late++
			late[a.CrewMemberID] += act.LateMinutes
		}
	}
	// DDPortugal FLT-06: guest reviews of each chauffeur's trips in the period.
	if revs, err := svc.s.Store.Reviews().ListAll(ctx, tenantID, 10000); err == nil {
		byA := map[string]int{}
		for _, rv := range revs {
			byA[rv.AssignmentID] = rv.Rating
		}
		sum := map[string]int{}
		for i := range all {
			a := &all[i]
			if a.CrewMemberID == "" || a.StartAt.Before(from) || !a.StartAt.Before(to) || byA[a.ID] == 0 {
				continue
			}
			r := rows[a.CrewMemberID]
			if r == nil {
				r = &model.PunctualityRow{CrewID: a.CrewMemberID, Name: n.crew[a.CrewMemberID]}
				rows[a.CrewMemberID] = r
			}
			r.Reviews++
			sum[a.CrewMemberID] += byA[a.ID]
		}
		for id, r := range rows {
			if r.Reviews > 0 {
				r.AvgRating = math.Round(float64(sum[id])*10/float64(r.Reviews)) / 10
			}
		}
	}
	out := []model.PunctualityRow{}
	for id, r := range rows {
		r.OnTimePct = pct(int64(r.OnTime), int64(r.Trips))
		if r.Late > 0 {
			r.AvgLateMinutes = math.Round(float64(late[id])*10/float64(r.Late)) / 10
		}
		out = append(out, *r)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, nil
}

// Calendar (DSP-04): jobs, shifts and time off the road for every vehicle and chauffeur in a window.
func (svc *FleetService) Calendar(ctx context.Context, tenantID string, from, to time.Time) (*model.Calendar, error) {
	if !to.After(from) || to.Sub(from) > 45*24*time.Hour {
		return nil, bad("choose up to 45 days")
	}
	n := svc.names(ctx, tenantID)
	cal := &model.Calendar{From: from, To: to, Rows: []model.CalendarRow{}, Blocks: []model.CalendarBlock{}}
	for _, id := range n.vOrder {
		cal.Rows = append(cal.Rows, model.CalendarRow{ID: id, Kind: model.SubjectVehicle, Label: n.vehicles[id]})
	}
	for _, id := range n.cOrder {
		cal.Rows = append(cal.Rows, model.CalendarRow{ID: id, Kind: model.SubjectChauffeur, Label: n.crew[id]})
	}
	all, err := svc.s.Store.Dispatch().ListAssignments(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	for i := range all {
		a := &all[i]
		if !worked(a) || overlap(a.StartAt, a.EndAt, from, to) == 0 {
			continue
		}
		label := "Job"
		if b, err := svc.s.Store.Bookings().Get(ctx, tenantID, a.BookingID); err == nil {
			if r, err := svc.s.Store.Requests().Get(ctx, tenantID, b.RequestID); err == nil && len(r.Items) > 0 {
				label = r.Items[0].PickupAddress
				if r.Items[0].DropoffAddress != "" {
					label += " → " + r.Items[0].DropoffAddress
				}
			}
		}
		blk := model.CalendarBlock{Kind: "job", Label: label, StartAt: a.StartAt, EndAt: a.EndAt, BookingID: a.BookingID, Status: a.Status}
		if a.FleetResourceID != "" {
			b := blk
			b.Row, b.RowKind = a.FleetResourceID, model.SubjectVehicle
			cal.Blocks = append(cal.Blocks, b)
		}
		if a.CrewMemberID != "" {
			b := blk
			b.Row, b.RowKind = a.CrewMemberID, model.SubjectChauffeur
			cal.Blocks = append(cal.Blocks, b)
		}
	}
	shifts, err := svc.s.Store.Fleet().Shifts(ctx, tenantID, "", from, to)
	if err != nil {
		return nil, err
	}
	for _, sh := range shifts {
		cal.Blocks = append(cal.Blocks, model.CalendarBlock{Row: sh.CrewID, RowKind: model.SubjectChauffeur, Kind: sh.Kind,
			Label: map[string]string{"shift": "On shift", "off": "Time off", "leave": "Leave"}[sh.Kind], StartAt: sh.StartAt, EndAt: sh.EndAt})
	}
	recs, err := svc.s.Store.Fleet().Records(ctx, tenantID, "", "")
	if err != nil {
		return nil, err
	}
	st, _ := svc.Settings(ctx, tenantID)
	labels := map[string]string{}
	for _, k := range st.RecordKinds {
		labels[k.Subject+"/"+k.Key] = k.Label
	}
	for _, r := range recs {
		if r.Downtime && overlap(r.StartAt, r.EndAt, from, to) > 0 {
			l := labels[r.SubjectKind+"/"+r.Kind]
			if r.Title != "" {
				l += ": " + r.Title
			}
			cal.Blocks = append(cal.Blocks, model.CalendarBlock{Row: r.SubjectID, RowKind: r.SubjectKind, Kind: "downtime", Label: l, StartAt: r.StartAt, EndAt: r.EndAt})
		}
	}
	sort.SliceStable(cal.Blocks, func(i, j int) bool { return cal.Blocks[i].StartAt.Before(cal.Blocks[j].StartAt) })
	return cal, nil
}
