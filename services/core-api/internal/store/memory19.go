package store

// Phase 59: in-memory soundscape store. Keyed tenantID/id with a separate
// idempotency index ("soundscape:{booking}") so generation never
// double-renders; copies in and out, matching every other memory store.

import (
	"context"
	"sort"
	"strings"
	"time"

	"concierge-engine/services/core-api/internal/httpx"
	"concierge-engine/services/core-api/internal/model"
)

func (m *memory) Soundscapes() SoundscapeStore { return &memSoundscapes{m} }

type memSoundscapes struct{ m *memory }

func (s *memSoundscapes) Create(_ context.Context, sc *model.Soundscape) error {
	s.m.mu.Lock()
	defer s.m.mu.Unlock()
	if sc.IdempotencyKey != "" {
		if _, ok := s.m.soundIdem[sc.TenantID+"/"+sc.IdempotencyKey]; ok {
			return httpx.ErrConflict
		}
	}
	cp := *sc
	s.m.soundscapes[sc.TenantID+"/"+sc.ID] = &cp
	if sc.IdempotencyKey != "" {
		s.m.soundIdem[sc.TenantID+"/"+sc.IdempotencyKey] = sc.ID
	}
	return nil
}

func (s *memSoundscapes) Get(_ context.Context, tenantID, id string) (*model.Soundscape, error) {
	s.m.mu.RLock()
	defer s.m.mu.RUnlock()
	sc, ok := s.m.soundscapes[tenantID+"/"+id]
	if !ok {
		return nil, httpx.ErrNotFound
	}
	cp := *sc
	return &cp, nil
}

func (s *memSoundscapes) ForBooking(_ context.Context, tenantID, bookingID string) (*model.Soundscape, error) {
	s.m.mu.RLock()
	defer s.m.mu.RUnlock()
	var best *model.Soundscape
	for _, sc := range s.m.soundscapes {
		if sc.TenantID == tenantID && sc.BookingID == bookingID &&
			(best == nil || sc.CreatedAt.After(best.CreatedAt)) {
			best = sc
		}
	}
	if best == nil {
		return nil, httpx.ErrNotFound
	}
	cp := *best
	return &cp, nil
}

func (s *memSoundscapes) Update(_ context.Context, sc *model.Soundscape) error {
	s.m.mu.Lock()
	defer s.m.mu.Unlock()
	if _, ok := s.m.soundscapes[sc.TenantID+"/"+sc.ID]; !ok {
		return httpx.ErrNotFound
	}
	cp := *sc
	s.m.soundscapes[sc.TenantID+"/"+sc.ID] = &cp
	return nil
}

func (s *memSoundscapes) ListForClient(_ context.Context, tenantID, clientID string, limit int) ([]model.Soundscape, error) {
	s.m.mu.RLock()
	defer s.m.mu.RUnlock()
	var out []model.Soundscape
	for _, sc := range s.m.soundscapes {
		if sc.TenantID == tenantID && sc.ClientID == clientID {
			out = append(out, *sc)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].CreatedAt.After(out[j].CreatedAt) })
	if limit > 0 && len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

func (s *memSoundscapes) ByStatus(_ context.Context, tenantID, status string, updatedBefore time.Time, limit int) ([]model.Soundscape, error) {
	s.m.mu.RLock()
	defer s.m.mu.RUnlock()
	var out []model.Soundscape
	for _, sc := range s.m.soundscapes {
		if sc.TenantID == tenantID && sc.Status == status && sc.UpdatedAt.Before(updatedBefore) {
			out = append(out, *sc)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].UpdatedAt.Before(out[j].UpdatedAt) })
	if limit > 0 && len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

func (s *memSoundscapes) DueForAudioRemoval(_ context.Context, tenantID string, pickupBefore, undatedBefore time.Time, limit int) ([]model.Soundscape, error) {
	s.m.mu.RLock()
	defer s.m.mu.RUnlock()
	var out []model.Soundscape
	for _, sc := range s.m.soundscapes {
		if sc.TenantID != tenantID || (sc.Status != model.SoundscapeRendered && sc.PhotoMediaID == "") {
			continue
		}
		var pickup int64
		if b, ok := s.m.bookings[sc.BookingID]; ok && b.TenantID == tenantID {
			if r, ok := s.m.requests[b.RequestID]; ok && len(r.Items) > 0 {
				pickup = r.Items[0].PickupAt
			}
		}
		due := !sc.CreatedAt.After(undatedBefore)
		if pickup > 0 {
			due = !time.Unix(pickup, 0).After(pickupBefore)
		}
		if due {
			out = append(out, *sc)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].UpdatedAt.Before(out[j].UpdatedAt) })
	if limit > 0 && len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

func (s *memSoundscapes) RetryableDegraded(_ context.Context, tenantID string, pickupAfter, idleBefore time.Time, limit int) ([]model.Soundscape, error) {
	s.m.mu.RLock()
	defer s.m.mu.RUnlock()
	type row struct {
		sc     model.Soundscape
		pickup int64
	}
	var rows []row
	for _, sc := range s.m.soundscapes {
		if sc.TenantID != tenantID || sc.Status != model.SoundscapeDegraded ||
			!strings.HasPrefix(sc.Detail, "provider-error") || !sc.UpdatedAt.Before(idleBefore) {
			continue
		}
		b, ok := s.m.bookings[sc.BookingID]
		if !ok || b.TenantID != tenantID {
			continue
		}
		r, ok := s.m.requests[b.RequestID]
		if !ok || len(r.Items) == 0 || r.Items[0].PickupAt <= pickupAfter.Unix() {
			continue
		}
		rows = append(rows, row{*sc, r.Items[0].PickupAt})
	}
	sort.Slice(rows, func(i, j int) bool { return rows[i].pickup < rows[j].pickup })
	var out []model.Soundscape
	for _, r := range rows {
		if limit > 0 && len(out) >= limit {
			break
		}
		out = append(out, r.sc)
	}
	return out, nil
}
