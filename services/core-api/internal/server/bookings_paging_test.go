package server_test

// Bookings list paging (test round 3, D8): the dispatch desk gets the
// newest page with the total in X-Total-Count, not every booking ever made.

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"testing"
	"time"

	"concierge-engine/services/core-api/internal/domain"
	"concierge-engine/services/core-api/internal/model"
)

func TestBookingsListPages(t *testing.T) {
	env := newEnv(t)
	ctx := context.Background()
	base := time.Date(2026, 12, 1, 8, 0, 0, 0, time.UTC)
	for i := 0; i < 5; i++ {
		if err := env.svc.Store.Bookings().Create(ctx, &model.Booking{
			ID: fmt.Sprintf("bk-%d", i), TenantID: env.tenantID, RequestID: fmt.Sprintf("rq-%d", i),
			QuoteID: "none", State: "CONFIRMED", CreatedAt: base.Add(time.Duration(i) * time.Hour),
		}); err != nil {
			t.Fatal(err)
		}
	}
	get := func(query string) ([]domain.DispatchBooking, string) {
		req, _ := http.NewRequest("GET", env.server.URL+"/v1/bookings"+query, nil)
		req.Header.Set("X-Tenant-ID", env.tenantID)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("%s: status %d", query, resp.StatusCode)
		}
		var rows []domain.DispatchBooking
		if err := json.NewDecoder(resp.Body).Decode(&rows); err != nil {
			t.Fatal(err)
		}
		return rows, resp.Header.Get("X-Total-Count")
	}
	rows, total := get("")
	if len(rows) != 5 || total != "5" || rows[0].ID != "bk-4" {
		t.Fatalf("default page: %d rows, total %s, first %v", len(rows), total, rows)
	}
	rows, total = get("?limit=2&offset=1")
	if len(rows) != 2 || total != "5" || rows[0].ID != "bk-3" || rows[1].ID != "bk-2" {
		t.Fatalf("page 2: %+v total %s", rows, total)
	}
	if rows, _ = get("?offset=99"); len(rows) != 0 {
		t.Fatalf("past the end should be empty, got %d", len(rows))
	}
	env.do("GET", "/v1/bookings?limit=-1", env.tenantID, nil, http.StatusUnprocessableEntity, nil)
	env.do("GET", "/v1/bookings?offset=abc", env.tenantID, nil, http.StatusUnprocessableEntity, nil)
}
