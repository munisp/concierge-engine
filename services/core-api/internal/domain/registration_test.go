package domain

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"concierge-engine/services/core-api/internal/kcadmin"
	"concierge-engine/services/core-api/internal/model"
)

type fakeKC struct {
	mu      sync.Mutex
	users   map[string]map[string]any // email -> user
	roles   map[string]string         // user id -> role
	emailed []string
}

func newFakeKC(t *testing.T) (*fakeKC, *kcadmin.Client) {
	f := &fakeKC{users: map[string]map[string]any{}, roles: map[string]string{}}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		switch {
		case r.URL.Path == "/realms/concierge/protocol/openid-connect/token":
			_ = r.ParseForm()
			if r.Form.Get("client_secret") != "s3" {
				w.WriteHeader(401)
				return
			}
			_, _ = w.Write([]byte(`{"access_token":"tok","expires_in":300}`))
		case r.Header.Get("Authorization") != "Bearer tok":
			w.WriteHeader(401)
		case r.Method == "POST" && r.URL.Path == "/admin/realms/concierge/users":
			u := map[string]any{}
			_ = json.NewDecoder(r.Body).Decode(&u)
			email := u["email"].(string)
			if _, ok := f.users[email]; ok {
				w.WriteHeader(409)
				return
			}
			id := "u-" + NewID()[:8]
			u["id"] = id
			f.users[email] = u
			w.Header().Set("Location", "/admin/realms/concierge/users/"+id)
			w.WriteHeader(201)
		case r.Method == "GET" && strings.HasPrefix(r.URL.Path, "/admin/realms/concierge/roles/"):
			_, _ = w.Write([]byte(`{"id":"r1","name":"` + strings.TrimPrefix(r.URL.Path, "/admin/realms/concierge/roles/") + `"}`))
		case r.Method == "POST" && strings.HasSuffix(r.URL.Path, "/role-mappings/realm"):
			var rs []map[string]any
			_ = json.NewDecoder(r.Body).Decode(&rs)
			id := strings.Split(r.URL.Path, "/")[5]
			f.roles[id] = rs[0]["name"].(string)
			w.WriteHeader(204)
		case r.Method == "PUT" && strings.HasSuffix(r.URL.Path, "/execute-actions-email"):
			f.emailed = append(f.emailed, strings.Split(r.URL.Path, "/")[5])
			w.WriteHeader(204)
		default:
			w.WriteHeader(404)
		}
	}))
	t.Cleanup(srv.Close)
	return f, &kcadmin.Client{BaseURL: srv.URL, Realm: "concierge", ClientID: "concierge-registrar", Secret: "s3"}
}

