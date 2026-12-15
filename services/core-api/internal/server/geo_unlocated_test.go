package server_test

import (
	"net/http"
	"testing"
)

// A vetted partner with no location is listed last with distance_km null; +Inf used to empty the whole response.
func TestNearestPartnersWithUnlocatedPartner(t *testing.T) {
	env := newEnv(t)
	env.do("POST", "/v1/partners", env.tenantID, map[string]any{
		"name": "Placed Cars", "verticals": []string{"ground"}, "payout_rail": "MANUAL", "status": "VETTED",
		"lat": 6.43, "lng": 3.42,
	}, http.StatusCreated, nil)
	env.do("POST", "/v1/partners", env.tenantID, map[string]any{
		"name": "Nowhere Cars", "verticals": []string{"ground"}, "payout_rail": "MANUAL", "status": "VETTED",
	}, http.StatusCreated, nil)
	var out []struct {
		Partner struct {
			Name string `json:"name"`
		} `json:"partner"`
		Distance *float64 `json:"distance_km"`
	}
	env.do("GET", "/v1/geo/nearest-partners?lat=6.4281&lng=3.4219&limit=5", env.tenantID, nil, http.StatusOK, &out)
	if len(out) != 2 || out[0].Partner.Name != "Placed Cars" || out[0].Distance == nil ||
		out[1].Partner.Name != "Nowhere Cars" || out[1].Distance != nil {
		t.Fatalf("nearest: %+v", out)
	}
}
