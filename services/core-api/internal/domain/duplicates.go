package domain

// Duplicate booking warning (DDPortugal CHN-04, 2026-12-21). The same guest booked twice for about the same
// time — a hotel desk and the guest's own WhatsApp, say — is flagged for staff, never refused: two cars for
// one family is a real booking too.

import (
	"context"
	"sort"
	"strings"
	"time"

	"concierge-engine/services/core-api/internal/model"
)

const DefaultDuplicateWindowMinutes = 120

var liveRequestStates = []model.RequestState{model.StateNew, model.StateCapturing, model.StateQuoting,
	model.StateNegotiating, model.StateAwaitingPayment, model.StateConfirmed, model.StateEscalated}

func live(s model.RequestState) bool {
	for _, l := range liveRequestStates {
		if s == l {
			return true
		}
	}
	return false
}

// duplicateWindow: 0 when the business switched the warning off.
func (svc *BookingService) duplicateWindow(ctx context.Context, tenantID string) time.Duration {
	mins := DefaultDuplicateWindowMinutes
	if t, err := svc.s.Store.Tenants().Get(ctx, tenantID); err == nil {
		if t.DispatchConfig.DuplicateCheckOff {
			return 0
		}
		if t.DispatchConfig.DuplicateWindowMinutes > 0 {
			mins = t.DispatchConfig.DuplicateWindowMinutes
		}
	}
	return time.Duration(mins) * time.Minute
}

// closeItems: the two requests share a service with pick-ups within the window (and, when both say
// where, the same pick-up place).
func closeItems(a, b *model.ServiceRequest, window time.Duration) bool {
	for _, x := range a.Items {
		for _, y := range b.Items {
			if x.PickupAt == 0 || y.PickupAt == 0 || x.Vertical != y.Vertical {
				continue
			}
			gap := time.Duration(x.PickupAt-y.PickupAt) * time.Second
			if gap < 0 {
				gap = -gap
			}
			if gap > window {
				continue
			}
			px, py := normPlace(x.PickupAddress), normPlace(y.PickupAddress)
			if px == "" || py == "" || px == py {
				return true
			}
		}
	}
	return false
}

func normPlace(s string) string {
	return strings.Join(strings.Fields(strings.ToLower(strings.TrimSpace(s))), " ")
}

// flagDuplicates fills r.PossibleDuplicateOf from the client's other live requests. Advisory.
func (svc *BookingService) flagDuplicates(ctx context.Context, r *model.ServiceRequest) {
	window := svc.duplicateWindow(ctx, r.TenantID)
	if window == 0 {
		return
	}
	others, err := svc.s.Store.Requests().ForClient(ctx, r.TenantID, r.ClientID, 50)
	if err != nil {
		return
	}
	for i := range others {
		o := &others[i]
		if o.ID != r.ID && live(o.State) && closeItems(r, o, window) {
			r.PossibleDuplicateOf = append(r.PossibleDuplicateOf, o.ID)
		}
	}
	if len(r.PossibleDuplicateOf) > 0 {
		svc.s.Events.Emit(ctx, r.TenantID, "service_request", r.ID, "request.possible_duplicate",
			map[string]any{"of": r.PossibleDuplicateOf, "client_id": r.ClientID})
	}
}

// DuplicatePair: two live requests of one client that look like the same trip.
type DuplicatePair struct {
	ClientID  string `json:"client_id"`
	RequestA  string `json:"request_a"`
	RequestB  string `json:"request_b"`
	StateA    string `json:"state_a"`
	StateB    string `json:"state_b"`
	PickupAt  int64  `json:"pickup_at"`
	Pickup    string `json:"pickup_address"`
	SourceA   string `json:"source_a"`
	SourceB   string `json:"source_b"`
	CreatedAt int64  `json:"created_at"` // the newer of the two
}

// Duplicates lists live look-alike pairs for staff, newest first.
func (svc *BookingService) Duplicates(ctx context.Context, tenantID string) ([]DuplicatePair, error) {
	window := svc.duplicateWindow(ctx, tenantID)
	out := []DuplicatePair{}
	if window == 0 {
		return out, nil
	}
	reqs, err := svc.s.Store.Requests().InStates(ctx, tenantID, liveRequestStates, 1000)
	if err != nil {
		return nil, err
	}
	byClient := map[string][]*model.ServiceRequest{}
	for i := range reqs {
		byClient[reqs[i].ClientID] = append(byClient[reqs[i].ClientID], &reqs[i])
	}
	for client, rs := range byClient {
		for i := 0; i < len(rs); i++ {
			for j := i + 1; j < len(rs); j++ {
				a, b := rs[i], rs[j]
				if !closeItems(a, b, window) {
					continue
				}
				if a.CreatedAt.After(b.CreatedAt) {
					a, b = b, a
				}
				p := DuplicatePair{ClientID: client, RequestA: a.ID, RequestB: b.ID, StateA: string(a.State),
					StateB: string(b.State), SourceA: a.SourceKind, SourceB: b.SourceKind, CreatedAt: b.CreatedAt.Unix()}
				if len(b.Items) > 0 {
					p.PickupAt, p.Pickup = b.Items[0].PickupAt, b.Items[0].PickupAddress
				}
				out = append(out, p)
			}
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].CreatedAt > out[j].CreatedAt })
	return out, nil
}
