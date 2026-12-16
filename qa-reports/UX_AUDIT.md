# UX audit

## Good
- The ride journey reads clearly for every party: the guest page changes heading at each step ("On the way to you" → "Journey complete"), and the chauffeur sees only the next valid buttons.
- Times show in the business's own time zone ("Pickup time (Lagos time)").
- The hotel desk explains the account model in one line ("Rides go on your monthly account: no card at booking"), and its booking confirmation tells the hotel what happens next.
- Public sites work from phone to desktop with no sideways scroll; booking form errors keep the guest's entries.

## Problems
| Sev | Issue | Where |
|---|---|---|
| P1 | The guest is promised a payment link that never comes (BUG-01) | public form "received" page |
| P2 | No privacy, terms or contact page; the only contact is WhatsApp | all public sites |
| P3 | Platform root goes straight to staff sign-in: no product page for a visitor | concierge.newfire.app |
| P3 | Leads (tablet, phone) and Campaigns (phone) scroll sideways (BUG-18); the other 20 console pages fit | /leads, /sequences |
| P3 | Viewer sees Save / New / Generate buttons that fail with 403 | /settings, /studio, /onboarding, /corporate, /sequences, /dispatch |
| P3 | Raw AI guardrail text on the Concierge desk | /console |
| P3 | Clients list shows nothing until you type and press Search | /clients |
| P3 | No "Forgot password" on the sign-in page | Keycloak |
| P3 | "Marina Crest Chauffeurs" (Lagos) vs "Film Rehearsal" using slug `marina-crest` | names / URLs |
| P3 | The Site Studio page tries to load the Cloudflare beacon and CSP blocks it (console noise) | /studio |

## Not covered
Keyboard-only navigation, screen reader, colour contrast, and Firefox/Safari rendering (see BLOCKED_TESTS.md).
