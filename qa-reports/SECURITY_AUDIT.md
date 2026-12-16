# Security audit

## Passed
| Check | How | Result |
|---|---|---|
| No token | API calls with no token, with X-Tenant-ID, with forged X-CE-Gateway, with unsigned JWT | 401 for all |
| Business switching | Business user sends another business's X-Tenant-ID | Ignored, own business returned |
| IDOR | Demo Lagos owner asks for a Marina Crest client: GET, 360, export, PATCH | 404; preferences returns `[]` |
| Platform listing | Non-admin roles on /v1/platform/tenants | 403 |
| Partner token | Hotel desk token on /v1/clients, /v1/tenant, /v1/bookings, /v1/partners, /v1/catalog | 403 |
| Partner isolation | Hotel desk sees the agency's rides? | No |
| Signed links | Forged /v1/track, /v1/trips, /v1/portal, /quote tokens | 403 |
| Stored XSS | Script in guest name, pickup, notes; viewed in Clients 360, Dispatch, Leads, Concierge desk | Nothing ran |
| Injection | `' OR 1=1 --`, `%`, `_`, `\`, `"; DROP TABLE…` in client search | Normal results |
| User enumeration | Wrong password vs unknown user | Same message |
| Brute force | Keycloak brute-force protection on | Only one wrong attempt made, to avoid locking the account |
| Headers | HSTS (2 years, preload), X-Frame-Options SAMEORIGIN, nosniff, strict referrer | Present |
| Sign-up | Keycloak registration and Frappe sign_up | Both disabled |
| LiveryOS visitor (not signed in) | /api/resource/Livery Ride, Driver, get_logged_user | 403 |
| Spam guards | Honeypot field and 3 s minimum on the public form | Fake success, nothing saved |

## Findings
| ID | Sev | Finding |
|---|---|---|
| BUG-02 | P1 | Write-scope staff can confirm an unpaid quote via API |
| BUG-03 | P2 | Viewer downloads full personal-data export of any client |
| BUG-04 | P2 | Public form attaches requests to an existing client by phone alone |
| BUG-05 | P2 | Dispatcher/concierge can change the AI autonomy dial |
| BUG-06 | P2 | LiveryOS ops opens User/Role/System Settings/Error Log (suspected) |
| BUG-08 | P3 | Access token valid after sign-out until expiry |
| BUG-16 | P3 | No CSP on console pages or LiveryOS |
| BUG-11 | P3 | Viewer sees write buttons (server refuses) |

## Database
- Row-level security is on for 54 tables. Off for: device_tokens (0 rows), farm_in_records, liveryos_affiliate_statements, liveryos_farm_ins, liveryos_seen_events, tenants. The app user `concierge` is not superuser and has no BYPASSRLS. **Suspected:** farm_in_records and liveryos_farm_ins hold tenant data without RLS; isolation there depends on the queries alone. Not exploited.

## Not tested
CSRF (the API uses bearer tokens, not cookies), SSRF, file-upload abuse on the photo song, rate limits, dependency CVEs, TLS configuration, secrets in images.
