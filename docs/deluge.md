# Use Deluge with Cask

[Quick start](../README.md#quick-start) · [Connect a client](clients.md) · [Download approvals](automation.md) · [Tested workflows](replacement.md#deluge-replacement-progress)

- [Find Wanted movies and episodes in Deluge](#find-wanted-movies-and-episodes-in-deluge)
- [Import an existing split movie](#import-an-existing-split-movie)
- [Watch Deluge for approved requests](#watch-deluge-for-approved-requests)
- [Import a torrent already in Deluge](#import-a-torrent-already-in-deluge)
- [Import a movie or season from a Deluge archive](#import-a-movie-or-season-from-a-deluge-archive)
- [Cross-seed an existing Deluge transfer](#cross-seed-an-existing-deluge-transfer)
- [Deluge seeding goals](#deluge-seeding-goals)

## Find Wanted movies and episodes in Deluge

An administrator can fulfill an approved movie request from a finished Deluge torrent without an indexer, a Wanted monitor or a new download.

**Selective downloads.** If you chose only some videos in Deluge, wait for the selected files to finish. Requests, Wanted, Activity and queue watches can import them while the torrent is seeding or paused at 100%. Cask leaves files marked **Do Not Download** (priority zero) out of the review, even if the files are already on disk. Cask reads priorities again when importing and restoring a reviewed video. It never changes them.

A missing or inconsistent priority list prevents verification. Check the selection in Deluge before retrying. Split movies need every video selected so a missing final disc cannot go unnoticed. The selective import option applies to existing queue videos. Archive processing and downloads submitted by Cask keep their usual completion checks.

1. Set up the download mapping and library imports. Check **Read-only Deluge queue** on the connection to block new submissions and cross-seeding. Existing connections keep their previous permissions. Editing a connection changes its binding, so check any existing rules before saving.
2. Approve the movie in **Requests** with automatic downloads and delegation off. Choose **Find in Deluge**. Look for **approved movie request** beside a match and verify the file, year and quality.
3. Confirm the selection and choose **Queue imports**. Follow progress in **Requests**. The member can play the imported movie if they have playback access.

Movies must have a known year and be released, unblocked and free of existing jobs, monitors and manager conflicts. Requests can match any enabled Deluge connection. A paused job still owns its request.

For an approved season or series, choose **Find in Deluge** in **Requests** and select the **requested episode** entries you want. A season request covers only that season. A whole series excludes specials. Cask checks each video against the season listing and skips unknown dates and unaired episodes. Cask can inspect up to 500 selected candidate videos across 100 matching seasons per transfer. When there are more than 12 matches, filter the list by title, episode code, air date, resolution or filename. Checked files stay visible as you search.

**Matched by episode title** appears in Requests, Wanted and Activity when Cask can verify the exact episode title. In a regular season folder, the title must be unique within that season. For example, `The.Show.S02.COMPLETE/Departure.mkv` and `The Show (2020)/Season 02/Departure.mkv` can match the episode named Departure. Cask ignores punctuation and case. A leading episode number in `02 - Departure.mkv`, `Episode 02 - Departure.mkv` or `E02.Departure.mkv` must agree with the unique title in that season. An unverified numbered title cannot be reassigned manually. For this layout, the torrent itself must identify the series and season. The title and TMDB episode ID must both be unique in the season, including upcoming episodes. A missing ID, placeholder, duplicate or extra label can prevent a match. Cask checks the same episode identity and air date again before importing or restoring the video.

**Without a season folder**, use the series name and premiere year inside the torrent. Both `The Show (2020)/Departure.mkv` and `The.Show.2020.Departure.mkv` can match Departure. `The Show (2020)/02 - Departure.mkv` and `The.Show.2020.E02.Departure.mkv` also require episode number 2. A number cannot disambiguate a repeated title. Cask checks all regular seasons, including future episodes, even for a single-season request. Both the title and TMDB episode ID must be unique across the series. Missing seasons, a second episode with that title or more than 12 regular seasons prevent the match. Use a season folder for repeated titles or longer shows. The request or monitor still limits which episodes can be imported.

**Matched by air date** shows the date used to identify a regular episode. A file like `The.Show.2025.01.08.mkv` must identify the series. A season folder can supply the name for `The.Show.S02/2025-01-08.webm`. Cask checks TMDB again when you confirm, before import and on restoration. If several episodes air on the same day, use the exact broadcast title or explicit part number from the listing, such as `The.Show.2025.01.08.Part.2.mkv`. A date alone cannot distinguish those broadcasts.

A season request or an episode monitor limits the check to that season. For a whole series or a new title in Activity, a loose file needs a date unique to one regular season. For a date without a season hint, Cask checks the entire series and supports up to 12 regular seasons. For a longer series, use a season folder or request the season you want.

A file such as `Show.S02E01-E02.mkv` can cover two to eight consecutive episodes in one regular season. Every episode must have aired and be free of conflicts. When a torrent contains both the combined video and separate copies, **Select unique matches** leaves those alternatives unchecked. Choose the combined video or the individual files. Cask imports the combined video once and counts each episode separately in Requests.

Each selected video gets a Wanted entry for import and recovery from the original download. Unselected files stay in Deluge for a later review. Members see progress for the tracked episodes in Requests. This does not subscribe to future releases or start indexer searches. Existing episode monitors keep their own quality and client settings. A paused follow still owns its scope.

For monitored movies and episodes, use **Wanted > Find in Deluge** to review completed downloads across multiple torrents. First create individual monitors with library imports enabled on the corresponding Deluge client. Choose **Start paused** to avoid starting a new download during review.

Cask checks active and paused monitors across all Wanted pages, regardless of the current filters. It looks for completed, seeding or paused torrents whose names begin with the monitored title. Each page inspects up to six potential transfers. **Check more transfers** keeps earlier matches. The scan reads names, states and progress from the full queue, including transfers beyond the 5,000 shown in Activity. Check unavailable clients before approving a match. Use **Activity > Transfers > Import to Wanted** for a differently named torrent.

Check the client, torrent, file, measured resolution and size. **Select unique matches** keeps checked files and fills the remaining slots from the filtered list. It checks for competing copies across all loaded results, even those hidden by your filter. For multiple copies, select a specific file. An episode such as `The.Show.S02.COMPLETE/S02E03.mkv` or `The Show (2020)/Season 02/S02E03.mkv` can use the show name from inside the torrent. The download directory outside the torrent cannot supply the title. A conflicting title or season cannot supply a match.

Confirm and queue up to 12 videos from any combination of transfers. Cask verifies every selected file and its monitor or request before saving the batch together. If a selection changed, review again. After queueing, each import runs independently with its own status and retry in Wanted or Requests. Deluge keeps the originals.

## Import an existing split movie

Use **Find in Deluge** for approved requests and Wanted monitors, or **Activity > Transfers > Import to Wanted** for a one-time import. A read-only queue is sufficient. A numbered movie set counts as one selection. Review every filename in order and check that the last disc is present.

The transfer must contain 2 to 12 main videos in one directory. Match the movie title and year, use a common release name and [number the files consecutively](clients.md#import-a-split-movie-from-deluge). All parts must have the same measured resolution. Cask rechecks every source and library ownership before adding the complete folder. Existing folders and upgrade monitors are ineligible. A failed verification leaves the originals in Deluge.

For a specific cut, select the matching **Movie edition** when importing a new title or use a request or monitor for that edition. Label every disc, for example `Film.2024.Extended.Disc.1.of.2.mkv` and `Film.2024.Extended.Disc.2.of.2.mkv`. Cask checks the edition on each source before adding the set and again before restoring a disc. A conflicting cut in the parent folder blocks the match. The library filenames end in the edition tag, so the player shows the cut and disc number together.

**Watch Deluge** also supports split movies when every file declares the total, such as `Film.2024.Disc.1.of.2.mkv` and `Film.2024.Disc.2.of.2.mkv`. For files named only `CD1` and `CD2`, confirm the set manually. For a missing library disc, [restore it from the original torrent](clients.md#restore-a-missing-movie-disc). A [scheduled check](recovery.md) can restore one missing disc by default when torrent restoration is enabled. Restoring several requires a separate opt-in. Split movie upgrades remain unavailable.

## Watch Deluge for approved requests

Use a watch when another tool or person adds torrents to Deluge. An administrator can have Cask import matching completed videos, including future episodes, without an indexer. Read-only Deluge connections work. This writes to your library and leaves Deluge jobs and their files alone.

1. Configure the download mapping and library imports. Approve the movie, season or series in **Requests** without starting a download or delegating the title.
2. On the approved request, choose **Watch Deluge**, select one queue and choose **Start watching**. For regular seasons or a series, choose **Match episode titles in season folders**, **Match episode titles without season folders** or **Match episodes by air date** to include those files alongside numbered episodes. Each option starts off. Stop and restart an existing watch to change them. A movie must already be released. The first check runs automatically.
3. Watch the request for import progress. A movie watch ends when its job is queued. A season or series watch looks for newly completed aired episodes about every 15 minutes. Under **Manage Deluge watch**, choose **Check queue now** to bring the next check forward or **Stop watching** to leave existing jobs and imports in place.

Cask looks for completed torrents starting with the requested title. It checks filenames, measured resolution, the requested quality and episode dates. Whole-series watches exclude specials. Each check queues up to 12 files. When a full batch leaves more distinct matches, Cask schedules another check 15 to 24 seconds later. Other due watches can run first. The next batch uses a fresh scan and ownership checks, even after a restart. When the backlog clears or a check fails, the watch returns to its regular interval. A paused episode monitor or subscription still owns its scope. If a combined video overlaps individual copies, use **Find in Deluge** to choose between them. Video contents cannot establish the title or cut.

A changed connection needs a new watch. Watches inspect matching torrents in batches of up to 32. Cask checks for duplicate copies across the entire result before choosing a video and repeats the scan before queueing imports. A change to the matching list between pages, an incomplete batch or an unreadable video holds the import for a later check. Each Deluge response must fit within 8 MiB. The watch has one minute to finish and holds if it finds more than 5,000 eligible matches. Each transfer supports up to 500 candidate videos and 100 matching seasons. Watches and searches allow 1 MiB of transfer details per torrent and 1.5 MiB per page. If a batch of long filenames exceeds the confirmation limit, choose fewer transfers at once. Use manual review for unlabelled files or archives.

## Import a torrent already in Deluge

An administrator can bring a completed movie or selected episodes into the library while Deluge keeps seeding. Configure the Deluge download mapping and library imports first.

1. Open **Activity > Transfers** and choose **Import to Wanted** on a finished torrent. Cask checks for eligible requests and Wanted entries. If the title is new, choose **Import a new title**. Select **Movie** or **Series**, optionally choose a movie edition, then search by name or enter a TMDB ID such as `#1234`. Check the title and year before choosing a result.
2. Check each filename, movie year or episode number, measured resolution and size. Select up to 12 matches, one per movie or episode. Confirm the matches and choose **Queue imports**.
3. Check progress or retry a failed import in **Wanted**. Once imported, open the title in **Library** for playback.

**Import a new title** works with a read-only Deluge connection, without an indexer, request or prior monitor. Each confirmed movie or episode gets a one-time Wanted entry. Single-file imports also support recovery. It does not start searches or follow future episodes. A numbered special can be imported directly. Cask checks the release date, current ownership, blocklist and selected files again at confirmation.

For a movie or episode already covered by a request or monitor, use **Check existing requests and Wanted**. Existing monitors need the same Deluge connection and library imports enabled. Unselected paused monitors stay paused. Existing automatic upgrade rules can start searching after import.

**If labels are missing**, choose **Assign video** on the individual transfer. For example, `The.Show.S02.COMPLETE/amber.mkv` can be assigned to an aired episode of season two. The season folder can also sit directly under the show name, as in `The Show (2020)/Season 02/amber.mkv`. For a movie, the filename or folder must identify the title and year. Choose the cut when selecting a new movie or use an existing edition monitor. Check the actual video or release listing yourself. Cask cannot verify the cut or episode from the video content. It leaves the choices blank, excludes assignments from **Select unique matches**, and keeps unassigned videos in Deluge.

Indexer search filters such as seeders and scores do not select the file. The measured resolution must be allowed by the monitor. Cask rechecks ownership and the selected download before publication. A changed client, stale review, missing file or competing manager can stop an import. Sources stay in place. This action supports completed MKV, WebM, MP4 and M4V videos in torrents with up to 500 candidate videos. It excludes archives and incomplete files.

## Import a movie or season from a Deluge archive

In **Settings → Sources & clients**, edit Deluge and set **Maximum unpacked video size (GiB)** before creating a download rule. Zero keeps unpacking off. A value from 1 to 128 enables unpacking and limits each video separately. Saving a client changes its revision, so review existing rules before changing this setting.

When Deluge finishes a torrent with one ZIP or one RAR set and no matching loose video, Cask checks the filenames inside. A movie needs its title and year. Each requested episode needs the series name and episode label. Cask skips samples and extras, unpacks only a unique match into a temporary library file, and verifies resolution and audio before publishing. If the library copy goes missing, Cask can use the original archive for recovery while Deluge keeps seeding.

Allow free library space for the unpacked video. A separate copy or conversion also needs space for its output. Cask accepts single-volume RARs and consecutive sets of up to 901 parts in the same folder, including `.rar` with `.r00`, `.r01` and numbered `.part01.rar` sets. Deluge must report every part complete. Keep the whole set for recovery. If any volume changes or goes missing while others remain, Cask stops automatic recovery for review. Archives are limited to 4,096 entries. Review a failed import in Activity and keep the original download for troubleshooting.

**Solid RAR seasons.** Files share compression data, so each episode import can read the entire set. Cask decodes the members in order, checks their integrity and writes only the selected video. Each pass is limited to 128 GiB of uncompressed data, a 64 MiB dictionary and two hours. The configured per-video size and free space checks still apply. A damaged member can block import of another episode in the same set.

**Password-protected ZIPs and RARs.** Use the torrent's 40-character lowercase info hash from Deluge as the filename under `/config/discovery/archive-passwords/` (beside the discovery state file if customized). Use a regular file readable only by discovery, with the exact password on a single UTF-8 line of up to 128 bytes. Keep the directory private and protect configuration backups. Cask reads only that torrent's file during import and recovery. It never saves the password in job history. After adding or correcting the file, open the movie in **Requests** and choose **Retry import**. For an episode, retry the import from **Wanted**. Keep the password available if you want Cask to restore a missing video later.

For encrypted ZIPs, Cask requires a readable directory of member names. The container includes 7-Zip for AES and legacy ZipCrypto members. A standalone Discovery process on Linux needs `7zz` on its execution path. Cask streams one matching video into private staging, checks the decoder result and keeps the original archive for seeding. If verification fails, check the password and the integrity of the original download. For an unencrypted, single-volume ZIP32 using Store or Deflate, Cask can reconstruct a missing or truncated end record in memory. The complete directory must fit in the final MiB, agree with the contiguous local records and pass normal extraction checks. The archive stays unchanged. Nested extraction, missing payloads and damaged directories remain unsupported.

## Cross-seed an existing Deluge transfer

Cross-seeding is off by default. An administrator can inspect a different private tracker for an existing seeding torrent, choose a match and have Cask verify every piece before creating a second Deluge torrent. Check both trackers' rules before using this feature. A tracker can count a metainfo request as a download.

1. Give Acquisition read access to the existing download mount with the same client paths as imports. In split installations, configure storage on Acquisition too. Keep the existing media and download folders separate from staging.
2. Create a dedicated, empty staging directory accessible to Cask and Deluge under the same Linux user. For example, mount the same folder at `/seeds` in both containers. Set `CASK_CROSS_SEED_DIR=/seeds` on Cask and `CASK_CROSS_SEED_ROOT=/seeds` on Cask for the path as seen by Deluge. These must point to the **same storage**. Mismatched paths can cause a new download in Deluge. The staging mount needs write access. This workflow needs Linux with `openat2` support.
3. Configure a separate enabled Torznab or Torrent RSS source with a pinned HTTPS private tracker origin. In **Activity**, choose **Cross-seed** on a seeding Deluge transfer. Select that source, edit the search text and choose **Find matches**. Matching uses the files in the entire torrent, including extras. Searching and confirming each inspect up to eight torrent files on the first page, subject to source limits.
4. Choose **Verify and seed** to recheck the selection. Cask creates a private folder for this job, uses copy-on-write clones when available and otherwise makes independent copies. Allow space for the entire torrent. Verification reads every staged byte in torrent order. Only after a successful check and another Deluge queue check can a new torrent be added. Existing transfers and the library remain unchanged.

**Activity ? Cross-seeding jobs** shows the last 100 jobs and the staging folder ID. Keep the folder while Deluge uses it. After an interrupted or unconfirmed add, check the queue and that folder before taking further action. Cask cannot reclaim a submitted folder automatically. A new instance must use the same Acquisition state volume.

This supports private BitTorrent v1 target files and complete seeding jobs with HTTPS trackers or no trackers. Deluge queues are limited to 5,000 entries. One verification runs at a time, up to 4,096 files, 256 GiB and two hours. Renamed files need an unambiguous match by relative path, filename or size. Magnet-only targets, partial file sets and automatic background discovery are outside this workflow.

## Deluge seeding goals

In **Activity**, open **Transfers** and choose **Seeding goals**. Add the HTTPS tracker origin, such as `https://tracker.example.org:8443`. Leave out the announce path, query and passkey. Enter the minimum seeding hours, share ratio or both. Zero disables that minimum. For a torrent with several matching trackers, Cask uses the highest time and ratio requirements. These settings apply across Deluge connections.

- **Seeding goal pending** means the torrent still needs time, uploads or completion. Filter with `goal:pending`.
- **Seeding at risk** flags a paused or failed transfer or a ratio rule that could stop it early. Choose **Seeding risks** or use `goal:risk` to investigate.
- **Seeding goal met** requires a completed transfer and both configured minimums. Use `goal:met` to see matches.
- **Goal data unavailable** means Deluge did not report enough information to confirm progress. Use `goal:unknown` to review these torrents.

Cask uses the client's cumulative seeding time and share ratio. It cannot verify tracker-side credit. Refresh the queue for a new observation. History retains changes in goal status, including after rules are edited. Tracker paths and passkeys stay out of the queue and its history.

**Keep new matching private torrents seeding past Deluge limits** disables ratio stops and automatic removal when Cask adds a verified private torrent file from the selected origin. This can use disk space and upload bandwidth indefinitely. Reaching a goal never stops or removes a transfer. Changing the setting leaves existing torrents and daemon defaults alone. Magnets and torrents without a verified private origin use the connection setting.

By default, new torrents inherit Deluge's seeding policy. In the Deluge connection editor, enable **Keep new torrents seeding past the ratio limit** to turn off ratio stops and removals on new magnets and torrent files submitted by Cask. Existing torrents and global defaults stay unchanged. This can increase disk and bandwidth use. Verify **No ratio stop** in Activity and check any external cleanup rules separately. A tracker can have additional requirements for seed time or availability.
