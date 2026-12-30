package domain

// Register your business + New business (2026-12-30).
//
// Self-service: a business fills in the form (Submit), confirms its e-mail from the link we send (Confirm), and the
// platform team approves it (Approve) or turns it down (Reject). Approval creates the business with a starter list
// of services in its currency and the owner's login; Keycloak e-mails the owner a link to set their own password.
// The platform admin can also create a business directly (CreateDirect): the same thing without the two waits.

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"regexp"
	"strings"
	"time"

	"concierge-engine/services/core-api/internal/httpx"
	"concierge-engine/services/core-api/internal/kcadmin"
	"concierge-engine/services/core-api/internal/model"
)

type RegistrationService struct {
	s        *Services
	kc       *kcadmin.Client
	emailURL string
}

// RegistrationInput: the form, from the business itself or the platform admin.
type RegistrationInput struct {
	BusinessName string `json:"business_name"`
	Country      string `json:"country"`
	Currency     string `json:"currency"`
	TimeZone     string `json:"time_zone"`
	OwnerName    string `json:"owner_name"`
	Email        string `json:"email"`
	Phone        string `json:"phone"`
	Website      string `json:"website"`
	FleetSize    int    `json:"fleet_size"`
	Note         string `json:"note"`
	Trap         string `json:"company_fax"` // left empty by people; filled by form robots
}

// CountryDefaults: currency for the countries we serve; the zone comes from the currency (CurrencyZones) unless
// the country has its own.
var CountryDefaults = map[string]struct{ Currency, Zone string }{
	"PT": {"EUR", "Europe/Lisbon"}, "ES": {"EUR", "Europe/Madrid"}, "FR": {"EUR", "Europe/Paris"},
	"IT": {"EUR", "Europe/Rome"}, "DE": {"EUR", "Europe/Berlin"}, "NL": {"EUR", "Europe/Amsterdam"},
	"IE": {"EUR", "Europe/Dublin"}, "GB": {"GBP", "Europe/London"}, "NG": {"NGN", "Africa/Lagos"},
	"GH": {"GHS", "Africa/Accra"}, "KE": {"KES", "Africa/Nairobi"}, "ZA": {"ZAR", "Africa/Johannesburg"},
	"AE": {"AED", "Asia/Dubai"}, "US": {"USD", "America/New_York"},
}

var reEmail = regexp.MustCompile(`^[^@\s]+@[^@\s]+\.[^@\s]+$`)

// FieldError: a form field the person must fix, with the message to show next to it.
type FieldError struct{ Field, Message string }

func (e *FieldError) Error() string { return e.Message }

func (svc *RegistrationService) clean(in RegistrationInput) (*model.BusinessRegistration, error) {
	r := &model.BusinessRegistration{
		BusinessName: strings.TrimSpace(in.BusinessName), Country: strings.ToUpper(strings.TrimSpace(in.Country)),
		Currency: strings.ToUpper(strings.TrimSpace(in.Currency)), TimeZone: strings.TrimSpace(in.TimeZone),
		OwnerName: strings.TrimSpace(in.OwnerName), Email: strings.ToLower(strings.TrimSpace(in.Email)),
		Phone: strings.TrimSpace(in.Phone), Website: strings.TrimSpace(in.Website), FleetSize: in.FleetSize,
		Note: strings.TrimSpace(in.Note),
	}
	switch {
	case len(r.BusinessName) < 2 || len(r.BusinessName) > 80:
		return nil, &FieldError{"business_name", "Give the business name (2 to 80 characters)."}
	case len(r.OwnerName) < 2 || len(r.OwnerName) > 80:
		return nil, &FieldError{"owner_name", "Give your full name."}
	case !reEmail.MatchString(r.Email) || len(r.Email) > 120:
		return nil, &FieldError{"email", "This does not look like an e-mail address."}
	case r.FleetSize < 0 || r.FleetSize > 10000:
		return nil, &FieldError{"fleet_size", "Give the number of cars, or leave it empty."}
	case len(r.Note) > 1000 || len(r.Phone) > 30 || len(r.Website) > 200:
		return nil, &FieldError{"note", "Please keep this shorter."}
	}
	d, ok := CountryDefaults[r.Country]
	if !ok {
		return nil, &FieldError{"country", "Choose the country the business works in."}
	}
	if r.Currency == "" {
		r.Currency = d.Currency
	}
	if _, ok := CurrencyZones[r.Currency]; !ok {
		return nil, &FieldError{"currency", "Choose one of the currencies offered."}
	}
	if r.TimeZone == "" {
		r.TimeZone = d.Zone
	}
	if !ValidTimeZone(r.TimeZone) {
		return nil, &FieldError{"time_zone", "Choose a time zone from the list."}
	}
	return r, nil
}

