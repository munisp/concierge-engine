package domain

// DDPortugal BKG-03 (2026-12-30): change a confirmed booking. Staff change the details, give a reason, and
// the change is kept (who, when, why, before and after). The guest and the booking partner get the
// "booking updated" e-mail and message. The price is not touched here: price changes keep their own
// reasoned record (FIN-09).

import (
	"context"
	"fmt"
	"strings"
	"time"

	"concierge-engine/services/core-api/internal/httpx"
	"concierge-engine/services/core-api/internal/model"
)

// BookingChange: the fields staff may change on a confirmed booking. Nil = unchanged.
type BookingChange struct {
	PickupAt        *int64  `json:"pickup_at,omitempty"`
	PickupAddress   *string `json:"pickup_address,omitempty"`
	DropoffAddress  *string `json:"dropoff_address,omitempty"`
	Passengers      *int    `json:"passengers,omitempty"`
	VehicleClass    *string `json:"vehicle_class,omitempty"`
	Hours           *int    `json:"hours,omitempty"`
	Notes           *string `json:"notes,omitempty"`
	FlightNumber    *string `json:"flight_number,omitempty"`
	ClientReference *string `json:"client_reference,omitempty"`
	ChildSeat       *string `json:"child_seat,omitempty"`
	BillingName     *string `json:"billing_name,omitempty"`
	BillingEmail    *string `json:"billing_email,omitempty"`
	PaymentMethod   *string `json:"payment_method,omitempty"`
	Reason          string  `json:"reason"`
}

// AmendResult: the saved change, plus warnings staff should act on.
type AmendResult struct {
	Amendment *model.BookingAmendment `json:"amendment"`
	Warnings  []string                `json:"warnings,omitempty"`
}

