package domain

// 2026-12-16: "a song about my ride" — the rider's opt-in sung track.

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"concierge-engine/services/core-api/internal/httpx"
	"concierge-engine/services/core-api/internal/model"
)

// lyricProvider sings: it returns lyrics only when the spec asks for vocals, and records the spec it got.
type lyricProvider struct{ got *CompositionSpec }

func (lyricProvider) Name() string { return "acestep" }
func (p lyricProvider) Render(_ context.Context, spec CompositionSpec) (*RenderResult, error) {
	*p.got = spec
	r := &RenderResult{Audio: []byte("ID3-song"), ContentType: "audio/mpeg", Title: spec.Title, Duration: 180}
	if spec.Vocals {
		r.Lyrics = "[chorus]\nRide on, " + spec.RiderName
	}
	return r, nil
}

func waitSong(t *testing.T, s *Services, tenantID, bookingID string) *SoundscapeView {
	t.Helper()
	for i := 0; i < 200; i++ {
		v, err := s.Music.View(context.Background(), tenantID, bookingID)
		if err != nil {
			t.Fatal(err)
		}
		if v.Status != model.SoundscapeRendering {
			return v
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("render never finished")
	return nil
}

func TestSongAboutMyRide(t *testing.T) {
	s := testServices(t, Deps{})
	ctx := context.Background()
	tenantID := seedTenant(t, s)
	res, err := s.Clients.Resolve(ctx, tenantID, "+33698765405", "", "Claire Dubois")
	if err != nil {
		t.Fatal(err)
	}
	cid := res.Client.ID
	bookingID := bookAt(t, s, tenantID, cid, "song1", time.Now().Add(48*time.Hour).Unix(), 2)

	// Default: instrumental, and the rider's name goes nowhere.
	spec, _, err := s.Music.CompositionFor(ctx, tenantID, bookingID)
	if err != nil {
		t.Fatal(err)
	}
	if spec.Vocals || spec.RiderName != "" || spec.Language != "" {
		t.Fatalf("default must be instrumental with no name: %+v", spec)
	}

	got := &CompositionSpec{}
	s.Music.SetProvider(lyricProvider{got: got})
	if _, err := s.Music.Generate(ctx, tenantID, bookingID); err != nil {
		t.Fatal(err)
	}
	if v := waitSong(t, s, tenantID, bookingID); v.Sung || v.Lyrics != "" {
		t.Fatalf("instrumental track shows as sung: %+v", v)
	}

	// Bad style is refused before anything is saved or rendered.
	if _, err := s.Music.RiderRecompose(ctx, tenantID, bookingID, cid, "karaoke"); !errors.Is(err, httpx.ErrValidation) {
		t.Fatalf("bad style: %v", err)
	}

	// The rider switches to a song: preference saved, first name only, English by default, lyrics kept.
	if _, err := s.Music.RiderRecompose(ctx, tenantID, bookingID, cid, "song_about_me"); err != nil {
		t.Fatal(err)
	}
	v := waitSong(t, s, tenantID, bookingID)
	if !got.Vocals || got.RiderName != "Claire" || got.Language != "en" || strings.Contains(got.Prompt, "Dubois") {
		t.Fatalf("sung spec: %+v", got)
	}
	if strings.Contains(v.Genre, "instrumental") || v.Genre == "" {
		t.Fatalf("a sung track must not be labelled instrumental: %q", v.Genre)
	}
	if !v.Sung || !strings.Contains(v.Lyrics, "Claire") || v.Title != "A song for Claire" || v.Version == "" {
		t.Fatalf("sung view: %+v", v)
	}
	rp, _ := s.Clients.RideProfile(ctx, tenantID, cid)
	if rp.Song != "song_about_me" {
		t.Fatalf("preference not saved: %+v", rp)
	}

	// And back to the soundtrack: no lyrics, no name.
	if _, err := s.Music.RiderRecompose(ctx, tenantID, bookingID, cid, "soundtrack"); err != nil {
		t.Fatal(err)
	}
	if v := waitSong(t, s, tenantID, bookingID); v.Sung || v.Lyrics != "" || got.RiderName != "" {
		t.Fatalf("soundtrack after song: %+v / %+v", v, got)
	}

	// Four tracks for this ride now (auto + 3 rider switches would be the 5th): refused.
	if _, err := s.Music.RiderRecompose(ctx, tenantID, bookingID, cid, "song_about_me"); err != nil {
		t.Fatal(err)
	}
	waitSong(t, s, tenantID, bookingID)
	if _, err := s.Music.RiderRecompose(ctx, tenantID, bookingID, cid, "soundtrack"); !errors.Is(err, httpx.ErrConflict) {
		t.Fatalf("5th track should be refused: %v", err)
	}
}

func TestSongRecomposeRefusedWhileComposing(t *testing.T) {
	s := testServices(t, Deps{})
	ctx := context.Background()
	tenantID := seedTenant(t, s)
	res, _ := s.Clients.Resolve(ctx, tenantID, "+39347123406", "", "Marco Rossi")
	bookingID := bookAt(t, s, tenantID, res.Client.ID, "song2", time.Now().Add(48*time.Hour).Unix(), 2)
	now := time.Now()
	if err := s.Store.Soundscapes().Create(ctx, &model.Soundscape{ID: NewID(), TenantID: tenantID, BookingID: bookingID,
		ClientID: res.Client.ID, Status: model.SoundscapeRendering, IdempotencyKey: "soundscape:" + bookingID,
		CreatedAt: now, UpdatedAt: now}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Music.RiderRecompose(ctx, tenantID, bookingID, res.Client.ID, "song_about_me"); !errors.Is(err, httpx.ErrConflict) {
		t.Fatalf("recompose during a render: %v", err)
	}
}
