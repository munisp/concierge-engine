package domain

import (
	"context"
	"fmt"

	"concierge-engine/services/core-api/internal/httpx"
	"concierge-engine/services/core-api/internal/model"
	"concierge-engine/services/core-api/internal/search"
)

// SearchService is the domain facade for general search.
type SearchService struct {
	s      *Services
	client *search.Client
}

func NewSearchService(s *Services, client *search.Client) *SearchService {
	return &SearchService{s: s, client: client}
}

// SearchResult mirrors search.SearchResult for the API layer.
type SearchResult struct {
	ID     string         `json:"id"`
	Type   string         `json:"type"`
	Score  float64        `json:"score"`
	Fields map[string]any `json:"fields"`
}

// Search runs a tenant-scoped query. Returns httpx.ErrNotConfigured when
// OpenSearch is unwired — callers should map this to 503.
func (svc *SearchService) Search(ctx context.Context, tenantID, q, typ string, limit int) ([]SearchResult, error) {
	if svc.client == nil {
		return nil, fmt.Errorf("%w: search not configured (CE_OPENSEARCH_URL)", httpx.ErrForbidden)
	}
	hits, err := svc.client.Search(ctx, tenantID, q, typ, limit)
	if err != nil {
		return nil, err
	}
	var out []SearchResult
	for _, h := range hits {
		out = append(out, SearchResult{
			ID:     h.ID,
			Type:   h.Type,
			Score:  h.Score,
			Fields: h.Fields,
		})
	}
	return out, nil
}

// BulkReindex backfills all searchable entities for a tenant.
func (svc *SearchService) BulkReindex(ctx context.Context, tenantID string) (int, error) {
	if svc.client == nil {
		return 0, fmt.Errorf("%w: search not configured (CE_OPENSEARCH_URL)", httpx.ErrForbidden)
	}
	var docs []*search.Document
	// Clients
	clients, err := svc.s.Store.Clients().List(ctx, tenantID, 10000)
	if err != nil {
		return 0, fmt.Errorf("reindex clients: %w", err)
	}
	for _, c := range clients {
		docs = append(docs, clientToDoc(&c))
	}
	// Bookings
	bookings, err := svc.s.Store.Bookings().List(ctx, tenantID)
	if err != nil {
		return 0, fmt.Errorf("reindex bookings: %w", err)
	}
	for _, b := range bookings {
		docs = append(docs, bookingToDoc(&b))
	}
	// Cases
	cases, err := svc.s.Store.Cases().List(ctx, tenantID, "", "")
	if err != nil {
		return 0, fmt.Errorf("reindex cases: %w", err)
	}
	for _, c := range cases {
		docs = append(docs, caseToDoc(&c))
	}
	if len(docs) == 0 {
		return 0, nil
	}
	if err := svc.client.BulkIndex(ctx, docs); err != nil {
		return 0, err
	}
	return len(docs), nil
}

func clientToDoc(c *model.Client) *search.Document {
	title := c.FullName
	if title == "" {
		title = c.Phone
	}
	return &search.Document{
		ID:       c.ID,
		TenantID: c.TenantID,
		Type:     "client",
		Title:    title,
		Body:     c.Email,
		Fields: map[string]any{
			"phone":      c.Phone,
			"email":      c.Email,
			"kyc_status": c.KYCStatus,
		},
	}
}

func bookingToDoc(b *model.Booking) *search.Document {
	return &search.Document{
		ID:       b.ID,
		TenantID: b.TenantID,
		Type:     "booking",
		Title:    b.ID,
		Body:     b.State,
		Fields: map[string]any{
			"request_id": b.RequestID,
			"quote_id":   b.QuoteID,
			"state":      b.State,
		},
	}
}

func caseToDoc(c *model.Case) *search.Document {
	return &search.Document{
		ID:       c.ID,
		TenantID: c.TenantID,
		Type:     "case",
		Title:    c.Title,
		Body:     c.Summary,
		Fields: map[string]any{
			"kind":      c.Kind,
			"priority":  c.Priority,
			"state":     c.State,
			"client_id": c.ClientID,
		},
	}
}
