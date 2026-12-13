package oidc

import (
	"reflect"
	"testing"
)

func TestExtractRolesDropsKeycloakDefaults(t *testing.T) {
	got := extractRoles("", []string{"default-roles-concierge", "offline_access", "dispatcher", "uma_authorization"})
	if want := []string{"dispatcher"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v want %v", got, want)
	}
	if got := extractRoles("", []string{"default-roles-concierge", "offline_access"}); len(got) != 0 {
		t.Fatalf("Keycloak's own roles must not count: %v", got)
	}
	if got := extractRoles("viewer", []string{"tenant-owner"}); !reflect.DeepEqual(got, []string{"viewer"}) {
		t.Fatalf("an explicit role claim wins: %v", got)
	}
}
