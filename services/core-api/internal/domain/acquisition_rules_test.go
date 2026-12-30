package domain

// DDPortugal §10.1 (2026-12-30): only platform-generated demand carries the acquisition fee.

import (
	"context"
	"testing"
	"time"

	"concierge-engine/services/core-api/internal/model"
)

func TestAcquisitionFeeOnlyOnPlatformDemand(t *testing.T) {
	s := testServices(t, Deps{})
	ctx := context.Background()
	tenantID := seedTenant(t, s)
	track := func(client, channel, campaign string) {
		s.TrackInherited(ctx, &model.AttributionEvent{TenantID: tenantID, ClientID: client, Kind: "page_view", Channel: channel, Campaign: campaign})
	}

	// A client who first wrote on WhatsApp and was later sent a campaign is the business's own client.
	own := outreachClient(t, s, tenantID, "+351910000001", true)
	track(own, "whatsapp", "")
	track(own, "outreach", "winter-offer")
	captureAcq(t, s, tenantID, own, "rule-own", 100000)
	if fees, _ := acqFees(t, s, tenantID); fees != 0 {
		t.Fatalf("own WhatsApp client charged a fee: %d", fees)
	}

	// An imported client arriving through SEO is still an existing client.
	imp := outreachClient(t, s, tenantID, "+351910000002", false)
	c, _ := s.Store.Clients().Get(ctx, tenantID, imp)
	c.Consent = map[string]any{"imported": true}
	if err := s.Store.Clients().Upsert(ctx, c); err != nil {
		t.Fatal(err)
	}
	track(imp, "seo", "")
	captureAcq(t, s, tenantID, imp, "rule-imported", 100000)
	if fees, _ := acqFees(t, s, tenantID); fees != 0 {
		t.Fatalf("imported client charged a fee: %d", fees)
	}

	// A client on file before the go-live date is an existing client.
	tenant, _ := s.Store.Tenants().Get(ctx, tenantID)
	tenant.AcquisitionConfig.LiveFrom = s.Now().Add(48 * time.Hour).Format("2006-01-02")
	if _, err := s.Tenants.UpdateConfig(ctx, tenant); err != nil {
		t.Fatal(err)
	}
	early := outreachClient(t, s, tenantID, "+351910000003", false)
	track(early, "ads", "")
	captureAcq(t, s, tenantID, early, "rule-early", 100000)
	if fees, _ := acqFees(t, s, tenantID); fees != 0 {
		t.Fatalf("client on file before go-live charged a fee: %d", fees)
	}
	tenant.AcquisitionConfig.LiveFrom = ""
	_, _ = s.Tenants.UpdateConfig(ctx, tenant)

	// A hotel the business already works with: no fee. The same booking from a partner the platform
	// introduced: fee.
	sr := &model.ServiceRequest{ClientID: own, SourcePartnerID: "hotel-1", SourceKind: "hotel"}
	cfg := model.AcquisitionConfig{Channels: defaultAcquisitionChannels()}
	fresh := outreachClient(t, s, tenantID, "+351910000004", false)
	sr.ClientID = fresh
	if _, _, why := s.acquisitionDecision(ctx, tenantID, sr, cfg); why != "existing partner relationship" {
		t.Fatalf("existing partner: want no fee, got reason %q", why)
	}
	cfg.IntroducedPartnerIDs = []string{"hotel-1"}
	if acq, _, why := s.acquisitionDecision(ctx, tenantID, sr, cfg); why != "" || acq != "partner" {
		t.Fatalf("introduced partner: want fee on channel partner, got %q / %q", acq, why)
	}

	// A genuinely new client from an ad still pays, as before.
	newc := outreachClient(t, s, tenantID, "+351910000005", false)
	track(newc, "ads", "")
	captureAcq(t, s, tenantID, newc, "rule-new", 100000)
	if fees, _ := acqFees(t, s, tenantID); fees != 10000 {
		t.Fatalf("new ad client: want 10000, got %d", fees)
	}
}
