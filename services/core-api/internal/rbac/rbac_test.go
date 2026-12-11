package rbac

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestScopesForRole(t *testing.T) {
	cases := []struct {
		role   string
		scopes []string
	}{
		{"viewer", []string{"read"}},
		{"chauffeur", []string{"read"}},
		{"dispatcher", []string{"read", "write"}},
		{"concierge", []string{"read", "write"}},
		{"tenant-owner", []string{"read", "write", "webhooks:manage"}},
		{"unknown", nil},
	}
	for _, c := range cases {
		got := ScopesForRole(c.role)
		if len(got) != len(c.scopes) {
			t.Fatalf("role %q: got %v want %v", c.role, got, c.scopes)
		}
		for i := range got {
			if got[i] != c.scopes[i] {
				t.Fatalf("role %q: got %v want %v", c.role, got, c.scopes)
			}
		}
	}
}

func TestHasRole(t *testing.T) {
	if !HasRole([]string{"viewer", "dispatcher"}, "dispatcher") {
		t.Fatal("expected HasRole true")
	}
	if HasRole([]string{"viewer", "dispatcher"}, "tenant-owner") {
		t.Fatal("expected HasRole false")
	}
}

func TestRoleFromContext(t *testing.T) {
	ctx := WithRole(context.Background(), "concierge")
	if RoleFromContext(ctx) != "concierge" {
		t.Fatalf("role from context: got %q", RoleFromContext(ctx))
	}
	if RoleFromContext(context.Background()) != "" {
		t.Fatal("empty context should return empty role")
	}
}

func TestRequireRole(t *testing.T) {
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	})

	// Allowed role passes
	mw := RequireRole("dispatcher", "concierge")
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/v1/test", nil)
	req = req.WithContext(WithRole(req.Context(), "dispatcher"))
	mw(handler).ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("allowed role: got %d", rec.Code)
	}

	// Disallowed role is 403
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodGet, "/v1/test", nil)
	req = req.WithContext(WithRole(req.Context(), "viewer"))
	mw(handler).ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("disallowed role: got %d", rec.Code)
	}

	// No role in context falls through (internal / API-key path)
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodGet, "/v1/test", nil)
	mw(handler).ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("no role should fall through: got %d", rec.Code)
	}
}

func TestRequireAdmin(t *testing.T) {
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	})

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/v1/test", nil)
	req = req.WithContext(WithRole(req.Context(), "tenant-owner"))
	RequireAdmin(handler).ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("admin should pass: got %d", rec.Code)
	}

	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodGet, "/v1/test", nil)
	req = req.WithContext(WithRole(req.Context(), "dispatcher"))
	RequireAdmin(handler).ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("non-admin should be 403: got %d", rec.Code)
	}
}

func TestRequireWrite(t *testing.T) {
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	})

	for _, role := range []string{"dispatcher", "concierge", "tenant-owner"} {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, "/v1/test", nil)
		req = req.WithContext(WithRole(req.Context(), role))
		RequireWrite(handler).ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("role %q should pass write gate: got %d", role, rec.Code)
		}
	}

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/v1/test", nil)
	req = req.WithContext(WithRole(req.Context(), "viewer"))
	RequireWrite(handler).ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("viewer should be 403 on write gate: got %d", rec.Code)
	}
}
