# Test cases and results

Automated suite: `tests/e2e-audit/` (Playwright 1.63, Chromium). Run it:

```
cd ~/Documents/concierge-engine
export QA_RUN=$(date +%m%d%H%M) NODE_PATH=~/Documents/ProspectFlow/node_modules
~/Documents/ProspectFlow/node_modules/.bin/playwright test -c tests/e2e-audit
```
Logins are read from `~/.concierge-dev-login` and `~/.liveryos-dev-login` and are never printed.

| ID | Title | Result |
|---|---|---|
| P-01 | Platform root opens staff sign-in | Pass (finding: no product page) |
| P-02 | Keycloak self-registration | Blocked by design |
| P-03 | 4 public sites: links, anchors, images, legal pages | Pass; no legal pages (BUG-07) |
| P-04 | Book now goes to the public form | Pass |
| P-05 | Guest books on Film Rehearsal; staff find the client | Pass |
| P-06 | Server validation: phone, email, past date, 51 guests, 2 years ahead | Pass |
| P-07 | Double click sends one request | Pass |
| P-08 | Unknown site or service → 404 | Pass |
| P-09 | Public pages at 4 screen sizes | Pass |
| C-01 | 6 roles × 22 console pages | Pass: 0 script errors, 0 failed requests |
| C-02 | Console at tablet and phone sizes | **Fail (BUG-18):** /leads at both sizes and /sequences on phone scroll sideways; the menu works |
| W-01 | Staff booking + sandbox payment | Pass |
| W-02 | Dispatch assign + chauffeur link + reload | Pass |
| W-03 | Chauffeur 5 steps, guest page follows | Pass |
| W-04 | Guest review saved | Pass |
| W-05 | Client 360 | Pass |
| W-06 | Hotel desk booking → staff dispatch | Pass |
| W-08 | Website request visible to staff | **Fail (BUG-01)** |
| W-09 | Unpaid quote confirm via API refused | **Fail (BUG-02)**; the test records the finding and doesn't fail on it |
| L-01 | LiveryOS sign-up off, visitor not signed in is refused | Pass |
| L-02 | LiveryOS Keycloak sign-in | Pass |
| L-03 | LiveryOS main pages | Pass (7/7) |
| L-04 | Ops vs system admin pages | Finding (BUG-06) |
| L-05 | LiveryOS sign-out | Pass |
| S-01 | No token / forged gateway / unsigned JWT → 401 | Pass |
| S-02 | X-Tenant-ID ignored for business users | Pass |
| S-03 | Other business's client by id (5 probes) | Pass (404s; preferences returns an empty list) |
| S-04 | Role write matrix | Pass for viewer; finding BUG-05 |
| S-05 | Viewer export | Finding (BUG-03) |
| S-06 | Partner token on staff routes → 403 | Pass |
| S-07 | Forged track/trip/portal/quote tokens → 403 | Pass |
| S-08 | Stored XSS via guest name/pickup/notes | Pass (nothing ran) |
| S-09 | Injection-looking search | Pass |
| S-10 | Security headers | Pass (CSP gaps, BUG-16) |
| S-11 | Sign-out; old token | Pass / finding (BUG-08) |
| S-12 | Wrong password vs unknown user, Forgot link | Pass / finding (BUG-10) |

Test-suite fixes made during the audit (tests only, never the app): the double-click method, browser validation switched off to reach the server checks, the 360 link, the S-03 judgement by response body, unique phone numbers, S-04 writing the value already stored.
