# Discovery request lifecycle events (v1)

The discovery service commits the state transition and durable outbox record atomically. Its relay sends `POST /v1/events` to the notifications service over authenticated internal HTTP. The envelope is CloudEvents 1.0 binary mode:

| Header | Value |
|---|---|
| ce-specversion | 1.0 |
| ce-id | UUIDv7, stable across retries |
| ce-source | /discovery |
| ce-type | request.submitted, request.approved, request.declined, request.cancelled, request.imported |
| ce-subject | Existing opaque request ID |
| ce-time | RFC 3339 UTC occurrence time |
| Content-Type | application/json |

The body follows [request.v1.json](request.v1.json). The schema is generated from the Go contract; CI checks the checked-in result. New optional fields are compatible. Breaking changes require a new event type/version and an explicit migration. The consumer may ignore unknown fields. Approval is a decision, not fulfillment.

`request.imported` records publication of a movie for an approved request. Its occurrence time is the completion time. The data still describes the approved request at version 1 for automatic approval or 2 for manual approval. Use `ce-type` to distinguish fulfillment and `ce-id` for deduplication. The event shares a commit with the completed job. Failed imports, direct monitors, manager delegation and episode imports do not emit it.

For a rolling split-service update, upgrade notifications before discovery. An older notifications service rejects the new event type and the discovery outbox retains it for retry. Existing destinations keep their subscriptions until an administrator selects **Movie imported**.

The consumer deduplicates by event ID with a payload hash, atomically creating eligible per-destination deliveries. Idempotent replay acknowledges existing work; a duplicate ID with conflicting data is rejected. Outbox records are removed only after the consumer acknowledges persistence. The worker orders queued events by request and destination, allowing other requests/destinations to progress when a delivery is backing off.
