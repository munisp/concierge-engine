package domain

import (
	"strings"
	"testing"

	"concierge-engine/services/core-api/internal/model"
)

func TestPickupAirportAndAirline(t *testing.T) {
	cases := []struct {
		item model.ServiceItem
		want string
	}{
		{model.ServiceItem{PickupAddress: "Lisbon Airport, Terminal 1"}, "Lisbon Humberto Delgado Airport (LIS)"},
		{model.ServiceItem{PickupAddress: "Aeroporto de Lisboa, Chegadas"}, "Lisbon Humberto Delgado Airport (LIS)"},
		{model.ServiceItem{PickupAddress: "LIS"}, "Lisbon Humberto Delgado Airport (LIS)"},
		{model.ServiceItem{PickupAddress: "Aeroporto do Porto"}, "Porto Francisco Sá Carneiro Airport (OPO)"},
		{model.ServiceItem{PickupAddress: "Arrivals hall", PickupLat: 37.0150, PickupLng: -7.9660}, "Faro Airport (FAO)"},
		{model.ServiceItem{PickupAddress: "Hotel Avenida Palace, Lisbon"}, ""},
		{model.ServiceItem{PickupAddress: "Rua da Lis 12, Leiria"}, ""},
		{model.ServiceItem{PickupAddress: "Terminal 2", Attributes: map[string]string{"airport": "Lisbon Airport T2"}}, "Lisbon Airport T2"},
	}
	for _, c := range cases {
		if got := pickupAirport(c.item); got != c.want {
			t.Errorf("pickupAirport(%q) = %q, want %q", c.item.PickupAddress, got, c.want)
		}
	}
	for flight, want := range map[string]string{"TP1351": "TAP Air Portugal", "tp 1351": "TAP Air Portugal", "U27654": "easyJet",
		"FR123": "Ryanair", "ZZ999": "", "TAP123": "", "": ""} {
		if got := flightAirline(model.ServiceItem{FlightNumber: flight}); got != want {
			t.Errorf("flightAirline(%q) = %q, want %q", flight, got, want)
		}
	}

	v := &noticeView{Kind: model.NoticeCancellation, Lang: "pt", Ref: "AB12CD34", Business: "DDP",
		Item: model.ServiceItem{PickupAddress: "Aeroporto de Lisboa", FlightNumber: "TP1351", DropoffAddress: "Hotel Avenida"}}
	_, text, htm := v.render()
	for _, want := range []string{"Aeroporto: Lisbon Humberto Delgado Airport (LIS)", "Companhia aérea: TAP Air Portugal", "Voo: TP1351"} {
		if !strings.Contains(text, want) {
			t.Fatalf("e-mail lacks %q:\n%s", want, text)
		}
	}
	if !strings.Contains(htm, "<s>Lisbon Humberto Delgado Airport (LIS)</s>") || !strings.Contains(htm, "background:#f6f1e6;") {
		t.Fatal("cancelled airport not struck through or pick-up box not shaded")
	}
}
