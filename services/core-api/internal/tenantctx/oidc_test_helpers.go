package tenantctx

import (
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

var testKey *rsa.PrivateKey

func init() {
	var err error
	testKey, err = rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		panic(err)
	}
}

func newFakeKeycloak(t *testing.T) (issuer string, audience string, shutdown func()) {
	t.Helper()
	mux := http.NewServeMux()
	mux.HandleFunc("/protocol/openid-connect/certs", func(w http.ResponseWriter, r *http.Request) {
		n := base64.RawURLEncoding.EncodeToString(testKey.PublicKey.N.Bytes())
		e := base64.RawURLEncoding.EncodeToString(bigIntToBytes(testKey.PublicKey.E))
		jwks := map[string]any{
			"keys": []map[string]any{
				{"kty": "RSA", "kid": "key-1", "use": "sig", "alg": "RS256", "n": n, "e": e},
			},
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(jwks)
	})
	srv := httptest.NewServer(mux)
	return srv.URL, "core-api", srv.Close
}

func mintJWT(t *testing.T, iss, aud, sub, orgID, orgName, role string, exp time.Time) string {
	t.Helper()
	header := base64urlEncodeJSON(map[string]string{"alg": "RS256", "kid": "key-1", "typ": "JWT"})
	payload := base64urlEncodeJSON(map[string]any{
		"iss":      iss,
		"aud":      aud,
		"sub":      sub,
		"exp":      exp.Unix(),
		"iat":      time.Now().Add(-time.Minute).Unix(),
		"org_id":   orgID,
		"org_name": orgName,
		"role":     role,
		"email":    sub + "@example.com",
	})
	signingInput := header + "." + payload
	hash := sha256.Sum256([]byte(signingInput))
	sig, err := rsa.SignPKCS1v15(rand.Reader, testKey, crypto.SHA256, hash[:])
	if err != nil {
		t.Fatal(err)
	}
	return signingInput + "." + base64.RawURLEncoding.EncodeToString(sig)
}

func base64urlEncodeJSON(v any) string {
	b, _ := json.Marshal(v)
	return base64.RawURLEncoding.EncodeToString(b)
}

func bigIntToBytes(n int) []byte {
	if n == 0 {
		return []byte{0}
	}
	var buf []byte
	for n > 0 {
		buf = append([]byte{byte(n & 0xff)}, buf...)
		n >>= 8
	}
	return buf
}
