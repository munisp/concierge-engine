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

func TestParseBusinessLinks(t *testing.T) {
	m := parseBusinessLinks(" biz-a=PT:k1 ;biz-b=NG:k2;bad;c=PT:;=PT:x")
	if len(m) != 2 || m["biz-a"] != (LiveryOSLink{"PT", "k1"}) || m["biz-b"] != (LiveryOSLink{"NG", "k2"}) {
		t.Fatalf("got %v", m)
	}
}
