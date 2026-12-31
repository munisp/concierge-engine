package server_test

// 2026-12-31: switch cars and chauffeurs off and on, and remove ones that never had a trip.

import (
	"net/http"
	"testing"

	"concierge-engine/services/core-api/internal/model"
)

func TestFleetAndCrewSwitchOffAndRemove(t *testing.T) {
	env := newEnv(t)
	var car, spare model.FleetResource
	env.do("POST", "/v1/dispatch/fleet", env.tenantID, map[string]any{"kind": "sedan", "label": "Mercedes E"}, http.StatusCreated, &car)
	env.do("POST", "/v1/dispatch/fleet", env.tenantID, map[string]any{"kind": "van", "label": "V-Class"}, http.StatusCreated, &spare)
	var joana, rui model.CrewMember
	env.do("POST", "/v1/dispatch/crew", env.tenantID, map[string]any{"full_name": "Joana Lopes", "vehicle_ids": []string{car.ID, spare.ID}}, http.StatusCreated, &joana)
	env.do("POST", "/v1/dispatch/crew", env.tenantID, map[string]any{"full_name": "Rui Costa"}, http.StatusCreated, &rui)
	env.do("PUT", "/v1/dispatch/crew/"+joana.ID+"/vetting", env.tenantID, map[string]any{"vetted": true}, http.StatusOK, nil)

	// Body must say on or off; unknown ids are 404.
	env.do("PUT", "/v1/dispatch/fleet/"+car.ID+"/active", env.tenantID, map[string]any{}, http.StatusUnprocessableEntity, nil)
	env.do("PUT", "/v1/dispatch/fleet/00000000-0000-0000-0000-000000000000/active", env.tenantID, map[string]any{"active": false}, http.StatusNotFound, nil)
	env.do("DELETE", "/v1/dispatch/crew/00000000-0000-0000-0000-000000000000", env.tenantID, nil, http.StatusNotFound, nil)

	// Switched off: kept in the list, but cannot be assigned.
	env.do("PUT", "/v1/dispatch/fleet/"+car.ID+"/active", env.tenantID, map[string]any{"active": false}, http.StatusOK, &car)
	if car.Active {
		t.Fatalf("car still on: %+v", car)
	}
	env.do("POST", "/v1/dispatch/assignments", env.tenantID, map[string]any{"booking_id": "bk-1", "fleet_resource_id": car.ID}, http.StatusConflict, nil)
	env.do("PUT", "/v1/dispatch/crew/"+joana.ID+"/active", env.tenantID, map[string]any{"active": false}, http.StatusOK, &joana)
	env.do("POST", "/v1/dispatch/assignments", env.tenantID, map[string]any{"booking_id": "bk-1", "crew_member_id": joana.ID}, http.StatusConflict, nil)

	// Back on: assignable again.
	env.do("PUT", "/v1/dispatch/fleet/"+car.ID+"/active", env.tenantID, map[string]any{"active": true}, http.StatusOK, nil)
	env.do("PUT", "/v1/dispatch/crew/"+joana.ID+"/active", env.tenantID, map[string]any{"active": true}, http.StatusOK, nil)
	env.do("POST", "/v1/dispatch/assignments", env.tenantID, map[string]any{"booking_id": "bk-1", "fleet_resource_id": car.ID, "crew_member_id": joana.ID}, http.StatusCreated, nil)

	// With a trip on record they stay (switch off instead); without one they go.
	env.do("DELETE", "/v1/dispatch/fleet/"+car.ID, env.tenantID, nil, http.StatusConflict, nil)
	env.do("DELETE", "/v1/dispatch/crew/"+joana.ID, env.tenantID, nil, http.StatusConflict, nil)
	env.do("DELETE", "/v1/dispatch/fleet/"+spare.ID, env.tenantID, nil, http.StatusNoContent, nil)
	env.do("DELETE", "/v1/dispatch/crew/"+rui.ID, env.tenantID, nil, http.StatusNoContent, nil)
	env.do("DELETE", "/v1/dispatch/crew/"+rui.ID, env.tenantID, nil, http.StatusNotFound, nil)

	var fleet []model.FleetResource
	env.do("GET", "/v1/dispatch/fleet", env.tenantID, nil, http.StatusOK, &fleet)
	if len(fleet) != 1 || fleet[0].ID != car.ID {
		t.Fatalf("fleet after remove: %+v", fleet)
	}
	var crew []model.CrewMember
	env.do("GET", "/v1/dispatch/crew", env.tenantID, nil, http.StatusOK, &crew)
	if len(crew) != 1 || crew[0].ID != joana.ID || len(crew[0].VehicleIDs) != 1 || crew[0].VehicleIDs[0] != car.ID {
		t.Fatalf("crew after remove (removed car must leave Joana's vehicles): %+v", crew)
	}
}
