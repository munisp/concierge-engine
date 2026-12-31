package domain

import (
	"strings"
	"testing"

	"concierge-engine/services/core-api/internal/model"
)

// Manual bug #19: saved generated answers follow today's areas and services; typed ones stay.
func TestLiveFAQs(t *testing.T) {
	ten := &model.Tenant{Name: "Tejo"}
	saved := []model.SiteFAQ{
		{Q: "Where does Tejo operate?", A: "We currently serve Dry 1552 Greater Lisbon. Each area page lists the services available there."},
		{Q: "What services are available?", A: "The catalog lists 9 services with transparent starting prices on each service page."},
		{Q: "Do you have child seats?", A: "Yes, ask when you book."},
	}
	svcs := make([]model.CatalogService, 13)
	areas := []model.ServiceArea{{Name: "Greater Lisbon"}, {Name: "Cascais"}}
	got := LiveFAQs(ten, saved, svcs, areas, nil)
	if len(got) != 3 || strings.Contains(got[0].A, "Dry") || !strings.Contains(got[0].A, "Greater Lisbon, Cascais") ||
		!strings.Contains(got[1].A, "13 services") || got[2].A != "Yes, ask when you book." {
		t.Fatalf("%+v", got)
	}
	if got := LiveFAQs(ten, saved, nil, nil, nil); len(got) != 1 {
		t.Fatalf("no areas or services: %+v", got)
	}
}
