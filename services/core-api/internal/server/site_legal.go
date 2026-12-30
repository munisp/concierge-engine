package server

// Privacy and contact pages for every public site (QA BUG-07).
//
//	GET /site/{slug}/privacy   what the booking form collects, why, who sees it, how to ask for it
//	GET /site/{slug}/contact   how to reach the business
//
// The privacy text is the platform's standard notice and only states what the
// platform itself does with a booking request. It makes no promise about how
// long a business keeps records: that is the business's call, so the page
// tells the visitor to ask them. Contact details come from the brand settings
// (whatsapp_number, plus optional contact_email, contact_phone, address).

import (
	"html/template"
	"log"
	"net/http"
	"strings"

	"concierge-engine/services/core-api/internal/domain"
	"concierge-engine/services/core-api/internal/httpx"
	"concierge-engine/services/core-api/internal/model"
)

type siteLegalView struct {
	Kind       string // privacy | contact
	Tenant     string
	HomeURL    string
	Lang       string
	RequestURL string
	PrivacyURL string
	ContactURL string
	ThemeCSS   template.CSS
	FontsURL   string
	WhatsApp   string
	Email      string
	Phone      string
	Address    string
	// DDPortugal NFR-03: the business's own notice (paragraphs) and the keeping periods it has set.
	Own       []string
	Retention domain.RetentionDays
}

func brandString(t *model.Tenant, key string) string {
	s, _ := t.Brand[key].(string)
	return strings.TrimSpace(s)
}

func (h *handlers) siteLegal(kind string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		t, _, _, err := h.siteData(r)
		if err != nil {
			httpx.WriteError(w, err)
			return
		}
		lang := siteLang(r, t)
		p := h.basePage(r, t, defaultLocale(t), "/og.png")
		base := h.siteBase(r, t.Slug)
		v := siteLegalView{
			Lang: lang, Kind: kind, Tenant: t.Name, HomeURL: p.HomeURL,
			RequestURL: withLang(base+"/request", lang), PrivacyURL: withLang(base+"/privacy", lang), ContactURL: withLang(base+"/contact", lang),
			ThemeCSS: p.ThemeCSS, FontsURL: p.FontsURL, WhatsApp: p.WhatsApp,
			Email: brandString(t, "contact_email"), Phone: brandString(t, "contact_phone"),
			Address: brandString(t, "address"), Retention: domain.RetentionInForce(t),
		}
		if kind == "privacy" {
			if pn, err := h.svc.PrivacyNoticeGet(r.Context(), t.ID); err == nil {
				txt := pn.Text[lang[:min(2, len(lang))]]
				if txt == "" {
					txt = pn.Text["en"]
				}
				for _, para := range strings.Split(strings.ReplaceAll(txt, "\r\n", "\n"), "\n\n") {
					if p := strings.TrimSpace(para); p != "" {
						v.Own = append(v.Own, p)
					}
				}
			}
		}
		if v.Email != "" && !siteEmailRe.MatchString(v.Email) {
			v.Email = ""
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "public, max-age=300")
		if err := siteLegalTmpl.Execute(w, v); err != nil {
			log.Printf("site %s page: %v", kind, err)
		}
	}
}

