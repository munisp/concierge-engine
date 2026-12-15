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
	soundscapeExpireScan      = 1000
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

	// Rendered rows made at least SoundscapeKeepAfterPickup ago are the only ones that can be due.
	rendered, err := svc.s.Store.Soundscapes().ByStatus(ctx, tenantID, model.SoundscapeRendered, now.Add(-SoundscapeKeepAfterPickup), soundscapeExpireScan)
	if err != nil {
		return res, err
	}
	for i := range rendered {
		sc := &rendered[i]
		if now.Before(svc.audioExpiry(ctx, tenantID, sc)) {
			continue
		}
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

// audioExpiry: SoundscapeKeepAfterPickup after the ride's pick-up, or SoundscapeKeepUndated after the track was made
// when the ride has no pick-up time (or the booking can no longer be read).
func (svc *MusicService) audioExpiry(ctx context.Context, tenantID string, sc *model.Soundscape) time.Time {
	undated := sc.CreatedAt.Add(SoundscapeKeepUndated)
	b, err := svc.s.Store.Bookings().Get(ctx, tenantID, sc.BookingID)
	if err != nil {
		return undated
	}
	req, err := svc.s.Store.Requests().Get(ctx, tenantID, b.RequestID)
	if err != nil || len(req.Items) == 0 || req.Items[0].PickupAt <= 0 {
		return undated
	}
	return time.Unix(req.Items[0].PickupAt, 0).Add(SoundscapeKeepAfterPickup)
}
