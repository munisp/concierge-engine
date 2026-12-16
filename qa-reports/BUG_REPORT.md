# Bug report: Concierge Engine + LiveryOS (dev)

Run 12161526, 16 Dec 2026. Environment: dev, concierge.newfire.app (audited on core dev-c43, web dev-c25; fixes in core dev-c45, web dev-c28; re-test run 12161745) and liveryos.newfire.app.
Evidence: `qa-reports/evidence/` (observations.jsonl, shots/, pw-out-*/ traces). No application code was changed during the audit.

**Confirmed** = reproduced in the browser or through the API, with evidence. **Suspected** = seen but not fully proven.

| ID | Sev | Status | Title |
|---|---|---|---|
| BUG-01 | P1 | **Fixed (core dev-c44 / web dev-c26)** | Website booking requests reach no staff work queue |
| BUG-02 | P1 | **Fixed (core dev-c44)** | An unpaid quote can be confirmed as a booking through the API |
| BUG-03 | P2 | **Fixed (core dev-c45 / web dev-c27)** | Read-only viewer can download a client's full personal-data export |
| BUG-04 | P2 | **Fixed (core dev-c45 / web dev-c27)** | A stranger's booking is filed under an existing client when the phone number matches |
| BUG-05 | P2 | **Fixed (core dev-c45 / web dev-c27)** | Dispatcher and concierge can change the owner's AI autonomy setting |
| BUG-06 | P2 | Config: by design, see below | LiveryOS ops login opens User, Role, System Settings and Error Log |
| BUG-07 | P2 | **Fixed (core dev-c45)** | Public sites have no privacy, terms or contact page |
| BUG-08 | P3 | Config ready: run keycloak/setup.sh | Access token keeps working after sign-out |
| BUG-09 | P3 | **Fixed (core dev-c45)** | Same trip submitted again a minute later books twice |
| BUG-10 | P3 | Config ready: run keycloak/setup.sh | No "Forgot password" link on the sign-in page |
| BUG-11 | P3 | **Fixed (web dev-c27)** | Read-only viewer is shown Save / New / Generate buttons |
| BUG-12 | P3 | **Fixed (web dev-c27)** | Concierge desk shows raw AI guardrail text to staff |
| BUG-13 | P3 | **Fixed (core dev-c45)** | Second review on a trip returns 201 Created but saves nothing |
| BUG-14 | P3 | **Fixed (core dev-c45 / web dev-c27)** | 12 requests stuck in CAPTURING with no quote and no expiry |
| BUG-15 | P3 | **Fixed (core dev-c45)** | Review submit loads every assignment and booking of the business |
| BUG-16 | P3 | **Fixed for the console (gateway)**; LiveryOS open | Console pages (/capture, /track) and LiveryOS send no Content-Security-Policy |
| BUG-17 | P3 | Open: test data, not changed | Film Rehearsal: Lisbon business priced in NGN with Lagos areas (test data) |
| BUG-18 | P3 | **Fixed (web dev-c27)** | Leads (tablet + phone) and Campaigns (phone) scroll sideways |

---

## BUG-01 (P1) Website booking requests reach no staff work queue
- **Role:** guest (public site) → staff (any role)
- **Steps:** 1. Open `/site/marina-crest/request`, fill in the form, wait 3 s, send. 2. Note the reference on the "received" page. 3. Sign in as staff for that business. Look on Dispatch board, Concierge desk, Leads and Cases.
- **Expected:** a new request that staff can see and act on (quote, payment link). The guest page says "We send a secure payment link when we confirm."
- **Actual:** the request is stored (state AWAITING_PAYMENT) but appears on none of the four queues (W-08: 0/0/0/0). It is only reachable by searching the guest by name in Clients → 360.
- **Root cause (code):** `site_request.go` opens a WEB conversation, creates the request and an instant quote. No payment link is created. No one is notified, and the API has no endpoint that lists open requests (`GET /v1/requests/{id}` only).
- **Impact:** paying customers from the website are silently lost. The DB already holds 44 requests in AWAITING_PAYMENT.
- **Fix:** an "Open requests" queue (or put them on the Dispatch board as "awaiting payment"), plus a payment link sent to the guest, or a staff alert.
- **Evidence:** observations "A website booking request is visible in a staff work queue"; `shots/P-05-*`.
- **Regression test:** 03-workflows W-08.

