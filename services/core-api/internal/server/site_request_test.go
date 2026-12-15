package server_test

// Public booking requests from the tenant's website: the form, the request it
// creates, the spam guards, and the redirect for old /capture?tenant= links.

import (
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"

	"concierge-engine/services/core-api/internal/model"
)

func siteEnvWithService(t *testing.T) (*testEnv, model.CatalogService) {
	env := newEnv(t) // slug "taylor", EUR
	var svc model.CatalogService
	env.do("POST", "/v1/catalog", env.tenantID, model.CatalogService{
		Vertical: "ground", Name: "Airport Transfer|executive", BaseMinor: 7500, Currency: "EUR",
		AutoQuotable: true, Active: true,
	}, http.StatusCreated, &svc)
	return env, svc
}

// requestsOf returns the requests on the test visitor's client record (the CRM's 360 view).
func requestsOf(env *testEnv) []model.ServiceRequest {
	var res struct {
		Client struct{ ID string } `json:"client"`
	}
	env.do("POST", "/v1/clients/resolve", env.tenantID, map[string]string{"phone": "+351 912 000 111"}, http.StatusOK, &res)
	var view struct {
		Requests []model.ServiceRequest `json:"requests"`
	}
	env.do("GET", "/v1/clients/"+res.Client.ID+"/360", env.tenantID, nil, http.StatusOK, &view)
	return view.Requests
}

func postForm(t *testing.T, base, path string, form url.Values) (int, string) {
	t.Helper()
	noRedirect := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := noRedirect.PostForm(base+path, form)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(b)
}

func goodForm(serviceID string) url.Values {
	day := time.Now().AddDate(0, 1, 0).Format("2006-01-02")
	return url.Values{
		"service": {serviceID}, "pickup": {"Lisbon Airport, Terminal 1"}, "dropoff": {"Cascais"},
		"date": {day}, "time": {"14:30"}, "passengers": {"2"}, "name": {"Inês Carvalho"},
		"phone": {"+351 912 000 111"}, "email": {"ines@example.com"}, "notes": {"Flight TP1234"},
		"started": {strconv.FormatInt(time.Now().Add(-20*time.Second).Unix(), 10)},
		"channel": {"seo"}, "campaign": {"svc-" + serviceID},
	}
}

func TestSiteRequestFormPreselectsTheService(t *testing.T) {
	env, svc := siteEnvWithService(t)
	status, _, body := getHost(t, env.server.URL, "/site/taylor/request?channel=seo&utm_campaign=svc-"+svc.ID, "", "", "")
	if status != http.StatusOK {
		t.Fatalf("form: %d", status)
	}
	for _, want := range []string{`value="` + svc.ID + `" selected`, "Airport Transfer (from EUR 75.00)",
		`name="website"`, `action="`} {
		if !strings.Contains(body, want) {
			t.Fatalf("form missing %q", want)
		}
	}
}

func TestSiteRequestCreatesRequestAndQuote(t *testing.T) {
	env, svc := siteEnvWithService(t)
	status, body := postForm(t, env.server.URL, "/site/taylor/request", goodForm(svc.ID))
	if status != http.StatusOK || !strings.Contains(body, "Thank you, Inês Carvalho") ||
		!strings.Contains(body, "EUR 75.00") {
		t.Fatalf("submit: %d %s", status, body)
	}
	// The request is in the console with the clicked service, a WEB conversation and the note.
	reqs := requestsOf(env)
	if len(reqs) != 1 {
		t.Fatalf("want 1 request, got %d", len(reqs))
	}
	it := reqs[0].Items[0]
	if it.Attributes["catalog_service_id"] != svc.ID || it.Passengers != 2 || it.PickupAddress != "Lisbon Airport, Terminal 1" ||
		!strings.Contains(it.Notes, "Flight TP1234") || reqs[0].ConversationID == "" {
		t.Fatalf("request item wrong: %+v conv=%q", it, reqs[0].ConversationID)
	}
	lisbon, _ := time.LoadLocation("Europe/Lisbon")
	if got := time.Unix(it.PickupAt, 0).In(lisbon).Format("15:04"); got != "14:30" {
		t.Fatalf("pick-up read in the wrong zone: %s", got)
	}
	// A double submit within the minute does not book twice.
	postForm(t, env.server.URL, "/site/taylor/request", goodForm(svc.ID))
	if reqs = requestsOf(env); len(reqs) != 1 {
		t.Fatalf("double submit booked twice: %d", len(reqs))
	}
}

func TestSiteRequestSpamGuardsSaveNothing(t *testing.T) {
	env, svc := siteEnvWithService(t)
	honeypot := goodForm(svc.ID)
	honeypot.Set("website", "http://spam.example")
	tooFast := goodForm(svc.ID)
	tooFast.Set("started", strconv.FormatInt(time.Now().Unix(), 10))
	for name, f := range map[string]url.Values{"honeypot": honeypot, "too fast": tooFast} {
		if status, _ := postForm(t, env.server.URL, "/site/taylor/request", f); status != http.StatusOK {
			t.Fatalf("%s: %d", name, status)
		}
	}
	if reqs := requestsOf(env); len(reqs) != 0 {
		t.Fatalf("spam created %d requests", len(reqs))
	}
}

func TestSiteRequestRefusesBadInput(t *testing.T) {
	env, svc := siteEnvWithService(t)
	f := goodForm(svc.ID)
	f.Set("phone", "call me")
	f.Set("date", "2020-01-01")
	f.Set("service", "not-a-service")
	status, body := postForm(t, env.server.URL, "/site/taylor/request", f)
	if status != http.StatusUnprocessableEntity {
		t.Fatalf("bad input: %d", status)
	}
	for _, want := range []string{"phone number", "already passed", "choose a service", `value="Lisbon Airport, Terminal 1"`} {
		if !strings.Contains(body, want) {
			t.Fatalf("bad-input page missing %q", want)
		}
	}
	// Script in a field comes back as text, never markup.
	f = goodForm(svc.ID)
	f.Set("phone", "x")
	f.Set("pickup", `<script>alert(1)</script>`)
	_, body = postForm(t, env.server.URL, "/site/taylor/request", f)
	if strings.Contains(body, "<script>alert(1)") {
		t.Fatal("form echoed markup unescaped")
	}
}

func TestOldCaptureLinksReachTheForm(t *testing.T) {
	env, _ := siteEnvWithService(t)
	noRedirect := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := noRedirect.Get(env.server.URL + "/request?tenant=" + env.tenantID + "&channel=qr&utm_campaign=qr-landing")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	loc := resp.Header.Get("Location")
	if resp.StatusCode != http.StatusFound || !strings.HasPrefix(loc, "/site/taylor/request?") ||
		!strings.Contains(loc, "utm_campaign=qr-landing") || strings.Contains(loc, "tenant=") {
		t.Fatalf("redirect: %d %q", resp.StatusCode, loc)
	}
	resp, _ = noRedirect.Get(env.server.URL + "/request?tenant=nope")
	resp.Body.Close()
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("unknown tenant: %d", resp.StatusCode)
	}
}
