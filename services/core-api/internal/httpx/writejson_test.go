package httpx

import (
	"encoding/json"
	"math"
	"net/http"
	"net/http/httptest"
	"testing"
)

// A value JSON can't carry used to give a 200 with an empty body (the geo page's nearest partners, 2026-12-15).
func TestWriteJSONUnencodableIsAnHonest500(t *testing.T) {
	rec := httptest.NewRecorder()
	WriteJSON(rec, http.StatusOK, map[string]any{"km": math.Inf(1)})
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("status %d", rec.Code)
	}
	var env struct {
		Error struct{ Code string } `json:"error"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &env); err != nil || env.Error.Code != "internal" {
		t.Fatalf("body %q: %v", rec.Body.String(), err)
	}

	rec = httptest.NewRecorder()
	WriteJSON(rec, http.StatusCreated, map[string]any{"items": []string(nil)})
	if rec.Code != http.StatusCreated || rec.Body.String() != "{\"items\":[]}\n" {
		t.Fatalf("normal write: %d %q", rec.Code, rec.Body.String())
	}
}
