package server

// Public booking requests from the tenant's own website.
//
//	GET  /site/{slug}/request   the form (server-rendered, no script: the site CSP allows none)
//	POST /site/{slug}/request   find-or-create the client, open a WEB conversation, create the
//	                            request and price it from the catalog. It lands in the console
//	                            like any other request.
//	GET  /request?tenant=<id>&… old-style booking links (site buttons, widget, printed QR codes
//	                            all point at the console's /capture?tenant=…, which now needs a
//	                            staff sign-in); the gateway forwards those here and this sends
//	                            the visitor on to the form.
//
// The business comes from the URL's slug, never from the form. Spam guards: a hidden field
// people never fill, a minimum fill time, plain length checks, and the platform's public rate
// limiter in front of every unauthenticated route.

import (
	"fmt"
	"html/template"
	"log"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
	_ "time/tzdata" // pick-up times are read in the business's zone; the image may lack zoneinfo

	"concierge-engine/services/core-api/internal/domain"
	"concierge-engine/services/core-api/internal/httpx"
	"concierge-engine/services/core-api/internal/model"
)

// minFillTime: a person takes longer than this to fill the form; a script posting at once does not.
const minFillTime = 3 * time.Second

var (
	sitePhoneRe = regexp.MustCompile(`^\+?[0-9][0-9 ()-]{6,20}$`)
	siteEmailRe = regexp.MustCompile(`^[^@\s]{1,64}@[^@\s]{1,190}\.[A-Za-z]{2,}$`)
)

// siteZone: the zone a business works in (its own setting, else its catalog currency's zone).
func siteZone(t *model.Tenant, services []model.CatalogService) *time.Location {
	cur := ""
	if len(services) > 0 {
		cur = services[0].Currency
	}
	return domain.TenantZone(t, cur)
}

type siteRequestForm struct {
	Name, Phone, Email, Pickup, Dropoff, Date, Time, Notes, ServiceID string
	Passengers                                                        int
	Channel, Campaign                                                 string
}

type siteRequestView struct {
	Lang       string
	Tenant     string
	HomeURL    string
	Action     string
	ThemeCSS   template.CSS
	FontsURL   string
	Services   []model.CatalogService
	Form       siteRequestForm
	Errors     []string
	Started    string
	Today      string
	WhatsApp   string
	Done       bool
	Quote      string // "EUR 110.00" when the catalog priced it at once
	Reference  string
	PrivacyURL string
	ContactURL string
}

func (h *handlers) siteRequestPage(w http.ResponseWriter, r *http.Request) {
	t, services, _, err := h.siteData(r)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	q := r.URL.Query()
	f := siteRequestForm{Passengers: 1, Channel: q.Get("channel"), Campaign: q.Get("utm_campaign"),
		Pickup: q.Get("pickup"), Dropoff: q.Get("dropoff")}
	if f.Channel == "" {
		f.Channel = "web"
	}
	// A service page's button stamps utm_campaign=svc-<id>: preselect that service.
	if id := strings.TrimPrefix(f.Campaign, "svc-"); id != f.Campaign {
		f.ServiceID = id
	}
	if id := q.Get("service"); id != "" {
		f.ServiceID = id
	}
	h.renderSiteRequest(w, r, t, services, f, nil, "", "")
}

