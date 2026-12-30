package store

import (
	"context"
	"sort"
	"time"

	"concierge-engine/services/core-api/internal/httpx"
	"concierge-engine/services/core-api/internal/model"
)

func (m *memory) Notices() NoticeStore { return &memNotices{m} }

type memNotices struct{ m *memory }

func (s *memNotices) GetSettings(_ context.Context, tenantID string) (*model.NoticeSettings, error) {
	s.m.mu.RLock()
	defer s.m.mu.RUnlock()
	n, ok := s.m.noticeSettings[tenantID]
	if !ok {
		return nil, httpx.ErrNotFound
	}
	cp := *n
	return &cp, nil
}

func (s *memNotices) PutSettings(_ context.Context, n *model.NoticeSettings) error {
	s.m.mu.Lock()
	defer s.m.mu.Unlock()
	cp := *n
	s.m.noticeSettings[n.TenantID] = &cp
	return nil
}

func (s *memNotices) Record(_ context.Context, n *model.BookingNotice) error {
	s.m.mu.Lock()
	defer s.m.mu.Unlock()
	k := n.TenantID + "/" + n.BookingID + "/" + n.Key
	if _, ok := s.m.bookingNotices[k]; ok {
		return httpx.ErrConflict
	}
	cp := *n
	cp.Recipients = append([]string(nil), n.Recipients...)
	s.m.bookingNotices[k] = &cp
	return nil
}

func (s *memNotices) ForBooking(_ context.Context, tenantID, bookingID string) ([]model.BookingNotice, error) {
	s.m.mu.RLock()
	defer s.m.mu.RUnlock()
	out := []model.BookingNotice{}
	for _, n := range s.m.bookingNotices {
		if n.TenantID == tenantID && n.BookingID == bookingID {
			out = append(out, *n)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].SentAt.Before(out[j].SentAt) })
	return out, nil
}

func (s *memNotices) Has(_ context.Context, tenantID, bookingID, key string) (bool, error) {
	s.m.mu.RLock()
	defer s.m.mu.RUnlock()
	_, ok := s.m.bookingNotices[tenantID+"/"+bookingID+"/"+key]
	return ok, nil
}

func (s *memNotices) Recent(_ context.Context, tenantID string, since time.Time, limit int) ([]model.BookingNotice, error) {
	s.m.mu.RLock()
	defer s.m.mu.RUnlock()
	out := []model.BookingNotice{}
	for _, n := range s.m.bookingNotices {
		if n.TenantID == tenantID && !n.SentAt.Before(since) {
			out = append(out, *n)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].SentAt.After(out[j].SentAt) })
	if limit > 0 && len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}