func TestRegisterYourBusiness(t *testing.T) {
	mailURL, mails := fakeMail(t)
	kc, client := newFakeKC(t)
	now := time.Now()
	s := testServices(t, Deps{EmailURL: mailURL, Registrar: client, TripSecret: "x", ConsoleBase: "https://c.example",
		Now: func() time.Time { return now }})
	ctx := context.Background()
	in := RegistrationInput{BusinessName: "Porto Prime Chauffeurs", Country: "pt", OwnerName: "Ana Costa",
		Email: "Ana@PortoPrime.example", FleetSize: 6}

	// Form checks name the field.
	var fe *FieldError
	if _, err := s.Registrations.Submit(ctx, RegistrationInput{BusinessName: "X", Country: "PT", OwnerName: "Ana", Email: "a@b.example"}); !errors.As(err, &fe) || fe.Field != "business_name" {
		t.Fatalf("short name: %v", err)
	}
	if _, err := s.Registrations.Submit(ctx, RegistrationInput{BusinessName: "Good Name", Country: "ZZ", OwnerName: "Ana", Email: "a@b.example"}); !errors.As(err, &fe) || fe.Field != "country" {
		t.Fatalf("bad country: %v", err)
	}
	// A robot gets the same answer, nothing stored.
	if _, err := s.Registrations.Submit(ctx, RegistrationInput{BusinessName: "Spam Co", Country: "PT", OwnerName: "Bot Bot", Email: "bot@x.example", Trap: "1"}); err != nil {
		t.Fatal(err)
	}
	if l, _ := s.Registrations.List(ctx, ""); len(l) != 0 {
		t.Fatalf("robot stored: %+v", l)
	}

	r, err := s.Registrations.Submit(ctx, in)
	if err != nil {
		t.Fatal(err)
	}
	if r.Email != "ana@portoprime.example" || r.Currency != "EUR" || r.TimeZone != "Europe/Lisbon" || r.Status != model.RegEmailPending {
		t.Fatalf("defaults: %+v", r)
	}
	m := mails()
	if len(m) != 1 || m[0].To != r.Email || !strings.Contains(m[0].HTML, "https://c.example/register/confirm?token=") {
		t.Fatalf("confirmation e-mail: %+v", m)
	}
	tok := m[0].HTML[strings.Index(m[0].HTML, "token=")+6:]
	tok = tok[:strings.Index(tok, `"`)]
	tok, _ = url.QueryUnescape(tok)

	// Cannot approve before the e-mail is confirmed.
	if _, err := s.Registrations.Approve(ctx, r.ID); !errors.As(err, &fe) {
		t.Fatalf("approved before confirm: %v", err)
	}
	if _, err := s.Registrations.Confirm(ctx, tok+"0"); err == nil {
		t.Fatal("tampered link confirmed")
	}
	c, err := s.Registrations.Confirm(ctx, tok)
	if err != nil || c.Status != model.RegAwaitingApproval {
		t.Fatalf("confirm: %+v %v", c, err)
	}
	// A second request from the same e-mail while one waits is refused.
	if _, err := s.Registrations.Submit(ctx, in); !errors.As(err, &fe) || fe.Field != "email" {
		t.Fatalf("duplicate: %v", err)
	}

	a, err := s.Registrations.Approve(ctx, r.ID)
	if err != nil {
		t.Fatal(err)
	}
	ten, err := s.Tenants.Get(ctx, a.TenantID)
	if err != nil || ten.Name != "Porto Prime Chauffeurs" || ten.Slug != "porto-prime-chauffeurs" || ten.PricingRules.Currency != "EUR" || ten.TimeZone != "Europe/Lisbon" {
		t.Fatalf("tenant: %+v %v", ten, err)
	}
	cat, _ := s.Store.Catalog().List(ctx, a.TenantID)
	if len(cat) == 0 || cat[0].Currency != "EUR" {
		t.Fatalf("starter services: %+v", cat)
	}
	u := kc.users["ana@portoprime.example"]
	attrs, _ := u["attributes"].(map[string]any)
	if u == nil || kc.roles[u["id"].(string)] != "tenant-owner" || len(kc.emailed) != 1 ||
		attrs["org_id"].([]any)[0] != a.TenantID || a.LoginStatus != "set-password e-mail sent" {
		t.Fatalf("owner login: %+v %+v %s", u, kc.roles, a.LoginStatus)
	}
	if _, err := s.Registrations.Approve(ctx, r.ID); err == nil {
		t.Fatal("approved twice")
	}

	// The platform admin creates one directly; the same name gets its own web address.
	d, err := s.Registrations.CreateDirect(ctx, RegistrationInput{BusinessName: "Porto Prime Chauffeurs", Country: "NG",
		OwnerName: "Tunde Bello", Email: "tunde@example.com"})
	if err != nil {
		t.Fatal(err)
	}
	t2, _ := s.Tenants.Get(ctx, d.TenantID)
	if t2.Slug != "porto-prime-chauffeurs-2" || t2.PricingRules.Currency != "NGN" || t2.TimeZone != "Africa/Lagos" || d.Source != "platform" {
		t.Fatalf("direct: %+v %+v", d, t2)
	}
	// An e-mail that already has a login: the business is made, the login is left for a person to sort out.
	e, err := s.Registrations.CreateDirect(ctx, RegistrationInput{BusinessName: "Second Biz", Country: "PT", OwnerName: "Ana Costa", Email: "ana@portoprime.example"})
	if err != nil || !strings.Contains(e.LoginStatus, "already exists") {
		t.Fatalf("existing login: %+v %v", e, err)
	}

	// Turn one down: the reason goes to the business.
	r2, _ := s.Registrations.Submit(ctx, RegistrationInput{BusinessName: "Fly By Night", Country: "GB", OwnerName: "Sam Lee", Email: "sam@fly.example"})
	if _, err := s.Registrations.Reject(ctx, r2.ID, ""); err == nil {
		t.Fatal("rejected without a reason")
	}
	j, err := s.Registrations.Reject(ctx, r2.ID, "We only work with licensed operators for now.")
	if err != nil || j.Status != model.RegRejected {
		t.Fatalf("reject: %+v %v", j, err)
	}
	last := mails()[len(mails())-1]
	if last.To != "sam@fly.example" || !strings.Contains(last.Body, "licensed operators") {
		t.Fatalf("rejection e-mail: %+v", last)
	}

	// Links expire after 48 hours.
	r3, _ := s.Registrations.Submit(ctx, RegistrationInput{BusinessName: "Late Co", Country: "PT", OwnerName: "Rui Sá", Email: "rui@late.example"})
	tok3 := s.Registrations.token(r3.ID)
	now = now.Add(49 * time.Hour)
	if _, err := s.Registrations.Confirm(ctx, tok3); !errors.Is(err, ErrLinkExpired) {
		t.Fatalf("old link: %v", err)
	}
}

func TestRegistrationWithoutRegistrar(t *testing.T) {
	s := testServices(t, Deps{TripSecret: "x"})
	_, err := s.Registrations.CreateDirect(context.Background(), RegistrationInput{BusinessName: "No Login Co", Country: "PT", OwnerName: "Ana Costa", Email: "a@b.example"})
	var fe *FieldError
	if !errors.As(err, &fe) || fe.Field != "login" {
		t.Fatalf("want a clear 'not set up': %v", err)
	}
	if l, _ := s.Tenants.List(context.Background()); len(l) != 0 {
		for _, t0 := range l {
			if t0.Name == "No Login Co" {
				t.Fatal("business created without a login")
			}
		}
	}
}
