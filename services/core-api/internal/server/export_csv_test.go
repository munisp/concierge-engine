package server_test

// DDPortugal CRM-05: lists export as CSV; formula-looking cells are defused, phone numbers kept.

import (
	"encoding/csv"
	"net/http"
	"strings"
	"testing"

	"concierge-engine/services/core-api/internal/domain"
)

func TestExportCSV(t *testing.T) {
	env := newEnv(t)
	var rr domain.ResolveResult
	env.do("POST", "/v1/clients/resolve", env.tenantID, map[string]any{"phone": "+351912223333", "name": "=HYPERLINK(\"x\")"},
		http.StatusOK, &rr)
	env.do("POST", "/v1/clients/resolve", env.tenantID, map[string]any{"phone": "+351914445555", "name": "João Sebastião"},
		http.StatusOK, &rr)

	get := func(path string) (*http.Response, string) {
		req, _ := http.NewRequest("GET", env.server.URL+path, nil)
		req.Header.Set("X-Tenant-ID", env.tenantID)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		return resp, readAll(t, resp)
	}
	resp, body := get("/v1/export/clients")
	if resp.StatusCode != 200 || !strings.HasPrefix(resp.Header.Get("Content-Type"), "text/csv") {
		t.Fatalf("status %d type %s", resp.StatusCode, resp.Header.Get("Content-Type"))
	}
	recs, err := csv.NewReader(strings.NewReader(strings.TrimPrefix(body, "\ufeff"))).ReadAll()
	if err != nil || len(recs) != 3 || recs[0][0] != "id" {
		t.Fatalf("csv: %v %v", recs, err)
	}
	if !strings.Contains(body, "'=HYPERLINK") || !strings.Contains(body, "+351914445555") ||
		!strings.Contains(body, "João Sebastião") || strings.Contains(body, "'+351") {
		t.Fatalf("cells: %s", body)
	}
	for _, l := range []string{"bookings", "leads", "partners", "cancellations"} {
		if resp, _ := get("/v1/export/" + l); resp.StatusCode != 200 {
			t.Fatalf("%s: %d", l, resp.StatusCode)
		}
	}
	if resp, _ := get("/v1/export/nothing"); resp.StatusCode != 404 {
		t.Fatalf("unknown list: %d", resp.StatusCode)
	}
}
