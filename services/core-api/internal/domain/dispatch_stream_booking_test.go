package domain

import (
	"strings"
	"testing"
	"time"
)

// A confirmed booking reaches the dispatch board's live stream, so a new ride to dispatch shows without a reload.
func TestConfirmedBookingIsPublishedToDispatchStream(t *testing.T) {
	s := testServices(t, Deps{})
	tenantID := seedTenant(t, s)
	res, err := s.Clients.Resolve(t.Context(), tenantID, "+2348066666604", "", "Stream Rider")
	if err != nil {
		t.Fatal(err)
	}
	hub := s.Dispatch.Hub()
	ch := make(chan sseEvent, 64)
	hub.mu.Lock()
	hub.clients[tenantID] = map[chan sseEvent]struct{}{ch: {}}
	hub.mu.Unlock()

	bid := bookAt(t, s, tenantID, res.Client.ID, "stream", time.Now().Add(48*time.Hour).Unix(), 1)
	deadline := time.After(2 * time.Second)
	for {
		select {
		case ev := <-ch:
			if ev.kind == "booking" && strings.Contains(string(ev.data), bid) {
				return
			}
		case <-deadline:
			t.Fatalf("no booking event for %s on the dispatch stream", bid)
		}
	}
}
