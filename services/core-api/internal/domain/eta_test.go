package domain

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"concierge-engine/services/core-api/internal/model"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func osrmBody(seconds float64) *http.Response {
	return &http.Response{
		StatusCode: http.StatusOK,
		Body: io.NopCloser(strings.NewReader(
			fmt.Sprintf(`{"code":"Ok","routes":[{"duration":%v}]}`, seconds))),
		Header: make(http.Header),
	}
}

func TestETAProviderDisabled(t *testing.T) {
	p := NewETAProvider("", nil)
	if p.Enabled() {
		t.Fatal("empty base must be disabled")
	}
	if _, err := p.DriveMinutes(context.Background(), 6.5, 3.4, 6.6, 3.3); !errors.Is(err, ErrETAUnavailable) {
		t.Fatalf("want ErrETAUnavailable, got %v", err)
	}
}

func TestETAProviderDriveMinutesAndCache(t *testing.T) {
	var calls atomic.Int32
	rt := roundTripFunc(func(r *http.Request) (*http.Response, error) {
		calls.Add(1)
		if !strings.HasPrefix(r.URL.Path, "/route/v1/driving/") {
			return &http.Response{StatusCode: http.StatusNotFound,
				Body: io.NopCloser(strings.NewReader("")), Header: make(http.Header)}, nil
		}
		return osrmBody(900), nil // 15 minutes
	})
	p := NewETAProvider("http://osrm.test", rt)
	m, err := p.DriveMinutes(context.Background(), 6.5244, 3.3792, 6.6018, 3.3515)
	if err != nil || m != 15 {
		t.Fatalf("drive minutes: %v %v", m, err)
	}
	// Same zone-pair inside the TTL must be served from cache.
	if _, err := p.DriveMinutes(context.Background(), 6.52440, 3.37920, 6.60180, 3.35150); err != nil {
		t.Fatal(err)
	}
	if calls.Load() != 1 {
		t.Fatalf("expected 1 engine call (cache hit), got %d", calls.Load())
	}
	// A different zone-pair misses the cache.
	if _, err := p.DriveMinutes(context.Background(), 6.44, 3.47, 6.60, 3.35); err != nil {
		t.Fatal(err)
	}
	if calls.Load() != 2 {
		t.Fatalf("expected 2 engine calls, got %d", calls.Load())
	}
}

func TestETAProviderEngineDownDegrades(t *testing.T) {
	rt := roundTripFunc(func(r *http.Request) (*http.Response, error) {
		return nil, errors.New("connection refused")
	})
	p := NewETAProvider("http://osrm.test", rt)
	if _, err := p.DriveMinutes(context.Background(), 6.5, 3.4, 6.6, 3.3); !errors.Is(err, ErrETAUnavailable) {
		t.Fatalf("want ErrETAUnavailable, got %v", err)
	}
}

func TestETAProviderNoRouteDegrades(t *testing.T) {
	rt := roundTripFunc(func(r *http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: http.StatusOK,
			Body:   io.NopCloser(strings.NewReader(`{"code":"NoRoute"}`)),
			Header: make(http.Header)}, nil
	})
	p := NewETAProvider("http://osrm.test", rt)
	if _, err := p.DriveMinutes(context.Background(), 6.5, 3.4, 6.6, 3.3); !errors.Is(err, ErrETAUnavailable) {
		t.Fatalf("want ErrETAUnavailable, got %v", err)
	}
}

// Matching integration: a crew member positioned near the pickup scores
// proximity points with osrm provenance; a far one scores fewer; a missing
// provider degrades to eta_unavailable with no score change and no ETA.
func TestSuggestCrewTrafficETA(t *testing.T) {
	setup := func(t *testing.T, rt http.RoundTripper) (s *Services, tenantID, bookingID, nearID, farID string) {
		t.Helper()
		deps := Deps{}
		s = testServices(t, deps)
		if rt != nil {
			s.ETA = NewETAProvider("http://osrm.test", rt)
		}
		ctx := context.Background()
		tenantID = seedTenant(t, s)
		clientID := outreachClient(t, s, tenantID, "+2348012345678", false)
		book := setupBookingWithRequest(t, s, tenantID, clientID)

		for _, tc := range []struct {
			name string
			lat  float64
			lng  float64
		}{{"Near Crew", 52.370, 4.900}, {"Far Crew", 52.100, 4.300}} {
			crew := &model.CrewMember{ID: "crew-" + strings.ReplaceAll(tc.name, " ", "-"), TenantID: tenantID, FullName: tc.name, Active: true, Vetted: true}
			if err := s.Store.Dispatch().AddCrewMember(ctx, crew); err != nil {
				t.Fatal(err)
			}
			a := &model.Assignment{ID: "asg-" + crew.ID, TenantID: tenantID, BookingID: "b-" + tc.name,
				CrewMemberID: crew.ID, Status: "COMPLETED"}
			if err := s.Store.Dispatch().CreateAssignment(ctx, a); err != nil {
				t.Fatal(err)
			}
			if err := s.Store.Dispatch().AddGeoStamp(ctx, &model.GeoStamp{
				TenantID: tenantID, AssignmentID: a.ID, Kind: "position",
				Lat: tc.lat, Lng: tc.lng, At: time.Now(),
			}); err != nil {
				t.Fatal(err)
			}
			if tc.name == "Near Crew" {
				nearID = crew.ID
			} else {
				farID = crew.ID
			}
		}
		return s, tenantID, book.ID, nearID, farID
	}

	t.Run("measured ETAs rank nearer crew higher with provenance", func(t *testing.T) {
		rt := roundTripFunc(func(r *http.Request) (*http.Response, error) {
			// Near position (52.370,4.900) → 3 min; far (52.100,4.300) → 45 min.
			if strings.Contains(r.URL.Path, "4.900000,52.370000;") {
				return osrmBody(180), nil
			}
			return osrmBody(2700), nil
		})
		s, tenantID, bookingID, nearID, farID := setup(t, rt)
		ranked, err := s.Dispatch.SuggestCrew(context.Background(), tenantID, bookingID)
		if err != nil {
			t.Fatal(err)
		}
		if len(ranked) != 2 {
			t.Fatalf("want 2 candidates, got %d", len(ranked))
		}
		var near, far *ScoredCrew
		for i := range ranked {
			switch ranked[i].Crew.ID {
			case nearID:
				near = &ranked[i]
			case farID:
				far = &ranked[i]
			}
		}
		if near == nil || far == nil {
			t.Fatal("both crew members must be ranked")
		}
		if near.ETAProvenance != "osrm" || near.ETAMinutes == nil || *near.ETAMinutes != 3 {
			t.Fatalf("near ETA: %+v", near)
		}
		if far.ETAProvenance != "osrm" || far.ETAMinutes == nil || *far.ETAMinutes != 45 {
			t.Fatalf("far ETA: %+v", far)
		}
		if near.Score <= far.Score {
			t.Fatalf("nearer crew must outrank: near %d far %d", near.Score, far.Score)
		}
	})

	t.Run("unconfigured provider degrades honestly without score change", func(t *testing.T) {
		s, tenantID, bookingID, _, _ := setup(t, nil)
		ranked, err := s.Dispatch.SuggestCrew(context.Background(), tenantID, bookingID)
		if err != nil {
			t.Fatal(err)
		}
		for _, sc := range ranked {
			if sc.ETAProvenance != "eta_unavailable" || sc.ETAMinutes != nil {
				t.Fatalf("degraded provenance expected, got %+v", sc)
			}
		}
	})
}
