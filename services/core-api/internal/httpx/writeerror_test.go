package httpx

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
)

// A 500 never carries the underlying error text (database or driver detail) to the caller.
func TestInternalErrorsHideTheirDetail(t *testing.T) {
	rec := httptest.NewRecorder()
	WriteError(rec, errors.New(`ERROR: value too long for type character(3) (SQLSTATE 22001)`))
	var env ErrorEnvelope
	_ = json.NewDecoder(rec.Body).Decode(&env)
	if rec.Code != http.StatusInternalServerError || env.Error.Code != "internal" || env.Error.Message != "internal error" {
		t.Fatalf("got %d %+v", rec.Code, env)
	}
	rec = httptest.NewRecorder()
	WriteError(rec, decodeError(errors.New("json: unknown field \"nme\"")))
	_ = json.NewDecoder(rec.Body).Decode(&env)
	if rec.Code != http.StatusBadRequest || env.Error.Message != `bad request: unknown field "nme"` {
		t.Fatalf("got %d %+v", rec.Code, env)
	}
}

// A database that is restarting answers 503 (retry), not 500.
func TestWriteErrorDatabaseDown(t *testing.T) {
	rec := httptest.NewRecorder()
	WriteError(rec, errors.New("failed to connect to `user=concierge database=concierge`: server error: FATAL: the database system is in recovery mode (SQLSTATE 57P03)"))
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("got %d", rec.Code)
	}
}
