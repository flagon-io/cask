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

## Native acquisition observation

The acquisition module owns source and transfer-client configuration, with its own file-backed state and private HTTP contract. The public Huma gateway requires an administrator and forwards verified scope. UUIDv7 connections use conditional revisions; credentials are write-only and never silently transferred to a different endpoint. Enabled indexers are queried in parallel with bounded deadlines and response sizes, preserving per-source health. Transfer polling is read-only (legacy qBittorrent session authentication and Transmission read RPC are exceptions to GET), with normalized statuses and opaque IDs. Both combined and split deployments use the same endpoints. No release or download mutation endpoint is exposed.

Acquisition adapters implement capability interfaces in `services/acquisition/adapter`: search, transfer observation, or both. The registry is immutable after construction, derives capabilities from implemented interfaces, and advertises configuration manifests through `GET /api/v1/acquisition/adapters`. Protocol and adapter IDs are open identifiers validated against the registry, not hardcoded UI/gateway enums. The domain owns credential storage, authorization, opaque observation IDs, deadlines and aggregation. Drivers own upstream authentication and wire formats; external transfer clients remain separate processes. New trusted adapters register at composition time; no runtime executable plugin loading or native transfer engine is implied.
