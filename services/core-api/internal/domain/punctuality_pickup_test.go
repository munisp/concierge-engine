package domain

import (
	"testing"
	"time"

	"concierge-engine/services/core-api/internal/model"
)

// Manual bug #21: lateness is measured from the pick-up time, not from the start of the chauffeur's block.
func TestPunctualityUsesPickupTime(t *testing.T) {
	pickup := time.Date(2026, 12, 20, 11, 45, 0, 0, time.UTC)
	a := &model.Assignment{ID: "a1", BookingID: "b1", StartAt: pickup.Add(-35 * time.Minute)}
	log := []model.TripLogEntry{{AssignmentID: "a1", Kind: "status", Value: "ARRIVED", At: pickup.Add(-9 * time.Minute)}}
	act := actualsFrom(a, log, 5, pickup)
	if act.OnTime == nil || !*act.OnTime || act.LateMinutes != 0 {
		t.Fatalf("arrived 9 min early: %+v", act)
	}
	log[0].At = pickup.Add(12 * time.Minute)
	act = actualsFrom(a, log, 5, pickup)
	if act.OnTime == nil || *act.OnTime || act.LateMinutes != 12 {
		t.Fatalf("12 min late: %+v", act)
	}
	// No pick-up time known: the block start is used, as before.
	act = actualsFrom(a, log, 5, time.Time{})
	if act.LateMinutes != 47 {
		t.Fatalf("fallback: %+v", act)
	}
}
