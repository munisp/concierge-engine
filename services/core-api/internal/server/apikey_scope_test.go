package server

import "testing"

// Manual bug #1 (2026-12-31): a key may carry only scopes its creator holds.
func TestCallerHolds(t *testing.T) {
	dispatcher := []string{"read", "write"}
	owner := []string{"read", "write", "webhooks:manage"}
	cases := []struct {
		caller []string
		scope  string
		want   bool
	}{
		{dispatcher, "read", true},
		{dispatcher, "write", true},
		{dispatcher, "webhooks:manage", false},
		{dispatcher, "partner", true},
		{owner, "webhooks:manage", true},
		{[]string{"read"}, "write", false},
		{[]string{"read", "finance"}, "partner", false},
	}
	for _, c := range cases {
		if got := callerHolds(c.caller, c.scope); got != c.want {
			t.Errorf("%v %s: got %v want %v", c.caller, c.scope, got, c.want)
		}
	}
}
