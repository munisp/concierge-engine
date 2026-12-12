# Kafka tuning guide — Concierge Engine

## Role
Event backbone: outbox-forwarder publishes audit, webhook, analytics,
and AI-training events.  Lakehouse bronze polls the outbox HTTP feed —
it is NOT a direct Kafka consumer today; that path is deferred until
bronze needs sub-second freshness.

## Partitioning guidance

| Topic | Partitions | Replication | Rationale |
|---|---|---|---|
| `concierge.audit` | 6 | 3 | High-volume, append-only; partition by `tenant_id` hash for per-tenant read parallelism. |
| `concierge.webhooks` | 6 | 3 | Burst traffic on payout completion; partition by `booking_id` to preserve ordering per booking. |
| `concierge.analytics` | 4 | 3 | Lower volume; partition by event date for time-range scans in lakehouse. |
| `concierge.ai-training` | 2 | 3 | Lowest volume; large messages (conversation turns). |

**Do not over-partition.**  Each partition is a log directory on disk
and a consumer-thread slot.  Start with the numbers above and re-partition
only when consumer-lag > 30 s for >5 min.

## Producer tuning (outbox-forwarder Go side)

The forwarder is a Dapr pubsub producer today (no native sarama/segmentio
code).  When native Kafka is wired, these settings apply:

```go
// Batch size: 16 KB balances latency vs throughput.
// 1 KB = too chatty; 64 KB = noticeable latency on low-volume.
config.Producer.Flush.Bytes = 16384

// Linger: 10 ms groups small messages into batches.
// 0 ms = lowest latency but lowest throughput.
config.Producer.Flush.Frequency = 10 * time.Millisecond

// Retries: 3 with 100 ms initial backoff.
config.Producer.Retry.Max = 3
config.Producer.Retry.Backoff = 100 * time.Millisecond

// Idempotence: required for exactly-once outbox semantics.
config.Producer.Idempotent = true
config.Net.MaxOpenRequests = 1 // required for idempotence
```

## Server properties overlay

Apply these overrides to `server.properties` (or KRaft ` KraftServerConfig`):

```properties
# Log retention: 7 days for dev; 30 days for production (lakehouse bronze
# can replay).  Adjust based on disk budget.
log.retention.hours=168
log.retention.bytes=-1

# Segment size: 1 GB segments reduce file-handle count on high-volume topics.
log.segment.bytes=1073741824

# Min ISR: 2 of 3 replicas must ack before the producer gets success.
#   Prevents data loss on single-broker failure.
min.insync.replicas=2

# Default replication: every topic gets 3 replicas in production.
default.replication.factor=3

# Num network threads: 3 is enough for CE's producer-only workload.
num.network.threads=3
num.io.threads=8

# Socket settings: 256 KB buffers are generous for LAN/K8s CNI.
socket.send.buffer.bytes=262144
socket.receive.buffer.bytes=262144
socket.request.max.bytes=104857600
```

## Dapr pubsub specifics

Because the app layer uses Dapr sidecar (not native Kafka client), the
tuning surface is Dapr component metadata:

```yaml
# infra/dapr/pubsub-kafka.yaml additions:
metadata:
  - name: maxMessageBytes
    value: "4096"        # CE events are small JSON; guard against bloated AI-training messages
  - name: retryInterval
    value: "100ms"
  - name: retryMax
    value: "3"
```

Dapr pubsub does NOT expose linger/flush controls; if those matter,
native Kafka producer code is required (deferred to Phase 3 performance
hardening).
