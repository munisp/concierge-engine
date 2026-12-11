// Package search provides an OpenSearch-backed general search capability.
// Honest degrade: when unconfigured every call returns ErrNotConfigured.
package search

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// ErrNotConfiguration is returned when the search client is used without
// the wiring it needs. We refuse rather than pretend results exist.
var ErrNotConfigured = errors.New("search: not configured")

// HTTPClient is the injectable transport.
type HTTPClient interface {
	Do(req *http.Request) (*http.Response, error)
}

// Client is a thin OpenSearch client.
type Client struct {
	baseURL string
	index   string
	http    HTTPClient
	timeout time.Duration
}

// NewClient validates configuration up front.
func NewClient(baseURL, index string, hc HTTPClient) (*Client, error) {
	if baseURL == "" {
		return nil, fmt.Errorf("%w: base URL required", ErrNotConfigured)
	}
	if index == "" {
		index = "concierge"
	}
	if hc == nil {
		hc = http.DefaultClient
	}
	return &Client{
		baseURL: strings.TrimRight(baseURL, "/"),
		index:   index,
		http:    hc,
		timeout: 10 * time.Second,
	}, nil
}

// Document is one searchable entity.
type Document struct {
	ID       string         `json:"id"`
	TenantID string         `json:"tenant_id"`
	Type     string         `json:"type"`     // booking | client | case
	Title    string         `json:"title"`    // searchable primary text
	Body     string         `json:"body"`     // searchable secondary text
	Fields   map[string]any `json:"fields"`   // typed facets
}

// SearchResult is one hit.
type SearchResult struct {
	ID       string         `json:"id"`
	Type     string         `json:"type"`
	Score    float64        `json:"score"`
	Fields   map[string]any `json:"fields"`
}

// Index sends one document to OpenSearch.
func (c *Client) Index(ctx context.Context, doc *Document) error {
	if c == nil {
		return ErrNotConfigured
	}
	url := fmt.Sprintf("%s/%s/_doc/%s", c.baseURL, c.index, doc.ID)
	body, _ := json.Marshal(doc)
	return c.do(ctx, http.MethodPut, url, body, nil)
}

// BulkIndex indexes many documents in one _bulk call.
func (c *Client) BulkIndex(ctx context.Context, docs []*Document) error {
	if c == nil {
		return ErrNotConfigured
	}
	var buf bytes.Buffer
	for _, d := range docs {
		meta := fmt.Sprintf(`{"index":{"_index":"%s","_id":"%s"}}%s`, c.index, d.ID, "\n")
		buf.WriteString(meta)
		b, _ := json.Marshal(d)
		buf.Write(b)
		buf.WriteByte('\n')
	}
	url := fmt.Sprintf("%s/_bulk", c.baseURL)
	return c.do(ctx, http.MethodPost, url, buf.Bytes(), nil)
}

// Search runs a tenant-scoped query.
func (c *Client) Search(ctx context.Context, tenantID, q, typ string, limit int) ([]SearchResult, error) {
	if c == nil {
		return nil, ErrNotConfigured
	}
	if limit <= 0 || limit > 100 {
		limit = 20
	}
	must := []map[string]any{
		{"term": map[string]any{"tenant_id": tenantID}},
	}
	if typ != "" {
		must = append(must, map[string]any{"term": map[string]any{"type": typ}})
	}
	if q != "" {
		must = append(must, map[string]any{
			"multi_match": map[string]any{
				"query":  q,
				"fields": []string{"title^2", "body"},
			},
		})
	}
	query := map[string]any{
		"query": map[string]any{
			"bool": map[string]any{"must": must},
		},
		"size": limit,
	}
	body, _ := json.Marshal(query)
	url := fmt.Sprintf("%s/%s/_search", c.baseURL, c.index)
	var resp searchResponse
	if err := c.do(ctx, http.MethodPost, url, body, &resp); err != nil {
		return nil, err
	}
	var out []SearchResult
	for _, h := range resp.Hits.Hits {
		out = append(out, SearchResult{
			ID:     h.ID,
			Type:   h.Source.Type,
			Score:  h.Score,
			Fields: h.Source.Fields,
		})
	}
	return out, nil
}

// EnsureIndex creates the index with mappings if absent.
func (c *Client) EnsureIndex(ctx context.Context) error {
	if c == nil {
		return ErrNotConfigured
	}
	mapping := map[string]any{
		"mappings": map[string]any{
			"properties": map[string]any{
				"id":        map[string]any{"type": "keyword"},
				"tenant_id": map[string]any{"type": "keyword"},
				"type":      map[string]any{"type": "keyword"},
				"title":     map[string]any{"type": "text"},
				"body":      map[string]any{"type": "text"},
				"fields":    map[string]any{"type": "object"},
			},
		},
	}
	body, _ := json.Marshal(mapping)
	url := fmt.Sprintf("%s/%s", c.baseURL, c.index)
	return c.do(ctx, http.MethodPut, url, body, nil)
}

type searchResponse struct {
	Hits struct {
		Hits []struct {
			ID     string  `json:"_id"`
			Score  float64 `json:"_score"`
			Source struct {
				Type   string         `json:"type"`
				Fields map[string]any `json:"fields"`
			} `json:"_source"`
		} `json:"hits"`
	} `json:"hits"`
}

func (c *Client) do(ctx context.Context, method, url string, body []byte, out any) error {
	ctx, cancel := context.WithTimeout(ctx, c.timeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, method, url, bytes.NewReader(body))
	if err != nil {
		return fmt.Errorf("search: build request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.http.Do(req)
	if err != nil {
		return fmt.Errorf("search: transport: %w", err)
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return fmt.Errorf("search: read response: %w", err)
	}
	if resp.StatusCode >= 400 {
		return fmt.Errorf("search: %s returned %d: %s", url, resp.StatusCode, truncate(string(data), 200))
	}
	if out != nil && len(data) > 0 {
		if err := json.Unmarshal(data, out); err != nil {
			return fmt.Errorf("search: decode: %w", err)
		}
	}
	return nil
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "…"
}
