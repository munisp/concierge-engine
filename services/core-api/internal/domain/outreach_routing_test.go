package domain

import (
	"context"
	"testing"

	"concierge-engine/services/core-api/internal/model"
)

func TestChannelRoutingNGWhatsAppFirst(t *testing.T) {
	s := testServices(t, Deps{WhatsAppURL: "http://wa.example.com"})
	ctx := context.Background()
	tenantID := seedTenant(t, s)
	clientID := outreachClient(t, s, tenantID, "+2348000000000", false)

	ch, _, err := s.Outreach.ChannelRouting(ctx, tenantID, clientID, "", model.OutreachService, "NG", false)
	if err != nil {
		t.Fatal(err)
	}
	if ch != model.OutreachChannelWhatsApp {
		t.Fatalf("NG non-critical must prefer WhatsApp, got %s", ch)
	}
}

func TestChannelRoutingNGCriticalAlwaysSMS(t *testing.T) {
	s := testServices(t, Deps{WhatsAppURL: "http://wa.example.com"})
	ctx := context.Background()
	tenantID := seedTenant(t, s)
	clientID := outreachClient(t, s, tenantID, "+2348000000001", false)

	ch, _, err := s.Outreach.ChannelRouting(ctx, tenantID, clientID, "", model.OutreachService, "NG", true)
	if err != nil {
		t.Fatal(err)
	}
	if ch != model.OutreachChannelSMS {
		t.Fatalf("NG critical must always SMS, got %s", ch)
	}
}

func TestChannelRoutingPushWhenTokenExists(t *testing.T) {
	s := testServices(t, Deps{})
	ctx := context.Background()
	tenantID := seedTenant(t, s)
	clientID := outreachClient(t, s, tenantID, "+971500000302", false)

	_, err := s.Devices.RegisterToken(ctx, tenantID, clientID, "push-tok-1", "ios")
	if err != nil {
		t.Fatal(err)
	}

	ch, toks, err := s.Outreach.ChannelRouting(ctx, tenantID, clientID, model.OutreachChannelPush, model.OutreachService, "PT", false)
	if err != nil {
		t.Fatal(err)
	}
	if ch != model.OutreachChannelPush {
		t.Fatalf("expected push, got %s", ch)
	}
	if len(toks) != 1 || toks[0] != "push-tok-1" {
		t.Fatalf("expected push tokens, got %v", toks)
	}
}

func TestChannelRoutingPushFallsBackWhenNoTokens(t *testing.T) {
	s := testServices(t, Deps{})
	ctx := context.Background()
	tenantID := seedTenant(t, s)
	clientID := outreachClient(t, s, tenantID, "+971500000303", false)

	ch, toks, err := s.Outreach.ChannelRouting(ctx, tenantID, clientID, model.OutreachChannelPush, model.OutreachService, "PT", false)
	if err != nil {
		t.Fatal(err)
	}
	// When no tokens and push requested, falls through to default (whatsapp)
	if ch != model.OutreachChannelWhatsApp {
		t.Fatalf("expected whatsapp fallback, got %s", ch)
	}
	if len(toks) != 0 {
		t.Fatalf("expected no tokens, got %v", toks)
	}
}
