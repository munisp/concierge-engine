# Feature inventory

Built from the running app (sidebar, public routes) and the code (`web/console/src/pages`, `services/core-api/internal/server`). "Tested" means exercised in this audit.

## Public (no sign-in)
| Surface | Path | What it does | Tested |
|---|---|---|---|
| Business website | `/site/{slug}/` | Server-rendered site per business, no scripts | Yes: links, images, 4 sizes |
| Booking form | `/site/{slug}/request` | Guest asks for a ride; spam guards (honeypot, 3 s); instant price | Yes: book, validation, dbl-click, XSS |
| Lead capture redirect | `/capture?tenant=` (nginx) | Redirects to the booking form | Yes |
| Guest tracking | `/track?token=` | Live status, map, soundtrack, photo song, review | Yes: status steps, review |
| Chauffeur trip page | `/chauffeur?token=` | Trip details, status buttons, location sharing, photo song | Yes: all 5 steps |
| Partner desk | `/partner` (Keycloak) | Hotel/agency: Book a car, Rides, Monthly statement | Yes |
| Client portal / quote | `/v1/portal/{token}`, `/quote/{token}` | Signed links | Forged-token refusal only |
| Embed, sitemap | `/embed/{slug}`, `/sitemap.xml` | Widget, SEO | Load only |

## Staff console (Keycloak realm `concierge`)
| Group | Page | Route | Tested |
|---|---|---|---|
| Bookings | New booking | /capture | Yes: full flow |
| | Concierge desk | /console | Crawl; seen handoff queue |
| | Dispatch board | /dispatch | Yes: assign, chauffeur link, client link |
| | Cases | /cases | Crawl |
| | KYC checks | /kyc | Crawl |
| Money & service | Receipts & SLA | /receipts | Crawl |
| | Aging | /aging | Crawl |
| | Geo | /geo | Crawl |
| Clients & growth | Clients (+360) | /clients | Yes: search, 360 |
| | Leads | /leads | Crawl |
| | Campaigns | /sequences | Crawl |
| | Referrals | /referrals | Crawl |
| | Corporate | /corporate | Crawl |
| | Growth | /growth | Crawl |
| | Insights | /insights | Crawl |
| Supply | Partners (statements) | /partners | Crawl |
| | Catalog | /catalog | Crawl; write probe |
| Business | Site Studio | /studio | Crawl |
| | Integrations | /integrations | Crawl |
| | Setup (onboarding, New business, imports) | /onboarding | Crawl |
| | Settings | /settings | Crawl |
| | Admin (name, AI autonomy) | /admin | Crawl; autonomy probe |

"Crawl" = opened by 6 roles at desktop size; no script errors, no failed requests. Its forms were not submitted.

## LiveryOS (Frappe / ERPNext, liveryos.newfire.app)
Livery Ride, Driver, Vehicle, Sales Order, Sales Invoice, Customer. All lists and the new-ride form were opened as liveryos.ops. Sign-up is disabled.

## Integrations seen (not exercised for real)
Payments: sandbox PSP on dev (Flutterwave/Paystack in prod config). WhatsApp, e-mail (Resend), ACE-Step music server, gemma4 vision, ERPNext loop, LiveryOS hand-off.
