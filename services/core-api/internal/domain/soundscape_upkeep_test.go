package domain

import (
	"context"
	"errors"
	"fmt"
	"sync/atomic"
	"testing"
	"time"

	"concierge-engine/services/core-api/internal/httpx"
	"concierge-engine/services/core-api/internal/model"
)

// testClock is safe to move while the booking's background render reads it.
type testClock struct{ ns atomic.Int64 }

func newTestClock(t time.Time) *testClock { c := &testClock{}; c.ns.Store(t.UnixNano()); return c }
func (c *testClock) Now() time.Time       { return time.Unix(0, c.ns.Load()) }
func (c *testClock) Set(t time.Time)      { c.ns.Store(t.UnixNano()) }

// A render cut off by a restart is retried once by the sweep; a second cut-off degrades it honestly; at most
// soundscapeRetriesPerSweep retries run per sweep; renders still within SoundscapeStuckAfter are left alone.
func TestSoundscapeUpkeepStuckRenders(t *testing.T) {
	clk := newTestClock(time.Now())
	clock := clk.Now()
	s := testServices(t, Deps{Now: clk.Now})
	ctx := context.Background()
	tenantID := seedTenant(t, s)
	res, err := s.Clients.Resolve(ctx, tenantID, "+2348066666601", "", "Stuck Rider")
	if err != nil {
		t.Fatal(err)
	}
	s.Music.SetProvider(fakeProvider{name: "faketone"})
	stuckRow := func(label, detail string) *model.Soundscape {
		t.Helper()
		bid := bookAt(t, s, tenantID, res.Client.ID, label, clock.Add(48*time.Hour).Unix(), 1)
		sc := &model.Soundscape{ID: NewID(), TenantID: tenantID, BookingID: bid, ClientID: res.Client.ID,
			Status: model.SoundscapeRendering, Genre: "jazz", Detail: detail, IdempotencyKey: "soundscape:test-stuck:" + bid, // apart from the booking's own background render
			CreatedAt: clock, UpdatedAt: clock}
		if err := s.Store.Soundscapes().Create(ctx, sc); err != nil {
			t.Fatal(err)
		}
		return sc
	}
	var first []*model.Soundscape
	for i := 0; i < 5; i++ {
		first = append(first, stuckRow(fmt.Sprintf("stuck-%d", i), ""))
	}
	twice := stuckRow("stuck-twice", soundscapeRetryMark)

	clock = clock.Add(SoundscapeStuckAfter + time.Minute)
	clk.Set(clock)
	fresh := stuckRow("in-flight", "") // just started: must be left alone
	got, err := s.Music.Upkeep(ctx, tenantID)
	if err != nil {
		t.Fatal(err)
	}
	if got.Retried != soundscapeRetriesPerSweep || got.Interrupted != 1 {
		t.Fatalf("first sweep: %+v", got)
	}
	tw, _ := s.Store.Soundscapes().Get(ctx, tenantID, twice.ID)
	if tw.Status != model.SoundscapeDegraded || tw.Detail != "render-interrupted" || tw.AiComposed || tw.FallbackID != "curated:jazz-standards" {
		t.Fatalf("cut off twice should degrade honestly: %+v", tw)
	}
	if f, _ := s.Store.Soundscapes().Get(ctx, tenantID, fresh.ID); f.Status != model.SoundscapeRendering || f.Detail != "" {
		t.Fatalf("an in-flight render was touched: %+v", f)
	}

	got, err = s.Music.Upkeep(ctx, tenantID) // the 2 left over from the budget
	if err != nil || got.Retried != 2 || got.Interrupted != 0 {
		t.Fatalf("second sweep: %+v %v", got, err)
	}
	for _, sc := range first {
		r, _ := s.Store.Soundscapes().Get(ctx, tenantID, sc.ID)
		if r.Status != model.SoundscapeRendered || !r.AiComposed || r.MediaID == "" || r.Detail == soundscapeRetryMark {
			t.Fatalf("retried render should be RENDERED: %+v", r)
		}
	}
	if got, _ = s.Music.Upkeep(ctx, tenantID); got != (UpkeepResult{}) {
		t.Fatalf("nothing left to do, got %+v", got)
	}
}

