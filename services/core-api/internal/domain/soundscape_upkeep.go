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
)

// UpkeepResult counts what one sweep did.
type UpkeepResult struct {
	Retried, Interrupted, Expired int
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
