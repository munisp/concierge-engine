package domain

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"image"
	"image/color"
	"image/jpeg"
	"testing"
	"time"

	"concierge-engine/services/core-api/internal/httpx"
	"concierge-engine/services/core-api/internal/model"
)

func testJPEG(t *testing.T) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 8, 8))
	img.Set(1, 1, color.RGBA{200, 30, 30, 255})
	var b bytes.Buffer
	if err := jpeg.Encode(&b, img, nil); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func TestPhotoSong(t *testing.T) {
	clk := newTestClock(time.Now())
	s := testServices(t, Deps{Now: clk.Now})
	ctx := context.Background()
	tenantID := seedTenant(t, s)
	res, err := s.Clients.Resolve(ctx, tenantID, "+33698765406", "", "Claire Dubois")
	if err != nil {
		t.Fatal(err)
	}
	cid := res.Client.ID
	pickup := clk.Now().Add(48 * time.Hour)
	bid := bookAt(t, s, tenantID, cid, "photo1", pickup.Unix(), 2)
	got := &CompositionSpec{}
	s.Music.SetProvider(lyricProvider{got: got})
	img := testJPEG(t)

	// Refused before anything is stored: bad tone, chauffeur without consent, not an image, too big.
	for name, call := range map[string]func() error{
		"tone":    func() error { _, e := s.Music.PhotoRecompose(ctx, tenantID, bid, cid, "rider", "mean", img, false); return e },
		"consent": func() error { _, e := s.Music.PhotoRecompose(ctx, tenantID, bid, cid, "chauffeur", "hype", img, false); return e },
		"by":      func() error { _, e := s.Music.PhotoRecompose(ctx, tenantID, bid, cid, "stranger", "hype", img, true); return e },
		"notimg":  func() error { _, e := s.Music.PhotoRecompose(ctx, tenantID, bid, cid, "rider", "hype", []byte("<html>"), false); return e },
		"big":     func() error { _, e := s.Music.PhotoRecompose(ctx, tenantID, bid, cid, "rider", "hype", make([]byte, PhotoSongMaxBytes+1), false); return e },
	} {
		if err := call(); !errors.Is(err, httpx.ErrValidation) {
			t.Fatalf("%s: want validation error, got %v", name, err)
		}
	}
	if v := waitSong(t, s, tenantID, bid); v.HasPhoto || v.Sung { // only the automatic soundtrack
		t.Fatalf("a refused photo left a track: %+v", v)
	}

	// Chauffeur photo with the rider's OK, roast tone. (The test clock stands still: step it so "latest track" is clear.)
	clk.Set(clk.Now().Add(time.Minute))
	if _, err := s.Music.PhotoRecompose(ctx, tenantID, bid, cid, "chauffeur", "roast", img, true); err != nil {
		t.Fatal(err)
	}
	v := waitSong(t, s, tenantID, bid)
	if v.Status != model.SoundscapeRendered || !v.Sung || !v.HasPhoto || v.PhotoBy != "chauffeur" || v.Tone != "roast" {
		t.Fatalf("photo song view: %+v", v)
	}
	if got.PhotoB64 != base64.StdEncoding.EncodeToString(img) || got.Tone != "roast" || !got.Vocals ||
		got.RiderName != "Claire" || got.Title != "A song about Claire" {
		t.Fatalf("spec sent to the music service: tone=%q vocals=%v name=%q title=%q photo=%d bytes",
			got.Tone, got.Vocals, got.RiderName, got.Title, len(got.PhotoB64))
	}
	md, err := s.Music.Photo(ctx, tenantID, bid)
	if err != nil || !bytes.Equal(md.Data, img) || md.ContentType != "image/jpeg" {
		t.Fatalf("cover photo: %v", err)
	}
	photoID := md.ID
	lib, err := s.Store.Media().List(ctx, tenantID)
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range lib {
		if m.ID == photoID || model.MediaPrivate(m.Kind) {
			t.Fatalf("rider's photo/song listed in the media library: %+v", m.Kind)
		}
	}

	// The rider's own selfie replaces it (a new track), hype tone.
	clk.Set(clk.Now().Add(time.Minute))
	if _, err := s.Music.PhotoRecompose(ctx, tenantID, bid, cid, "rider", "hype", img, false); err != nil {
		t.Fatal(err)
	}
	if v = waitSong(t, s, tenantID, bid); v.PhotoBy != "rider" || v.Tone != "hype" {
		t.Fatalf("selfie song: %+v", v)
	}

	// After the ride the audio and every photo go.
	clk.Set(pickup.Add(SoundscapeKeepAfterPickup + time.Hour))
	if _, err := s.Music.Upkeep(ctx, tenantID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Store.Media().Get(ctx, tenantID, photoID); !errors.Is(err, httpx.ErrNotFound) {
		t.Fatalf("first photo kept after the ride: %v", err)
	}
	if _, err := s.Music.Photo(ctx, tenantID, bid); !errors.Is(err, httpx.ErrNotFound) {
		t.Fatalf("cover still served after the ride: %v", err)
	}
	if v, _ = s.Music.View(ctx, tenantID, bid); v.HasPhoto || v.HasAudio {
		t.Fatalf("expired photo song: %+v", v)
	}
}
