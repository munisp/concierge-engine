package domain

// In-house chauffeur acknowledgement (DDPortugal DSP-07, 2026-12-21). A partner answers a job on the partner
// portal; a chauffeur of the business's own fleet confirms it on their trip page. Jobs not confirmed in time
// are listed for the dispatcher.

import (
	"context"
	"sort"
	"time"

	"concierge-engine/services/core-api/internal/httpx"
	"concierge-engine/services/core-api/internal/model"
)

const DefaultAckWithinMinutes = 30

// Acknowledge: the chauffeur confirms the job from their trip link. Idempotent (the first confirmation stands).
func (svc *TripService) Acknowledge(ctx context.Context, token string) (*model.TripAck, error) {
	tenantID, assignmentID, err := svc.ParseToken(token)
	if err != nil {
		return nil, err
	}
	return svc.s.Dispatch.acknowledge(ctx, tenantID, assignmentID, "button")
}

func (svc *DispatchService) acknowledge(ctx context.Context, tenantID, assignmentID, via string) (*model.TripAck, error) {
	if prev, err := svc.s.Store.TripAcks().Get(ctx, tenantID, assignmentID); err == nil {
		return prev, nil
	}
	a, err := svc.assignment(ctx, tenantID, assignmentID)
	if err != nil {
		return nil, err
	}
	ack := &model.TripAck{TenantID: tenantID, AssignmentID: a.ID, CrewMemberID: a.CrewMemberID,
		AcknowledgedAt: svc.s.Now(), Via: via}
	if err := svc.s.Store.TripAcks().Create(ctx, ack); err != nil {
		if prev, gerr := svc.s.Store.TripAcks().Get(ctx, tenantID, assignmentID); gerr == nil {
			return prev, nil // lost a race to a second tap
		}
		return nil, err
	}
	svc.s.Events.Emit(ctx, tenantID, "assignment", a.ID, "dispatch.chauffeur_acknowledged",
		map[string]any{"crew_member_id": a.CrewMemberID, "via": via})
	return ack, nil
}

func (svc *DispatchService) assignment(ctx context.Context, tenantID, id string) (*model.Assignment, error) {
	list, err := svc.s.Store.Dispatch().ListAssignments(ctx, tenantID)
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

// AwaitingAck is one in-house job its chauffeur has not confirmed yet.
type AwaitingAck struct {
	AssignmentID   string    `json:"assignment_id"`
	BookingID      string    `json:"booking_id"`
	CrewMemberID   string    `json:"crew_member_id"`
	AssignedAt     time.Time `json:"assigned_at"`
	StartAt        time.Time `json:"start_at,omitzero"`
	MinutesWaiting int       `json:"minutes_waiting"`
	Overdue        bool      `json:"overdue"`
}

// Unacknowledged lists in-house jobs still waiting for the chauffeur's confirmation, overdue first.
func (svc *DispatchService) Unacknowledged(ctx context.Context, tenantID string) ([]AwaitingAck, error) {
	list, err := svc.s.Store.Dispatch().ListAssignments(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	acked, err := svc.s.Store.TripAcks().List(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	done := map[string]bool{}
	for _, a := range acked {
		done[a.AssignmentID] = true
	}
	limit := DefaultAckWithinMinutes
	if t, err := svc.s.Store.Tenants().Get(ctx, tenantID); err == nil && t.DispatchConfig.AckWithinMinutes > 0 {
		limit = t.DispatchConfig.AckWithinMinutes
	}
	now := svc.s.Now()
	out := []AwaitingAck{}
	for _, a := range list {
		if a.Status != "ASSIGNED" || a.CrewMemberID == "" || done[a.ID] { // a named chauffeur of the business
			continue
		}
		mins := int(now.Sub(a.CreatedAt).Minutes())
		out = append(out, AwaitingAck{AssignmentID: a.ID, BookingID: a.BookingID, CrewMemberID: a.CrewMemberID,
			AssignedAt: a.CreatedAt, StartAt: a.StartAt, MinutesWaiting: mins, Overdue: mins >= limit})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Overdue != out[j].Overdue {
			return out[i].Overdue
		}
		return out[i].AssignedAt.Before(out[j].AssignedAt)
	})
	return out, nil
}