func (svc *BookingService) AmendBooking(ctx context.Context, tenantID, bookingID, actor string, in BookingChange) (*AmendResult, error) {
	in.Reason = strings.TrimSpace(in.Reason)
	if in.Reason == "" || len(in.Reason) > 500 {
		return nil, bad("give the reason for the change (up to 500 characters)")
	}
	b, err := svc.s.Store.Bookings().Get(ctx, tenantID, bookingID)
	if err != nil {
		return nil, err
	}
	r, err := svc.s.Store.Requests().Get(ctx, tenantID, b.RequestID)
	if err != nil {
		return nil, err
	}
	if r.State == model.StateCompleted || r.State == model.StateCancelled {
		return nil, bad("a completed or cancelled booking cannot be changed")
	}
	if len(r.Items) == 0 {
		return nil, httpx.ErrConflict
	}
	t, err := svc.s.Store.Tenants().Get(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	zone := TenantZone(t, "")
	it := &r.Items[0]
	var changes []model.AmendmentChange
	str := func(field string, dst *string, v *string, max int) error {
		if v == nil {
			return nil
		}
		nv := strings.TrimSpace(*v)
		if len(nv) > max {
			return bad("%s is too long", field)
		}
		if nv != *dst {
			changes = append(changes, model.AmendmentChange{Field: field, Before: *dst, After: nv})
			*dst = nv
		}
		return nil
	}
	for _, f := range []struct {
		name string
		dst  *string
		v    *string
		max  int
	}{
		{"pickup_address", &it.PickupAddress, in.PickupAddress, 300}, {"dropoff_address", &it.DropoffAddress, in.DropoffAddress, 300},
		{"vehicle_class", &it.VehicleClass, in.VehicleClass, 60}, {"notes", &it.Notes, in.Notes, 2000},
		{"flight_number", &it.FlightNumber, in.FlightNumber, 12}, {"client_reference", &it.ClientReference, in.ClientReference, 80},
		{"child_seat", &it.ChildSeat, in.ChildSeat, 80}, {"billing_name", &it.BillingName, in.BillingName, 120},
		{"billing_email", &it.BillingEmail, in.BillingEmail, 200}, {"payment_method", &it.PaymentMethod, in.PaymentMethod, 60},
	} {
		if err := str(f.name, f.dst, f.v, f.max); err != nil {
			return nil, err
		}
	}
	if in.BillingEmail != nil && it.BillingEmail != "" && !validEmail(it.BillingEmail) {
		return nil, bad("the billing e-mail is not valid")
	}
	if in.PickupAddress != nil && it.PickupAddress == "" {
		return nil, bad("the pick-up address cannot be empty")
	}
	when := func(u int64) string {
		if u <= 0 {
			return ""
		}
		return time.Unix(u, 0).In(zone).Format("02/01/2006 15:04")
	}
	timeMoved := false
	if in.PickupAt != nil && *in.PickupAt != it.PickupAt {
		if *in.PickupAt < svc.s.Now().Add(-time.Hour).Unix() {
			return nil, bad("the new pick-up time is in the past")
		}
		changes = append(changes, model.AmendmentChange{Field: "pickup_at", Before: when(it.PickupAt), After: when(*in.PickupAt)})
		it.PickupAt, timeMoved = *in.PickupAt, true
	}
	num := func(field string, dst *int, v *int, min, max int) error {
		if v == nil || *v == *dst {
			return nil
		}
		if *v < min || *v > max {
			return bad("%s must be %d to %d", field, min, max)
		}
		changes = append(changes, model.AmendmentChange{Field: field, Before: fmt.Sprint(*dst), After: fmt.Sprint(*v)})
		*dst = *v
		return nil
	}
	if err := num("passengers", &it.Passengers, in.Passengers, 1, 60); err != nil {
		return nil, err
	}
	if err := num("hours", &it.Hours, in.Hours, 0, 72); err != nil {
		return nil, err
	}
	if len(changes) == 0 {
		return nil, bad("nothing was changed")
	}
	r.Version++
	r.UpdatedAt = svc.s.Now()
	if err := svc.s.Store.Requests().Update(ctx, r); err != nil {
		return nil, err
	}
	am := &model.BookingAmendment{ID: NewID(), TenantID: tenantID, BookingID: b.ID, Actor: actorOr(actor), Reason: in.Reason,
		Changes: changes, CreatedAt: svc.s.Now()}
	if err := svc.s.Store.Amendments().Add(ctx, am); err != nil {
		return nil, err
	}
	svc.s.Audit.Log(ctx, tenantID, am.Actor, "booking.amended", "booking", b.ID, map[string]any{"reason": am.Reason, "changes": changes})
	svc.s.Events.Emit(ctx, tenantID, "booking", b.ID, "booking.amended", map[string]any{"amendment_id": am.ID, "fields": len(changes), "reason": am.Reason})
	res := &AmendResult{Amendment: am}
	if a := svc.s.Notices.latestAssignment(ctx, tenantID, b.ID); a != nil {
		if timeMoved {
			res.Warnings = append(res.Warnings, "The pick-up time moved: check the chauffeur and vehicle are still free, and tell the chauffeur.")
		}
	}
	svc.s.Notices.Dispatch(tenantID, b.ID, model.NoticeChanged, model.NoticeChanged+":"+am.ID)
	if r.ClientID != "" {
		body := "Your booking " + strings.ToUpper(b.ID[:8]) + " has been updated. Please check your e-mail for the new details."
		if c, err := svc.s.Store.Clients().Get(ctx, tenantID, r.ClientID); err == nil && strings.HasPrefix(strings.ToLower(c.Locale), "pt") {
			body = "A sua reserva " + strings.ToUpper(b.ID[:8]) + " foi atualizada. Consulte o seu e-mail para ver os novos dados."
		}
		_, _ = svc.s.Outreach.Send(ctx, tenantID, SendOutreachInput{ClientID: r.ClientID, Purpose: model.OutreachService,
			Body:           body,
			IdempotencyKey: "amended:" + am.ID})
	}
	return res, nil
}

// BookingDetails: the booking's current details (the first item) and its change history.
type BookingDetails struct {
	Details    *model.ServiceItem       `json:"details,omitempty"`
	Amendments []model.BookingAmendment `json:"amendments"`
}

func (svc *BookingService) Amendments(ctx context.Context, tenantID, bookingID string) (*BookingDetails, error) {
	b, err := svc.s.Store.Bookings().Get(ctx, tenantID, bookingID)
	if err != nil {
		return nil, err
	}
	out := &BookingDetails{}
	if r, err := svc.s.Store.Requests().Get(ctx, tenantID, b.RequestID); err == nil && len(r.Items) > 0 {
		out.Details = &r.Items[0]
	}
	if out.Amendments, err = svc.s.Store.Amendments().ForBooking(ctx, tenantID, bookingID); err != nil {
		return nil, err
	}
	return out, nil
}
