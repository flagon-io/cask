# Organize your library

[Quick start](../README.md#quick-start) · [Playback](playback.md) · [Imports](automation.md#optional-imports-and-transcoding-with-isolated-mounts)

- [Local library](#local-library)
- [Import files from disk](#import-files-from-disk)
- [Track movie and episode file changes](#track-movie-and-episode-file-changes)
- [Inspect video and audio streams](#inspect-video-and-audio-streams)
- [Browse your library](#browse-your-library)
- [Keep a restricted catalog separate](#keep-a-restricted-catalog-separate)
- [Check music, books, audiobooks and comics](#check-music-books-audiobooks-and-comics)
- [Match a local library](#match-a-local-library)

## Local library

The default Compose mount maps `./library` to `/library`. Use `CASK_LIBRARY_PATH` to select another host directory. Cask reads files under `Movies`, `TV`, `TV Shows` and `Series` on inventory refresh, with a 30-second cache. Only optional imports write to the destination. A separate read-only `/data` mount is not scanned.

- `Movies/Arrival (2016) {tmdb-329865}/Arrival.mkv`
- `TV/Example (2020) {tmdb-123}/Season 01/Example.S01E01.mkv`

Use a folder per title. Movie files directly under `Movies` are also recognized. For a single episode, use `S01E02`, `S1E2`, `1x02` or `01x02`. The x form accepts one or two season digits and exactly two episode digits. Cask recognizes these names in the library, returned releases, RSS feeds and completed downloads. Indexer queries use `S01E02` by default. Choose an alternate spelling per source under **Episode query format**. Mixed or repeated labels require review. Use the S/E format for combined episodes. Counts represent files, not episode completeness. Untagged titles appear in Library but cannot participate in exact identity checks. Symlinks, hidden files, empty files and common extras folders are skipped. An unreadable directory, a scan deeper than eight levels or over 250,000 entries reports an unavailable source and blocks automatic acquisition.

### Connect existing media folders

Open **Library** after startup. You can play recognized files without a Plex server, TMDB token, download client or import job. The administrator sees scan progress and movie and TV file counts in guided setup and Library. Open Library pages refresh after a complete scan. **File history → Needs review** identifies issues such as unlabelled episodes. Matching, moving files, replacement downloads and cleanup each have separate controls.

For a shared parent directory with custom names, set these values in your private `.env` and recreate the container.

```dotenv
CASK_LIBRARY_PATH=/mnt/user/media
CASK_MOVIE_FOLDERS=Films,Classics
CASK_TV_FOLDERS=Shows
```

The folder lists add up to 32 direct children to the standard names and use exact spelling. Leave them blank if you use only standard folders. A missing configured folder, duplicate name or symlink makes the scan unavailable. Keep private media outside these shared folders. The standard library mount allows writes for enabled imports.

For **separate read-only folders**, keep the default writable Cask library separate from your existing collection. With standard Compose, set the following host paths in `.env` and add [compose.media.yml](../compose.media.yml). This example uses Unraid shares. Desktop installations can point the variables at folders on different drives.

```dotenv
CASK_EXISTING_MOVIES=/mnt/user/Films
CASK_EXISTING_TV=/mnt/user/Shows
```

```sh
docker compose -f compose.yml -f compose.media.yml up -d --build
```

Both directories must exist. The overlay exposes them under `/library/Existing Movies` and `/library/Existing TV`. Reserve those two names and avoid mounting the same files twice. Include the same overlay when recreating or stopping the stack. Keep any torrent and VPN overrides too. For split services, mount the corresponding directories read-only under Catalog's library and configure the two folder lists on Catalog. For shared storage the library is under `/data/media`.

### Episodes without a show folder

Cask groups loose episodes directly under `TV`, `TV Shows` or `Series` by the exact title before the episode number. For example, `TV/Example (2020) {tmdb-123} - S01E01.mkv` and `TV/Example (2020) {tmdb-123}.1x02.mp4` play in order. Keep the title, year and optional tag consistent. A show directory with the same name stays separate.

For untagged episodes, use [Match local titles](#match-a-local-library). Review the match again if the group changes. A shared directory cannot establish ownership for automatic upgrades or recovery. Cask leaves the files in place. Put private videos outside the library roots.

## Import files from disk

Use **Library > Import files** as an administrator to organize completed movies and episodes without a download client. Configure TMDB and [enable local imports](automation.md#optional-imports-and-transcoding-with-isolated-mounts) first. Keep the source separate from your library. Do not put private videos or active downloads here.

1. Create an `imports` folder inside your completed downloads mount. For example, with `CASK_DOWNLOAD_PATH=/mnt/user/data/downloads`, use `/mnt/user/data/downloads/imports`. In shared mode use `torrents/imports` under the shared data directory.
2. Put finished MKV, MP4, M4V or WebM videos there. Choose **Scan folder** and filter by folder or filename. Cask skips hidden files, symlinks, empty files and common extras. The scan stays local.
3. For a mixed batch, select up to 24 videos or complete movie sets and choose **Auto-match selected**. This sends parsed titles or IDs from selected filenames and folders to TMDB. Try `Signal Ridge (2024).mkv`, `North Shore.S01E02.webm` or `North Shore (2024)/Season 01/S01E02.webm`. A matching `{tmdb-123}` or `[tmdbid-123]` tag can disambiguate a title. Cask checks the title, any supplied year and release details. It leaves ambiguous names, duplicate targets and searches larger than three pages for manual matching.
4. Check the suggestions. Use **Remove** to change a pairing. For manual matching, select one movie or a group of episodes from the same series. Choose **Match selected** and search TMDB by title or ID such as `#123`. Identify the movie edition if applicable. For episodes, Cask fills in explicit numbers such as `S02E01`. For unnumbered videos, enter the season and episode yourself. Season zero means specials.
5. Repeat for other titles in the same batch, up to 24 selections. **Review destinations** shows each source, measured resolution, episode title when available and proposed library path. Check every pairing before confirming. Cask cannot identify a film or episode from the footage.
6. Choose **Queue imports**. Cask saves the batch together and processes each video separately. Isolated mounts use a copy. Shared mode requires a hardlink. Both keep the source and refuse to replace a destination. Cask checks the file, release metadata and ownership again before publication.

**Split movies** count as one selection. Keep all two to twelve discs in one folder with the same title, year and disc marker. Include the total in every filename, for example `Signal Ridge (2024) - Disc 1 of 2.mkv` and `Signal Ridge (2024) - Disc 2 of 2.mkv`. Cask also recognizes CD, Disk, Pt and Part. The videos must share one resolution. Check every filename and destination in order. Cask stages all discs before adding one new movie folder. If a disc is missing, duplicated or changed, check the originals and scan again. For a specific edition, repeat the cut before each disc number, for example `Signal Ridge (2024) Directors Cut - Disc 1 of 2.mkv`. Check the suggested cut and the edition tag on every destination. A missing or conflicting label prevents an edition-specific import. Split movies always need a new movie folder.

**Combined episodes** stay in one file. For two to eight consecutive episodes in one regular season, label the file explicitly, for example `North Shore.S02E01-E03.mkv` or `North Shore.S02E01E02E03.mkv`. Both automatic and manual matching keep the full range. Review lists each episode in order. All must have aired and be available to import. If another file includes any of those episodes, select just one copy. Cask checks the whole range again before adding the video to your library.

**Recent jobs** shows up to 200 active and recent jobs. Scans hide queued and previously imported files recorded there by default. If a job fails or is interrupted, check its destination and review the source again. A failed job does not undo successful imports. The queue does not subscribe to future releases or send a download request.

The folder can contain up to 500 candidate videos, 10,000 entries and eight levels, with relative paths up to 512 bytes. Use smaller groups for slow storage. Import supports 720p, 1080p and 2160p videos. Ambiguous episode ranges and unaired titles need separate handling. Existing requests, monitors, active manager routes, conflicting provider labels or an unavailable catalog can prevent import. For an approved request already in Deluge, use [Find in Deluge](deluge.md#find-wanted-movies-and-episodes-in-deluge).

## Track movie and episode file changes

Open **Library > File history** as an administrator. New indexes use **Watch folders** immediately, including installations that have never opened File history. Existing schedules remain unchanged. Choose **Scan files** for an immediate check. The first scan lists the videos already on disk without counting them as new additions. This covers your existing movie and TV folders, including files added outside Cask.

Under **Scan schedule**, choose how Catalog should notice new files.

- **Manual** keeps your history and runs only when you choose **Scan files**.
- **Hourly** and **Daily** check for a due scan at startup and about every 15 minutes.
- **Watch folders** scans at startup and when enabled. On Linux, Catalog listens for changes under the media root and in each scanned movie and TV directory. It groups events over five seconds and runs one complete scan per batch. File history refreshes while open. This setting only updates inventory and history. Recovery permissions are separate.

Watch mode also scans every 15 minutes to catch missed events. Some network mounts never report changes made on another host. If folder notifications are unavailable or the system watch limit is reached, the dialog shows a warning and Catalog retries on the next periodic scan. Failed folder scans retry after one minute and keep the previous inventory. Choose an hourly or daily schedule if frequent full scans put too much load on storage.

- **Changes** lists the latest 10,000 additions, changes, disappearances and returns. A file move can produce two entries. Cask compares paths, sizes, modification times and, on Linux, filesystem and inode numbers. Changes to episode overlap warnings also appear here.
- **Missing** lists up to 250,000 paths absent from the latest successful scan. Check the mount before replacing anything. For Cask imports, use the recovery controls in Wanted or Requests.
- **Needs review** flags empty videos, missing or duplicate [movie parts](playback.md#play-a-movie-split-across-files), TV files without a show title or clear episode label, and overlapping numbers in the same folder or loose group and season. For example, a combined S01E01-E03 and a separate S01E02 both appear here.
- **All files** searches the current inventory by relative path. A listed file may still need matching or conversion before playback.

Scans follow the same video extensions, folder exclusions and directory limits as the local library. A failed scan keeps the last complete inventory. If a previously scanned top-level media directory disappears, restore the mount or directory before scanning again. An accessible but empty directory may look like missing files. Manual scans have a short request timeout. For a large library, schedule a scan to allow up to three minutes. File history never edits, deletes or automatically reacquires a video.

Open **Video storage trend** to compare total movie and episode bytes with the oldest successful daily scan in the last 30 days. Each successful scan replaces that UTC day's sample. After at least seven days between observations, Cask projects the net daily change forward 30 days from the latest scan, with a floor of zero. Filters leave the trend unchanged. Hardlinks count per path. Use System health to check actual space on disk. A forecast never triggers cleanup.

## Inspect video and audio streams

In **Library > File history**, run **Scan files** and choose **Inspect streams**. This administrator check covers indexed movie and TV files, including existing collections and videos added through **Import files**. It checks the whole inventory even when you have a search or filter open.

- Open **All files** for resolution, video and main audio codecs, audio and subtitle track counts and inspection times. Labelled commentary counts as a track but cannot satisfy the main audio check.
- Use **Unchecked** to see what's left. Each click spends up to nine seconds on up to 500 files. Unchecked videos go first, then the oldest inspections. Click again to continue.
- Use **Stream warnings** to find files with no recognized main audio, unreadable or unsupported formats, and files that need a fresh scan. If a video changed or disappeared, check the mount and choose **Scan files** again. A successful scan discards results for changed or missing files.

For automatic checks, choose **Hourly**, **Daily** or **Watch folders** and enable **Inspect indexed video and audio streams in the background**. This is off by default. Catalog works through pending files at startup and about every 15 minutes, even between inventory scans. Hourly and daily schedules allow 45 seconds per batch. Watch mode also checks after folder changes and uses nine seconds per batch. Background checks skip results less than 24 hours old. Choosing **Manual** disables background inspection and keeps past results.

Catalog reads metadata from MP4, MOV, Matroska and WebM family files. A warning can mean that a format is unsupported or a check timed out. A recognized stream cannot guarantee playback or audible dialogue. These checks never download, convert or repair files. For recovery of managed imports, see [Wanted file checks](recovery.md).

## Browse your library

Library opens in poster view. Switch to the list for source and file details. More titles load as you scroll in both layouts. If a page fails, choose **Retry** to keep your place. **Back to top** returns to the filters. For Previous and Next buttons, choose **Use pages** below the results. Choose **Continuous scroll** to switch back. Cask remembers both preferences in this browser. Search by title, filter by type, player or genre, or sort by title, release year or recent additions. **Recent** uses each server’s added date and the latest file modification time for local titles. Titles with unknown dates sort last. Choose a genre on a title to explore the rest of your library. Genre filters use tags supplied by connected services.

Cask reads artwork from Plex, Jellyfin and Emby through the catalog service. A local movie or series folder can also contain a `poster.jpg`, `poster.jpeg`, `poster.png` or `poster.webp` file up to 5 MiB. For series, put the image in the show folder above the season folders. When artwork is unavailable, Cask can use a matched TMDB ID and your configured TMDB credential. Titles without artwork remain browsable.

### Save a collection

Set a title search, media type, genre, player or sort order in the Library. Open **My collections**, give the current selection a name and choose **Save collection**. You can save up to 24 combinations per account. Open one to apply those filters from the first page, including new matching titles and their current posters. **Remove** forgets only the saved rule. These collections stay private to your account.

For a shared filter, an administrator can open **Household collections**, enter a name and choose **Share collection**. All viewers with library access can read the name, search terms and filters. Only administrators can add or remove household collections. Each household has 24 slots separate from personal collections. Reopen a collection to include newly matching titles. Sharing never grants additional library or playback permissions, edits an external server or removes any media.

## Keep a restricted catalog separate

This feature is disabled by default. It supports a separate local video inventory and a private watchlist for **one named administrator**. It never sends titles to metadata providers, download clients or shared notifications.

1. In **Requests ? Your account ID**, copy the account ID of the administrator who should have access.
2. Mount a dedicated read-only folder such as `/private` outside the shared library. Keep these files out of shared mounts, downloads and connected media servers. Do not expose the same files through a second mount or a hardlink. Cask cannot detect every filesystem alias or restrict media already visible through other services.
3. Set `CASK_RESTRICTED_DIR=/private` and `CASK_RESTRICTED_ADMIN` to that single account ID on Cask, or on Catalog in split mode. Restart and open the lock icon in **Library**. A regular member, a different administrator and a wildcard grant cannot open the catalog.
4. Label a file like `Studio/Title {stashdb-01912345-0000-7000-8000-000000000001}.mkv`. Use `tpdb` for a separate provider namespace. These UUIDs are local labels. MP4, MKV, WebM, AVI, MOV and M4V files are recognized. Duplicate identities and empty files need review.
5. Choose **Follow** or **Track a private title**. Each scan checks up to 500 watches against current files. Missing watches clear when a matching file arrives. Scanning reads filenames and file sizes only. The dialog closes when the tab is hidden.

Remove both settings and restart to disable access. Watches persist in a separate owner-readable JSON file beside Catalog's source configuration. That file contains private titles and provider IDs in plain text. Protect configuration backups. Each account and root path has a separate watchlist. This feature does not provide playback, remote metadata lookup or acquisition.

## Check music, books, audiobooks and comics

With local storage configured, administrators can open these collections even when the movie and TV library is empty. See the [collection guide](collections.md) for folder examples, embedded tags, audiobook chapters and publication watches. These libraries use local files and have separate scan histories.

## Match a local library

Administrators can open **Library → Match local titles** beside Refresh, or choose **Match title** on an individual movie or series. Select an untagged title and search by name or enter a TMDB ID such as `#329865`. **Find suggestions** searches TMDB for dated titles on the current page. Only unique exact title and year matches on a single results page are suggested. Review up to 12 at once before saving. The **Linked** tab lets you change or remove a match.

Cask verifies each selection against TMDB, checks the local inventory again, then saves the whole batch together. A stale file or a conflicting local identity stops the batch. A match is metadata only. It affects discovery, player links and download checks without renaming files, granting replacement rights or changing external managers. TV availability still follows the episode numbers in each filename. New episodes in a matched series folder inherit the link. A movie replaced outside Cask needs a new review. Titles with explicit TMDB tags are excluded from manual linking.

**Matching multiple movie editions.** In an untagged folder such as `Movies/Film (2023)`, put each cut directly in the folder and repeat its exact name, for example `Film (2023) {edition-Theatrical}.mkv` and `Film (2023) {edition-Extended}.mkv`. Cask also recognizes `Director's Cut`, `Final Cut` and `Unrated`. Review the edition labels together before linking. Each cut needs a distinct file and label. Duplicate labels, two hardlinks to the same file, extra unlabelled videos and mismatched titles prevent matching.

For a movie or series already linked or tagged with a TMDB ID, open its Library details and choose **Refresh metadata**. For a batch, use **Library → Match local titles → Metadata**, select up to 12 titles and review the changes. Cask fetches the latest title, year, genres and available details when you save. The saved overview, runtime or season count and rating remain available if TMDB goes offline. Poster images still need a local copy or network access. Search also finds the original local name.

Under **Metadata schedule**, choose **Refresh now and daily** or **Refresh now and weekly** to repeat the check for the selected titles. The default refresh keeps each existing schedule. New titles start with manual checks. The review shows the last refresh and next check. Choose **Stop scheduled checks** for scheduled titles to keep their saved details even when TMDB is offline.

Discovery checks one due title every 30 seconds. If verification fails, Cask keeps the saved details and retries in about an hour. Open **Library → Match local titles → Metadata** to see failed checks and review retry times. Refresh keeps the same provider ID, files and playback history. For a tagged title, choose **Restore filename title** during review to clear saved details and use its original name and year again. The tag stays in place. Restoring the filename or changing a manual link also removes its schedule.
