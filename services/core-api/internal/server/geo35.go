package server

import "concierge-engine/services/core-api/internal/model"

// Phase 35 acquisition geography: embedded reference tables for the
// airport (A1) and city-pair route (A2) SEO pages. Coordinates are
// well-known reference points (airport terminals / city centres) — stable
// public facts, used for distance estimates and coverage checks only,
// never presented as surveyed data.

// The airport table moved to model (2026-12-30) so the guest e-mails can name the pick-up airport too.
type geoPoint = model.GeoPoint

var airports35 = model.Airports

func airportByIATA(code string) *geoPoint {
	for i := range airports35 {
		if airports35[i].Code == code {
			return &airports35[i]
		}
	}
	return nil
}

// cities35: city centres for the route-estimate pages (A2).
var cities35 = []geoPoint{
	{Code: "amsterdam", Name: "Amsterdam", Lat: 52.3676, Lng: 4.9041},
	{Code: "rotterdam", Name: "Rotterdam", Lat: 51.9244, Lng: 4.4777},
	{Code: "the-hague", Name: "The Hague", Lat: 52.0705, Lng: 4.3007},
	{Code: "utrecht", Name: "Utrecht", Lat: 52.0907, Lng: 5.1214},
	{Code: "eindhoven", Name: "Eindhoven", Lat: 51.4416, Lng: 5.4697},
	{Code: "brussels", Name: "Brussels", Lat: 50.8503, Lng: 4.3517},
	{Code: "antwerp", Name: "Antwerp", Lat: 51.2194, Lng: 4.4025},
	{Code: "paris", Name: "Paris", Lat: 48.8566, Lng: 2.3522},
	{Code: "london", Name: "London", Lat: 51.5074, Lng: -0.1278},
	{Code: "dubai", Name: "Dubai", Lat: 25.2048, Lng: 55.2708},
	{Code: "abu-dhabi", Name: "Abu Dhabi", Lat: 24.4539, Lng: 54.3773},
	{Code: "berlin", Name: "Berlin", Lat: 52.5200, Lng: 13.4050},
	{Code: "munich", Name: "Munich", Lat: 48.1351, Lng: 11.5820},
	{Code: "frankfurt", Name: "Frankfurt", Lat: 50.1109, Lng: 8.6821},
	{Code: "zurich", Name: "Zurich", Lat: 47.3769, Lng: 8.5417},
	{Code: "geneva", Name: "Geneva", Lat: 46.2044, Lng: 6.1432},
	{Code: "milan", Name: "Milan", Lat: 45.4642, Lng: 9.1900},
	{Code: "rome", Name: "Rome", Lat: 41.9028, Lng: 12.4964},
	{Code: "madrid", Name: "Madrid", Lat: 40.4168, Lng: -3.7038},
	{Code: "barcelona", Name: "Barcelona", Lat: 41.3874, Lng: 2.1686},
	{Code: "lisbon", Name: "Lisbon", Lat: 38.7223, Lng: -9.1393},
	{Code: "new-york", Name: "New York", Lat: 40.7128, Lng: -74.0060},
	{Code: "los-angeles", Name: "Los Angeles", Lat: 34.0522, Lng: -118.2437},
	{Code: "miami", Name: "Miami", Lat: 25.7617, Lng: -80.1918},
	{Code: "lagos", Name: "Lagos", Lat: 6.5244, Lng: 3.3792},
	{Code: "abuja", Name: "Abuja", Lat: 9.0765, Lng: 7.3986},
	{Code: "nairobi", Name: "Nairobi", Lat: -1.2921, Lng: 36.8219},
	{Code: "johannesburg", Name: "Johannesburg", Lat: -26.2041, Lng: 28.0473},
	{Code: "cape-town", Name: "Cape Town", Lat: -33.9249, Lng: 18.4241},
	{Code: "singapore", Name: "Singapore", Lat: 1.3521, Lng: 103.8198},
	{Code: "hong-kong", Name: "Hong Kong", Lat: 22.3193, Lng: 114.1694},
	{Code: "tokyo", Name: "Tokyo", Lat: 35.6762, Lng: 139.6503},
	{Code: "sydney", Name: "Sydney", Lat: -33.8688, Lng: 151.2093},
	{Code: "istanbul", Name: "Istanbul", Lat: 41.0082, Lng: 28.9784},
	{Code: "doha", Name: "Doha", Lat: 25.2854, Lng: 51.5310},
	{Code: "riyadh", Name: "Riyadh", Lat: 24.7136, Lng: 46.6753},
	{Code: "cairo", Name: "Cairo", Lat: 30.0444, Lng: 31.2357},
	{Code: "mumbai", Name: "Mumbai", Lat: 19.0760, Lng: 72.8777},
	{Code: "delhi", Name: "Delhi", Lat: 28.6139, Lng: 77.2090},
}

func cityBySlug(slug string) *geoPoint {
	for i := range cities35 {
		if cities35[i].Code == slug {
			return &cities35[i]
		}
	}
	return nil
}