// Audio stays until SoundscapeKeepAfterPickup after the pick-up, then is deleted and the row becomes EXPIRED
// (provenance kept, no audio claimed). A re-render afterwards makes a fresh track.
func TestSoundscapeUpkeepRemovesAudioAfterRide(t *testing.T) {
	clk := newTestClock(time.Now())
	clock := clk.Now()
	s := testServices(t, Deps{Now: clk.Now})
	ctx := context.Background()
	tenantID := seedTenant(t, s)
	res, err := s.Clients.Resolve(ctx, tenantID, "+2348066666602", "", "Done Rider")
	if err != nil {
		t.Fatal(err)
	}
	s.Music.SetProvider(fakeProvider{name: "faketone"})
	pickup := clock.Add(48 * time.Hour)
	bid := bookAt(t, s, tenantID, res.Client.ID, "expire", pickup.Unix(), 1)
	sc, err := s.Music.Generate(ctx, tenantID, bid)
	if err != nil || sc.Status != model.SoundscapeRendered {
		t.Fatalf("render: %+v %v", sc, err)
	}
	mediaID := sc.MediaID

	clock = pickup.Add(SoundscapeKeepAfterPickup - time.Hour)
	clk.Set(clock)
	if got, _ := s.Music.Upkeep(ctx, tenantID); got.Expired != 0 {
		t.Fatalf("audio removed before %v after the ride: %+v", SoundscapeKeepAfterPickup, got)
	}
	if _, err := s.Music.Audio(ctx, tenantID, bid); err != nil {
		t.Fatalf("audio should still play: %v", err)
	}

	clock = pickup.Add(SoundscapeKeepAfterPickup + time.Hour)
	clk.Set(clock)
	if got, _ := s.Music.Upkeep(ctx, tenantID); got.Expired != 1 {
		t.Fatalf("audio not removed after the ride: %+v", got)
	}
	if _, err := s.Store.Media().Get(ctx, tenantID, mediaID); !errors.Is(err, httpx.ErrNotFound) {
		t.Fatalf("media should be deleted, got %v", err)
	}
	if _, err := s.Music.Audio(ctx, tenantID, bid); !errors.Is(err, httpx.ErrNotFound) {
		t.Fatalf("audio route should 404 after expiry, got %v", err)
	}
	v, _ := s.Music.View(ctx, tenantID, bid)
	if v.Status != model.SoundscapeExpired || v.HasAudio || !v.AiComposed || v.Provider != "faketone" {
		t.Fatalf("expired view: %+v", v)
	}
	if got, _ := s.Music.Upkeep(ctx, tenantID); got.Expired != 0 {
		t.Fatalf("expired twice: %+v", got)
	}

	again, err := s.Music.Regenerate(ctx, tenantID, bid)
	if err != nil || again.Status != model.SoundscapeRendered || again.MediaID == "" {
		t.Fatalf("re-render after expiry: %+v %v", again, err)
	}
}

