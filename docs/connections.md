# Connect an existing media stack

[Quick start](../README.md#quick-start) · [Side-by-side trial](coexistence.md) · [Household access](household.md)

## Observe your existing stack

For a [disposable inventory comparison](coexistence.md#disposable-inventory-comparison), use the separate Compose trial with empty read-only media directories. It discards its configuration on stop or restart.

For an existing installation, set `CASK_MANAGERS_READ_ONLY=true` in `.env` before starting Compose. On Unraid, enable **Read-only Radarr and Sonarr**. This blocks manager creates even from previously queued jobs. Download clients and library writes have separate controls. Follow the [side-by-side checklist](coexistence.md#first-side-by-side-trial) before connecting production services.

1. Sign in as owner and open **Settings → Media connections**.
2. Add any combination of Plex, Jellyfin, Emby, Radarr and Sonarr instances with a friendly name and reachable base URL. For Plex, use **Connect Plex**. For Jellyfin or Emby, create a server API key in the administration dashboard. Enter the server base URL including any reverse proxy prefix. Cask adds the standard /emby suffix for Emby if needed. These two connections sync inventory only. Local and Plex sign-in work independently of server inventory. These credentials may be privileged, so keep Cask and its configuration private.
3. Click **Test connection**, then **Save connection**. You can edit and remove connections without restarting Cask or changing the external applications.
4. Browse **Library** for search, media-type filters, source provenance, tracking state and reported file counts.
5. Open **Settings → Compare libraries** as an administrator to check manager write protection, compare provider IDs across sources and review [conflicts and possible duplicates](coexistence.md#reading-the-comparison). For a Sonarr series, choose [Check episodes](coexistence.md#checking-episode-coverage) to compare season coverage, including specials and episodes with missing files.

Connections are persisted under `/config/integrations/sources.json` (mode 0600). Credentials are never returned in API responses. The file can also be provisioned manually using [the example](../deploy/integrations.example.json) before first startup. Use trusted networks or HTTPS for API credentials, and ensure Cask can reach the chosen source URLs from its container. A Docker service name requires a shared network; a LAN address is often simpler on Unraid.

The dashboard shows 30-second cached source inventories and independently reports failed sources. Up to eight connections are supported. Remote inventory requests use GET. The local library scan reads filenames and file metadata. Library groups records of the same media type with the same TMDB ID across sources. Local files take precedence. Search also matches alternate source titles. Conflicting TVDB IDs, multiple versions on a single source and unknown identities stay separate. The player filter shows the selected server’s entries. The API returns raw records unless `group_titles=true` is set. Grouping changes the view only. Each source keeps its own file counts and ownership.

## Delegate approved requests

1. Connect your existing Radarr and Sonarr instances in **Connections**. No write access is used by connection setup or inventory.
2. In **Automation**, select a manager, quality profile and root folder for Movies or Series. Cask reads the manager's actual options; paths are paths in the manager's container, not Cask's filesystem. Enable a route deliberately. **Search immediately after adding** is optional and off by default. When enabled, the manager uses its own configured sources, privileges, indexers and download clients; only use sources you are authorized to access.
3. Make a request and approve it (or use the existing per-account automatic-approval rules). The approval and pinned fulfillment job persist together. The Requests page shows queued, delegated, already managed, blocked and review-required states. Administrators can queue previously approved requests individually, but enabling a route never backfills old requests.
4. If an unavailable manager prevents conflict checks, the job retries with bounded exponential backoff and jitter. After five preflight attempts it needs administrator attention. If a POST might have succeeded, the job performs read-only reconciliation (up to three checks); it never blindly adds again. Check the manager manually if review is required. An administrator may recheck; this remains read-only. Only after verifying the external state should you cancel and submit a fresh request.

Cask pins both the route revision and the selected endpoint binding, revalidates the profile and root and checks exact TMDB (movie) or TVDB (series) identity against fresh inventories of all configured managers of the same type. If a title already exists, Cask does not monitor, upgrade, search or otherwise modify that existing record. A conflicting duplicate or unavailable source blocks new creation until resolved. Independent external writers can still race Cask, so no distributed exactly-once guarantee is made.

Disabling or editing a route pauses outstanding writes on its previous revision. Reconcile-only work remains safe to finish against the original target. Connection edits cannot race a Cask manager operation. Cancel stops further Cask work, not a manager's already-started downloads. Cask never deletes, renames, transcodes or moves media in this workflow; the media mount stays read-only. Sonarr delegation requires an exact TVDB ID and supports whole-series requests only. A delegated title is not necessarily downloaded, complete or playable. Request-level Discord events still report approvals, not downstream acquisition outcomes.

Current scope: one route per media type, no season selection, automatic takeover, quality upgrades or native downloader. Use a disposable/test manager or a safe existing configuration when trialing a new route. The adapters are contract- and fixture-tested; actual live manager and Unraid hardware compatibility has not yet been independently verified.
