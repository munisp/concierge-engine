package tenantctx

// Test round 3, D9: when the API-key lookup cannot reach the database the
// caller gets 503 + Retry-After, not 401/403 ("your key is wrong").

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"concierge-engine/services/core-api/internal/httpx"
)

func TestKeyLookupOutageIs503(t *testing.T) {
	SetKeyAuthenticator(func(_ context.Context, header string) (string, []string, string, error) {
		if header == "Bearer cek_down" {
			return "", nil, "", fmt.Errorf("%w: api key lookup: connection refused", httpx.ErrUnavailable)
		}
		return "", nil, "", httpx.ErrForbidden
	})
	defer SetKeyAuthenticator(nil)
	h := Middleware(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(200) }))
	for _, gateway := range []bool{false, true} {
		SetGatewayHeader("")
		if gateway {
			SetGatewayHeader("X-CE-Gateway")
		}
		for header, want := range map[string]int{"Bearer cek_down": 503, "Bearer cek_wrongwrong": map[bool]int{false: 403, true: 401}[gateway]} {
			req := httptest.NewRequest("GET", "/v1/partner/rides", nil)
			req.Header.Set("Authorization", header)
			if gateway {
				req.Header.Set("X-CE-Gateway", "1")
			}
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, req)
			if rec.Code != want {
				t.Fatalf("gateway=%v %s: got %d want %d", gateway, header, rec.Code, want)
			}
			if want == 503 && rec.Header().Get("Retry-After") == "" {
				t.Fatal("503 should carry Retry-After")
			}
		}
	}
	SetGatewayHeader("")
}