// ---------------------------------------------------------------- self-service

// Submit records the request and e-mails the confirmation link. A robot (trap filled) gets the same answer as a
// person but nothing is stored or sent.
func (svc *RegistrationService) Submit(ctx context.Context, in RegistrationInput) (*model.BusinessRegistration, error) {
	r, err := svc.clean(in)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(in.Trap) != "" {
		return &model.BusinessRegistration{Status: model.RegEmailPending}, nil
	}
	prev, err := svc.s.Store.Registrations().ByEmail(ctx, r.Email)
	if err != nil {
		return nil, err
	}
	recent := 0
	for _, p := range prev {
		if p.Status == model.RegAwaitingApproval {
			return nil, &FieldError{"email", "We already have a request from this e-mail; we will be in touch soon."}
		}
		if p.CreatedAt.After(svc.s.Now().Add(-24 * time.Hour)) {
			recent++
		}
	}
	if recent >= 3 {
		return nil, &FieldError{"email", "Too many requests from this e-mail today. Please try again tomorrow."}
	}
	r.ID, r.Status, r.Source, r.CreatedAt = NewID(), model.RegEmailPending, "self", svc.s.Now()
	if err := svc.s.Store.Registrations().Create(ctx, r); err != nil {
		return nil, err
	}
	link := svc.s.ConsoleBase() + "/register/confirm?token=" + svc.token(r.ID)
	svc.mail(ctx, r.Email, "Confirm your e-mail to register "+r.BusinessName,
		[]string{"Dear " + r.OwnerName + ",", "Thank you for registering " + r.BusinessName + ".",
			"Please confirm this is your e-mail address. The link works for 48 hours."},
		link, "Confirm my e-mail",
		[]string{"If you did not ask for this, you can ignore this e-mail."})
	return r, nil
}

const regTokenPrefix = "register/"

func (svc *RegistrationService) token(id string) string {
	payload := fmt.Sprintf("%s%s/%d", regTokenPrefix, id, svc.s.Now().Add(48*time.Hour).Unix())
	mac := hmac.New(sha256.New, svc.s.Trips.secret)
	mac.Write([]byte(payload))
	return base64.RawURLEncoding.EncodeToString([]byte(payload)) + "." + hex.EncodeToString(mac.Sum(nil))
}

func (svc *RegistrationService) parse(token string) (string, error) {
	b64, sig, ok := strings.Cut(token, ".")
	raw, err := base64.RawURLEncoding.DecodeString(b64)
	if !ok || err != nil {
		return "", httpx.ErrForbidden
	}
	mac := hmac.New(sha256.New, svc.s.Trips.secret)
	mac.Write(raw)
	want := hex.EncodeToString(mac.Sum(nil))
	if !hmac.Equal([]byte(sig), []byte(want)) {
		return "", httpx.ErrForbidden
	}
	rest, ok := strings.CutPrefix(string(raw), regTokenPrefix)
	if !ok {
		return "", httpx.ErrForbidden
	}
	id, exp, _ := strings.Cut(rest, "/")
	var until int64
	fmt.Sscan(exp, &until)
	if svc.s.Now().Unix() > until {
		return "", ErrLinkExpired
	}
	return id, nil
}

// ErrLinkExpired: the confirmation link is older than 48 hours.
var ErrLinkExpired = errors.New("this link has expired; please register again")

// Confirm marks the e-mail confirmed; the request then waits for the platform team.
func (svc *RegistrationService) Confirm(ctx context.Context, token string) (*model.BusinessRegistration, error) {
	id, err := svc.parse(token)
	if err != nil {
		return nil, err
	}
	r, err := svc.s.Store.Registrations().Get(ctx, id)
	if err != nil {
		return nil, err
	}
	if r.Status != model.RegEmailPending {
		return r, nil // already confirmed: show where it stands
	}
	now := svc.s.Now()
	r.Status, r.ConfirmedAt = model.RegAwaitingApproval, &now
	if err := svc.s.Store.Registrations().Update(ctx, r); err != nil {
		return nil, err
	}
	svc.mail(ctx, r.Email, "We have your request to register "+r.BusinessName,
		[]string{"Dear " + r.OwnerName + ",", "Your e-mail is confirmed. Our team will look at your request for " +
			r.BusinessName + " and e-mail you, usually within one working day."}, "", "", nil)
	return r, nil
}