var siteLegalTmpl = template.Must(template.New("legal").Funcs(template.FuncMap{"tr": siteTr}).Parse(`<!doctype html><html lang="{{.Lang}}"><head><meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>{{if eq .Kind "privacy"}}{{tr .Lang "Privacy"}}{{else}}{{tr .Lang "Contact"}}{{end}} | {{.Tenant}}</title>
{{if .FontsURL}}<link rel="stylesheet" href="{{.FontsURL}}">{{end}}
<style>
:root{--ink:#0e1626;--accent:#c9a227;--muted:#5b6672;--surface:#faf9f6;--surface-raised:#fff;--on-accent:#0e1626;--hairline:#e3ddc9;--radius:8px;--font-main:Georgia,serif;--font-body:system-ui,-apple-system,sans-serif}
{{.ThemeCSS}}
*{box-sizing:border-box}body{margin:0;background:var(--surface);color:var(--ink);font-family:var(--font-body);font-size:16px;line-height:1.55}
.nav{display:flex;justify-content:space-between;align-items:center;padding:16px max(5vw,16px);background:var(--ink);color:#fff}
.nav a{color:#fff;text-decoration:none;font-family:var(--font-main);font-size:1.2rem;letter-spacing:.06em}
main{max-width:720px;margin:0 auto;padding:32px max(5vw,16px) 64px;overflow-wrap:anywhere}
h1{font-family:var(--font-main);font-size:2.2rem;line-height:1.1;margin:0 0 16px}
h2{font-family:var(--font-main);font-size:1.25rem;margin:28px 0 6px}
.card{background:var(--surface-raised);border:1px solid var(--hairline);border-radius:var(--radius);padding:20px 24px;margin:0 0 12px}
.muted{color:var(--muted)}
.btn{display:inline-block;margin-top:16px;padding:12px 18px;border-radius:var(--radius);background:var(--accent);color:var(--on-accent);text-decoration:none;font-weight:700}
footer{text-align:center;color:var(--muted);font-size:.85rem;padding:24px}footer a{color:var(--muted)}
</style></head><body>
<nav class="nav"><a href="{{.HomeURL}}">{{.Tenant}}</a></nav>
<main>
{{if eq .Kind "privacy"}}
<h1>{{tr .Lang "Privacy"}}</h1>
<p class="muted">{{printf (tr .Lang "How %s uses the details you give when you ask for a booking.") .Tenant}}</p>
<h2>{{tr .Lang "What we collect"}}</h2>
<p>{{tr .Lang "Your name, phone number, e-mail address if you give one, the pick-up and drop-off places, the date and time, the number of passengers and any notes you add. If you book by WhatsApp or chat, we keep the messages of that conversation."}}</p>
<h2>{{tr .Lang "Why"}}</h2>
<p>{{tr .Lang "To price your trip, confirm it with you, send you a payment link, arrange your driver and look after you during and after the trip. We do not sell your details."}}</p>
<h2>{{tr .Lang "Who sees them"}}</h2>
<p>{{printf (tr .Lang "The %s team, and the driver given your trip (they see your name, phone number and trip details). Payments are handled by the payment provider named on the payment page; we never see your full card number.") .Tenant}}</p>
<h2>{{tr .Lang "Your choices"}}</h2>
<p>{{printf (tr .Lang "You can ask %s for a copy of your details, to correct them, or to delete them, and you can ask us to stop sending you offers at any time. Use the details on the") .Tenant}} <a href="{{.ContactURL}}">{{tr .Lang "contact page"}}</a>.</p>
<h2>{{tr .Lang "How long we keep them"}}</h2>
{{if .Retention.Disabled}}<p>{{printf (tr .Lang "Ask %s how long they keep your details.") .Tenant}}</p>{{else}}<ul>
<li>{{tr .Lang "Your driver's location during the trip:"}} {{if .Retention.Locations}}{{.Retention.Locations}} {{tr .Lang "days"}}{{else}}{{tr .Lang "kept until you ask us to delete it"}}{{end}}</li>
<li>{{tr .Lang "Chat and WhatsApp messages, after the conversation is closed:"}} {{if .Retention.Messages}}{{.Retention.Messages}} {{tr .Lang "days"}}{{else}}{{tr .Lang "kept until you ask us to delete it"}}{{end}}</li>
<li>{{tr .Lang "Which advert or link brought you to us:"}} {{if .Retention.Ads}}{{.Retention.Ads}} {{tr .Lang "days"}}{{else}}{{tr .Lang "kept until you ask us to delete it"}}{{end}}</li>
<li>{{tr .Lang "Bookings, payments and invoices: kept as long as the law requires for accounting."}}</li>
</ul>{{end}}
{{range .Own}}<p>{{.}}</p>{{end}}
{{else}}
<h1>{{tr .Lang "Contact"}}</h1>
<p class="muted">{{printf (tr .Lang "How to reach %s.") .Tenant}}</p>
{{if .WhatsApp}}<div class="card"><strong>WhatsApp</strong><br><a href="{{.WhatsApp}}">{{tr .Lang "Chat with us on WhatsApp"}}</a></div>{{end}}
{{if .Phone}}<div class="card"><strong>{{tr .Lang "Phone"}}</strong><br>{{.Phone}}</div>{{end}}
{{if .Email}}<div class="card"><strong>{{tr .Lang "E-mail"}}</strong><br><a href="mailto:{{.Email}}">{{.Email}}</a></div>{{end}}
{{if .Address}}<div class="card"><strong>{{tr .Lang "Address"}}</strong><br>{{.Address}}</div>{{end}}
<div class="card"><strong>{{tr .Lang "Booking"}}</strong><br>{{tr .Lang "Send a request and we will get back to you."}}<br><a class="btn" href="{{.RequestURL}}">{{tr .Lang "Request a booking"}}</a></div>
{{end}}
</main>
<footer><a href="{{.HomeURL}}">{{.Tenant}}</a> · <a href="{{.PrivacyURL}}">{{tr .Lang "Privacy"}}</a> · <a href="{{.ContactURL}}">{{tr .Lang "Contact"}}</a></footer>
</body></html>`))
