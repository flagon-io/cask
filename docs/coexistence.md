# Coexistence and progressive migration

Cask is a native media control plane, not a permanent wrapper around other applications. Nevertheless, installing Cask must not require a clean slate, media relocation, or a big-bang migration. Existing applications are integrations, not mandatory runtime dependencies.

## Adoption workflow

1. **Connect:** register existing Radarr, Sonarr, Lidarr, Readarr, Prowlarr, Bazarr, Seerr, Tdarr/other processors, transfer clients, and media servers using explicitly configured endpoints and credentials. Check connectivity and adapter capabilities.
2. **Observe:** reconcile read-only inventories, external identifiers, monitored state, policies, paths, indexer configuration (where explicitly accessible), queues, history, and requests. Never import passwords or API keys into logs or export bundles; prompt for secrets when not recoverable. Report unsupported configurations instead of guessing.
3. **Shadow:** compare existing state with Cask's policy decisions, show proposed actions and conflicts, but do not submit jobs, rename, move, delete, transcode or publish anything.
4. **Hybrid:** choose ownership by library, media domain, and workflow (requests, acquisition, import, processing, subtitles, etc.). Delegate external-owned tasks through supported adapters only after explicit authorization. Distinguish shared read-only observation from authoritative mutation.
5. **Cut over:** preview changes, save a revisioned configuration snapshot, reconcile and drain in-flight work, require the user to disable or narrow conflicting external automation, then transfer ownership and run a bounded reconciliation. Never automatically stop or uninstall external containers.
6. **Retire or roll back:** allow the user to revoke an integration or surrender ownership; preserve media, provenance, audit history and external identifiers. Export portable configuration and a recovery plan. A rollback restores ownership/configuration where possible; it cannot undo externally completed side effects automatically.

## Non-negotiable invariants

- Exactly one authoritative writer per resource and workflow. Claims must account for canonical filesystem paths, download categories, and overlapping library roots. Cask cannot guarantee that an independently operated external program honors Cask's internal leases; require operator confirmation and verify external state where available. Uncertain ownership stays read-only.
- No broad filesystem scans or writes until mounts are explicitly designated. Path mappings must translate container paths into shared logical roots; never rely on coincidentally identical path strings.
- Identity reconciliation is based on provider IDs plus domain-specific matching, not names alone. Imports are resumable, paginated, idempotent and auditable. Retain external IDs and adapter versions.
- Use source-specific adapters with capability reporting and contract tests. External API coverage varies by product/version; unknown fields or lossy conversions must be surfaced in a reviewable plan.
- Existing in-flight transfers and processing jobs can be observed or adopted only when their identifiers, paths, and ownership are known. Never requeue or delete them by default.
- Cask remains the native source of truth only for explicitly adopted resources. Plex/Jellyfin/Emby remain playback targets regardless of adoption state.

## Planned implementation

A dedicated integrations/reconciliation module maintains connection records, capability snapshots and external identity mappings. The durable workflow layer owns adoption plans, write claims, approvals and transitions. Domain services own policy and data, with HTTP contracts in both combined and split deployments. The UI presents a migration inventory, per-resource action preview, conflicts and ownership status. Every migration adapter must pass fixture-based, read-only, idempotency, partial failure and rollback-planning tests before enabling writes.

## Implemented first slice

Radarr and Sonarr inventory adapters support operator-configured instances and make only GET requests for inventory from each source's v3 API. Users with explicit catalog-view access can browse read-only source records in the dashboard. A source can fail independently, and the UI reports that failure rather than presenting it as a healthy empty library. A 30-second in-memory snapshot prevents repeated refreshes from hammering the source. The owner or an explicitly authorized administrator can test and manage connection configuration in Cask. Connection configuration is stored atomically and credentials are write-only. Inventory records are not written to disk, no upstream configurations are changed, and no ownership transfers occur yet.

The first hybrid workflow is implemented: administrators can opt into a single Radarr movie or Sonarr whole-series route, selecting a live manager profile and root. Approval durably queues a pinned job, with explicit administrative queueing of historical approvals. Cask only creates an absent exact-ID title; the existing manager retains acquisition, file and policy ownership. Fresh conflict checks fail closed, and ambiguous POST outcomes reconcile read-only. Route changes block queued writes rather than retarget them. Disabling delegation does not undo previously delegated changes.

An administrator can authorize resolution upgrades for one verified local file through Wanted. Cask requires its exact canonical path, a supported video stream and fresh manager checks. The monitor records reversible same-extension swaps. Existing manager records, other files and transfers stay untouched.

Persistent identity reconciliation, shadow policy evaluation, per-library ownership claims, takeover/cutover and rollback remain planned. See the README for the supported configuration.
