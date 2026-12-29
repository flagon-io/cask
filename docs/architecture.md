# Cask architecture

## Product direction

A unified self-hosted control plane for the media lifecycle: discovery, requests, acquisition, validation, processing, organization, publication, observation, retention, and reconciliation. Movie, television, anime, music, books, audiobooks, comics and other domains share infrastructure without flattening their distinct identity models. Plex, Jellyfin, Emby and other playback applications remain separate integration targets.

## Decisions

- Go by default, Next.js and TypeScript for the web client. Better Auth supplies browser sessions, local identity and short-lived JWTs for Go endpoints.
- Modular monorepo with cmd/{service}/main.go, services/{service}/ and web/{application}/. Service boundaries are HTTP contracts in every deployment mode.
- One image and local SQLite by default; optional remote workers, PostgreSQL and independently deployed services when warranted.
- The Go API gateway owns public routes, validation and authentication; domain services own domain logic, persistence and migrations. No direct cross-service table reads.
- Language-independent HTTP contracts permit rewriting individual services in Rust or another language after profiling proves a benefit.
- Durable jobs and event delivery for all asynchronous work; no long-running synchronous request chains.
- One source configuration surface: TMDB and other metadata providers, user-configured Torznab/Newznab/RSS search sources, and transfer clients such as qBittorrent, Transmission, SABnzbd and NZBGet.
- Plex/Jellyfin/Emby availability, request approvals, subtitles, release quality, policy reconciliation, safe processing, CPU/GPU workers, storage, analytics and retention are first-class product capabilities.
- Notifications: Discord, SMTP, Slack, Telegram, ntfy, webhooks, browser and in-app channels with subscription rules, retries, delivery logs and deduplication.
- Unraid and Compose are first-class. Keep a shared data mount for efficient imports where supported, persistent config, PUID/PGID/UMASK, optional hardware access, and reversible media operations.

## Bootstrap scope

Go gateway and catalog health contract, Next.js shell, Better Auth sessions and JWT verification at the Go gateway, Huma-generated OpenAPI and typed web client, Docker build, combined/split Compose, and Unraid template. The first read-only catalog slice implements authenticated internal HTTP calls, secure one-time owner onboarding, explicit catalog viewer/administrator authorization, durable atomic connection configuration, and Radarr/Sonarr source-record inventory with bounded refresh, independent source status, search and pagination. The discovery service now owns native TMDB search and canonical media request identity, validated provider settings, request history and approval state. Only the gateway forwards authenticated actor identity across the private service-token boundary. Inventory and connection setup never write to upstream services. Discovery owns opt-in revisioned fulfillment routes and durable jobs; catalog owns the guarded external add, never updating or deleting an existing remote record. No direct file operations are performed. Plex and Jellyfin inventory adapters and exact provider-ID availability are implemented. Notifications consume versioned discovery events via an authenticated HTTP transactional outbox, own subscriptions and separate delivery state, and deliver Discord notifications asynchronously. Future milestones expand persistent catalog identity/reconciliation, download/availability progress, additional adapters, acquisition and safe processing. Incremental adoption of existing stacks is a first-class requirement; see [coexistence](coexistence.md). Each feature should ship with contract and integration tests. Auth and deployment must be validated before public exposure.


## Hybrid request fulfillment

Discovery commits approval and a fulfillment job together, with a UUIDv7 job ID and a snapshot of the enabled route. Each job is scoped to one approved title and stored in the discovery state owner. Catalog alone has Arr credentials; the worker calls its authenticated HTTP delegation contract in both combined and split deployment. The public gateway authenticates the administrator, maps conditional-write headers and forwards requests. No other module reads private state.

Catalog discovers live quality profiles/root folders, pins a source binding, refreshes same-type manager inventories, checks exact identity and uses a narrowly allowlisted create payload. It never updates an existing manager record. Serialize external writes with connection mutations; route changes pause queued writes and cannot occur mid-dispatch. Preflight failures receive capped jittered retry; ambiguous outcomes or a recovered dispatch claim trigger read-only reconciliation, not a second create. Terminal status appears on the request, without exposing internal root paths, endpoints or credentials to members. The file-backed queue is single-instance; do not run two writers on the same state mount. External manager ownership and acquisition remain external. See [coexistence](coexistence.md) for the migration path.

### Restricted catalog boundary

