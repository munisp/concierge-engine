package domain

// Reasons on price changes (DDPortugal FIN-09, 2026-12-21). Every change to a price or a refund is written to
// the audit log as "price.<kind>" with who, before, after and the reason. The business can make the reason
// compulsory (pricing_rules.require_change_reason).

import (
	"context"
	"strings"

	"concierge-engine/services/core-api/internal/httpx"
	"concierge-engine/services/core-api/internal/model"
)

const maxReasonLen = 500

// CheckChangeReason refuses a change without a reason when the business requires one.
func (s *Services) CheckChangeReason(ctx context.Context, tenantID, reason string) error {
	if len(reason) > maxReasonLen {
		return httpx.ErrValidation
	}
	if strings.TrimSpace(reason) != "" {
		return nil
	}
	if t, err := s.Store.Tenants().Get(ctx, tenantID); err == nil && t.PricingRules.RequireChangeReason {
		return httpx.ErrValidation
	}
	return nil
}

// LogPriceChange records one change; kind e.g. catalog_price, rate_card, rate_card_removed, pricing_rules, refund.
func (s *Services) LogPriceChange(ctx context.Context, tenantID, actor, kind, resource, resourceID, reason string, before, after any) {
	s.Audit.Log(ctx, tenantID, actor, "price."+kind, resource, resourceID,
		map[string]any{"before": before, "after": after, "reason": strings.TrimSpace(reason)})
	s.Events.Emit(ctx, tenantID, resource, resourceID, "price.changed",
		map[string]any{"kind": kind, "actor": actor, "reason": strings.TrimSpace(reason)})
}

// PriceChanges: the recent price changes and refunds, newest first.
func (s *Services) PriceChanges(ctx context.Context, tenantID string) ([]model.AuditEntry, error) {
	all, err := s.Store.Audit().List(ctx, tenantID, 500)
	if err != nil {
		return nil, err
	}
	out := []model.AuditEntry{}
	for _, e := range all {
		if strings.HasPrefix(e.Action, "price.") {
			out = append(out, e)
		}
	}
	return out, nil
}
