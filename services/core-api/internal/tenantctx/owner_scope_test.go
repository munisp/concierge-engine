package tenantctx

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
)

// QA BUG-03 / BUG-05: the client data export and the AI autonomy dial need the owner scope.
func TestOwnerOnlyRoutes(t *testing.T) {
	SetKeyAuthenticator(func(_ context.Context, header string) (string, []string, string, error) {
		switch header {
		case "Bearer cek_read":
			return "t-1", []string{"read"}, "", nil
		case "Bearer cek_write":
			return "t-1", []string{"write"}, "", nil
		case "Bearer cek_owner":
			return "t-1", []string{"write", "webhooks:manage"}, "", nil
		}
		return "", nil, "", errors.New("nope")
	})
	defer SetKeyAuthenticator(nil)
	h := Middleware(http.HandlerFunc(okHandler))
	for _, c := range []struct {
		key, method, path string
		want              int
	}{
		{"cek_read", http.MethodGet, "/v1/clients/c-1/export", http.StatusForbidden},
		{"cek_write", http.MethodGet, "/v1/clients/c-1/export", http.StatusForbidden},
		{"cek_owner", http.MethodGet, "/v1/clients/c-1/export", http.StatusOK},
		{"cek_write", http.MethodPut, "/v1/tenant/autonomy", http.StatusForbidden},
		{"cek_owner", http.MethodPut, "/v1/tenant/autonomy", http.StatusOK},
		{"cek_read", http.MethodGet, "/v1/clients/c-1/360", http.StatusOK},
		{"cek_write", http.MethodPut, "/v1/tenant", http.StatusOK}, // site settings stay open to writers
	} {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(c.method, c.path, nil)
		req.Header.Set("Authorization", "Bearer "+c.key)
		h.ServeHTTP(rec, req)
		if rec.Code != c.want {
			t.Errorf("%s %s %s: got %d, want %d", c.key, c.method, c.path, rec.Code, c.want)
		}
	}
}
