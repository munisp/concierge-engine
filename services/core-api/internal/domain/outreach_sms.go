package domain

import (
	"context"
	"encoding/json"
)

// deliverSMS calls the SMS adapter /v1/send.
func (svc *OutreachService) deliverSMS(ctx context.Context, tenantID, phone string, in SendOutreachInput) (status, detail, externalRef string) {
	if svc.smsURL == "" {
		return "failed", "SMS adapter not configured (CE_SMS_ADAPTER_URL)", ""
	}
	payload, _ := json.Marshal(map[string]any{
		"tenant_id": tenantID, "to": phone,
		"body": in.Body, "client_id": in.ClientID,
	})
	return postToAdapter(ctx, svc.smsURL, payload)
}