## BUG-02 (P1) An unpaid quote can be confirmed as a booking through the API
- **Role:** any role with write scope (dispatcher, concierge, tenant-owner, platform-admin)
- **Steps:** 1. New booking → Get instant quote (do not pay). 2. `POST /v1/quotes/{quote_id}/confirm` with the staff token.
- **Expected:** refused until payment is captured (or allowed only for account/partner clients).
- **Actual:** 201 Created; the booking is CONFIRMED, goes to dispatch and has no payment (W-09, Film Rehearsal, quote bf2ba61b…).
- **Root cause:** `BookingService.Confirm` checks expiry, one-booking-per-request and KYC, but not payment. The comment says "paid/approved quote". No screen calls this route.
- **Data seen:** 31 direct CONFIRMED bookings in Demo Lagos have no captured payment. That is consistent with this path, but their origin is not proven.
- **Impact:** a staff member (or a stolen staff token) can confirm unpaid rides. Revenue control is bypassed.
- **Fix:** require a CAPTURED payment_intent, or an explicit "pay later / on account" flag with its own permission and audit.
- **Regression test:** 03-workflows W-09.

## Fixes for BUG-01 and BUG-02 (deployed to dev 16 Dec 2026)
- **BUG-01:** new `GET /v1/requests/open` lists requests in QUOTING or AWAITING_PAYMENT (guest, trip, price, origin: website/partner/staff/chat). The Dispatch board has a new **Waiting for payment** card on top. **Payment link** issues and copies the guest's link (same key as New booking, so there's one link per quote). On sandbox, **Record test payment** captures it and the trip moves to Bookings to dispatch. Verified: W-08 and W-10 pass on dev.
- **BUG-02:** `POST /v1/quotes/{id}/confirm` now confirms only a quote with a CAPTURED payment, or one from a bill-to-desk partner; otherwise 409 `payment_required`. A replay for an already-booked quote still returns its booking. Also closed a second route to the same bypass: the generic `POST /v1/payments/webhooks/{psp}` (staff token, no provider signature) now only moves **sandbox** payments; Stripe and Paystack keep their signed routes. Verified: W-09 returns 409 on dev.
- Tests: new `confirm_payment_test.go` and `open_requests_test.go`; 5 old tests now pay before confirming. All Go tests pass; regression W-01..W-06 passes on dev. `scripts/seed-demo.sh` now captures before confirming.
- Not changed: the 31 existing unpaid Demo Lagos bookings stay as they are.

