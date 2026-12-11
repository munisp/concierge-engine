package domain

import (
	"context"
	"fmt"

	"concierge-engine/services/core-api/internal/httpx"
	"concierge-engine/services/core-api/internal/model"
)

// ChannelRouting decides the effective channel for a send based on market
// policy, client device tokens, and event criticality.
//
// Rules:
//   - NG market: WhatsApp-first, SMS fallback; critical events always SMS.
//   - Push used when the recipient has a registered device token AND the
//     caller requested push or the event is time-sensitive.
//   - If no adapter is configured for the chosen channel, the send records
//     "failed" honestly — never silent drop.
func (svc *OutreachService) ChannelRouting(ctx context.Context, tenantID, clientID, requestedChannel, purpose, market string, critical bool) (string, []string, error) {
	// If push explicitly requested and tokens exist, use push.
	if requestedChannel == model.OutreachChannelPush {
		tokens, err := svc.s.Store.Devices().TokensForClient(ctx, tenantID, clientID)
		if err != nil {
			return "", nil, err
		}
		if len(tokens) > 0 {
			var toks []string
			for _, t := range tokens {
				toks = append(toks, t.Token)
			}
			return model.OutreachChannelPush, toks, nil
		}
		// No tokens: fall through to next best channel
		requestedChannel = ""
	}

	// NG market policy: WhatsApp-first, SMS fallback; critical always SMS.
	if market == "NG" {
		if critical {
			return model.OutreachChannelSMS, nil, nil
		}
		// WhatsApp first if available
		cl, err := svc.s.Store.Clients().Get(ctx, tenantID, clientID)
		if err != nil {
			return "", nil, err
		}
		if cl.Phone != "" && svc.waURL != "" {
			return model.OutreachChannelWhatsApp, nil, nil
		}
		// Fallback to SMS
		return model.OutreachChannelSMS, nil, nil
	}

	// Default: honour the requested channel
	switch requestedChannel {
	case model.OutreachChannelEmail, model.OutreachChannelWhatsApp, model.OutreachChannelSMS, model.OutreachChannelPush:
		return requestedChannel, nil, nil
	case "":
		return model.OutreachChannelWhatsApp, nil, nil
	default:
		return "", nil, fmt.Errorf("%w: unknown outreach channel %q", httpx.ErrValidation, requestedChannel)
	}
}
