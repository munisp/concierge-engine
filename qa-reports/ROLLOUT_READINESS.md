# Rollout readiness

## Can this platform be rolled out to the public tomorrow?
**Decision: NO-GO for public launch. GO for continued demos and pilots with known businesses, with staff watching.**

The score is 71/100, but two P1 bugs decide the answer on their own:
- **BUG-01:** website bookings land on no staff screen. Guests are promised a payment link that never comes.
- **BUG-02:** staff can confirm an unpaid booking through the API.

## Score
| Area | Weight | Score | Why |
|---|---|---|---|
| Core functionality | 25 | 19 | Staff booking, dispatch, chauffeur, tracking, review, partner desk all pass; website intake is broken |
| User journeys | 20 | 15 | 10 of 12 journeys pass; J1 partial; J12 blocked by design |
| Data integrity | 15 | 10 | Tenant links all clean; unpaid confirmed bookings, phone-match merging, 1 orphan payment |
| Security | 15 | 11 | Isolation, tokens, XSS, injection all pass; viewer export, AI-dial permission, LiveryOS admin pages, no CSP |
| UX | 10 | 7 | Clear ride flow; no legal pages, write buttons for viewers, raw guardrail text |
| Error handling | 10 | 8 | 0 script errors in 132 page loads; server validation good; misleading 201 on a duplicate review |
| Test coverage | 5 | 1 | Chromium only; no load, cross-browser or accessibility testing |
| **Total** | **100** | **71** | |

## Before launch (required)
1. Fix BUG-01: an open-requests queue plus a payment link or staff alert. Re-run W-08.
2. Fix BUG-02: confirm only with a captured payment or an explicit on-account permission. Re-run W-09.
3. Fix BUG-03 and BUG-05 (permissions), and BUG-04 (phone merge from the public form).
4. Privacy notice, terms and contact page on every public site (BUG-07).
5. Re-run the whole `tests/e2e-audit` suite and a load test on the hotel booking path.

## Ready now
- Tenant isolation and signed-link security.
- The staff-led ride from booking to review.
- The hotel and agency partner desks with monthly statements.
- LiveryOS sign-in and data views.

## Remaining uncertainty
- Load: core-api runs a single replica on dev.
- Real payment and messaging providers.
- Firefox and Safari.
- Accessibility.
- Whether LiveryOS ops can actually change admin settings (BUG-06).
