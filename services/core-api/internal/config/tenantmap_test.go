package config

import "testing"

func TestParseTenantMap(t *testing.T) {
	m := parseTenantMap(" lagos_vip:8c7f , lisboa_prime:1449 ,bad, :x,y: ")
	if len(m) != 2 || m["lagos_vip"] != "8c7f" || m["lisboa_prime"] != "1449" {
		t.Fatalf("got %v", m)
	}
	if len(parseTenantMap("")) != 0 {
		t.Fatal("empty must be empty")
	}
}
