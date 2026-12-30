# Organize your library

[Quick start](../README.md#quick-start) · [Playback](playback.md) · [Imports](automation.md#optional-imports-and-transcoding-with-isolated-mounts)

- [Local library](#local-library)
- [Browse your library](#browse-your-library)
- [Keep a restricted catalog separate](#keep-a-restricted-catalog-separate)
- [Check music, books, audiobooks and comics](#check-music-books-audiobooks-and-comics)
- [Match a local library](#match-a-local-library)

## Local library

The default Compose mount maps `./library` to `/library`. Use `CASK_LIBRARY_PATH` to select another host directory. Cask reads files under `Movies`, `TV`, `TV Shows` and `Series` on inventory refresh, with a 30-second cache. Only optional imports write to the destination. A separate read-only `/data` mount is not scanned.

- `Movies/Arrival (2016) {tmdb-329865}/Arrival.mkv`
- `TV/Example (2020) {tmdb-123}/Season 01/Example.S01E01.mkv`

Use a folder per title. Movie files directly under `Movies` are also recognized. For a single episode, use `S01E02`, `S1E2`, `1x02` or `01x02`. The x form accepts one or two season digits and exactly two episode digits. Cask recognizes these names in the library, returned releases, RSS feeds and completed downloads. Indexer queries use `S01E02` by default. Choose an alternate spelling per source under **Episode query format**. Mixed or repeated labels require review. Use the S/E format for combined episodes. Counts represent files, not episode completeness. Untagged titles appear in Library but cannot participate in exact identity checks. Symlinks, hidden files, empty files and common extras folders are skipped. An unreadable directory, a scan deeper than eight levels or over 250,000 entries reports an unavailable source and blocks automatic acquisition.

## Browse your library

Library opens in poster view. Switch to the list for source and file details. More titles load as you scroll in both layouts. If a page fails, choose **Retry** to keep your place. **Back to top** returns to the filters. For Previous and Next buttons, choose **Use pages** below the results. Choose **Continuous scroll** to switch back. Cask remembers both preferences in this browser. Search by title, filter by type, player or genre, or sort by title, release year or recent additions. **Recent** uses each server’s added date and the latest file modification time for local titles. Titles with unknown dates sort last. Choose a genre on a title to explore the rest of your library. Genre filters use tags supplied by connected services.

Cask reads artwork from Plex, Jellyfin and Emby through the catalog service. A local movie or series folder can also contain a `poster.jpg`, `poster.jpeg`, `poster.png` or `poster.webp` file up to 5 MiB. For series, put the image in the show folder above the season folders. When artwork is unavailable, Cask can use a matched TMDB ID and your configured TMDB credential. Titles without artwork remain browsable.

## Keep a restricted catalog separate

This feature is disabled by default. It supports a separate local video inventory and a private watchlist for **one named administrator**. It never sends titles to metadata providers, download clients or shared notifications.

1. In **Requests ? Your account ID**, copy the account ID of the administrator who should have access.
2. Mount a dedicated read-only folder such as `/private` outside the shared library. Keep these files out of shared mounts, downloads and connected media servers. Do not expose the same files through a second mount or a hardlink. Cask cannot detect every filesystem alias or restrict media already visible through other services.
3. Set `CASK_RESTRICTED_DIR=/private` and `CASK_RESTRICTED_ADMIN` to that single account ID on Cask, or on Catalog in split mode. Restart and open the lock icon in **Library**. A regular member, a different administrator and a wildcard grant cannot open the catalog.
4. Label a file like `Studio/Title {stashdb-01912345-0000-7000-8000-000000000001}.mkv`. Use `tpdb` for a separate provider namespace. These UUIDs are local labels. MP4, MKV, WebM, AVI, MOV and M4V files are recognized. Duplicate identities and empty files need review.
5. Choose **Follow** or **Track a private title**. Each scan checks up to 500 watches against current files. Missing watches clear when a matching file arrives. Scanning reads filenames and file sizes only. The dialog closes when the tab is hidden.

Remove both settings and restart to disable access. Watches persist in a separate owner-readable JSON file beside Catalog's source configuration. That file contains private titles and provider IDs in plain text. Protect configuration backups. Each account and root path has a separate watchlist. This feature does not provide playback, remote metadata lookup or acquisition.

## Check music, books, audiobooks and comics

With local storage configured, an administrator can open **Library → Other libraries** and choose **Scan folder**. Each tab reads one directory under the existing media root. Folder names are case insensitive. Scans leave media unchanged and never submit downloads. Only administrators can browse this inventory.

| Directory | Example relative path | What Cask counts |
| --- | --- | --- |
| music | `Artist/Sunrise [tracks-12+8]/CD 2/01 - Dawn.flac` | Numbered tracks on each disc. A gap of 2.4 means track four on disc two. |
| books | `Author/Sunrise {isbn-9780306406157}.epub` | A nonempty EPUB, PDF, MOBI, AZW3 or FB2 file. Formats with the same file stem in the same folder share one entry. |
| audiobooks | `Author/Sunrise {isbn-9780306406157} [chapters-12]/01.m4b` | Numbered audio files, independent of the ebook. Embedded chapters are not counted. |
| magazines | `Orbit {issn-0317-8471}/Orbit #12.pdf` | One entry per ISSN and positive issue number. Use PDF, EPUB, CBZ or CBR. |
| comics | `Series/Sunrise {comicvine-1200} [issues-6]/Sunrise #1.cbz` | Numbered CBZ, CBR, CB7 or PDF files. Put each volume in its own directory. |

Use one folder per album, audiobook or volume. Optional provider tags go before the optional total. For music, use `{mbid-UUID}` with the MusicBrainz release UUID. Provider tags are local labels. Cask does not contact these providers. Numbers start at one. Without totals or with unnumbered files, coverage is unknown. Duplicate numbers, invalid totals, empty files and duplicate provider IDs within a collection need review. The list shows the first 20 missing positions. A complete count does not verify media integrity.

Under **Books**, open **Authors and editions** to follow an author folder by name or enter a specific ISBN and publication date. The folder count includes all titles in folders of that name. An edition matches by ISBN across the books library. Under **Magazines**, open **Issue schedules** and enter the title, ISSN, first expected number, date and frequency. Cask checks ISSN digits and groups copies by ISSN and number. For example, `#012` and `#12` produce one issue flagged for review. Both files are preserved.

A watch enables a local scan at startup and every 15 minutes. Choose **Scan folder** for an immediate check. Watches use the last successful scan. Weekly, monthly, quarterly and yearly schedules count issues due by today's UTC date, display up to 12 missing numbers and show the next expected issue. A schedule starting on January 31 uses the last day of February and returns to March 31. Dates and numbers come from your schedule. Cask does not look up publisher catalogs or acquire books and magazines. **Unfollow** removes the watch and leaves the inventory and files alone. The last watch on a tab turns off its scheduled scans when removed. Catalog stores up to 100 watches per tab in a new `publication_settings` table alongside existing playback data.

Search by title, parent folder or ID. **Needs review** includes unknown, incomplete and conflicting entries. Catalog adds a library_collections table to its local playback.sqlite database on first use. Existing playback records stay unchanged. Each tab stores its last successful inventory and up to 20 change summaries. Identical scans refresh the latest timestamp. Missing folders and failed scans preserve the previous inventory. Scans skip hidden entries and symbolic links and stop at 20,000 titles, 250,000 directory entries or eight folder levels. These limits apply separately to each scan.

## Match a local library

Administrators can open **Library → Match local titles** beside Refresh, or choose **Match title** on an individual movie or series. Select an untagged title and search by name or enter a TMDB ID such as `#329865`. **Find suggestions** searches TMDB for dated titles on the current page. Only unique exact title and year matches on a single results page are suggested. Review up to 12 at once before saving. The **Linked** tab lets you change or remove a match.

Cask verifies each selection against TMDB, checks the local inventory again, then saves the whole batch together. A stale file or a conflicting local identity stops the batch. A match is metadata only. It affects discovery, player links and download checks without renaming files, granting replacement rights or changing external managers. TV availability still follows the episode numbers in each filename. New episodes in a matched series folder inherit the link. A movie replaced outside Cask needs a new review. Titles with explicit TMDB tags are excluded from manual linking.

**Matching multiple movie editions.** In an untagged folder such as `Movies/Film (2023)`, put each cut directly in the folder and repeat its exact name, for example `Film (2023) {edition-Theatrical}.mkv` and `Film (2023) {edition-Extended}.mkv`. Cask also recognizes `Director's Cut`, `Final Cut` and `Unrated`. Review the edition labels together before linking. Each cut needs a distinct file and label. Duplicate labels, two hardlinks to the same file, extra unlabelled videos and mismatched titles prevent matching.

For a movie or series already linked or tagged with a TMDB ID, open its Library details and choose **Refresh metadata**. For a batch, use **Library → Match local titles → Metadata**, select up to 12 titles and review the changes. Cask fetches the latest title, year, genres and available details when you save. The saved overview, runtime or season count and rating remain available if TMDB goes offline. Poster images still need a local copy or network access. Search also finds the original local name.

Under **Metadata schedule**, choose **Refresh now and daily** or **Refresh now and weekly** to repeat the check for the selected titles. The default refresh keeps each existing schedule. New titles start with manual checks. The review shows the last refresh and next check. Choose **Stop scheduled checks** for scheduled titles to keep their saved details even when TMDB is offline.

Discovery checks one due title every 30 seconds. If verification fails, Cask keeps the saved details and retries in about an hour. Open **Library → Match local titles → Metadata** to see failed checks and review retry times. Refresh keeps the same provider ID, files and playback history. For a tagged title, choose **Restore filename title** during review to clear saved details and use its original name and year again. The tag stays in place. Restoring the filename or changing a manual link also removes its schedule.
