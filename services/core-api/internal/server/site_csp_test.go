package server_test

import (
	"crypto/sha256"
	"encoding/base64"
	"io"
	"net/http"
	"strings"
	"testing"
)

// The site's scroll-reveal script must be allowed by the CSP hash, or the
// browser blocks it and every [data-reveal] section stays invisible.
func TestSiteInlineScriptAllowedByCSP(t *testing.T) {
	env := newEnv(t)
	seedLisbonTenant(t, env)
	resp, err := http.Get(env.server.URL + "/site/taylor/")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	buf := new(strings.Builder)
	if _, err := io.Copy(buf, resp.Body); err != nil {
		t.Fatal(err)
	}
	body := buf.String()
	csp := resp.Header.Get("Content-Security-Policy")
	found := 0
	for rest := body; ; {
		i := strings.Index(rest, "<script>")
		if i < 0 {
			break
		}
		rest = rest[i+len("<script>"):]
		j := strings.Index(rest, "</script>")
		if j < 0 {
			t.Fatal("unterminated script")
		}
		sum := sha256.Sum256([]byte(rest[:j]))
		h := "'sha256-" + base64.StdEncoding.EncodeToString(sum[:]) + "'"
		if !strings.Contains(csp, h) {
			t.Fatalf("inline script not allowed by CSP %q (hash %s)", csp, h)
		}
		found++
	}
	if found == 0 {
		t.Fatal("expected the reveal script on the landing page")
	}
}
