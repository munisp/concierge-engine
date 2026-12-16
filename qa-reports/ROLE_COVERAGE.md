# Role coverage

Roles come from `services/core-api/internal/rbac/rbac.go` and the Keycloak realm `concierge`. The sidebar shows every page to every role; the server enforces access.

| Role | Scopes | Login used | Crawl (22 pages) | Write probes | Journeys |
|---|---|---|---|---|---|
| platform-admin | all, any business | platform.admin | 0 errors | Allowed | J2–J7, J9 |
| tenant-owner | read, write, webhooks | marina.owner, lagos.owner | 0 errors | Allowed | IDOR probes |
| concierge | read, write | marina.concierge | 0 errors | Allowed (incl. AI dial, BUG-05) | n/a |
| dispatcher | read, write | marina.dispatcher | 0 errors | Allowed (incl. AI dial, BUG-05) | n/a |
| viewer | read | marina.viewer | 0 errors; sees write buttons | **Refused (403)** | Export allowed (BUG-03) |
| chauffeur | no login; signed link | link from Dispatch | n/a | Status steps only | J4 |
| partner (hotel/agency) | /v1/partner/* only | rehearsal.miradouro | n/a | Staff routes 403 | J8 |
| guest | signed tracking link / public form | none | n/a | Forged links 403 | J1, J5, J6 |
| LiveryOS ops | Frappe roles | liveryos.ops | 7 pages OK | not attempted | J10 |

## Role × action matrix (what was proven)
| Action | viewer | dispatcher | concierge | owner | admin | partner |
|---|---|---|---|---|---|---|
| Read clients | ✓ | ✓ | ✓ | ✓ | ✓ | ✗ 403 |
| Export client data | ✓ (BUG-03) | ✓ | ✓ | ✓ | ✓ | ✗ |
| Create catalog item | ✗ 403 | ✓ (422 empty body) | ✓ | ✓ | ✓ | ✗ |
| Change AI autonomy | ✗ 403 | ✓ (BUG-05) | ✓ (BUG-05) | ✓ | ✓ | ✗ |
| List all businesses | ✗ | ✗ | ✗ | ✗ | ✓ | ✗ |
| Another business's data | n/a | n/a | n/a | ✗ 404 | ✓ by design | ✗ |

Not covered: atlantico.desk (agency) and miradouro.desk (Marina Crest's own hotel), which have the same role as the hotel login tested; lagos.dispatcher.