func (h *handlers) siteRequestSubmit(w http.ResponseWriter, r *http.Request) {
	t, services, _, err := h.siteData(r)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 16<<10)
	if err := r.ParseForm(); err != nil {
		http.Error(w, "form too large", http.StatusRequestEntityTooLarge)
		return
	}
	field := func(k string, max int) string {
		v := strings.Join(strings.Fields(r.PostForm.Get(k)), " ")
		if len([]rune(v)) > max {
			v = string([]rune(v)[:max])
		}
		return v
	}
	f := siteRequestForm{
		Name: field("name", 120), Phone: field("phone", 24), Email: field("email", 254),
		Pickup: field("pickup", 200), Dropoff: field("dropoff", 200), Date: field("date", 10),
		Time: field("time", 5), Notes: field("notes", 500), ServiceID: field("service", 64),
		Channel: field("channel", 32), Campaign: field("campaign", 120),
	}
	f.Passengers, _ = strconv.Atoi(field("passengers", 3))

	// Spam guards answer like a success, so a bot learns nothing.
	started, _ := strconv.ParseInt(r.PostForm.Get("started"), 10, 64)
	if r.PostForm.Get("website") != "" || started == 0 || time.Since(time.Unix(started, 0)) < minFillTime {
		h.renderSiteRequest(w, r, t, services, siteRequestForm{}, nil, "", "received")
		return
	}

	var problems []string
	if f.Name == "" {
		problems = append(problems, "Please tell us your name.")
	}
	if !sitePhoneRe.MatchString(f.Phone) {
		problems = append(problems, "Please give a phone number we can reach you on (WhatsApp is fine).")
	}
	if f.Email != "" && !siteEmailRe.MatchString(f.Email) {
		problems = append(problems, "That e-mail address doesn't look right.")
	}
	if f.Pickup == "" || f.Dropoff == "" {
		problems = append(problems, "Please give both the pick-up and the drop-off.")
	}
	if f.Passengers < 1 || f.Passengers > 50 {
		problems = append(problems, "Please give the number of guests (1 to 50).")
	}
	var svc *model.CatalogService
	for i := range services {
		if services[i].ID == f.ServiceID {
			svc = &services[i]
		}
	}
	if svc == nil {
		problems = append(problems, "Please choose a service.")
	}
	loc := siteZone(t, services)
	when, perr := time.ParseInLocation("2006-01-02 15:04", f.Date+" "+f.Time, loc)
	switch {
	case perr != nil:
		problems = append(problems, "Please give the pick-up date and time.")
	case when.Before(time.Now().Add(-5 * time.Minute)):
		problems = append(problems, "The pick-up time has already passed.")
	case when.After(time.Now().AddDate(1, 0, 7)):
		problems = append(problems, "We take bookings up to a year ahead.")
	}
	if len(problems) > 0 {
		w.WriteHeader(http.StatusUnprocessableEntity)
		h.renderSiteRequest(w, r, t, services, f, problems, "", "")
		return
	}

	ctx := r.Context()
	resolved, err := h.svc.Clients.ResolveV2(ctx, t.ID, domain.ResolveInput{
		Phone: f.Phone, Email: f.Email, Name: f.Name, Locale: r.Header.Get("Accept-Language"),
		Timezone: loc.String(), StrictName: true,
	})
	if err != nil {
		h.siteRequestFailed(w, r, t, services, f, err)
		return
	}
	clientID := resolved.Client.ID
	conv, err := h.svc.Conversations.Open(ctx, t.ID, clientID, "WEB", "")
	if err != nil {
		h.siteRequestFailed(w, r, t, services, f, err)
		return
	}
	note := fmt.Sprintf("Website booking request: %s, %s to %s, %s at %s, %d guest(s).",
		siteServiceName(svc.Name), f.Pickup, f.Dropoff, f.Date, f.Time, f.Passengers)
	if f.Notes != "" {
		note += " Note: " + f.Notes
	}
	_, _ = h.svc.Conversations.AppendMessage(ctx, &model.Message{
		TenantID: t.ID, ConversationID: conv.ID, Author: "CLIENT", Body: note})
	if f.Channel != "" || f.Campaign != "" {
		h.svc.Events.Track(ctx, &model.AttributionEvent{TenantID: t.ID, Kind: "page_view",
			Channel: f.Channel, Campaign: f.Campaign, ClientID: clientID})
	}
	notes := "Booked on the website"
	if f.Notes != "" {
		notes = f.Notes + "; " + notes
	}
	attrs := map[string]string{"catalog_service_id": svc.ID}
	if sc := resolved.SharedContactWith; sc != nil {
		// Same phone or e-mail as another client, different name: kept apart,
		// flagged for staff (audit BUG-04).
		attrs["shared_contact_client_id"], attrs["shared_contact_name"] = sc.ID, sc.FullName
		_, _ = h.svc.Conversations.AppendMessage(ctx, &model.Message{
			TenantID: t.ID, ConversationID: conv.ID, Author: "SYSTEM",
			Body: fmt.Sprintf("Check this guest: the phone or e-mail on the form is already on file for %q. "+
				"Filed as a separate client; merge them in Clients if it is the same person.", sc.FullName)})
	}
	sr, err := h.svc.Booking.CreateRequest(ctx, &model.ServiceRequest{
		TenantID: t.ID, ClientID: clientID, ConversationID: conv.ID,
		// One request per person, trip and day: a double click, a refresh or the
		// same form sent again later that day does not book twice (audit BUG-09).
		// A new day starts a new request, so a guest can rebook after a cancellation.
		IdempotencyKey: fmt.Sprintf("site:%s:%s:%d:%s", clientID, svc.ID, when.Unix(),
			time.Now().In(loc).Format("20060102")),
		Items: []model.ServiceItem{{
			Vertical: svc.Vertical, PickupAddress: f.Pickup, DropoffAddress: f.Dropoff,
			PickupAt: when.Unix(), Passengers: f.Passengers, Notes: notes,
			Attributes: attrs,
		}},
	})
	if err != nil {
		h.siteRequestFailed(w, r, t, services, f, err)
		return
	}
	quote := ""
	if q, instant, qerr := h.svc.Booking.QuoteRequest(ctx, t.ID, sr.ID); qerr == nil && instant && q != nil {
		quote = fmt.Sprintf("%s %.2f", q.Currency, float64(q.TotalMinor)/100)
	}
	ref := strings.ToUpper(sr.ID)
	if len(ref) > 8 {
		ref = ref[:8]
	}
	h.renderSiteRequest(w, r, t, services, f, nil, quote, ref)
}

