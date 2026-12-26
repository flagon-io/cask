# Engineering playbook alignment

Cask adopts the [syntaqx engineering playbook](https://www.syntaqx.com/docs) as the default for new design and code. The project remains an edge preview; this page records implemented standards and intentional compatibility constraints rather than claiming certification.

## Implemented in the notifications milestone

| Practice | Cask implementation |
| --- | --- |
| [Service boundaries](https://www.syntaqx.com/docs/architecture/service-boundaries) | One deployment by default; explicit HTTP contracts, no cross-domain persistence access, independently deployable composition roots. CI rejects cross-domain implementation imports. |
| [Events](https://www.syntaqx.com/docs/architecture/events) | Atomic request/outbox commit, CloudEvents binary HTTP, UUIDv7 event IDs, RFC 3339 UTC times, durable receipt deduplication, acknowledgements only after persistence; checked-in generated event schema. |
| [Background jobs](https://www.syntaqx.com/docs/architecture/background-jobs) | One independently retryable destination delivery per event; bounded queue, single worker, status/history, dead letters, deliberate retry. Preserve the event-time media title as an intentionally immutable, minimal snapshot. |
| [Retries](https://www.syntaqx.com/docs/architecture/retries-and-timeouts) | Explicit connect and total timeouts; jittered backoff and capped delivery attempts; honor Discord rate-limit delays; invalid webhook credentials disable a destination. Internal outbox handoff retains unacknowledged facts and keeps retrying with a capped interval. |
| [API principles](https://www.syntaqx.com/docs/api-design/principles) and [JSON fields](https://www.syntaqx.com/docs/requests/json-conventions) | Huma-generated OpenAPI, typed client, snake_case new notification fields, UUIDv7 resource IDs, bare resource representations, 202 asynchronous actions, 204 deletion, conditional PUT with ETag and 412/428, correlation Request-Id header and internal propagation. |
| [Commits and review](https://www.syntaqx.com/docs/development/commits-and-reviews) | Conventional Commits, check-generated artifacts, short-lived feature branches/PRs, test evidence, green CI gating images and archives. Human maintainers retain ownership of every change. |

## Library browsing and pagination

Follow the [pagination guide](https://www.syntaqx.com/docs/requests/pagination). Start with `GET /api/v1/catalog/titles?group_titles=true&limit=25` for a bare array. Library, Requests and Wanted follow the supplied `Link` header URLs for `next` and `prev`. Missing relations mark the end of a walk. Change filters by starting a new walk. The limit defaults to 25 and has a maximum of 100. Invalid, expired or mismatched cursors return 422. Cursors expire after an hour. Authorization is checked on each request.

- Library groups clear matches, filters the resulting titles and orders them before seeking by sort values and ID. Each catalog snapshot reuses up to four sorted index lists. A cold query still scans the snapshot. Cached page seeks use binary search. Inserts and deletions around a boundary do not shift an offset. A change to a title’s sort key or identity can move it across the boundary.
- `/api/v1/catalog/inventory`, `/api/v1/requests` and `/api/v1/monitors` preserve their v1 response shapes, including inexpensive in-memory totals, and accept legacy offsets separately for existing consumers. These views include source status and playback history, quotas or follow state. Paging links always use cursors. Requests sort by creation time and ID. Monitors sort by air date, title, season, episode and ID.
- Discover and release search also follow gateway-generated `Link` URLs. TMDB uses page numbers up to 500. Indexers use offsets up to 5,000 and return up to 50 results per source. They cannot guarantee stable positions when the upstream feed changes.

## Hybrid fulfillment

- New fulfillment jobs have UUIDv7 identities, revisioned state, snake_case public fields, conditional PUT commands, bounded retries and terminal status visible to the request owner. Approval and its job are atomic; no downstream availability is needed to approve. Catalog is the only domain that holds manager credentials and performs external writes, through a private HTTP contract.
- Jobs pin the route revision and connection binding. A persisted in-flight claim transitions to read-only reconciliation following a crash; unknown external outcomes never automatically trigger another create. Admin-only route selection and queued historical fulfillment are enforced at both the gateway and domain boundary.

## Deliberate constraints and follow-up

- The existing public gateway and clients use `/api/v1`, camelCase legacy fields, and some legacy opaque identifiers. Keep existing consumers and files functional. Migrate to header-selected API versions and a consistent snake_case surface through explicit compatibility adapters, not a flag-day change. New notification resources use snake_case and UUIDv7; the legacy discovery settings response adds its backlog field in the existing style.
- The notifications overview is a bounded dashboard projection, not a generic collection endpoint. Delivery history currently retains the latest 250 terminal records, with pending work preserved. Expand to cursor-paginated operational history before longer retention or very large libraries.
- Notification and discovery state are atomic single-writer files for the single-instance edge preview. This avoids introducing a database server just to stand Cask up. Move each domain independently to a durable transactional database with migrations and retention policy before supporting replicas or unlimited history.
- Discovery stores daily movie subscriptions in the optional `movie_following` array in `/config/discovery/state.json`. Older files load with no subscriptions. Each check commits the new monitors, jobs and remembered movie IDs in one state write. Back up the config volume before upgrading. Before downgrading, stop all movie subscriptions in Wanted. Older versions can drop the array when rewriting state and cannot resume those subscriptions.
- Public TMDB lists and collections now accept 500 entries. Personal watchlists still hold 100 bookmarks. Their optional following.baseline array can hold 500 identities with the existing schema. Before downgrading, stop following any personal lists with more than 100 identities. Older builds reject those baselines at startup. Upgrade Catalog before Discovery in split deployments so large movie selections can use one fresh availability check.
- Discord's ordinary incoming webhook API does not supply a caller-controlled idempotency key. Cask deduplicates its internal handoff and queue creation, but external duplicate messages are possible after an ambiguous response or crash. No exact-once claim.
- Request IDs are generated at the gateway and propagated on internal synchronous calls. Event IDs correlate the asynchronous handoff. Full distributed tracing, alerting, audit retention, API-wide idempotency keys and version negotiation remain tracked hardening work.
- Release remains an edge preview until validation against live media servers and a real Unraid installation. Native acquisition, library ownership transfer and destructive actions require their own review and safe migration tests.
