package domain

import (
	"context"
	"testing"
)

// A guest e-mail typed on a staff booking is kept for a client found by phone who has none, never replaces one on
// file, and public forms (strict name) never write it.
func TestResolveKeepsGuestEmail(t *testing.T) {
	s := testServices(t, Deps{})
	ctx := context.Background()
	tenantID := seedTenant(t, s)
	r, err := s.Clients.ResolveV2(ctx, tenantID, ResolveInput{Phone: "+351910000001", Name: "Ana Kit"})
	if err != nil || r.Client.Email != "" {
		t.Fatalf("seed: %v %+v", err, r)
	}
	if _, err := s.Clients.ResolveV2(ctx, tenantID, ResolveInput{Phone: "+351910000001", Name: "Ana Kit", Email: "not-an-email"}); err != nil {
		t.Fatal(err)
	}
	if c, _ := s.Clients.Get(ctx, tenantID, r.Client.ID); c.Email != "" {
		t.Fatalf("bad address kept: %q", c.Email)
	}
	if _, err := s.Clients.ResolveV2(ctx, tenantID, ResolveInput{Phone: "+351910000001", Name: "Ana Kit", Email: "ana@kit.example", StrictName: true}); err != nil {
		t.Fatal(err)
	}
	if c, _ := s.Clients.Get(ctx, tenantID, r.Client.ID); c.Email != "" {
		t.Fatalf("public form wrote the e-mail: %q", c.Email)
	}
	if _, err := s.Clients.ResolveV2(ctx, tenantID, ResolveInput{Phone: "+351910000001", Name: "Ana Kit", Email: "ana@kit.example"}); err != nil {
		t.Fatal(err)
	}
	if c, _ := s.Clients.Get(ctx, tenantID, r.Client.ID); c.Email != "ana@kit.example" {
		t.Fatalf("e-mail not kept: %q", c.Email)
	}
	if _, err := s.Clients.ResolveV2(ctx, tenantID, ResolveInput{Phone: "+351910000001", Name: "Ana Kit", Email: "other@kit.example"}); err != nil {
		t.Fatal(err)
	}
	if c, _ := s.Clients.Get(ctx, tenantID, r.Client.ID); c.Email != "ana@kit.example" {
		t.Fatalf("e-mail on file replaced: %q", c.Email)
	}
}
