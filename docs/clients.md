# Connect download clients

Set `CASK_CLIENTS_READ_ONLY=true` on the combined container or the split Acquisition service and recreate it to block new submissions across all clients, including cross-seeding and previously approved jobs. **Sources & clients** and **Activity** show the guard. Queue checks can still contact clients. This does not block library imports or Radarr and Sonarr delegation.

The setting leaves existing connection grants on disk. Saving a client while the guard is active stores a read-only grant. Before removing the guard, review older connections and pending jobs, since prior grants can become active again. Use separate configuration and read-only mounts for a side-by-side trial.

[Optional Cask Torrent and early playback](torrent.md) · [Quick start](../README.md#quick-start) · [Indexers](sources.md) · [Deluge](deluge.md) · [Automation](automation.md)

- [Endpoints and credentials](#endpoints-and-credentials)
- [Transfers and torrent history](#transfers-and-torrent-history)
- [Sort new downloads by media type](#sort-new-downloads-by-media-type)
- [Enable Usenet downloads](#enable-usenet-downloads)
- [Torrent releases with extras](#torrent-releases-with-extras)
- [Enable Transmission downloads](#enable-transmission-downloads)
- [Enable qBittorrent downloads](#enable-qbittorrent-downloads)

## Endpoints and credentials

| Adapter | Endpoint example | Authentication |
| --- | --- | --- |
| Torznab / Newznab | `http://indexer:9696/1/api` (full feed API) | Source API key, if required |
| qBittorrent | `http://qbittorrent:8080` (WebUI base) | qBittorrent API key or WebUI username/password |
| Transmission | `http://transmission:9091/transmission/rpc` | Optional HTTP Basic credentials |
| SABnzbd | `http://sabnzbd:8080` (WebUI base) | Full API key |
| NZBGet | `http://nzbget:6789` (Web UI base or full `/jsonrpc` endpoint) | Control username and password, or none if authentication is disabled |
| Deluge | `http://deluge:8112` (WebUI base) | Existing WebUI password; connect the WebUI to its daemon first |

## Transfers and torrent history

Administrators can use **Settings → Sources & clients** to configure Torznab and Newznab indexers, qBittorrent, Transmission, SABnzbd, NZBGet and Deluge. Cask does not embed or install transfer clients; connect the separately managed clients you already use. Use only sources and media you are authorized to access.

Open **Activity → Transfers** to see the current queue. For torrents, Cask shows upload speed, total uploaded bytes and share ratio when the client reports them. Select **Refresh** for a new reading. Deluge also reports elapsed seeding time and whether it will pause or remove each torrent at a share ratio threshold. **Show ratio removals** filters the queue and history to that rule. Combine `ratio:remove` with a title or label to narrow the results. Other filters include `ratio:pause`, `ratio:continue` and `ratio:stop` (stop enabled, removal setting unknown).

The adapter list, supported protocols, authentication forms and search/observation capabilities are discovered via the authenticated API. Save a connection, then test it. Indexer capabilities are not proof that search credentials work; perform a release search to verify. In **Activity**, release search optionally filters one source or category ID and displays up to 25 results per source per page. **Activity → Transfers** shows 50 jobs per page. Use **Filter** with a title, client, label, category, status or the displayed ID. Combine terms such as `household seeding` to narrow the list. Deluge shows failures and active downloads ahead of completed seeds, then sorts each group by newest first. Deluge labels appear when the Label plugin supplies them. Cask also reads Transmission labels, qBittorrent tags and categories, and SABnzbd and NZBGet categories. Leave these fields empty in the client if you do not use them. Filtering is read-only and never changes routing.

In **Requests** and **Wanted**, administrators can choose **View transfer** on a confirmed torrent to open its exact Activity row. Episodes from a shared pack open the same transfer. **Clear** returns to the whole queue. The link identifies the torrent on the saved client connection and contains no raw torrent hash. If the client is offline or the torrent has been removed, the link cannot show a current row.

Open **Torrent history** in Transfers to see up to 50 recent changes matching the filter. Search for `failed` to find earlier failures even after recovery or removal. Use the displayed ID to see one torrent's history. Cask records the first observation and changes in status, title, label, category or share ratio (to two decimals) when the queue refreshes. Changes between checks may be missed. An offline client or missing torrent does not imply a failed download.

Acquisition saves these observations in `/config/acquisition/state.json.transfers`, including titles, labels and categories. It keeps the latest observation for each visible torrent plus up to 2,000 earlier records and 1,000 additional failures across clients. Editing, disabling or removing a client clears its prior observations on the next fresh queue check. If saving fails, Activity warns you and retries on the next fresh check.

Activity displays up to 5,000 Deluge jobs per client within the response size limit. [Find in Deluge and queue watches](deluge.md#watch-deluge-for-approved-requests) check the completed queue independently. Other clients retain their 100-job limit. A warning marks a truncated queue. Refresh starts at page one and can reuse a ten-second cache. Pages share one observation for up to two minutes. If another refresh replaces it, refresh to start again. Unavailable sources are reported separately. Credentials are write-only and persisted in `/config/acquisition/state.json` (mode 0600); configure trusted endpoints only. Deleting a connection never deletes upstream jobs.

Search exposes metadata and opaque observation IDs, not download URLs. Transfer observation does not pause, delete or add jobs. An administrator can submit a release in Requests or enable an automatic movie rule. The default root Compose file starts the gateway and all service modules automatically; split deployment also includes an independently runnable acquisition service.

## Sort new downloads by media type

In **Settings → Sources & clients**, edit Deluge, qBittorrent or Transmission and open **Download folders**. Choose **Use Unraid folders** for `/data/torrents/movies` and `/data/torrents/tv`, or supply your own client folder and relative subfolders. Leave a subfolder empty to use the client default. Check both path previews before saving. With Deluge's move-on-completion setting enabled, Cask sets the destination for completed files and preserves the incomplete folder. Existing transfers keep their locations. See [client path examples](unraid.md#route-new-movie-and-tv-downloads) before changing existing rules.

## Enable Usenet downloads

1. Add a Newznab feed and an external SABnzbd or NZBGet server in **Settings → Sources & clients**. Test both. On the client connection, explicitly enable **Allow new downloads**. Without that grant Cask can only observe the queue.
2. Point the client's completed directory at the mounted downloads directory. With shared storage, use `/data/usenet/complete` and keep incomplete files in `/data/usenet/incomplete`. If the client sees another path, set **Client folder** to that path. The optional Cask subfolder is relative to the completed directory. With separate mounts use the normal download root and mapping.
3. Choose the client for an approved movie or pair it with Newznab in an automation rule or episode monitor. Resolution, scores, identity, codec and size still apply. Seed counts apply only to torrents. Your client controls categories and unpacking.

Cask fetches a plain NZB from a same-origin link or enclosure after rechecking the release. The URL must work directly without redirects or extra cookies. For standard API downloads, Cask uses the indexer's saved key for [authenticated downloads](sources.md#authenticated-indexer-downloads). The response is bounded to 8 MiB. Cask uploads the file after a release name check against queue and history, then tracks the returned job ID. Keep history available until import. For NZBGet, Cask matches the returned ID and original NZB filename.

Keep each job in a separate completed folder. The client can report the final video or the job directory. Cask searches up to four subfolder levels and 1,024 entries across that job, skipping `Sample` and `Samples` folders and videos named or ending in the word `sample`. It requires one video for a regular release, one matching file for an explicit movie edition or one exact episode match for a pack. Multiple matches, incomplete scans and symlinks encountered during the search stop the import for review. Cask leaves unpacking to the client and preserves all jobs and downloads.

## Torrent releases with extras

With Deluge, qBittorrent and Transmission, Cask can import a feature or episode bundled with previews. It skips videos in dedicated folders such as `Samples`, `Trailers` and `Extras`, plus explicit filename endings such as `.sample.mkv` or `-trailer.mp4`. All files stay in the transfer for seeding. When previews are present the remaining video must identify the movie by title and year or identify the selected episode. Exactly one complete video must match the requested scope. If several possible videos remain, an administrator can select **Choose video** on the failed import in **Requests** or **Wanted**. Review the filenames and sizes, then choose **Import selected video**. Cask retries the original import without adding a torrent. The selection applies only to this job, including later restoration from the same download.

The picker for failed imports handles up to 50 complete candidates. For a torrent already in Deluge, [Find in Deluge](deluge.md#find-wanted-movies-and-episodes-in-deluge) can review up to 500 selected videos per transfer. It excludes conflicting movie IDs, editions and episode numbers. Check the original client if the filenames are unclear or no matching files are available. If the selected file changes or another manager claims the title, Cask stops before publishing.

## Import a split movie from Deluge

When a Cask movie download finishes with several main videos, open **Requests** or **Wanted** and select **Choose video** on the failed import. For a numbered set, check the order and confirm the final disc is present before choosing **Import all parts**. A name like `Film.2024.CD2.webm` alone cannot tell Cask whether there should be a third disc.

- Use 2 to 12 files in one directory with the same title, year, release name and part label. Start at 1 and put the number immediately before the extension. Examples include `Film.2024.CD1.webm` and `Film.2024.CD2.webm`. A declared total such as `Disc 1 of 2` must match the file count.
- For an edition-specific import, label every disc with the same cut before its number, for example `Film.2024.Extended.CD1.webm` and `Film.2024.Extended.CD2.webm`. Cask recognizes Theatrical, Extended, Director's Cut, Final Cut and Unrated. Check the cut and the entire list before importing. A folder label alone is insufficient.
- Choose original quality for copies or shared storage hardlinks. For a Cask movie request with conversion enabled, review the MKV format and subtitle setting before confirming. The size limit covers all discs together. Follow progress in **Conversions**. Each part must pass the selected resolution and any required audio language checks. Cask checks the transfer and library ownership again before making the folder visible. The filesystem must support atomic directory rename without replacement.
- Open the movie in **Library** to [play or resume a part](playback.md#play-a-movie-split-across-files). All downloads remain available for seeding.

For torrents already in the queue, see [Import an existing split movie](deluge.md#import-an-existing-split-movie). All split imports require a new movie folder. Existing torrents adopted through Wanted or a queue watch keep their original format. Split movie upgrades remain unsupported. If an import is interrupted, inspect the movie folder and any hidden `.cask-*.partial` directory before retrying.

## Restore a missing movie disc

In **Requests** or **Wanted**, open **Check movie parts** on the original import. As an administrator, compare the library and download status for each disc. Check the discs you want or use **Select all missing discs**, then confirm the selection. Cask restores them in disc order, keeping their original names. Copies and hardlinks retain playback positions. Converted discs use the saved settings and count surviving files toward the size limit. A newly encoded file can have a new playback identity and lose its resume position. It leaves other discs and the seeding torrent in place. If a check fails, completed repairs stay in place. Open **Check movie parts** again to review the remaining gaps.

Cask needs the original movie folder, storage mode and complete torrent. It checks the remaining files and asks Catalog to check for competing copies or management claims before writing. Changed files, an unavailable client or a moved folder need manual review. Only new imports with recorded file identities offer this action. It cannot recover older sets by scanning filenames.

To restore a single missing disc automatically, [schedule a file check](recovery.md) in **Wanted** and enable **Restore missing videos from original torrents**. This also covers approved movie requests. To let a check repair several discs at once, also enable **Restore multiple missing discs in a split movie**. This can rebuild the entire set inside the original folder.

## Enable Transmission downloads

1. In **Settings → Sources & clients**, enter the full Transmission RPC URL. Set **Username and password** if required by the daemon. Save and test the connection. Existing connections remain read-only.
2. In **Download folders**, map the completed directory to the Cask downloads mount. Choose optional movie and TV subfolders. Select **Allow new downloads** and save.
3. Pair the client with Torznab for manual requests or automatic monitoring. Cask sends a hash-only magnet or verified torrent file and honors the daemon’s start and pause settings. Check **Activity** if a new transfer is paused.

Cask checks for duplicate hashes and verifies the exact hash after adding. An uncertain response requires manual review. Existing transfers stay untouched. Imports require complete metadata and a fully downloaded, wanted video. For a season pack the requested episode must match exactly one video.

## Enable qBittorrent downloads

1. In **Settings → Sources & clients**, add a download client or edit your existing qBittorrent connection. Use its WebUI base URL and an API key if available, or choose **Username and password**.
2. Save and test the connection. Both new and existing qBittorrent connections start with read-only queue access.
3. Edit the connection and select **Allow new downloads**. You can now choose it for manual requests, movie automation and episode monitors. Enabling downloads alone starts no jobs.

Cask checks for an existing hash before sending a magnet or torrent file and verifies that it appeared in the queue. It never takes over existing transfers. Turning off the grant removes the client from download choices and stops completion checks for that connection. Review rules and monitors after editing the connection.
