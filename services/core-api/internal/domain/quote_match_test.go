package domain

import (
	"testing"

	"concierge-engine/services/core-api/internal/model"
)

func TestMatchCatalog(t *testing.T) {
	cat := []model.CatalogService{
		{ID: "plain", Vertical: "CHAUFFEUR_POINT_TO_POINT", Name: "Airport Transfer", Active: true, AutoQuotable: true},
		{ID: "suv", Vertical: "CHAUFFEUR_POINT_TO_POINT", Name: "Executive SUV|suv", Active: true, AutoQuotable: true},
		{ID: "off", Vertical: "CHAUFFEUR_POINT_TO_POINT", Name: "Old", Active: false, AutoQuotable: true},
	}
	cases := []struct {
		name string
		item model.ServiceItem
		want string
	}{
		{"class suffix wins", model.ServiceItem{Vertical: "CHAUFFEUR_POINT_TO_POINT", VehicleClass: "suv"}, "suv"},
		{"classless service prices other classes", model.ServiceItem{Vertical: "CHAUFFEUR_POINT_TO_POINT", VehicleClass: "business"}, "plain"},
		{"picked service wins", model.ServiceItem{Vertical: "CHAUFFEUR_POINT_TO_POINT", VehicleClass: "suv", Attributes: map[string]string{"catalog_service_id": "plain"}}, "plain"},
		{"inactive pick is ignored", model.ServiceItem{Vertical: "CHAUFFEUR_POINT_TO_POINT", VehicleClass: "suv", Attributes: map[string]string{"catalog_service_id": "off"}}, "suv"},
		{"other vertical has no match", model.ServiceItem{Vertical: "AVIATION_CHARTER", VehicleClass: "business"}, ""},
	}
	for _, c := range cases {
		got := matchCatalog(cat, c.item)
		id := ""
		if got != nil {
			id = got.ID
		}
		if id != c.want {
			t.Errorf("%s: got %q, want %q", c.name, id, c.want)
		}
	}
}