Catalog accepts an optional separate, read-only directory and one account ID. Both gateway and Catalog require administrator access. Catalog also compares the verified viewer with the configured account before reading private files or watches. The access probe returns only an enabled flag. Search terms and watch details travel in request bodies, and responses use `no-store`. The private scanner never creates shared inventory items, provider lookups, recommendation inputs, requests, playback records or notification events. Watch revisions are saved atomically in a separate private file scoped by account and root. Removing the settings leaves that file intact.

## Native acquisition

The acquisition module owns source and transfer-client configuration, with its own file-backed state and private HTTP contract. The public Huma gateway requires an administrator and forwards verified scope. UUIDv7 connections use conditional revisions; credentials are write-only and never silently transferred to a different endpoint. Enabled indexers are queried in parallel with bounded deadlines and response sizes, preserving per-source health. Transfer polling is read-only (qBittorrent session authentication and Transmission read RPC are exceptions to GET), with normalized statuses and opaque IDs. Both combined and split deployments use the same endpoints. Discovery owns the approved request and its durable fulfillment job. An administrator can select a movie release when manager delegation is disabled. The worker persists dispatch intent, checks fresh catalog identities over HTTP and asks acquisition to revalidate the selected release and client. A failed or interrupted write with unknown outcome requires manual review. The public response omits raw upstream identities and credentials.

Acquisition adapters implement capability interfaces in `services/acquisition/adapter`: search, transfer observation and optional create-only magnet submission. The registry is immutable after construction, derives capabilities from implemented interfaces, and advertises configuration manifests through `GET /api/v1/acquisition/adapters`. Protocol and adapter IDs are open identifiers validated against the registry, not hardcoded UI/gateway enums. The domain owns credential storage, authorization, opaque observation IDs, deadlines and aggregation. Drivers own upstream authentication and wire formats; external transfer clients remain separate processes. New trusted adapters register at composition time; no runtime executable plugin loading or native transfer engine is implied.

### Deluge cross-seeding

