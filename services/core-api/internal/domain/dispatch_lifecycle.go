package domain

// Switch a car or chauffeur off and on, or remove one that never had a trip (2026-12-31).
// A switched-off car or chauffeur is kept with its history but is not offered, matched or assigned.

import (
	"context"
	"fmt"

	"concierge-engine/services/core-api/internal/httpx"
	"concierge-engine/services/core-api/internal/model"
)

func (svc *DispatchService) fleetResource(ctx context.Context, tenantID, id string) (*model.FleetResource, error) {
	fleet, err := svc.s.Store.Dispatch().ListFleet(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	for i := range fleet {
		if fleet[i].ID == id {
			return &fleet[i], nil
		}
	}
	return nil, httpx.ErrNotFound
}

func (svc *DispatchService) SetFleetActive(ctx context.Context, tenantID, actor, id string, active bool) (*model.FleetResource, error) {
	if err := svc.s.Store.Dispatch().SetFleetActive(ctx, tenantID, id, active); err != nil {
		return nil, err
	}
	f, err := svc.fleetResource(ctx, tenantID, id)
	if err != nil {
		return nil, err
	}
	kind := "fleet.switched_on"
	if !active {
		kind = "fleet.switched_off"
	}
	svc.s.Events.Emit(ctx, tenantID, "fleet_resource", id, kind, map[string]any{"label": f.Label})
	svc.s.Audit.Log(ctx, tenantID, actor, kind, "fleet_resource", id, map[string]any{"label": f.Label})
	return f, nil
}

func (svc *DispatchService) SetCrewActive(ctx context.Context, tenantID, actor, id string, active bool) (*model.CrewMember, error) {
	if err := svc.s.Store.Dispatch().SetCrewActive(ctx, tenantID, id, active); err != nil {
		return nil, err
	}
	c, err := svc.crewMember(ctx, tenantID, id)
	if err != nil {
		return nil, err
	}
	kind := "crew.switched_on"
	if !active {
		kind = "crew.switched_off"
	}
	svc.s.Events.Emit(ctx, tenantID, "crew_member", id, kind, map[string]any{"name": c.FullName})
	svc.s.Audit.Log(ctx, tenantID, actor, kind, "crew_member", id, map[string]any{"name": c.FullName})
	return c, nil
}

func (svc *DispatchService) DeleteFleetResource(ctx context.Context, tenantID, actor, id string) error {
	f, err := svc.fleetResource(ctx, tenantID, id)
	if err != nil {
		return err
	}
	if err := svc.s.Store.Dispatch().DeleteFleetResource(ctx, tenantID, id); err != nil {
		return err
	}
	svc.s.Events.Emit(ctx, tenantID, "fleet_resource", id, "fleet.removed", map[string]any{"label": f.Label})
	svc.s.Audit.Log(ctx, tenantID, actor, "fleet.removed", "fleet_resource", id, map[string]any{"label": f.Label, "plate": f.Plate})
	return nil
}

func (svc *DispatchService) DeleteCrewMember(ctx context.Context, tenantID, actor, id string) error {
	c, err := svc.crewMember(ctx, tenantID, id)
	if err != nil {
		return err
	}
	if err := svc.s.Store.Dispatch().DeleteCrewMember(ctx, tenantID, id); err != nil {
		return err
	}
	svc.s.Events.Emit(ctx, tenantID, "crew_member", id, "crew.removed", map[string]any{"name": c.FullName})
	svc.s.Audit.Log(ctx, tenantID, actor, "crew.removed", "crew_member", id, map[string]any{"name": c.FullName})
	return nil
}

// activeOnly refuses an assignment to a car or chauffeur that is switched off.
func (svc *DispatchService) activeOnly(ctx context.Context, a *model.Assignment) error {
	if a.FleetResourceID != "" && a.PartnerID == "" {
		f, err := svc.fleetResource(ctx, a.TenantID, a.FleetResourceID)
		if err == nil && !f.Active {
			return fmt.Errorf("%w: %s is switched off; switch it on before assigning", httpx.ErrConflict, f.Label)
		}
	}
	if a.CrewMemberID != "" {
		c, err := svc.crewMember(ctx, a.TenantID, a.CrewMemberID)
		if err == nil && !c.Active {
			return fmt.Errorf("%w: %s is switched off; switch them on before assigning", httpx.ErrConflict, c.FullName)
		}
	}
	return nil
}