func (h *handlers) siteRequestFailed(w http.ResponseWriter, r *http.Request, t *model.Tenant,
	services []model.CatalogService, f siteRequestForm, err error) {
	log.Printf("site request: %v", err)
	w.WriteHeader(http.StatusServiceUnavailable)
	h.renderSiteRequest(w, r, t, services, f,
		[]string{"Sorry, we couldn't save your request just now. Please try again in a minute, or message us on WhatsApp."}, "", "")
}

// captureRedirect sends old-style booking links (/capture?tenant=<id>&…) to the tenant's form.
func (h *handlers) captureRedirect(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	t, err := h.svc.Store.Tenants().Get(r.Context(), q.Get("tenant"))
	if err != nil || t == nil || t.Slug == "" {
		http.NotFound(w, r)
		return
	}
	q.Del("tenant")
	target := "/site/" + url.PathEscape(t.Slug) + "/request"
	if enc := q.Encode(); enc != "" {
		target += "?" + enc
	}
	http.Redirect(w, r, target, http.StatusFound)
}

func siteServiceName(name string) string {
	if i := strings.LastIndex(name, "|"); i > 0 {
		return name[:i]
	}
	return name
}

func (h *handlers) renderSiteRequest(w http.ResponseWriter, r *http.Request, t *model.Tenant,
	services []model.CatalogService, f siteRequestForm, problems []string, quote, ref string) {
	lang := siteLang(r, t)
	p := h.basePage(r, t, defaultLocale(t), "/og.png")
	v := siteRequestView{Lang: lang,
		Tenant: t.Name, HomeURL: p.HomeURL, ThemeCSS: p.ThemeCSS, FontsURL: p.FontsURL,
		Action: h.siteBase(r, t.Slug) + "/request", Services: services, Form: f, Errors: problems,
		Started: strconv.FormatInt(time.Now().Unix(), 10), WhatsApp: p.WhatsApp,
		Today: time.Now().In(siteZone(t, services)).Format("2006-01-02"),
		Done:  ref != "", Quote: quote, Reference: ref,
		PrivacyURL: withLang(p.PrivacyURL, lang), ContactURL: withLang(p.ContactURL, lang),
	}
	if ref == "received" {
		v.Reference = "" // spam guard: same page, nothing saved
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	if err := siteRequestTmpl.Execute(w, v); err != nil {
		log.Printf("site request page: %v", err)
	}
}

var siteRequestTmpl = template.Must(template.New("request").Funcs(template.FuncMap{
	"svcName": siteServiceName,
	"tr":      siteTr,
	"price": func(s model.CatalogService) string {
		if s.BaseMinor <= 0 {
			return ""
		}
		return fmt.Sprintf("%s %.2f", s.Currency, float64(s.BaseMinor)/100)
	},
}).Parse(`<!doctype html><html lang="{{.Lang}}"><head><meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<meta name="robots" content="noindex">
<title>{{tr .Lang "Request a booking"}} | {{.Tenant}}</title>
{{if .FontsURL}}<link rel="stylesheet" href="{{.FontsURL}}">{{end}}
<style>
:root{--ink:#0e1626;--accent:#c9a227;--muted:#5b6672;--surface:#faf9f6;--surface-raised:#fff;--on-accent:#0e1626;--hairline:#e3ddc9;--radius:8px;--font-main:Georgia,serif;--font-body:system-ui,-apple-system,sans-serif}
{{.ThemeCSS}}
*{box-sizing:border-box}body{margin:0;background:var(--surface);color:var(--ink);font-family:var(--font-body);font-size:16px}
.nav{display:flex;justify-content:space-between;align-items:center;padding:16px max(5vw,16px);background:var(--ink);color:#fff}
.nav a{color:#fff;text-decoration:none;font-family:var(--font-main);font-size:1.2rem;letter-spacing:.06em}
main{max-width:720px;margin:0 auto;padding:32px max(5vw,16px) 64px}
h1{font-family:var(--font-main);font-size:2.2rem;line-height:1.1;margin:0 0 8px}
.lead{color:var(--muted);margin:0 0 28px}
form{background:var(--surface-raised);border:1px solid var(--hairline);border-radius:var(--radius);padding:24px;display:grid;gap:16px}
.row{display:grid;grid-template-columns:1fr 1fr;gap:16px}@media(max-width:560px){.row{grid-template-columns:1fr}}
label{display:grid;gap:6px;font-weight:600;font-size:.92rem;min-width:0}
input,select,textarea{font:inherit;padding:11px 12px;border:1px solid var(--hairline);border-radius:var(--radius);background:#fff;color:var(--ink);width:100%}
textarea{min-height:80px}.opt{font-weight:400;color:var(--muted)}
button{font:inherit;font-weight:700;padding:14px;border:0;border-radius:var(--radius);background:var(--accent);color:var(--on-accent);cursor:pointer}
.errors{background:#fdecea;border:1px solid #f1b0a8;border-radius:var(--radius);padding:12px 16px;margin:0 0 16px}
.hp{position:absolute;left:-9999px;width:1px;height:1px;overflow:hidden}
.done{background:var(--surface-raised);border:1px solid var(--hairline);border-radius:var(--radius);padding:28px}
.price{font-family:var(--font-main);font-size:2rem;margin:8px 0}.muted{color:var(--muted)}
.btn{display:inline-block;margin-top:16px;padding:12px 18px;border-radius:var(--radius);background:var(--accent);color:var(--on-accent);text-decoration:none;font-weight:700}
</style></head><body>
<nav class="nav"><a href="{{.HomeURL}}">{{.Tenant}}</a></nav>
<main>
{{if .Done}}
<div class="done">
<h1>{{tr .Lang "Thank you"}}{{if .Form.Name}}, {{.Form.Name}}{{end}}</h1>
<p class="lead">{{tr .Lang "We have your request"}}{{if .Reference}} ({{tr .Lang "reference"}} {{.Reference}}){{end}}. {{tr .Lang "Your concierge will confirm the details with you"}}{{if .Form.Phone}} {{tr .Lang "on"}} {{.Form.Phone}}{{end}} {{tr .Lang "shortly."}}</p>
{{if .Quote}}<p class="muted">{{tr .Lang "Your price"}}</p><p class="price">{{.Quote}}</p><p class="muted">{{tr .Lang "We send a secure payment link when we confirm."}}</p>{{end}}
<a class="btn" href="{{.HomeURL}}">{{tr .Lang "Back to"}} {{.Tenant}}</a>
</div>
{{else}}
<h1>{{tr .Lang "Request a booking"}}</h1>
<p class="lead">{{tr .Lang "Tell us about your trip. We confirm every booking personally, usually within minutes."}}</p>
{{if .Errors}}<div class="errors" role="alert">{{range .Errors}}<div>{{tr $.Lang .}}</div>{{end}}</div>{{end}}
<form method="post" action="{{.Action}}">
<input type="hidden" name="lang" value="{{.Lang}}">
<label>{{tr .Lang "Service"}}
<select name="service" required>
<option value="">{{tr .Lang "Choose a service"}}</option>
{{range .Services}}<option value="{{.ID}}"{{if eq .ID $.Form.ServiceID}} selected{{end}}>{{svcName .Name}}{{with price .}} ({{tr $.Lang "from"}} {{.}}){{end}}</option>{{end}}
</select></label>
<div class="row">
<label>{{tr .Lang "Pick-up"}}<input name="pickup" required maxlength="200" value="{{.Form.Pickup}}" placeholder="{{tr .Lang "e.g. Lisbon Airport, Terminal 1"}}"></label>
<label>{{tr .Lang "Drop-off"}}<input name="dropoff" required maxlength="200" value="{{.Form.Dropoff}}" placeholder="{{tr .Lang "Hotel or address"}}"></label>
</div>
<div class="row">
<label>{{tr .Lang "Date"}}<input type="date" name="date" required min="{{.Today}}" value="{{.Form.Date}}"></label>
<label>{{tr .Lang "Pick-up time"}}<input type="time" name="time" required value="{{.Form.Time}}"></label>
</div>
<div class="row">
<label>{{tr .Lang "Guests"}}<input type="number" name="passengers" min="1" max="50" required value="{{.Form.Passengers}}"></label>
<label>{{tr .Lang "Your name"}}<input name="name" required maxlength="120" autocomplete="name" value="{{.Form.Name}}"></label>
</div>
<div class="row">
<label>{{tr .Lang "Phone (WhatsApp is fine)"}}<input type="tel" name="phone" required maxlength="24" autocomplete="tel" value="{{.Form.Phone}}" placeholder="+351 ..."></label>
<label>{{tr .Lang "E-mail"}} <span class="opt">({{tr .Lang "optional"}})</span><input type="email" name="email" maxlength="254" autocomplete="email" value="{{.Form.Email}}"></label>
</div>
<label>{{tr .Lang "Anything else?"}} <span class="opt">({{tr .Lang "flight number, child seat, luggage"}})</span><textarea name="notes" maxlength="500">{{.Form.Notes}}</textarea></label>
<div class="hp" aria-hidden="true"><label>Website<input name="website" tabindex="-1" autocomplete="off"></label></div>
<input type="hidden" name="started" value="{{.Started}}">
<input type="hidden" name="channel" value="{{.Form.Channel}}">
<input type="hidden" name="campaign" value="{{.Form.Campaign}}">
<button type="submit">{{tr .Lang "Send my request"}}</button>
<p class="muted" style="margin:0;font-size:.88rem">{{tr .Lang "We use your details only to arrange this trip."}}{{if .WhatsApp}} {{tr .Lang "Prefer to chat?"}} <a href="{{.WhatsApp}}">{{tr .Lang "Message us on WhatsApp"}}</a>.{{end}}</p>
</form>
{{end}}
</main>
<p style="text-align:center;font-size:.85rem;padding:0 16px 24px"><a style="color:var(--muted)" href="{{.PrivacyURL}}">{{tr .Lang "Privacy"}}</a> · <a style="color:var(--muted)" href="{{.ContactURL}}">{{tr .Lang "Contact"}}</a></p>
</body></html>`))
