package domain

// Soundscape upkeep (2026-12-15), run every minute per tenant by core-api:
//
//   - Stuck renders. Generate runs in a goroutine; if core-api restarts mid-render the row stays RENDERING for
//     good. A row still RENDERING after SoundscapeStuckAfter gets one retry (Detail "retry" marks it); if that is
//     interrupted too, it is DEGRADED as "render-interrupted" with its stock playlist. Never left hanging, never
//     retried in a loop.
//   - Old audio. A track is for one ride: SoundscapeKeepAfterPickup after the pick-up (SoundscapeKeepUndated after
//     it was made when there is no pick-up time) the audio is deleted and the row becomes EXPIRED, keeping its
//     provenance. ~2.2 MB a ride would otherwise fill the media volume (10 GiB ≈ 4,500 rides).
//   - Missed renders. A ride DEGRADED because the music service was busy (503, queue full) or down is re-rendered
//     in place while its pick-up is still SoundscapeRetryLead away, at most once every SoundscapeRetryEvery and
//     soundscapeDegradedRetriesPerSweep a sweep (soonest pick-up first), so a burst of bookings or a short outage
//     no longer leaves those rides on the stock playlist for good. Added after a test burst left 123 rides so.

import (
	"context"
	"errors"
	"time"

	"concierge-engine/services/core-api/internal/httpx"
	"concierge-engine/services/core-api/internal/model"
)

const (
	SoundscapeStuckAfter      = 10 * time.Minute
	SoundscapeKeepAfterPickup = 72 * time.Hour
	SoundscapeKeepUndated     = 30 * 24 * time.Hour
	soundscapeRetryMark       = "retry"
	soundscapeRetriesPerSweep = 3 // each retry can take up to the provider timeout; the rest wait for the next sweep
	soundscapeExpireBatch     = 500
	SoundscapeRetryEvery      = 10 * time.Minute
	SoundscapeRetryLead       = 15 * time.Minute
	// Leaves room in the music service's queue (one render at a time, 3 waiting) for live bookings.
	soundscapeDegradedRetriesPerSweep = 2
)

// UpkeepResult counts what one sweep did.
type UpkeepResult struct {
	Retried, Interrupted, Expired int
	Recovered                     int // missed renders that now have their AI track
}

// Upkeep runs both jobs for one tenant.
func (svc *MusicService) Upkeep(ctx context.Context, tenantID string) (UpkeepResult, error) {
	var res UpkeepResult
	now := svc.s.Now()
	stuck, err := svc.s.Store.Soundscapes().ByStatus(ctx, tenantID, model.SoundscapeRendering, now.Add(-SoundscapeStuckAfter), 50)
	if err != nil {
		return res, err
	}
	for i := range stuck {
		sc := &stuck[i]
		if sc.Detail == soundscapeRetryMark || res.Retried >= soundscapeRetriesPerSweep {
			if sc.Detail != soundscapeRetryMark {
				continue // a first retry, but this sweep's budget is spent
			}
			svc.degrade(sc, "render-interrupted")
			if err := svc.s.Store.Soundscapes().Update(ctx, sc); err != nil {
				return res, err
			}
			res.Interrupted++
			continue
		}
		spec, _, err := svc.CompositionFor(ctx, tenantID, sc.BookingID)
		if err == nil {
			svc.attachPhoto(ctx, sc, spec)
		}
		if err != nil {
			svc.degrade(sc, "render-interrupted")
			if err := svc.s.Store.Soundscapes().Update(ctx, sc); err != nil {
				return res, err
			}
			res.Interrupted++
			continue
		}
		sc.Detail, sc.UpdatedAt = soundscapeRetryMark, now
		if err := svc.s.Store.Soundscapes().Update(ctx, sc); err != nil {
			return res, err
		}
		res.Retried++
		if _, err := svc.render(ctx, sc, spec); err != nil {
			return res, err
		}
	}

	missed, err := svc.s.Store.Soundscapes().RetryableDegraded(ctx, tenantID, now.Add(SoundscapeRetryLead),
		now.Add(-SoundscapeRetryEvery), soundscapeDegradedRetriesPerSweep)
	if err != nil {
		return res, err
	}
	for i := range missed {
		sc := &missed[i]
		spec, _, err := svc.CompositionFor(ctx, tenantID, sc.BookingID)
		if err != nil {
			continue // booking unreadable: leave it on the stock playlist
		}
		svc.attachPhoto(ctx, sc, spec)
		sc.Status, sc.FallbackID, sc.UpdatedAt = model.SoundscapeRendering, "", now
		if err := svc.s.Store.Soundscapes().Update(ctx, sc); err != nil {
			return res, err
		}
		out, err := svc.render(ctx, sc, spec)
		if err != nil {
			return res, err
		}
		if out.Status == model.SoundscapeRendered {
			res.Recovered++
		}
	}

	// Which tracks are due is decided in the query (pick-up + 72h, or made + 30d when the ride has no pick-up
	// time), so rides booked far ahead never crowd due tracks out of the batch. Anything past the batch size
	// is picked up on the next minute's sweep.
	due, err := svc.s.Store.Soundscapes().DueForAudioRemoval(ctx, tenantID,
		now.Add(-SoundscapeKeepAfterPickup), now.Add(-SoundscapeKeepUndated), soundscapeExpireBatch)
	if err != nil {
		return res, err
	}
	for i := range due {
		sc := &due[i]
		if sc.MediaID != "" {
			if err := svc.s.Store.Media().Delete(ctx, tenantID, sc.MediaID); err != nil && !errors.Is(err, httpx.ErrNotFound) {
				return res, err
			}
		}
		if sc.PhotoMediaID != "" { // a photo song's cover goes with its audio
			if err := svc.s.Store.Media().Delete(ctx, tenantID, sc.PhotoMediaID); err != nil && !errors.Is(err, httpx.ErrNotFound) {
				return res, err
			}
			sc.PhotoMediaID = ""
		}
		if sc.Status != model.SoundscapeRendered { // a failed photo song: only its photo had to go
			sc.UpdatedAt = now
			if err := svc.s.Store.Soundscapes().Update(ctx, sc); err != nil {
				return res, err
			}
			res.Expired++
			continue
		}
		sc.Status, sc.MediaID, sc.Detail, sc.UpdatedAt = model.SoundscapeExpired, "", "audio-removed-after-ride", now
		if err := svc.s.Store.Soundscapes().Update(ctx, sc); err != nil {
			return res, err
		}
		res.Expired++
	}
	return res, nil
}

func (svc *MusicService) degrade(sc *model.Soundscape, why string) {
	sc.Status, sc.Detail, sc.AiComposed = model.SoundscapeDegraded, why, false
	sc.FallbackID = curatedFallback(sc.Genre)
	sc.UpdatedAt = svc.s.Now()
}