## Fixes for BUG-03 to BUG-18 (deployed to dev 16 Dec 2026: core dev-c45, web dev-c28, gateway config)
- **BUG-03 / BUG-05 (owner-only):** the client data export (`GET /v1/clients/{id}/export`) and the AI autonomy dial (`PUT /v1/tenant/autonomy`) now need the owner scope (tenant-owner, platform-admin, or an owner key). The console hides the export button for other roles and disables the dial's Save with a note. Verified on dev (S-04): viewer, dispatcher and concierge get 403 on the dial, the owner gets 200. The viewer gets no export file (S-05). `PUT /v1/tenant` was left open to writers on purpose, because Studio and Growth save site settings through it.
- **BUG-04 (shared phone):** the public form only files a request under an existing client when the name matches too. Case, accents and a first name alone are ignored ("ines" = "Inês Carvalho"). Otherwise it makes a new client, and the request shows "⚠ same phone/e-mail as <name>" on Waiting for payment, plus a note in the conversation. Phone and e-mail lookups (e.g. WhatsApp) now return the oldest client, so the real owner of a number keeps it.
- **BUG-07:** every site now has `/privacy` and `/contact` pages, linked from the site footer and the booking form. Contact shows WhatsApp, plus phone, e-mail and address if the brand settings hold `contact_phone`, `contact_email` and `address`. The privacy page is the platform's standard notice. It makes no promise about how long records are kept, and terms of service still need the business's own text.
- **BUG-09:** the website idempotency key is now client + service + pick-up time + **day** (in the business's time zone). The same trip sent again that day is one request.
- **BUG-11:** for viewer and chauffeur, the console disables buttons that change data and shows "Your role can view but not change anything here". Verified on dev: 0 pages offer write buttons to the viewer.
- **BUG-12:** the Concierge desk shows a plain reason for each held AI reply (e.g. 'The AI mentioned "2027" but couldn't check it against the booking system.'). The raw text is under "Technical detail".
- **BUG-13 / BUG-15:** a second review on a trip returns the review already on file with 200 (verified on dev: W-04 API probe 200). The lookup reads assignment → booking → request directly instead of loading the whole business.
- **BUG-14:** requests in CAPTURING (no price yet) now show on Waiting for payment, with **Get price** and **Close** (with a confirm). There is still no automatic expiry: staff close stale ones. The 12 old ones on dev are now visible there.
- **BUG-16:** the gateway sends a Content-Security-Policy on every console page (/, /capture, /track, /partner …): own files only, plus Keycloak, OpenStreetMap tiles and Cloudflare's analytics beacon. Verified: 6 roles × 22 pages crawl with no CSP errors (C-01), and S-10 sees CSP on /capture. **LiveryOS is not changed** (Frappe app; open).
- **BUG-18:** wide tables scroll inside their card, long text wraps, and the Campaigns canvas no longer needs 420px. Verified: 0 of 22 pages scroll sideways at tablet and phone (C-02).
- **BUG-06 (not changed, by design):** `keycloak/setup.sh` (liveryos) deliberately gives liveryos.ops System Manager, so it is the business's admin login. For a least-privilege desk login, add one without System Manager: `keycloak/setup.sh user <username> <email> "<First Last>" "Sales User,Fleet Manager"` (needs KC_ADMIN_PASSWORD).
- **BUG-08 / BUG-10 (config ready, not applied):** `apps/concierge-engine-newwave-dev/keycloak/setup.sh` now sets a 5-minute access-token lifespan and turns the "Forgot password" link on (`--no-merge`, so no secrets are rewritten). It needs the Keycloak admin password, so you need to run it: `read -rs KC_ADMIN_PASSWORD; export KC_ADMIN_PASSWORD; ./setup.sh`. The reset e-mail only sends if realm `concierge` has SMTP settings.
- **BUG-17 (not changed):** Film Rehearsal test data (NGN prices, Lagos areas on a Lisbon business).
- **Re-test on dev (run 12161745):** 01-public 15/15 (each site now links 2 legal pages), 02-console-crawl 8/8 (C-02 passed after the dev-c28 Campaigns fix), 03-workflows 9/9 (W-08 finds the website guest on the Dispatch board), 05-security 12/12. Still flagged by S-11/S-12 until setup.sh is run: an old token after sign-out, and no Forgot password link. LiveryOS (04) was not re-run: it was not changed.
- **Tests:** new `qa_fixes_test.go` (shared phone, unpriced requests, privacy/contact pages, review once per trip), `samename_test.go` and `owner_scope_test.go`. The full Go suite passes, with and without `-tags pg`. tsc passes.

## BUG-03 (P2) Read-only viewer can download a client's full personal-data export
- **Role:** viewer (marina.viewer)
- **Actual:** lists all clients and downloads `/v1/clients/{id}/export`. The file holds client, preferences, requests, bookings, cases, conversations, attribution, outreach and consent history (S-05).
- **Expected:** exports (a GDPR Art. 15 file) limited to owner, or a "privacy" permission.
- **Fix:** add an export scope; audit every export.

## BUG-04 (P2) A stranger's booking is filed under an existing client when the phone matches
- **Steps:** submit the public form with a phone number that already belongs to a client, under a different name.
- **Actual:** the request is attached to the existing client and the new name is dropped. Seen twice: S-08's first run, "QA XSS…" filed under "QA Unpaid…".
- **Impact:** anyone who knows a client's number can add trips to that client's history. Staff then see the wrong person and contact the wrong guest.
- **Fix:** if the name differs, create a new client or flag the match for staff review; never merge silently from a public form.

## BUG-05 (P2) Dispatcher and concierge can change the AI autonomy setting
- `PUT /v1/tenant/autonomy` returns 200 for marina.dispatcher and marina.concierge (S-04). The setting governs how freely the AI answers guests; it reads as an owner setting.
- **Fix:** require tenant-owner. (The test sent the value already stored, 0, so nothing changed.)

## BUG-06 (P2, suspected) LiveryOS ops login opens system admin pages
- liveryos.ops opened `/app/user`, `/app/role`, `/app/system-settings` and `/app/error-log` with no permission message (L-04).
- **Not verified:** whether the pages showed data or could save. Check the role's permissions in Frappe Role Permission Manager.

## BUG-07 (P2) Public sites have no privacy, terms or contact page
- None of the 4 sites (demo-lagos, marina-crest, marina-crest-chauffeurs, tejo-luxe) links a privacy notice, terms or contact page; only wa.me (P-03).
- The booking form collects name, phone and email. Tejo Luxe is in Portugal (GDPR Art. 13 notice required).

## BUG-08 (P3) Access token keeps working after sign-out
- After Sign out, the console asks for sign-in again (pass), but the old bearer token still calls the API until it expires (S-11).
- Normal for JWTs, but keep the token lifetime short (Keycloak access-token lifespan), or check the session.

## BUG-09 (P3) Same trip submitted again a minute later books twice
- The idempotency key is client + service + pickup + **minute**. A double click is caught; a resubmit a minute later makes a second request ("QA Double" ×2).

## BUG-10 (P3) No "Forgot password" link
- Keycloak realm `concierge` sign-in page has no reset link (S-12). Wrong password and unknown user give the same message (good).

## BUG-11 (P3) Viewer is shown write buttons
- The viewer sees: Remove vetting (/dispatch), New sequence, Generate monthly invoice, Add vehicle / Add FAQ (/studio), New business / Import (/onboarding), Save (/settings, /admin). The server refuses them (403), so this is UX only.

## BUG-12 (P3) Concierge desk shows raw guardrail text
- A handoff shows internal text such as "factuality: numeric claim '2027' not in tool outputs" to staff. Translate it into plain words ("AI held this reply: it mentioned a date it couldn't verify").

## BUG-13 (P3) Second review returns 201 but saves nothing
- `POST /v1/track/{token}/review` again → 201. The DB keeps one review (unique tenant+assignment, ON CONFLICT DO NOTHING). Return 409 or the existing review.

## BUG-14 (P3) Requests stuck in CAPTURING
- 12 requests in CAPTURING with no quote, never updated; the oldest is from 12 Dec. No expiry or clean-up.

## BUG-15 (P3, suspected) Review submit loads the whole business
- `submitTrackReview` lists every assignment and every booking of the business to find one client (9,400+ bookings on dev). Slow at scale; use a direct join.

## BUG-16 (P3) Missing Content-Security-Policy
- Public sites send CSP. The console (/capture, /track) and LiveryOS do not. HSTS, X-Frame-Options and nosniff are present everywhere.

## BUG-17 (P3) Test-data quality in Film Rehearsal
- Lisbon time zone, but prices in NGN and Lagos areas on its site. "6181 clients served." Confusing for demos, not a code bug.

## BUG-18 (P3) Console pages scroll sideways on small screens
- C-02: at 768px, /leads is 951px wide. At 390px, /leads is 945px and /sequences is 436px (a `.card` with a `.muted` paragraph). The other 20 pages fit, and the menu button opens the navigation at both sizes.
- Fix: wrap the Leads table in `overflow-x:auto` and let long text in the Campaigns card wrap.