// ---------------------------------------------------------------- platform team

func (svc *RegistrationService) List(ctx context.Context, status string) ([]model.BusinessRegistration, error) {
	return svc.s.Store.Registrations().List(ctx, status, 200)
}

// Approve creates the business and the owner's login for a confirmed request.
func (svc *RegistrationService) Approve(ctx context.Context, id string) (*model.BusinessRegistration, error) {
	r, err := svc.s.Store.Registrations().Get(ctx, id)
	if err != nil {
		return nil, err
	}
	if r.Status != model.RegAwaitingApproval {
		return nil, &FieldError{"status", "Only a request with a confirmed e-mail that is waiting for approval can be approved."}
	}
	return svc.provision(ctx, r)
}

// Reject turns a request down and tells the business why.
func (svc *RegistrationService) Reject(ctx context.Context, id, reason string) (*model.BusinessRegistration, error) {
	r, err := svc.s.Store.Registrations().Get(ctx, id)
	if err != nil {
		return nil, err
	}
	if r.Status != model.RegAwaitingApproval && r.Status != model.RegEmailPending {
		return nil, &FieldError{"status", "This request was already decided."}
	}
	reason = strings.TrimSpace(reason)
	if len(reason) < 3 || len(reason) > 500 {
		return nil, &FieldError{"reason", "Say briefly why (it goes to the business)."}
	}
	now := svc.s.Now()
	r.Status, r.Reason, r.DecidedAt = model.RegRejected, reason, &now
	if err := svc.s.Store.Registrations().Update(ctx, r); err != nil {
		return nil, err
	}
	svc.mail(ctx, r.Email, "Your request to register "+r.BusinessName,
		[]string{"Dear " + r.OwnerName + ",", "Thank you for your interest. We cannot open an account for " +
			r.BusinessName + " at this time.", reason}, "", "", nil)
	return r, nil
}

// CreateDirect: the platform admin creates a business and its owner's login in one step.
func (svc *RegistrationService) CreateDirect(ctx context.Context, in RegistrationInput) (*model.BusinessRegistration, error) {
	r, err := svc.clean(in)
	if err != nil {
		return nil, err
	}
	now := svc.s.Now()
	r.ID, r.Source, r.CreatedAt, r.ConfirmedAt = NewID(), "platform", now, &now
	r.Status = model.RegAwaitingApproval
	if err := svc.s.Store.Registrations().Create(ctx, r); err != nil {
		return nil, err
	}
	return svc.provision(ctx, r)
}

// ResendLogin sends the owner's set-password e-mail again (it lasts 3 days).
func (svc *RegistrationService) ResendLogin(ctx context.Context, id string) (*model.BusinessRegistration, error) {
	r, err := svc.s.Store.Registrations().Get(ctx, id)
	if err != nil {
		return nil, err
	}
	if r.Status != model.RegApproved || r.TenantID == "" {
		return nil, &FieldError{"status", "The business is not created yet."}
	}
	svc.ownerLogin(ctx, r)
	return r, svc.s.Store.Registrations().Update(ctx, r)
}

func (svc *RegistrationService) provision(ctx context.Context, r *model.BusinessRegistration) (*model.BusinessRegistration, error) {
	if !svc.kc.Configured() {
		return nil, &FieldError{"login", "Login creation is not set up on this server yet, so the owner could not get a login. Nothing was created."}
	}
	region := "EU"
	if r.Country == "AE" {
		region = "UAE"
	}
	t, err := svc.s.InstantOn.ProvisionTenant(ctx, &model.Tenant{Name: r.BusinessName, Slug: svc.freeSlug(ctx, r.BusinessName),
		Region: region, TimeZone: r.TimeZone, PricingRules: model.PricingRules{Currency: r.Currency}})
	if err != nil {
		return nil, err
	}
	now := svc.s.Now()
	r.Status, r.TenantID, r.DecidedAt = model.RegApproved, t.ID, &now
	svc.ownerLogin(ctx, r)
	r.LiveryOSStatus = svc.ConnectLiveryOS(ctx, t.ID)
	if err := svc.s.Store.Registrations().Update(ctx, r); err != nil {
		return nil, err
	}
	svc.s.Events.Emit(ctx, t.ID, "tenant", t.ID, "tenant.registered",
		map[string]any{"source": r.Source, "registration_id": r.ID, "login": r.LoginStatus})
	return r, nil
}

