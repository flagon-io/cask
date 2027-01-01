# Coexistence and progressive migration

Cask is a native media control plane, not a permanent wrapper around other applications. Nevertheless, installing Cask must not require a clean slate, media relocation, or a big-bang migration. Existing applications are integrations, not mandatory runtime dependencies.

## First side-by-side trial

To keep your account, settings and playback progress across restarts, use the [persistent companion](companion.md). It protects your existing media and blocks both manager delegation and download submissions.

### Disposable inventory comparison

Use this option from a source checkout with Docker Compose on a trusted computer. It runs a separate project on [127.0.0.1 port 18080](http://127.0.0.1:18080). It has no host mounts, blocks manager delegation and starts with empty read-only media and download directories. The configuration, owner account and saved connections disappear when the container stops or restarts.

```sh
docker compose -p cask-trial -f compose.trial.yml up -d --build --wait
docker compose -p cask-trial -f compose.trial.yml exec trial cat /config/setup-token
```

Keep the setup token private. Open the local URL, create the owner account and add only Radarr and Sonarr under **Settings ? Media connections**. Use addresses reachable from the trial container. Loopback inside Docker refers to the container. Keep automation, download clients and shared storage disconnected. The trial can reach network services and the manager guard only covers Radarr and Sonarr.

1. Verify **Compare libraries** reports manager writes blocked. Stop if a manager is unavailable or any ID conflicts appear.
2. Check a known movie with a file, one monitored movie without a file, and a partially downloaded show against each manager. Compare IDs, monitoring flags and reported file counts. Unknown counts require manual review. The empty local library is intentional. A manager-only result does not establish that a file is missing on your server.
3. Record discrepancies before stopping. Keep both managers running. A successful comparison only establishes what Cask can read.

```sh
docker compose -p cask-trial -f compose.trial.yml down
```

The [trial test](../tests/trial.mjs) checks the mount flags, initial owner setup, both inventories, denied delegation options and GET-only traffic against local fixtures. The [browser test](../tools/browser/comparison.mjs) checks conflicts and member access. Neither uses production credentials.

### Existing installation checklist

1. Use a separate Cask configuration directory and empty media directories. Leave download clients, automation and shared storage disconnected. The default Compose installation mounts `/library` writable. You can compare manager inventories without mounting any production files.
2. Set `CASK_MANAGERS_READ_ONLY=true` and `CASK_CLIENTS_READ_ONLY=true` in `.env` and run `docker compose up -d --build --wait` from the source checkout. In split mode set the manager lock on Catalog and the client lock on Acquisition. On Unraid enable **Read-only Radarr and Sonarr**. Changes take effect when the container is recreated.
3. Add one manager at a time under **Settings → Media connections**. Test and save each connection. Check the source count and any unavailable sources under **System health → Library**. In **Library**, compare a movie with a file, a monitored movie without a file and a partially downloaded series against the corresponding manager. Check each source separately because the combined view can group titles.
4. Open **Settings → Compare libraries** and verify that Radarr and Sonarr writes are blocked. Leave delegation disabled. Pause the trial if the guard is off, a source is unavailable or identities disagree.
5. Compare TMDB and TVDB IDs in the source applications when availability is unknown. When one ID matches and the other contradicts it, Cask withholds player links in the availability result and reports unknown. A Sonarr record with the same TMDB ID and no TVDB ID also blocks a delegated create. A TVDB-only Sonarr record can still establish an exact match.

The switch blocks new Radarr and Sonarr routes and create attempts, including jobs queued before startup. Inventory and read-only reconciliation remain available. It does not revoke credentials, cancel an in-flight upstream operation, clear saved routes or disable native downloads and imports. Review existing routes and jobs before turning it off. The default is `false`, which preserves existing installations and still requires explicit delegation.

## Reading the comparison

Administrators can search by title or numeric provider ID, select movies or series, then filter by outcome. Expand a group to see each source’s title, IDs, monitoring status and reported file count. Unknown file counts differ from zero. Counts represent groups across all pages for the current search and media type. The report uses the same 30-second snapshot as Library.

| Result | What to check |
| --- | --- |
| Shared | A manager and library share an ID. Confirm actual files and episode coverage separately. |
| Manager only / Library only | Only one side reports the ID. Different provider namespaces, unmatched files and naming differences can hide overlaps. Check both applications before taking any action. |
| ID conflict | A TMDB ID links to multiple TVDB IDs or vice versa. Review the source metadata first. |
| Possible duplicate | Several managers report the same ID or one source reports it repeatedly. Check for intentional editions. |
| Missing ID | The record has no usable provider ID. Matching title text alone never joins records. |
| Incomplete | One side has no configured inventory or a relevant source is unavailable. Check connections and refresh after the cache expires. |

Conflicts take priority over duplicates. The report links movies by TMDB and series by TMDB or TVDB, keeping movie and series identities separate. It shows up to twelve records per group. The comparison cannot change a match, queue a job or transfer ownership.

### Checking episode coverage

Expand a Sonarr series and choose **Check episodes**. The series needs a TVDB ID, a unique manager record and a group with at most twelve records. Resolve conflicting IDs or duplicate records first. If several libraries match, select the library to compare. An installation without a matching library still shows Sonarr's episode inventory. In the disposable trial, expect **Unknown** in the Library column.

The administrator report checks the Sonarr series ID and provider IDs, reads its episode list, then compares season and episode numbers against the selected library. Local coverage comes from the catalog snapshot. Plex, Jellyfin and Emby use a series-specific episode lookup. Unavailable listings, duplicate local episodes and ambiguous local names leave library coverage unknown. A changed identity or an episode count inconsistent with Sonarr's series statistics requires a refresh. The report is limited to 10,000 distinct episode numbers across the series.

- **File differences** includes both directions. Two sources can each report two episodes while only agreeing on one. A combined video can cover several episodes.
- **Monitored without file** uses the individual Sonarr episode flag. Check series monitoring and the UTC air date separately. Future episodes may appear here.
- Select a season or **Specials** to narrow the list. Filtering and paging use the current response. **Refresh episodes** repeats the check.

No manager writes, searches, file changes or ownership transfers occur. Confirm alternate release orders and actual playback separately. A matching number does not establish that two files contain the same video.

### Stage individual Sonarr gaps

For a partially filled show, open **Check episodes**, leave **All seasons** selected and expand **Stage episodes in Wanted**. Select whole seasons of missing episodes or individual gaps, including specials. Choose up to 250 dated episodes per batch. For a large backlog, expand each season to review its count. To work on just one season, set the season filter before selecting episodes.

Both the show and each selected episode must be monitored in Sonarr. The list omits files reported by Sonarr or the displayed library. Before saving, Cask scans all connected libraries and rechecks the series, episode IDs, numbering, flags and air dates. An unavailable source, ambiguous coverage, a new file or a changed selection stops the entire batch. TMDB dates must agree within one calendar day of Sonarr's UTC date. Check alternate episode orders manually.

Choose the source, client, quality limits and whether to import completed files. In a split installation, update Catalog and Discovery together before staging multiple seasons. Staging creates paused individual monitors. It leaves other episodes and existing monitors alone. It creates no subscription or season pack. Keep the monitors paused until the ownership handoff. In Wanted, filter by **Paused from Radarr or Sonarr** to find the staged monitors. Review each **Resume** individually or select up to 100 monitors under **Bulk actions** and choose **Resume monitoring**.

### Continue a Sonarr subscription

Under **Check episodes** leave **All seasons** selected. In **Stage episodes in Wanted**, check **Follow newly announced episodes**. Review the listed seasons, specials and whether higher-numbered seasons will be included. Cask shows this choice when Sonarr supplies a complete episode count, season flags and a supported new-season policy. It checks the reviewed settings and episode list again before saving. If they have changed, refresh the comparison.

Stage the subscription by itself for an up-to-date library, or include selected gaps in the same submission. The subscription remembers episode numbers already listed by either Sonarr or TMDB in its scope. This keeps unmonitored episodes and skipped gaps out of automatic searches. Select any existing dated episodes you want to acquire explicitly. Cask supports up to 5,000 known episodes per subscription and 2,000 per season. Check numbering before handoff.

Both the subscription and selected gaps start paused. After retiring the corresponding manager rule, choose **Resume discovery** on the subscription in **Wanted**. Resume any selected gaps separately. Cask uses the chosen Cask quality settings and checks TMDB for additions, including episodes announced while paused. Later changes in Sonarr do not sync.

## Copy a quality order from Radarr or Sonarr

Open **Movie quality** or **Series quality** when staging titles. Choose **Read Radarr quality orders** or **Read Sonarr quality orders**, select a profile and check the list. Cask reads only the selected kind of manager. It uses the configured connections even in read-only mode. No delegation is required.

- Radarr can also supply a [profile language](https://github.com/Radarr/Radarr/blob/develop/src/NzbDrone.Core/DecisionEngine/Specifications/LanguageSpecification.cs). Check **Copy Radarr release language** to replace the local release language when applying the order. Choosing **Any** removes that requirement. The checkbox starts off. Copying scores alone leaves the requirement unchanged. Unsupported language IDs are flagged for review.
- For [Sonarr quality profiles](https://github.com/Sonarr/Sonarr/blob/develop/src/NzbDrone.Core/Profiles/Qualities/QualityProfile.cs), review the language conditions in custom formats. Set a separate **Release language** in Cask if needed.
- **Use quality order** copies the displayed groups into the draft. This is a snapshot. Subsequent manager edits and disconnections do not affect saved rules.
- A group can include several sources and resolutions. Cask filters out ineligible releases first, then chooses the first group with a match. Within a group, local scores and the usual tie breakers apply. A bare WEB label qualifies only when WEB-DL and WEBRip share a group at that resolution.
- The preview counts omitted enabled qualities. Cask recognizes HDTV, WEB-DL, WEBRip and Blu-ray at 720p, 1080p and 2160p, plus Remux at 1080p and 2160p. Missing or conflicting source labels fail the search rule. Review local scores, custom formats, language and size limits before staging.
- Cask copies the cutoff if it maps to an enabled quality or group in the preview. Otherwise the first group becomes the default target. Review **Edit sources and upgrade cutoff** and save the order. Staging alone leaves upgrades off. Enable upgrades on a new Wanted monitor or an approval rule to follow the [quality cutoff](quality.md#quality-profiles). Manager upgrade permissions stay separate.
- For existing videos and one-time Deluge imports, [confirm the current source](upgrades.md#upgrade-by-source) before using a source order. If you cannot confirm the source, skip the video or choose a resolution-only profile.

Update Catalog, Discovery, Acquisition and the web application together in a split installation.

## Copy custom format scores

After reading a Radarr or Sonarr profile, review **Custom format scores**. The list shows the first 64 nonzero scores. Check individual rules or choose **Select all available scores**. On longer lists, filter by name and choose **Select filtered scores** to add a subset. Clearing the filter keeps earlier selections. **Clear selection** removes all checks. Use **Add selected scores only** or **Use quality order and selected scores** to update the draft.

Existing rules stay in place. A profile can hold 64 uniquely named formats. Lists with more than eight rules must fit within 48 KiB. If they exceed that limit, remove some selections and review your thresholds.

- Positive and negative scores from -10,000 to 10,000 can carry over. Each format scores once. Cask can copy release title and group patterns, language, resolution, source and size conditions, including inverted matches and multiple required patterns. Open [Custom formats](quality.md#quality-profiles) to inspect or edit the result.
- Language IDs differ between [Radarr](https://github.com/Radarr/Radarr/blob/develop/src/NzbDrone.Core/Languages/Language.cs) and [Sonarr](https://github.com/Sonarr/Sonarr/blob/develop/src/NzbDrone.Core/Languages/Language.cs). Cask converts them to language codes and keeps the option to match another language. Test **Original language** with a sample title language. Compare the detected labels for releases with several languages, subtitle tags or missing labels. The managers can infer languages differently.
- Group conditions use the parsed group, as in [Radarr](https://github.com/Radarr/Radarr/blob/develop/src/NzbDrone.Core/CustomFormats/Specifications/ReleaseGroupSpecification.cs) and [Sonarr](https://github.com/Sonarr/Sonarr/blob/develop/src/NzbDrone.Core/CustomFormats/Specifications/ReleaseGroupSpecification.cs). Test tagged and untagged releases. Manager exceptions for particular group names and tracker suffixes may differ. An inverted group pattern also matches unknown groups.
- Cask reads the minimum and maximum from [Radarr](https://github.com/Radarr/Radarr/blob/develop/src/NzbDrone.Core/CustomFormats/Specifications/SizeSpecification.cs) and [Sonarr](https://github.com/Sonarr/Sonarr/blob/develop/src/NzbDrone.Core/CustomFormats/Specifications/SizeSpecification.cs) as GiB. A release must exceed the minimum and can equal the maximum. Check the whole pack size when testing series profiles.
- If all scored rules fit and are selected, you can also replace the local minimum score and minimum upgrade gain. This is optional. The manager's score cutoff is shown for comparison. Set an upgrade target separately.
- If any condition is unsupported, the whole format stays unchecked and unavailable. Review unsupported conditions separately. Ambiguous names and patterns Cask cannot run also need review. A failed format lookup leaves the quality order available.

Use **Test release labels** before saving. Cask applies case-insensitive Go expressions to normalized text after the movie year or episode number. The original manager may match a different title or filename. Test both a release you want and a release you would exclude. The local rules keep working after disconnection.

## Stage a wanted list in Cask

Connect a media server or index at least one local file so the comparison includes a library. On an installation configured for native downloads, open **Compare libraries** and expand **Stage in Wanted**. Cask offers individual monitored Radarr movies and Sonarr series with zero reported files and no matching library entry. Comparisons with unavailable sources, conflicting IDs, duplicates or unknown file counts are excluded. Use **Check episodes** for a partially filled series.

1. Select up to 20 eligible titles on the current page. Choose the search source, client and separate movie and series quality settings. Library imports and preferred season packs are optional.
2. Select **Stage**. Cask checks the current catalog snapshot and looks up the selected titles in TMDB. For a TVDB-only series, the lookup must resolve uniquely and the series details must confirm the TVDB ID. A failed check leaves the batch unchanged. Existing Cask monitors and subscriptions keep their settings.
3. Review the paused entries in **Wanted**. Staging creates no transfers and makes no changes to the managers. A series subscription covers all regular seasons, including episodes previously disabled in Sonarr. You can also include a reviewed [quality order](#copy-a-quality-order-from-radarr-or-sonarr) and [custom format scores](#copy-custom-format-scores). Manager exclusions and queues stay separate.
4. Check for in-flight transfers, unmatched local files and ownership conflicts before resuming. Keep the new entries paused during a side-by-side trial. After an explicit handoff, use **Resume** for movies and **Resume discovery** for series. Existing availability and manager checks still apply before download.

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

Persistent identity reconciliation, shadow policy evaluation, per-library ownership claims, takeover/cutover and rollback remain planned. See [Connect an existing media stack](connections.md) for the supported configuration.
