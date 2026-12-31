// Package httpx: JSON helpers and the platform error envelope.
package httpx

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"reflect"
	"strings"
)

type ErrorEnvelope struct {
	Error struct {
		Code    string `json:"code"`
		Message string `json:"message"`
	} `json:"error"`
}

var (
	ErrNotFound   = errors.New("not found")
	ErrConflict   = errors.New("conflict")
	ErrValidation = errors.New("validation")
	ErrForbidden  = errors.New("forbidden")
	// ErrBadRequest: the request body could not be read as the JSON the
	// endpoint expects (malformed, empty, wrong type, unknown field).
	ErrBadRequest = errors.New("bad request")
	// ErrUnavailable: a dependency the request needs (the database) did
	// not answer. 503 + Retry-After, so callers retry instead of treating
	// a short outage as "your key is wrong" (test round 3, D9).
	ErrUnavailable = errors.New("unavailable")
)

func WriteJSON(w http.ResponseWriter, status int, v any) {
	// Empty lists go out as [], not null, at any depth: the Postgres store
	// returns nil slices when nothing matches and the console calls .map()
	// and .length on them.
	v = emptyLists(v)
	// Encode before the status goes out: a value JSON can't carry (NaN, +Inf) used to leave a 200 with an empty
	// body, which clients failed to parse. Now it is an honest 500, logged.
	body, err := json.Marshal(v)
	if err != nil {
		log.Printf("httpx: response not encodable: %v", err)
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = w.Write([]byte(`{"error":{"code":"internal","message":"response could not be encoded"}}` + "\n"))
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_, _ = w.Write(append(body, '\n'))
}

func WriteError(w http.ResponseWriter, err error) {
	var env ErrorEnvelope
	status := http.StatusInternalServerError
	code := "internal"
	switch {
	case errors.Is(err, ErrNotFound):
		status, code = http.StatusNotFound, "not_found"
	case errors.Is(err, ErrConflict):
		status, code = http.StatusConflict, "conflict"
	case errors.Is(err, ErrValidation):
		status, code = http.StatusUnprocessableEntity, "validation"
	case errors.Is(err, ErrForbidden):
		status, code = http.StatusForbidden, "forbidden"
	case errors.Is(err, ErrBadRequest):
		status, code = http.StatusBadRequest, "bad_request"
	case errors.Is(err, ErrUnavailable) || dbDown(err):
		status, code = http.StatusServiceUnavailable, "unavailable"
		w.Header().Set("Retry-After", "2")
	}
	env.Error.Code = code
	env.Error.Message = err.Error()
	if status == http.StatusInternalServerError {
		// Never hand database or driver text to the caller; it stays in the log.
		log.Printf("internal error: %v", err)
		env.Error.Message = "internal error"
	}
	if status == http.StatusServiceUnavailable {
		log.Printf("unavailable: %v", err)
		env.Error.Message = "temporarily unavailable, try again shortly"
	}
	WriteJSON(w, status, env)
}

// dbDown: the database is restarting or unreachable (it went down when the host disk filled, 2026-12-31).
// That is a short outage to retry, not a fault in the request, so it answers 503 rather than 500.
func dbDown(err error) bool {
	m := err.Error()
	return strings.Contains(m, "failed to connect to") || strings.Contains(m, "SQLSTATE 57P03") ||
		strings.Contains(m, "the database system is starting up") || strings.Contains(m, "the database system is shutting down")
}

func Decode(r *http.Request, v any) error {
	defer r.Body.Close()
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	return decodeError(dec.Decode(v))
}

// decodeError turns a JSON decoding failure into ErrBadRequest with a message
// a caller can act on, so a bad body is a 400 and never a 500.
func decodeError(err error) error {
	if err == nil {
		return nil
	}
	var syn *json.SyntaxError
	var typ *json.UnmarshalTypeError
	switch {
	case errors.Is(err, io.EOF):
		return fmt.Errorf("%w: request body is empty", ErrBadRequest)
	case errors.Is(err, io.ErrUnexpectedEOF), errors.As(err, &syn):
		return fmt.Errorf("%w: request body is not valid JSON", ErrBadRequest)
	case errors.As(err, &typ):
		if typ.Field != "" {
			return fmt.Errorf("%w: field %q must be a %s", ErrBadRequest, typ.Field, typ.Type.String())
		}
		return fmt.Errorf("%w: request body has the wrong shape", ErrBadRequest)
	case strings.HasPrefix(err.Error(), "json: unknown field "):
		return fmt.Errorf("%w: %s", ErrBadRequest, strings.TrimPrefix(err.Error(), "json: "))
	}
	return fmt.Errorf("%w: request body could not be read", ErrBadRequest)
}

// emptyLists returns v with every nil slice (other than []byte, which JSON
// writes as a string) replaced by an empty one, in nested structs, pointers,
// maps and interfaces too. v itself is not changed: it works on a copy.
func emptyLists(v any) any {
	if v == nil {
		return nil
	}
	out := fixValue(reflect.ValueOf(v), 0)
	if !out.IsValid() {
		return v
	}
	return out.Interface()
}

func fixValue(v reflect.Value, depth int) reflect.Value {
	if depth > 24 || !v.IsValid() {
		return v
	}
	switch v.Kind() {
	case reflect.Slice:
		if v.Type().Elem().Kind() == reflect.Uint8 {
			return v
		}
		if v.IsNil() {
			return reflect.MakeSlice(v.Type(), 0, 0)
		}
		c := reflect.MakeSlice(v.Type(), v.Len(), v.Len())
		for i := 0; i < v.Len(); i++ {
			c.Index(i).Set(fixValue(v.Index(i), depth+1))
		}
		return c
	case reflect.Ptr:
		if v.IsNil() {
			return v
		}
		c := reflect.New(v.Type().Elem())
		c.Elem().Set(fixValue(v.Elem(), depth+1))
		return c
	case reflect.Interface:
		if v.IsNil() {
			return v
		}
		c := reflect.New(v.Type()).Elem()
		c.Set(fixValue(v.Elem(), depth+1))
		return c
	case reflect.Map:
		if v.IsNil() {
			return v
		}
		c := reflect.MakeMapWithSize(v.Type(), v.Len())
		it := v.MapRange()
		for it.Next() {
			c.SetMapIndex(it.Key(), fixValue(it.Value(), depth+1))
		}
		return c
	case reflect.Struct:
		c := reflect.New(v.Type()).Elem()
		c.Set(v)
		for i := 0; i < c.NumField(); i++ {
			if f := c.Field(i); f.CanSet() {
				f.Set(fixValue(f, depth+1))
			}
		}
		return c
	}
	return v
}
