#!/usr/bin/env bash
# staging_smoke.sh — post-deploy verification for concierge-engine staging.
#
# Fail-loud, named checks, zero cleanup needed: the demo tenant slug carries
# a run timestamp, so re-runs never collide and never adopt a stale tenant.
#
#   CE_API=https://staging-api.example.com ./scripts/staging_smoke.sh
#
# Checks:
#   1. healthz
#   2. GA migration DRY-RUN — plans 6 entities, writes nothing
#   3. GA migration COMMIT — demo Lisbon tenant, v3 site seed
#   4. public site renders the v3 engine markers + migrated catalog
#   5. tenant-scoped catalog API serves the migrated services
set -euo pipefail
API="${CE_API:-http://localhost:8000}"
RUN="$(date +%s)"
SLUG="smoke-lisboa-$RUN"
PASS=0

# Optional ops reporting: if N8N_WEBHOOK_URL is set, the result of this run
# is POSTed to the n8n staging-smoke-reporter flow (ops/n8n/). Failure to
# report never fails the smoke itself.
report() {  # report <status> <check>
    [ -n "${N8N_WEBHOOK_URL:-}" ] || return 0
    curl -sf -m 5 "$N8N_WEBHOOK_URL" -H 'Content-Type: application/json' \
        -d "{\"status\":\"$1\",\"check\":\"$2\",\"slug\":\"$SLUG\",\"pass\":$PASS,\"api\":\"$API\",\"ts\":$RUN}" \
        >/dev/null 2>&1 || echo "  WARN: n8n report failed (ignored)"
}

ok()   { PASS=$((PASS+1)); echo "  PASS  $1"; }
die()  { echo "  FAIL  $1" >&2; report failed "$1"; exit 1; }

echo "== 1/5 healthz ($API)"
curl -sf "$API/healthz" >/dev/null && ok "healthz" || die "healthz unreachable"

BUNDLE=$(cat <<JSON
{
  "tenant": {"slug":"$SLUG","name":"Smoke Lisboa $RUN","currency":"EUR","country":"PT",
             "brand":{"whatsapp_number":"+351900000009"}},
  "services": [
    {"name":"Airport Transfer","vertical":"CHAUFFEUR_POINT_TO_POINT","base_minor":6500,"currency":"EUR","auto_quotable":true},
    {"name":"Sintra Private Tour","vertical":"PRIVATE_TOUR","base_minor":35000,"currency":"EUR"}
  ],
  "areas": [{"name":"Lisbon","polygon":[[38.69,-9.23],[38.80,-9.23],[38.80,-9.09],[38.69,-9.09]]}],
  "clients": [{"full_name":"Smoke Client","phone":"+3519$((RUN % 100000000))"}],
  "site": {"locales":["pt-PT","en"],"theme":{"preset":"noir-royale"}}
}
JSON
)

echo "== 2/5 GA migrate dry-run writes nothing"
DRY=$(curl -sf "$API/v1/platform/migrate/ga" -H 'Content-Type: application/json' \
  -d "{\"bundle\":$BUNDLE}")
echo "$DRY" | python3 -c 'import sys,json; r=json.load(sys.stdin); assert r["dry_run"] and r["would_create"]==6 and r["created"]==0, r' \
  && ok "dry-run plans 6, creates 0" || die "dry-run report wrong: $DRY"
curl -sf "$API/site/$SLUG/" >/dev/null 2>&1 && die "dry-run leaked a tenant site" || ok "no site after dry-run"

echo "== 3/5 GA migrate commit"
COMMIT=$(curl -sf "$API/v1/platform/migrate/ga" -H 'Content-Type: application/json' \
  -d "{\"dry_run\":false,\"bundle\":$BUNDLE}")
echo "$COMMIT" | python3 -c 'import sys,json; r=json.load(sys.stdin); assert r["created"]==6 and r["rejected"]==0, r' \
  && ok "commit created 6, rejected 0" || die "commit report wrong: $COMMIT"

echo "== 4/5 migrated site renders v3 engine"
SITE=$(curl -sf "$API/site/$SLUG/") || die "site 404 after commit"
for marker in "design-classic hero-fullbleed motion-" "Airport Transfer" "--on-accent:" "Lisbon"; do
  case "$SITE" in *"$marker"*) ok "site renders: $marker";; *) die "site missing: $marker";; esac
done

echo "== 5/5 catalog API (tenant-scoped)"
TENANT=$(curl -sf "$API/v1/platform/tenants" | python3 -c \
  "import sys,json; print([t['id'] for t in json.load(sys.stdin) if t['slug']=='$SLUG'][0])")
COUNT=$(curl -sf "$API/v1/catalog" -H "X-Tenant-ID: $TENANT" | python3 -c 'import sys,json; print(len(json.load(sys.stdin)))')
[ "$COUNT" = "2" ] && ok "catalog serves 2 migrated services" || die "catalog count $COUNT != 2"

echo
echo "STAGING SMOKE: $PASS checks passed (tenant $SLUG left in place for manual QA)"
report passed all
