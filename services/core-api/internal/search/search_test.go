package search

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
)

type fakeTransport struct {
	reqs      []*http.Request
	bodies    []string
	resp      *http.Response
	err       error
}

func (f *fakeTransport) Do(req *http.Request) (*http.Response, error) {
	f.reqs = append(f.reqs, req)
	if req.Body != nil {
		b, _ := io.ReadAll(req.Body)
		f.bodies = append(f.bodies, string(b))
	} else {
		f.bodies = append(f.bodies, "")
	}
	if f.err != nil {
		return nil, f.err
	}
	return f.resp, nil
}

func jsonResp(status int, v any) *http.Response {
	b, _ := json.Marshal(v)
	return &http.Response{
		StatusCode: status,
		Body:       io.NopCloser(strings.NewReader(string(b))),
		Header:     http.Header{"Content-Type": []string{"application/json"}},
	}
}

func TestSearchNotConfigured(t *testing.T) {
	var c *Client
	_, err := c.Search(context.Background(), "t1", "q", "", 10)
	if !errors.Is(err, ErrNotConfigured) {
		 t.Fatalf("expected ErrNotConfigured, got %v", err)
	}
}

func TestSearchQueryDSLShape(t *testing.T) {
	ft := &fakeTransport{
		resp: jsonResp(200, map[string]any{
			"hits": map[string]any{
				"hits": []map[string]any{},
			},
		}),
	}
	c, _ := NewClient("http://localhost:9200", "test", ft)
	_, err := c.Search(context.Background(), "tenant-1", "hello", "client", 5)
	if err != nil {
		 t.Fatal(err)
	}
	if len(ft.bodies) != 1 {
		 t.Fatalf("expected 1 request, got %d", len(ft.bodies))
	}
	var q map[string]any
	if err := json.Unmarshal([]byte(ft.bodies[0]), &q); err != nil {
		 t.Fatal(err)
	}
	must := q["query"].(map[string]any)["bool"].(map[string]any)["must"].([]any)
	if len(must) != 3 {
		 t.Fatalf("expected 3 must clauses (tenant + type + query), got %d", len(must))
	}
	// Verify tenant filter
	term := must[0].(map[string]any)["term"].(map[string]any)
	if term["tenant_id"] != "tenant-1" {
		 t.Fatalf("tenant filter wrong: %v", term)
	}
	// Verify type filter
	term2 := must[1].(map[string]any)["term"].(map[string]any)
	if term2["type"] != "client" {
		 t.Fatalf("type filter wrong: %v", term2)
	}
}

func TestSearchTenantFilterEnforced(t *testing.T) {
	ft := &fakeTransport{
		resp: jsonResp(200, map[string]any{
			"hits": map[string]any{
				"hits": []map[string]any{
					{"_id": "b1", "_score": 1.0, "_source": map[string]any{"type": "booking", "fields": map[string]any{}}},
				},
			},
		}),
	}
	c, _ := NewClient("http://localhost:9200", "test", ft)
	res, err := c.Search(context.Background(), "tenant-a", "x", "", 10)
	if err != nil {
		 t.Fatal(err)
	}
	if len(res) != 1 {
		 t.Fatalf("expected 1 result, got %d", len(res))
	}
	// Ensure the request body contains the tenant term filter
	if !strings.Contains(ft.bodies[0], `"tenant_id":"tenant-a"`) {
		 t.Fatalf("tenant filter not in query: %s", ft.bodies[0])
	}
}

func TestEnsureIndexCreatesMapping(t *testing.T) {
	ft := &fakeTransport{
		resp: jsonResp(200, map[string]any{"acknowledged": true}),
	}
	c, _ := NewClient("http://localhost:9200", "test", ft)
	if err := c.EnsureIndex(context.Background()); err != nil {
		 t.Fatal(err)
	}
	if len(ft.reqs) != 1 {
		 t.Fatalf("expected 1 request, got %d", len(ft.reqs))
	}
	if !strings.Contains(ft.bodies[0], `"mappings"`) {
		 t.Fatalf("expected mapping in body: %s", ft.bodies[0])
	}
}

func TestBulkIndexSendsBulkFormat(t *testing.T) {
	ft := &fakeTransport{
		resp: jsonResp(200, map[string]any{"errors": false, "items": []any{}}),
	}
	c, _ := NewClient("http://localhost:9200", "test", ft)
	err := c.BulkIndex(context.Background(), []*Document{
		{ID: "d1", TenantID: "t1", Type: "client", Title: "Ada"},
	})
	if err != nil {
		 t.Fatal(err)
	}
	if len(ft.bodies) != 1 {
		 t.Fatalf("expected 1 request, got %d", len(ft.bodies))
	}
	// Bulk format: action line + source line
	lines := strings.Split(strings.TrimSpace(ft.bodies[0]), "\n")
	if len(lines) != 2 {
		 t.Fatalf("expected 2 lines in bulk body, got %d: %s", len(lines), ft.bodies[0])
	}
	if !strings.Contains(lines[0], `"index"`) {
		 t.Fatalf("expected index action: %s", lines[0])
	}
}