// Tracks for rides far in the future must not crowd a due track out of the sweep: which tracks are due is decided
// by the store query, not by reading a fixed number of the oldest tracks and checking each one.
func TestSoundscapeUpkeepFindsDueTrackBehindManyFutureRides(t *testing.T) {
	clk := newTestClock(time.Now())
	start := clk.Now()
	s := testServices(t, Deps{Now: clk.Now})
	ctx := context.Background()
	tenantID := seedTenant(t, s)
	res, err := s.Clients.Resolve(ctx, tenantID, "+2348066666603", "", "Many Rides")
	if err != nil {
		t.Fatal(err)
	}
	s.Music.SetProvider(fakeProvider{name: "faketone"})
	far := start.Add(400 * 24 * time.Hour).Unix()
	for i := 0; i < soundscapeExpireBatch+20; i++ {
		clk.Set(start.Add(time.Duration(i) * time.Second)) // older than the due track
		bid := bookAt(t, s, tenantID, res.Client.ID, fmt.Sprintf("future-%d", i), far, 1)
		waitRendered(t, s, tenantID, bid)
	}
	clk.Set(start.Add(time.Hour))
	pickup := start.Add(2 * time.Hour)
	due := bookAt(t, s, tenantID, res.Client.ID, "due", pickup.Unix(), 1)
	waitRendered(t, s, tenantID, due)

	clk.Set(pickup.Add(SoundscapeKeepAfterPickup + time.Minute))
	got, err := s.Music.Upkeep(ctx, tenantID)
	if err != nil || got.Expired != 1 {
		t.Fatalf("want exactly the one due track removed, got %+v %v", got, err)
	}
	if v, _ := s.Music.View(ctx, tenantID, due); v.Status != model.SoundscapeExpired {
		t.Fatalf("due track: %+v", v)
	}
}

// waitRendered: confirming a booking starts its render in the background; Generate returns that in-flight row.
func waitRendered(t *testing.T, s *Services, tenantID, bookingID string) {
	t.Helper()
	ctx := context.Background()
	for i := 0; i < 200; i++ {
		sc, err := s.Music.Generate(ctx, tenantID, bookingID)
		if err == nil && sc.Status == model.SoundscapeRendered {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("booking %s never rendered", bookingID)
}

// A ride whose render failed because the music service was busy or down gets its AI track later, while the ride is
// still ahead; a ride about to start, or retried a moment ago, is left alone.
func TestSoundscapeUpkeepRecoversMissedRenders(t *testing.T) {
	clk := newTestClock(time.Now())
	start := clk.Now()
	s := testServices(t, Deps{Now: clk.Now})
	ctx := context.Background()
	tenantID := seedTenant(t, s)
	res, err := s.Clients.Resolve(ctx, tenantID, "+2348066666605", "", "Busy Night")
	if err != nil {
		t.Fatal(err)
	}
	s.Music.SetProvider(failProvider{})
	later := bookAt(t, s, tenantID, res.Client.ID, "missed-later", start.Add(48*time.Hour).Unix(), 1)
	soon := bookAt(t, s, tenantID, res.Client.ID, "missed-soon", start.Add(20*time.Minute).Unix(), 1)
	for _, bid := range []string{later, soon} {
		waitStatus(t, s, tenantID, bid, model.SoundscapeDegraded)
	}
	s.Music.SetProvider(fakeProvider{name: "faketone"})

	clk.Set(start.Add(time.Minute)) // too soon after the failure
	if got, _ := s.Music.Upkeep(ctx, tenantID); got.Recovered != 0 {
		t.Fatalf("retried within %v: %+v", SoundscapeRetryEvery, got)
	}
	clk.Set(start.Add(SoundscapeRetryEvery + time.Minute)) // the 20-minute ride now starts in ~9 min: too late
	got, err := s.Music.Upkeep(ctx, tenantID)
	if err != nil || got.Recovered != 1 {
		t.Fatalf("want the 48h ride recovered only, got %+v %v", got, err)
	}
	v, _ := s.Music.View(ctx, tenantID, later)
	if v.Status != model.SoundscapeRendered || !v.AiComposed || !v.HasAudio || v.FallbackID != "" {
		t.Fatalf("recovered ride: %+v", v)
	}
	if v, _ := s.Music.View(ctx, tenantID, soon); v.Status != model.SoundscapeDegraded {
		t.Fatalf("ride starting soon should keep its stock playlist: %+v", v)
	}
}

func waitStatus(t *testing.T, s *Services, tenantID, bookingID, status string) {
	t.Helper()
	for i := 0; i < 200; i++ {
		if v, err := s.Music.View(context.Background(), tenantID, bookingID); err == nil && v.Status == status {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("booking %s never reached %s", bookingID, status)
}
