# Executive summary: Concierge Engine + LiveryOS QA audit

**Date:** 16 Dec 2026 · **Environment:** dev (concierge.newfire.app, liveryos.newfire.app) · **Run id:** 12161526

## Verdict
**Readiness 71 / 100: NOT ready for public launch; fine for continued demos and pilots with known staff.**
Two P1 bugs block a public launch, whatever the score.

1. **Website bookings are lost** (BUG-01). A guest who books on the public site gets a reference and is told a payment link is coming, but the request appears on no staff screen.
2. **A booking can be confirmed without payment** (BUG-02). Any staff role with write access can confirm an unpaid quote through the API.

## What works (tested in a real browser)
- Staff booking end to end: quote → test payment → confirmed → dispatched → chauffeur's 5 status steps → guest tracking page updates at each step → review saved.
- Hotel partner desk: book a car, see it under Rides and on the monthly statement; staff see it on the dispatch board, confirmed without payment. The hotel cannot see the agency's rides.
- Business isolation: a business user cannot switch business or read another business's client by id. Forged tokens, forged gateway headers and tampered signed links are all refused.
- No script injection ran anywhere (guest name, pickup, notes); injection-looking searches are harmless.
- 6 roles × 22 console pages: no script errors and no failed requests.
- Public sites: links, images, booking form and server-side validation all pass at desktop, laptop, tablet and phone sizes.
- LiveryOS: Keycloak sign-in, all main pages, sign-up disabled, a visitor who isn't signed in is refused, sign-out works.

## Findings
- **P1:** 2
- **P2:** 5: viewer can export a client's full data file; a phone match attaches a stranger's booking to an existing client; dispatcher can change the owner's AI setting; LiveryOS ops may reach admin pages (suspected); no privacy, terms or contact page.
- **P3:** 11 (see BUG_REPORT.md)

## Not tested (see BLOCKED_TESTS.md)
- Real payments, WhatsApp, SMS and email delivery (sandbox on dev).
- Self-registration (disabled by design).
- Load and performance.
- Firefox and Safari.
- Full accessibility audit.

## Next steps
1. Fix BUG-01 and BUG-02, then re-run `tests/e2e-audit` (W-08, W-09 turn green).
2. Fix BUG-03, BUG-04 and BUG-05, and add privacy and terms pages.
3. Run a load test and cross-browser checks before launch.
