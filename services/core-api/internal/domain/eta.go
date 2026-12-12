package domain

// Traffic-aware ETA provider (audit-gap tranche): an OSRM-compatible routing
// engine client (Valhalla works through its OSRM-compatible proxy mode) used
// by the chauffeur matcher to weigh "how far is this crew member from the
// pickup" with real drive minutes instead of straight-line guesses.
//
// Honesty contract: when the provider is not configured (CE_ETA_BASE_URL
// empty) or the engine is unreachable, DriveMinutes returns
// ErrETAUnavailable and the matcher records provenance "eta_unavailable" on
// the suggestion — it never fabricates travel times. Responses are cached
// per zone-pair (≈1 km grid) for two minutes so a matching burst against one
// pickup does not hammer the engine.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"
)

// ErrETAUnavailable marks every honest-degrade path: unconfigured provider,
// unreachable engine, or a route the engine cannot compute.
var ErrETAUnavailable = errors.New("eta provider unavailable")

const (
	etaCacheTTL   = 2 * time.Minute
	etaZoneDigits = 2 // 0.01° ≈ 1 km zone-pair cache grid
)

type etaCacheEntry struct {
	minutes float64
	at      time.Time
}

// ETAProvider is a minimal OSRM-compatible client with a zone-pair cache.
// The transport is injectable for tests; a nil RoundTripper uses a
// timeout-bounded default client.
type ETAProvider struct {
	base string
	hc   *http.Client
	now  func() time.Time

	mu    sync.Mutex
	cache map[string]etaCacheEntry
}

// NewETAProvider wires the provider. base empty = disabled (honest degrade).
func NewETAProvider(base string, rt http.RoundTripper) *ETAProvider {
	hc := &http.Client{Timeout: 4 * time.Second}
	if rt != nil {
		hc.Transport = rt
	}
	return &ETAProvider{
		base:  strings.TrimSuffix(base, "/"),
		hc:    hc,
		now:   time.Now,
		cache: map[string]etaCacheEntry{},
	}
}

// Enabled reports whether a routing engine is configured.
func (p *ETAProvider) Enabled() bool { return p != nil && p.base != "" }

// etaZoneKey quantizes a coordinate onto the cache grid.
func etaZoneKey(lat, lng float64) string {
	return fmt.Sprintf("%.*f,%.*f", etaZoneDigits, lat, etaZoneDigits, lng)
}

// DriveMinutes returns the traffic-aware drive time between two points in
// minutes, or ErrETAUnavailable. Results are cached per zone-pair for
// etaCacheTTL.
func (p *ETAProvider) DriveMinutes(ctx context.Context, fromLat, fromLng, toLat, toLng float64) (float64, error) {
	if !p.Enabled() {
		return 0, ErrETAUnavailable
	}
	key := etaZoneKey(fromLat, fromLng) + ">" + etaZoneKey(toLat, toLng)
	p.mu.Lock()
	if e, ok := p.cache[key]; ok && p.now().Sub(e.at) < etaCacheTTL {
		p.mu.Unlock()
		return e.minutes, nil
	}
	p.mu.Unlock()

	url := fmt.Sprintf("%s/route/v1/driving/%f,%f;%f,%f?overview=false",
		p.base, fromLng, fromLat, toLng, toLat)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return 0, ErrETAUnavailable
	}
	resp, err := p.hc.Do(req)
	if err != nil {
		return 0, fmt.Errorf("%w: %v", ErrETAUnavailable, err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode != http.StatusOK {
		return 0, fmt.Errorf("%w: engine %d", ErrETAUnavailable, resp.StatusCode)
	}
	var out struct {
		Code   string `json:"code"`
		Routes []struct {
			Duration float64 `json:"duration"` // seconds
		} `json:"routes"`
	}
	if err := json.Unmarshal(raw, &out); err != nil || out.Code != "Ok" || len(out.Routes) == 0 {
		return 0, fmt.Errorf("%w: no route", ErrETAUnavailable)
	}
	minutes := out.Routes[0].Duration / 60.0

	p.mu.Lock()
	p.cache[key] = etaCacheEntry{minutes: minutes, at: p.now()}
	// Bound the cache: matching is per-pickup bursty, so a soft cap with
	// wholesale reset is preferable to per-entry eviction bookkeeping.
	if len(p.cache) > 4096 {
		p.cache = map[string]etaCacheEntry{key: p.cache[key]}
	}
	p.mu.Unlock()
	return minutes, nil
}
