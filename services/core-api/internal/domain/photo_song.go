package domain

// 2026-12-16: "a song about me" from a photo — like the reel where a song is made about how a rider looks. The
// photo comes from the rider (a selfie on the tracking page) or from the chauffeur once the rider has agreed. The
// music service looks at it, writes a short description of what it may talk about (clothes, colours, accessories,
// the mood — never body, age, race or anything sensitive), and writes the lyrics in the tone asked for:
// "hype" (flattering) or "roast" (playful). The photo is kept as the track's cover art and deleted with the audio
// after the ride (Upkeep).

import (
	"context"
	"encoding/base64"
	"fmt"
	"net/http"
	"strings"

	"concierge-engine/services/core-api/internal/httpx"
	"concierge-engine/services/core-api/internal/model"
)

// PhotoSongMaxBytes caps one photo (the pages shrink it to ~1024 px JPEG first, ~150-300 KB).
const PhotoSongMaxBytes = 6 << 20

var photoSongTones = map[string]bool{"hype": true, "roast": true}

// PhotoRecompose makes a sung track about the rider from a photo. by is "rider" or "chauffeur"; a chauffeur photo
// needs riderAgreed (the chauffeur confirms they asked). Same guards as RiderRecompose: not while composing, at
// most maxRiderRenders tracks per booking.
func (svc *MusicService) PhotoRecompose(ctx context.Context, tenantID, bookingID, clientID, by, tone string,
	img []byte, riderAgreed bool) (*model.Soundscape, error) {
	if !photoSongTones[tone] {
		return nil, fmt.Errorf("%w: tone must be hype or roast", httpx.ErrValidation)
	}
	if by != "rider" && by != "chauffeur" {
		return nil, fmt.Errorf("%w: photo must come from the rider or the chauffeur", httpx.ErrValidation)
	}
	if by == "chauffeur" && !riderAgreed {
		return nil, fmt.Errorf("%w: ask the rider first and tick that they agreed", httpx.ErrValidation)
	}
	if len(img) == 0 || len(img) > PhotoSongMaxBytes {
		return nil, fmt.Errorf("%w: the photo must be an image under 6 MB", httpx.ErrValidation)
	}
	ct := http.DetectContentType(img)
	if ct != "image/jpeg" && ct != "image/png" && ct != "image/webp" {
		return nil, fmt.Errorf("%w: the photo must be a JPEG, PNG or WebP image", httpx.ErrValidation)
	}
	if err := svc.recomposeAllowed(ctx, tenantID, bookingID, clientID); err != nil {
		return nil, err
	}
	// A photo song is a sung song: record the rider's choice so the composition asks for vocals.
	if _, err := svc.s.Clients.SavePreference(ctx, tenantID, clientID, "ride.song", "song_about_me",
		"service", "photo song ("+by+")", by); err != nil {
		return nil, err
	}
	spec, _, err := svc.CompositionFor(ctx, tenantID, bookingID)
	if err != nil {
		return nil, err
	}
	now := svc.s.Now()
	md := &model.Media{ID: NewID(), TenantID: tenantID, Kind: model.MediaKindSoundscapePhoto,
		ContentType: ct, Data: img, SizeBytes: len(img), CreatedAt: now}
	if err := svc.s.Store.Media().Put(ctx, md); err != nil {
		return nil, err
	}
	sc := &model.Soundscape{
		ID: NewID(), TenantID: tenantID, BookingID: bookingID, ClientID: clientID,
		Status: model.SoundscapeRendering,
		Genre:  spec.Genre, Language: spec.Language, Mood: spec.Mood,
		TempoBPM: spec.TempoBPM, Title: spec.Title, Duration: spec.Duration,
		PhotoMediaID: md.ID, PhotoBy: by, Tone: tone,
		IdempotencyKey: fmt.Sprintf("soundscape:%s:photo:%d", bookingID, now.UnixNano()),
		CreatedAt:      now, UpdatedAt: now,
	}
	svc.photoSpec(sc, spec, img)
	sc.Genre, sc.Title = spec.Genre, spec.Title
	if err := svc.s.Store.Soundscapes().Create(ctx, sc); err != nil {
		_ = svc.s.Store.Media().Delete(ctx, tenantID, md.ID)
		return nil, err
	}
	bg := context.WithoutCancel(ctx)
	go func() {
		defer func() { _ = recover() }()
		_, _ = svc.render(bg, sc, spec)
	}()
	return sc, nil
}

// photoSpec turns a composition into a photo song: the image, the tone, an upbeat hip-hop default (the reel's
// style) when the rider has no genre of their own, and the title.
func (svc *MusicService) photoSpec(sc *model.Soundscape, spec *CompositionSpec, img []byte) {
	spec.Vocals = true
	if spec.Language == "" {
		spec.Language = "en"
	}
	spec.Tone = sc.Tone
	spec.PhotoB64 = base64.StdEncoding.EncodeToString(img)
	if spec.Genre == "lounge pop" || strings.Contains(spec.Genre, "instrumental") {
		spec.Genre = "upbeat hip hop"
	}
	if spec.RiderName != "" {
		spec.Title = "A song about " + spec.RiderName
	} else {
		spec.Title = "A song about you"
	}
	spec.Prompt += ", " + sc.Tone + " lyrics about the rider's look"
}

// attachPhoto re-adds a photo song's image and tone when Upkeep retries a render (the photo lives in media).
func (svc *MusicService) attachPhoto(ctx context.Context, sc *model.Soundscape, spec *CompositionSpec) {
	if sc.PhotoMediaID == "" || sc.Tone == "" {
		return
	}
	md, err := svc.s.Store.Media().Get(ctx, sc.TenantID, sc.PhotoMediaID)
	if err != nil {
		return // photo gone: retry as a plain sung song
	}
	svc.photoSpec(sc, spec, md.Data)
}

// recomposeAllowed: not while a track is being composed, and at most maxRiderRenders tracks per booking.
func (svc *MusicService) recomposeAllowed(ctx context.Context, tenantID, bookingID, clientID string) error {
	prev, err := svc.s.Store.Soundscapes().ListForClient(ctx, tenantID, clientID, 200)
	if err != nil {
		return err
	}
	n := 0
	for _, p := range prev {
		if p.BookingID != bookingID {
			continue
		}
		n++
		if p.Status == model.SoundscapeRendering {
			return fmt.Errorf("%w: your track is still being composed", httpx.ErrConflict)
		}
	}
	if n >= maxRiderRenders {
		return fmt.Errorf("%w: this ride already has %d tracks", httpx.ErrConflict, n)
	}
	return nil
}

// Photo returns the current track's cover photo, or ErrNotFound.
func (svc *MusicService) Photo(ctx context.Context, tenantID, bookingID string) (*model.Media, error) {
	sc, err := svc.s.Store.Soundscapes().ForBooking(ctx, tenantID, bookingID)
	if err != nil {
		return nil, err
	}
	if sc.PhotoMediaID == "" {
		return nil, httpx.ErrNotFound
	}
	return svc.s.Store.Media().Get(ctx, tenantID, sc.PhotoMediaID)
}