// ConnectLiveryOS gives the business its own LiveryOS fleet and says what happened in plain words.
// A failure never undoes the business: the platform admin can connect it again from Businesses.
func (svc *RegistrationService) ConnectLiveryOS(ctx context.Context, tenantID string) string {
	if svc.s.LiveryOS == nil {
		return "not connected: LiveryOS is not set up on this server"
	}
	link, err := svc.s.LiveryOS.Connect(ctx, tenantID)
	if err != nil {
		return "not connected: " + err.Error()
	}
	return "connected: fleet " + link.FleetID + " (" + link.Market + ")"
}

// ownerLogin creates the owner's login (or resends its e-mail) and writes what happened in LoginStatus.
func (svc *RegistrationService) ownerLogin(ctx context.Context, r *model.BusinessRegistration) {
	first, last, _ := strings.Cut(r.OwnerName, " ")
	_, err := svc.kc.CreateOwner(ctx, kcadmin.Owner{Email: r.Email, FirstName: first, LastName: strings.TrimSpace(last),
		Role: "tenant-owner", OrgID: r.TenantID, OrgName: r.BusinessName})
	switch {
	case err == nil:
		r.LoginStatus = "set-password e-mail sent"
	case errors.Is(err, kcadmin.ErrExists):
		r.LoginStatus = "a login with this e-mail already exists: add this business to it by hand"
	default:
		r.LoginStatus = "login not finished: " + err.Error()
	}
	if err == nil {
		svc.mail(ctx, r.Email, r.BusinessName+" is ready on Concierge",
			[]string{"Dear " + r.OwnerName + ",", "Your business " + r.BusinessName + " is set up.",
				"You will get a separate e-mail with a link to choose your password (it works for 3 days). Then sign in here; a short guide takes you through your prices, e-mails and website."},
			svc.s.ConsoleBase()+"/onboarding", "Sign in", nil)
	}
}

var reSlug = regexp.MustCompile(`[^a-z0-9]+`)

func (svc *RegistrationService) freeSlug(ctx context.Context, name string) string {
	base := strings.Trim(reSlug.ReplaceAllString(strings.ToLower(name), "-"), "-")
	if len(base) > 40 {
		base = strings.Trim(base[:40], "-")
	}
	if base == "" {
		base = "business"
	}
	taken := map[string]bool{}
	if list, err := svc.s.Tenants.List(ctx); err == nil {
		for _, t := range list {
			taken[t.Slug] = true
		}
	}
	slug := base
	for i := 2; taken[slug]; i++ {
		slug = fmt.Sprintf("%s-%d", base, i)
	}
	return slug
}

// mail sends a plain platform e-mail (not a business's). Failures are not fatal: the request is stored and
// the platform team sees it either way.
func (svc *RegistrationService) mail(ctx context.Context, to, subject string, paras []string, link, button string, after []string) {
	if svc.emailURL == "" || to == "" {
		return
	}
	var text, htm strings.Builder
	htm.WriteString(`<!DOCTYPE html><html><body style="margin:0;background:#f4f2ee;font-family:Helvetica,Arial,sans-serif;color:#1d1d1f"><div style="max-width:560px;margin:0 auto;padding:28px 22px"><p style="font-size:13px;letter-spacing:.18em;text-transform:uppercase;margin:0 0 22px">Concierge</p><div style="background:#fff;border-radius:10px;padding:26px 24px">`)
	for _, p := range paras {
		text.WriteString(p + "\n\n")
		htm.WriteString(`<p style="margin:0 0 12px;line-height:1.5">` + html.EscapeString(p) + `</p>`)
	}
	if link != "" {
		text.WriteString(button + ": " + link + "\n\n")
		htm.WriteString(`<p style="margin:18px 0"><a href="` + html.EscapeString(link) + `" style="display:inline-block;background:#1d1d1f;color:#fff;text-decoration:none;padding:12px 20px;border-radius:6px;font-weight:600">` + html.EscapeString(button) + `</a></p>`)
	}
	for _, p := range after {
		text.WriteString(p + "\n\n")
		htm.WriteString(`<p style="margin:0 0 12px;color:#6b6b6b;font-size:13px">` + html.EscapeString(p) + `</p>`)
	}
	htm.WriteString(`</div></div></body></html>`)
	payload, _ := json.Marshal(map[string]any{"to": to, "subject": subject, "body": text.String(), "html": htm.String(), "from_name": "Concierge"})
	_, _, _ = postToAdapter(ctx, svc.emailURL, payload)
}