Acquisition owns the optional [cross-seeding workflow](../README.md#cross-seed-an-existing-deluge-transfer). Only an administrator can request a search on a chosen private tracker or authorize one verified add. A candidate binds the current client, original transfer, file layout, source configuration and target info hash. Confirmation repeats discovery. The worker reads the download mount and writes into a dedicated staging directory. It never points a second torrent at the original files. It checks all v1 pieces across file boundaries, then serializes a fresh source transfer and duplicate check with client edits and other submissions.

The optional `.cross-seeds.json` journal beside Acquisition state stores only opaque identifiers, display information and job outcomes. Interrupted verification fails before dispatch. The worker records a review state before calling Deluge. An uncertain response preserves the independent files and prevents an automatic replay. There is no new library import, media ownership change or control over an existing upstream transfer.

### Movie processing

Discovery owns the import state on native movie jobs. A separate worker processes one file at a time so that fulfillment stays responsive. The admin-only import action requires a conditional revision and an explicit copy or transcode choice. Acquisition checks the pinned client revision and retrieves completion metadata only for the exact torrent returned by the original submission. The browser supplies neither a path nor a hash.

Each Torznab connection may pin one HTTPS origin in `private_tracker_origin`. An omitted field on an existing source preserves the setting. An empty string clears it. Changing it revises the source binding. Acquisition verifies the original private v1 info bytes and only retains the matching primary announce in the transient client upload. The download client handles tracker communication. Announce paths and query credentials stay out of Cask configuration, receipts and API responses. Public sources continue to strip all tracker metadata.

The registry advertises magnet submission separately from observation. qBittorrent and Transmission require an explicit per-connection grant. Transmission negotiates JSON-RPC or legacy RPC during the duplicate check. A write is never replayed, even after a session challenge. An absent grant keeps existing configurations read-only. Acquisition checks this policy for manual and automatic selection, dispatch and completion. Only reads can retry after WebUI session expiry. A qBittorrent add requires a fresh duplicate check, an acknowledgement and confirmation of the exact hash in the client queue.

Configure the shared client prefix with `CASK_DOWNLOAD_ROOT` to enable imports. `CASK_DELUGE_DOWNLOAD_ROOT` remains a fallback. A confined read-only download root and a separate library root limit file access. Initial imports use a no-replace hard link from the download or a synced temporary file. A job interrupted while waiting can resume polling. A job interrupted while writing requires review, preventing silent replay. The saved status describes the file operation only. The library server owns indexing and availability.

### Monitored upgrades

Discovery persists a private receipt for each opt-in import with its relative path, device, inode, size and modification time. Only the same monitor can use that receipt. The scheduler compares resolution rank first and optionally release score against the installed version. A fresh catalog request checks external managers separately so an existing local or playback copy cannot mask a manager conflict. Older catalog versions cannot issue the required upgrade clearance.

Processing checks the receipt inside a pinned directory, prepares the new file under a unique hidden name and uses Linux `RENAME_EXCHANGE` for the swap. Both versions survive the swap. There is no delete-and-replace fallback. The worker verifies both identities after exchange. An interruption during publication requires review. The state writer stores the new receipt and the next search or final status together.

### Automatic movie selection

The discovery service owns the optional movie rule, conditional revisions and search schedule. A movie approval and its initial search persist together. Radarr movie delegation and this rule are mutually exclusive. The administrator preview and scheduled search share one read-only acquisition path. Each rule pins opaque source and client bindings. An acquisition connection created after this change receives an instance UUID so reusing a deleted connection ID cannot silently reactivate its binding. Existing connection files load without migration.

An omitted `additional_sources` list retains single-indexer behavior. Each entry pins a distinct source revision and minimum listing age. Discovery verifies the primary source against `client_binding` and registers feed watches for every source. A rule spanning torrents and Usenet must pin `alternate_client` with the other protocol and its client binding. Acquisition verifies both clients against the same connection snapshot and dispatches only to the client pinned for the winning protocol. Discovery checks the corresponding receipt before import. Acquisition applies the stricter of protocol and source minimum ages before ranking. Among equal quality and score, rule order precedes seeder and size comparisons. Automatic multi-indexer searches collapse mirrors after ranking. Dispatch rechecks the exact listing and source count. Discovery rejects a single-source response to a multi-indexer rule, so upgrade Acquisition before enabling this feature in a split installation.

For each additional indexer, optional `wait_minutes` defines a window from the first eligible fallback. Discovery persists the search time in `first_fallback` and sends whole elapsed minutes on subsequent previews and submission checks. Acquisition filters held matches before ranking and returns the smallest pending window. Discovery can search sooner for new listings and shares the deadline across a season pack trial. Discovery rejects a response without wait support when a positive wait was configured. Upgrade Acquisition first in split installations. Existing rules default to zero wait.

Acquisition returns a source-specific feed key and an optional opaque mirror key derived from the torrent info hash or normalized Usenet title. Discovery commits each source checkpoint with the jobs it wakes. Each job remembers up to 32 mirror keys and their configured source delays for 35 minutes. Missing mirror keys preserve the original behavior. Errors, incomplete previews and rule edits clear the hints. Discovery discards these hints before history if the state file reaches its size limit. A feed can only advance a search. Release selection still requires a fresh preview.

A single poller checks at most one due job every three seconds. On restart, read-only searches can resume. A revision check discards results from a cancelled search or replaced rule. A match becomes a durable selection for the existing fulfillment worker, which checks library identity and requests a fresh release and client validation before submission. A lost acknowledgement requires review. Completion lookups use the pinned client binding and returned torrent identity. Only explicitly enabled automatic copies enter the import queue.

Deploy acquisition, discovery, the gateway and web from the same release. Back up the configuration before upgrading. Older builds cannot interpret active monitoring jobs. Restore the matching backup if rolling back.

### Storage layouts

The [shared Unraid layout](unraid.md) opts into one data mount with separate torrent and media directories. The importer links the validated open input descriptor into the pinned library directory on Linux. A link failure is visible and never triggers an unplanned copy. Transcodes always create an independent output. The original isolated layout retains copy semantics. The existing `copy_to_library` API flag requests an original-quality import in either layout. The `hardlink_imports` response identifies shared mode.

Acquisition stores optional per-client path mappings with the connection revision. Discovery validates the mapping again before resolving a relative input under its downloads root. Release previews bind the source and available destinations to their instance identities. New submissions retain the precise client binding through completion and restart. Older submitted jobs without a binding keep their existing revision checks.

## Web interface

Use the checked-in [shadcn/ui](https://ui.shadcn.com/) primitives in `web/cask/components/ui` and the `@/components/ui` alias. They are adapted from the New York registry with Radix, Tailwind v4 and Lucide. Keep the upstream license with the components. Review upstream updates against local variants before replacing files. Use `app/theme.css` for Cask design tokens and primitive styling. Keep page layouts and responsive rules with the application.

Prefer shared inputs, labels, buttons, native selects, tables, badges and status indicators. Use Radix for focus handling, keyboard navigation and dismissal in new dialogs and tab panels. Preserve native media controls, form semantics and the browser top layer for nested playback. Keep the loading state in the same grid as its content. Exercise the production build with reduced motion and delayed requests on a touch viewport.
