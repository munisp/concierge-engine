# Dapr, Permify, Fluvio — tuning & placement notes

## Dapr (pubsub + statestore sidecar)

**Current state:** K8s pod annotations only (`dapr.io/enabled: "true"`).
Zero application code calls Dapr APIs.  The pubsub-kafka and state.redis
components are YAML declarations in `infra/dapr/`.

**What batching / tuning looks like when adopted:**

```yaml
# infra/dapr/pubsub-kafka.yaml additions for production throughput:
apiVersion: dapr.io/v1alpha1
kind: Component
metadata:
  name: domain-events
spec:
  type: pubsub.kafka
  metadata:
    # Existing: brokers, consumerGroup, authType
    - name: maxMessageBytes
      value: "4096"
    - name: consumeRetryInterval
      value: "100ms"
    - name: disableTls
      value: "true"   # dev only; production use TLS
    - name: batchSize
      value: "100"    # Dapr sidecar batches 100 messages before app callback
    - name: batchTimeout
      value: "1s"
```

**Statestore (Redis) batching:**
Dapr statestore does NOT natively batch `StateItem` writes.  For bulk
idempotency-key insertion (payout batch), use:
- Dapr transaction API (multi-item atomic) if Redis supports it, OR
- Native `redis-rs` / `go-redis` pipeline (faster, but loses Dapr abstraction).

**When to abandon Dapr abstraction:**
If p99 pubsub latency > 50 ms (measured via Dapr sidecar metrics),
switch to native Kafka client (sarama/segmentio) for the hot path.
Keep Dapr for statestore and secrets (lower call volume).

---

## Permify (Zanzibar-style authorization)

**Current state:** ABSENT — score 0.  No code, no compose, no policy.

**Where it slots if adopted:**
1. **Schema:** Define tenant-scoped relations:
   ```
   entity tenant { relation admin @user }
   entity booking { relation owner @user; relation tenant @tenant }
   ```
2. **Client:** Add `permify-rs` (Rust) or HTTP client to core-api
   middleware, sitting AFTER Keycloak JWT validation but BEFORE
   the domain handler.
3. **Check pattern:**
   ```go
   // middleware/authz.go
   if !permifyClient.Check(ctx, userID, "booking:read", bookingID) {
       return ErrForbidden
   }
   ```
4. **Deployment:** Sidecar per core-api pod or standalone service
   with gRPC.  Permify uses Postgres as its datastore — can share
   the same Postgres cluster with a dedicated database `permify`.

**Alternative:** SpiceDB (AuthZed) has better horizontal scaling
and is CNCF-backed.  Evaluate both when the un-defer trigger hits
(>10 tenants with cross-tenant sharing).

---

## Fluvio (Rust streaming)

**Current state:** EVALUATED, NOT ADOPTED — honest deferred-register entry.
Kafka covers every streaming surface.  See `docs/deferred-register.md`.

**Revisit threshold:**
- Edge/offline streaming: first-party device ingestion (GPS trackers
  on vehicles) that must buffer locally and sync when connectivity
  returns.  Kafka requires constant connectivity; Fluvio's WASM
  smart modules can run on-device.
- Cost: Fluvio's per-stream overhead is ~1/10th of Kafka's at
  <100 messages/sec per partition.  If CE scales to 10k low-volume
  IoT streams, Fluvio becomes cheaper.

**Migration path if adopted:**
1. Deploy Fluvio cluster (3x SC, 2x SPUs).
2. Mirror `concierge.audit` and `concierge.analytics` topics to
   Fluvio streams for side-by-side validation.
3. Migrate IoT ingestion path first (highest Fluvio fit).
4. Keep Kafka for money topics (`funds.commands`, `funds.settlements`)
   — the KEDA ecosystem is mature there.
