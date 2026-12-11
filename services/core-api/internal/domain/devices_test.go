package domain

import (
	"context"
	"testing"
)

func TestDeviceRegistryIdempotentUpsert(t *testing.T) {
	s := testServices(t, Deps{})
	ctx := context.Background()
	tenantID := seedTenant(t, s)
	clientID := outreachClient(t, s, tenantID, "+971500000300", false)

	d1, err := s.Devices.RegisterToken(ctx, tenantID, clientID, "tok-abc", "ios")
	if err != nil {
		t.Fatal(err)
	}
	if d1.Token != "tok-abc" || d1.Platform != "ios" {
		t.Fatalf("bad device token: %+v", d1)
	}

	// Upsert same token: same record, updated platform
	d2, err := s.Devices.RegisterToken(ctx, tenantID, clientID, "tok-abc", "android")
	if err != nil {
		t.Fatal(err)
	}
	if d2.ID != d1.ID {
		t.Fatalf("upsert must reuse id, got %s vs %s", d2.ID, d1.ID)
	}
	if d2.Platform != "android" {
		t.Fatalf("upsert must update platform: %s", d2.Platform)
	}

	list, err := s.Devices.TokensForClient(ctx, tenantID, clientID)
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 1 {
		t.Fatalf("expected 1 token, got %d", len(list))
	}
}

func TestDeviceRegistryDelete(t *testing.T) {
	s := testServices(t, Deps{})
	ctx := context.Background()
	tenantID := seedTenant(t, s)
	clientID := outreachClient(t, s, tenantID, "+971500000301", false)

	d, _ := s.Devices.RegisterToken(ctx, tenantID, clientID, "tok-del", "web")
	if err := s.Devices.DeleteToken(ctx, tenantID, d.ID); err != nil {
		t.Fatal(err)
	}
	list, err := s.Devices.TokensForClient(ctx, tenantID, clientID)
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 0 {
		t.Fatalf("expected 0 tokens after delete, got %d", len(list))
	}
}
