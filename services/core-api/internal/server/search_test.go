package server_test

import (
	"net/http"
	"testing"
)

func TestSearchUnconfiguredIs503(t *testing.T) {
	env := newEnv(t)
	env.do("GET", "/api/search?q=hello", env.tenantID, nil, http.StatusServiceUnavailable, nil)
}

func TestSearchReindexUnconfiguredIs503(t *testing.T) {
	env := newEnv(t)
	env.do("POST", "/api/search/reindex", env.tenantID, nil, http.StatusServiceUnavailable, nil)
}
