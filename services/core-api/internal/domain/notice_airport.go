package domain

// The pick-up box of the guest e-mails (DDPortugal, 2026-12-30): when the guest is collected at an airport, the
// e-mail names the airport and the airline, as the business's current e-mails do. Both can be given on the
// booking ("airport", "airline" attributes); otherwise they are worked out from the pick-up and the flight number.

import (
	"strings"
	"unicode"

	"concierge-engine/services/core-api/internal/model"
)

// Local names guests and staff write for an airport's city.
var airportCityAliases = map[string]string{"lisboa": "LIS", "porto": "OPO", "oporto": "OPO", "faro": "FAO",
	"algarve": "FAO", "funchal": "FNC", "madeira": "FNC", "ponta delgada": "PDL", "açores": "PDL", "azores": "PDL"}

func airportName(a model.GeoPoint) string { return a.Name + " (" + a.Code + ")" }

// pickupAirport: the airport the guest is collected at, or "" when the pick-up is not an airport.
func pickupAirport(it model.ServiceItem) string {
	if v := strings.TrimSpace(it.Attributes["airport"]); v != "" {
		return v
	}
	if it.PickupLat != 0 || it.PickupLng != 0 {
		for _, a := range model.Airports {
			if haversineKm(it.PickupLat, it.PickupLng, a.Lat, a.Lng) <= 4 {
				return airportName(a)
			}
		}
	}
	if strings.TrimSpace(it.PickupAddress) == "" {
		return ""
	}
	// Whole words only: "aeroporto" must not read as Porto, "Rua da Lis" not as LIS.
	words := strings.FieldsFunc(strings.ToLower(it.PickupAddress), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) })
	padded := " " + strings.Join(words, " ") + " "
	has := func(phrase string) bool {
		p := strings.FieldsFunc(strings.ToLower(phrase), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) })
		return len(p) > 0 && strings.Contains(padded, " "+strings.Join(p, " ")+" ")
	}
	saysAirport := has("airport") || has("aeroporto") || has("aeropuerto") || has("aéroport") || has("aeroport")
	for _, a := range model.Airports {
		if has(a.Name) || (has(a.Code) && (saysAirport || len(words) <= 3)) || (saysAirport && a.City != "" && has(a.City)) {
			return airportName(a)
		}
	}
	if saysAirport {
		for alias, code := range airportCityAliases {
			if has(alias) {
				for _, a := range model.Airports {
					if a.Code == code {
						return airportName(a)
					}
				}
			}
		}
	}
	return ""
}

// flightAirline: the airline from the flight number's two-character code (TP1351 = TAP Air Portugal).
func flightAirline(it model.ServiceItem) string {
	if v := strings.TrimSpace(it.Attributes["airline"]); v != "" {
		return v
	}
	f := strings.ToUpper(strings.ReplaceAll(strings.TrimSpace(it.FlightNumber), " ", ""))
	if len(f) < 3 || !unicode.IsDigit(rune(f[2])) {
		return ""
	}
	return model.Airlines[f[:2]]
}
