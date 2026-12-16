package server_test

// Audit BUG-01: a website booking request must reach a staff queue, and
// leave it once the guest has paid.

import (
	"net/http"
	"testing"
)

type openRow struct {
	RequestID  string `json:"request_id"`
	State      string `json:"state"`
	Origin     string `json:"origin"`
	ClientName string `json:"client_name"`
	Phone      string `json:"phone"`
	Pickup     string `json:"pickup_address"`
	Passengers int    `json:"passengers"`
	QuoteID    string `json:"quote_id"`
	TotalMinor int64  `json:"total_minor"`
	Currency   string `json:"currency"`
}

func TestWebsiteRequestReachesTheOpenQueue(t *testing.T) {
	env, svc := siteEnvWithService(t)
	if status, body := postForm(t, env.server.URL, "/site/taylor/request", goodForm(svc.ID)); status != http.StatusOK {
		t.Fatalf("submit: %d %s", status, body)
	}

	var rows []openRow
	env.do("GET", "/v1/requests/open", env.tenantID, nil, http.StatusOK, &rows)
	if len(rows) != 1 {
		t.Fatalf("want the website request in the queue, got %+v", rows)
	}
	r := rows[0]
	if r.Origin != "website" || r.State != "AWAITING_PAYMENT" || r.ClientName != "Inês Carvalho" ||
		r.Pickup != "Lisbon Airport, Terminal 1" || r.Passengers != 2 ||
		r.QuoteID == "" || r.TotalMinor != 7500 || r.Currency != "EUR" {
		t.Fatalf("queue row: %+v", r)
	}

	// Staff send the payment link from the queue; the guest pays; the row leaves.
	var intent struct {
		ID string `json:"id"`
	}
	env.do("POST", "/v1/payments/links", env.tenantID, map[string]any{
		"quote_id": r.QuoteID, "mode": "FULL", "idempotency_key": "staff-link-" + r.QuoteID,
	}, http.StatusCreated, &intent)
	env.do("GET", "/v1/requests/open", env.tenantID, nil, http.StatusOK, &rows)
	if len(rows) != 1 {
		t.Fatalf("a sent link alone must keep the request open: %+v", rows)
	}
	env.do("POST", "/v1/payments/sandbox/"+intent.ID+"/capture", env.tenantID, nil, http.StatusOK, nil)
	env.do("GET", "/v1/requests/open", env.tenantID, nil, http.StatusOK, &rows)
	if len(rows) != 0 {
		t.Fatalf("paid request still open: %+v", rows)
	}
}

func TestOpenRequestsRejectsBadLimit(t *testing.T) {
	env := newEnv(t)
	env.do("GET", "/v1/requests/open?limit=abc", env.tenantID, nil, http.StatusUnprocessableEntity, nil)
	var rows []openRow
	env.do("GET", "/v1/requests/open", env.tenantID, nil, http.StatusOK, &rows)
	if rows == nil || len(rows) != 0 {
		t.Fatalf("empty queue should be [], got %#v", rows)
	}
}
