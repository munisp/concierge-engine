package server_test

import (
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"
)

// DDPortugal NFR-12: the request form, its errors, and the privacy / contact pages in Portuguese.
func TestSiteRequestPortuguese(t *testing.T) {
	env := newEnv(t)
	seedLisbonTenant(t, env) // pt-PT first, then en
	get := func(path, accept string) string {
		req, _ := http.NewRequest("GET", env.server.URL+path, nil)
		if accept != "" {
			req.Header.Set("Accept-Language", accept)
		}
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		b, _ := io.ReadAll(res.Body)
		return string(b)
	}
	if b := get("/site/taylor/request", ""); !strings.Contains(b, "Pedir uma reserva") || !strings.Contains(b, `lang="pt-PT"`) {
		t.Fatalf("default pt-PT request form not in Portuguese: %.300s", b)
	}
	if b := get("/site/taylor/request?lang=en", ""); !strings.Contains(b, "Request a booking") || strings.Contains(b, "Pedir uma reserva") {
		t.Fatal("?lang=en did not give English")
	}
	if b := get("/site/taylor/privacy?lang=pt-PT", ""); !strings.Contains(b, "O que recolhemos") || !strings.Contains(b, "contact?lang=pt-PT") {
		t.Fatal("privacy page not in Portuguese, or its links lose the language")
	}
	if b := get("/site/taylor/contact?lang=pt-PT", ""); !strings.Contains(b, "Pedir uma reserva") {
		t.Fatal("contact page not in Portuguese")
	}
	if b := get("/site/taylor/en/", ""); !strings.Contains(b, "/capture?") {
		t.Fatal("English page has no booking button")
	}
	// Errors come back in the visitor's language.
	res, err := http.PostForm(env.server.URL+"/site/taylor/request", url.Values{"lang": {"pt-PT"}, "phone": {"+351912345678"}, "started": {strconv.FormatInt(time.Now().Add(-time.Minute).Unix(), 10)}})
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(res.Body)
	if !strings.Contains(string(b), "Diga-nos o seu nome") {
		i := strings.Index(string(b), "role=\"alert\""); t.Fatalf("error not in Portuguese: %.600s", string(b)[max(i, 0):])
	}
}
