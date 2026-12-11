package domain

import (
	"context"
	"encoding/json"
)

// deliverPush calls the push adapter /v1/send.
func (svc *OutreachService) deliverPush(ctx context.Context, tenantID string, tokens []string, in SendOutreachInput) (status, detail, externalRef string) {
	if svc.pushURL == "" {
		return "failed", "push adapter not configured (CE_PUSH_ADAPTER_URL)", ""
	}
	payload, _ := json.Marshal(map[string]any{
		"tenant_id": tenantID, "tokens": tokens,
		"body": in.Body, "client_id": in.ClientID,
	})
	return postToAdapter(ctx, svc.pushURL, payload)
}
