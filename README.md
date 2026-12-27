# Cask

> [!WARNING]
> **Cask is in early alpha and is not ready for use.** Keep your existing stack running. If you want to try Cask, use a disposable installation with sample media on a trusted local network. See the [replacement audit](docs/replacement.md) for known gaps.

Cask is a self-hosted media manager. Browse movies and series, review household requests, index local files, and automate movie and episode downloads through your own sources and an external client (Deluge, qBittorrent, Transmission, SABnzbd or NZBGet). Run it without Radarr, Sonarr, Seerr or a playback server.

![Cask Discover showing a featured movie, streaming filters and trending titles](docs/images/cask-discover.jpg)

*The Discover page with fictional titles and sample artwork.*

## Quick start

Use the included [published-image Compose file](compose.image.yml):

```sh
docker compose -f compose.image.yml up -d
```

Or build from the source repository:

```sh
docker compose up -d --build
```

Open http://localhost:8080. Retrieve your one-time setup code from the running container (Linux, macOS, Windows PowerShell or Git Bash):

```sh
docker exec cask sh -c "cat /config/setup-token"
```

Create the owner account using the setup code. Local account passwords need at least six characters with no complexity rules. Use a longer, unique password and HTTPS for remotely accessible installations. Integration credentials follow their upstream service requirements, not the Cask account policy. The browser then opens a guided setup wizard for your TMDB credential, media servers, acquisition connections and request permissions. Choose **Finish later** to resume from **Settings → Guided setup**. The browser remembers only the last step for your account. Additional registrations are disabled by default. The owner has administrative and catalog access automatically; the code is consumed during initial setup. Never share the code or your configuration directory. To allow additional users explicitly, set `CASK_ALLOW_SIGNUP=true`; by default new accounts are members with no catalog access. Use `CASK_CATALOG_VIEWERS` to grant read-only access by account ID, or `*` to allow all authenticated accounts.

If Cask restarts while you’re signed in, the browser retries temporary session and permission failures before opening the requested page. If you see **Account check unavailable**, choose **Retry access check** once the server is ready. This checks access again without resubmitting a download or other action.

### Your Cask workspace

Cask opens to Discover after sign-in. Browse movies and series, explore regional streaming catalogs, and create requests. Library presents connected titles and availability; Requests tracks approvals and fulfillment; Activity shows release search and external transfer queues. Administrators configure optional media servers, download clients, sources, request permissions, delegation, and notifications in Settings. Arr applications are **not required** for discovery, requests, transfer observation or manual movie downloads.

### Install on a phone

1. Give Cask a trusted HTTPS origin reachable from the phone. For example, proxy `https://cask.home.example` to the published Cask port and set `CASK_BASE_URL=https://cask.home.example`. Preserve the original host, scheme and byte-range headers. The default Compose bind is loopback. If the proxy runs on another host, bind `CASK_BIND_ADDRESS` to an appropriate LAN interface and restrict access to the proxy. Recreate the container after changing settings.
2. Open that exact URL on the phone and sign in. Tap your avatar → **Install Cask**. In iPhone Safari, use **Share → Add to Home Screen**, enable **Open as Web App** if offered, then tap **Add**. On Android, use **Install app** or **Add to Home screen** in the browser menu.
3. Launch Cask from the home screen. It still needs a connection to your server. Cask does not cache authenticated pages or video for offline use.

### Recover a failed download

Open **Wanted → Job history** as an administrator to trace a movie or episode across searches, transfers and imports. Search by title, episode code, release or error. **Failures and interruptions only** includes client outages, stalled transfers, blocked jobs and failed imports, even when the original download later succeeded. Repeated polls during one outage produce a single entry. Removing a monitor leaves its recent history intact.

Cask records changes from this version onward. Discovery keeps up to 2,048 changes across the installation, dropping older entries sooner if its state file approaches the size limit. Release skips are stored separately, so an expired history entry never makes a skipped release eligible again.

For a movie, episode or series subscription with imports enabled, optionally select **Try up to two other releases**. A confirmed client failure skips that release and starts a new ranked search after a short delay. Two exclusions exhaust the automatic budget. This leaves the original transfer in your client. Search, submission and import still check the library and your saved settings.

In **Wanted**, **Retry** checks the original transfer. **Skip release** asks for confirmation before excluding it and looking for an alternative. Cask remembers up to 20 skips for the same TMDB movie or exact season and episode range. Across indexers it compares the torrent info hash or the normalized Usenet release name. Renaming a Usenet release can defeat that match. Season packs and individual episodes have separate searches.

**Blocklist → Skipped releases** lets administrators review skips from active and removed monitors. Use **Allow again** while searching, paused, blocked or after removing a monitor. This preserves the automatic replacement limit and starts no download. If you remove tracking, Cask keeps skip history for the most recent 512 removed monitors with skips or used retries. Recreating one restores its exclusions and used retries with the newly selected automation settings. Manual movie selection, previews and automatic searches also check retained skips. Older exclusions may lack release details. Monitors removed before this update have no recoverable history.

When a confirmed transfer disappears or the client stops responding, Cask keeps its original ID across restarts and retries the status check with increasing delays up to about an hour. After five consecutive unavailable checks, look in **Wanted → Needs attention**. Choose **Check transfer** to poll sooner. A missing response never triggers another submission. A changed client binding still requires administrator review.

After two hours of unchanged active download progress, a monitor appears under **Needs attention**. Pauses, missing progress and outages reset the timer. Stalls, ambiguous submissions and import errors never trigger automatic replacement. Check available space and client errors before skipping.

When explicitly selecting a season pack with imports enabled, you can opt into **Try up to two other packs**. Every selected episode must have a confirmed client failure on the same transfer. Cask rechecks the season, library, client and monitor settings before scheduling one shared search. Each alternative can download a full season. The two-retry limit survives restarts. If any episode succeeded, review the pack in **Wanted**. **Replace pack** and **Search separately** turn off automatic retries for the new searches.

### Browse your library

Library opens in poster view. Switch to the list for source and file details. More titles load as you scroll in both layouts. If a page fails, choose **Retry** to keep your place. **Back to top** returns to the filters. For Previous and Next buttons, choose **Use pages** below the results. Choose **Continuous scroll** to switch back. Cask remembers both preferences in this browser. Search by title, filter by type, player or genre, or sort by title, release year or recent additions. **Recent** uses each server’s added date and the latest file modification time for local titles. Titles with unknown dates sort last. Choose a genre on a title to explore the rest of your library. Genre filters use tags supplied by connected services.

Cask reads artwork from Plex, Jellyfin and Emby through the catalog service. A local movie or series folder can also contain a `poster.jpg`, `poster.jpeg`, `poster.png` or `poster.webp` file up to 5 MiB. For series, put the image in the show folder above the season folders. When artwork is unavailable, Cask can use a matched TMDB ID and your configured TMDB credential. Titles without artwork remain browsable.

### Match a local library

Administrators can open **Library → Match local titles** beside Refresh, or choose **Match title** on an individual movie or series. Select an untagged title and search by name or enter a TMDB ID such as `#329865`. **Find suggestions** searches TMDB for dated titles on the current page. Only unique exact title and year matches on a single results page are suggested. Review up to 12 at once before saving. The **Linked** tab lets you change or remove a match.

Cask verifies each selection against TMDB, checks the local inventory again, then saves the whole batch together. A stale file or a conflicting local identity stops the batch. A match is metadata only. It affects discovery, player links and download checks without renaming files, granting replacement rights or changing external managers. TV availability still follows the episode numbers in each filename. New episodes in a matched series folder inherit the link. A movie replaced outside Cask needs a new review. Titles with explicit TMDB tags are excluded from manual linking.

**Matching multiple movie editions.** In an untagged folder such as `Movies/Film (2023)`, put each cut directly in the folder and repeat its exact name, for example `Film (2023) {edition-Theatrical}.mkv` and `Film (2023) {edition-Extended}.mkv`. Cask also recognizes `Director's Cut`, `Final Cut` and `Unrated`. Review the edition labels together before linking. Each cut needs a distinct file and label. Duplicate labels, two hardlinks to the same file, extra unlabelled videos and mismatched titles prevent matching.

For a movie or series already linked or tagged with a TMDB ID, open its Library details and choose **Refresh metadata**. For a batch, use **Library → Match local titles → Metadata**, select up to 12 titles and review the changes. Cask fetches the latest title, year, genres and available details when you save. The saved overview, runtime or season count and rating remain available if TMDB goes offline. Poster images still need a local copy or network access. Search also finds the original local name.

Under **Metadata schedule**, choose **Refresh now and daily** or **Refresh now and weekly** to repeat the check for the selected titles. The default refresh keeps each existing schedule. New titles start with manual checks. The review shows the last refresh and next check. Choose **Stop scheduled checks** for scheduled titles to keep their saved details even when TMDB is offline.

Discovery checks one due title every 30 seconds. If verification fails, Cask keeps the saved details and retries in about an hour. Open **Library → Match local titles → Metadata** to see failed checks and review retry times. Refresh keeps the same provider ID, files and playback history. For a tagged title, choose **Restore filename title** during review to clear saved details and use its original name and year again. The tag stays in place. Restoring the filename or changing a manual link also removes its schedule.

### Watch from the library

Open a local movie or series in **Library** and choose **Watch in Cask**. Choose a version or episode, seek, or resume on another device signed in as the same user. At the end of an episode you can cancel the countdown or skip ahead. The player offers direct play of compatible local files only. Codec support depends on the browser and device. Cask does not transcode during playback or proxy video from a media server. Links to Plex, Jellyfin and Emby appear only when a connected server has a matching playable item.

**Request subtitles.** In Discover, expand **Request subtitles** before submitting a title, season selection or movie collection. Choose up to five language and track type combinations, or reuse a profile saved in this browser. Each new request stores its own copy. You and your administrators can see those choices in **Requests**.

Once a local file is available, members with playback access can open **Requests → Playback** to check the selected version or episode. A forced track alone cannot satisfy a full dialogue request. For an accessibility request, Cask looks for SDH or CC labels. An administrator can add a missing track with **Manage subtitles**. Reopen Playback to check again. Requesting a track does not trigger a download or delay the video import.

After an import or version switch, Cask asks Catalog to refresh the library on the next lookup. If Catalog misses that notification, the file stays in the library. Reopen Playback after the 30-second cache expires.

Administrators with OpenSubtitles configured can also choose **Search OpenSubtitles** beside a missing requirement for a linked movie or single episode. Search sends the title ID, episode numbers where applicable and subtitle filters. With downloads enabled, review the release and confirm **Download and import** to use quota and share the track with viewers of that file.

**Local subtitles.** Open **Captions** in the Cask player to choose embedded text or an SRT or WebVTT file beside the video. For example, `Arrival.en.sdh.srt` and `Arrival.fr.vtt` both work with `Arrival.mkv`. Language is optional, as are `forced`, `sdh` and `cc` labels.

Cask remembers the language and caption type you choose in this menu for your account on this browser. Adjust timing by 0.25 seconds at a time, up to 15 seconds in either direction. Each correction stays with one track on one file. Neither setting modifies your media.

Cask extracts embedded text on demand with FFmpeg. Supported formats include SubRip, ASS, SSA, WebVTT and MP4 timed text. Styling is stripped. Image subtitles such as PGS and VobSub require a separate text file. Each video supports up to 32 embedded tracks and 16 adjacent UTF-8 files, with a 512 KiB limit per track. Direct play still requires a browser-compatible video.

**Library → Subtitle queue.** Administrators can check all local movies and episodes against up to five requirements at once. For example, choose English SDH and French full dialogue, then save a private browser profile or open **Shared profiles** to share the current requirements with other administrators. Up to 12 shared profiles persist on the server. Applying one changes only the current scan. Removing one leaves private profiles and subtitle files intact. Changing requirements updates the results without probing the videos again. The scan checks one video at a time while the dialog is open. Pause and resume in place, filter by title or retry unavailable files. Choose **Manage** to import a missing track. Opening the manager pauses an active scan.

**Optional OpenSubtitles search.** Set `CASK_OPENSUBTITLES_API_KEY` in the Compose environment or the advanced Unraid settings and recreate Cask (Catalog for split deployments). Use your own [OpenSubtitles API key](https://www.opensubtitles.com/en/consumers). Under a missing file, choose **Find subtitles → Search OpenSubtitles**. Search and download confirmation send the linked TMDB ID, season and episode when applicable, language and track filters. Cask ranks up to ten results from the returned page by normalized release name, edition, source and resolution, using download count to break ties. The comparison runs locally. Conflicting or ambiguous SxxExx labels are excluded. A match cannot guarantee timing. Unmatched titles and combined episodes require manual selection. Open a result on the provider site, then import the downloaded SRT or WebVTT through **Manage**. No provider account is needed for local scans or imports.

**Find exact matches** in the subtitle queue preselects the first missing requirement per searchable video on the filtered page. Pick any combination of missing languages and track types, up to ten searches. Use a requirement shortcut to focus the batch on a single language and track type. Review the proposed tracks and deselect any you want to skip. Only a single matching release name with one downloadable file qualifies. **Import** rechecks coverage before each download. It stops on a provider error and never retries a download automatically. Use **Rescan** after an interruption. Timing still needs a visual check.

**Download from the queue.** Downloads are off by default. To allow them, set `CASK_OPENSUBTITLES_DOWNLOADS=true` alongside the API key on Catalog, or enable downloads in Unraid. If your account requires authentication, set `CASK_OPENSUBTITLES_TOKEN` to the provider access token without a Bearer prefix. Replace it when it expires and recreate the container. Cask never sends the account token to the file host.

For a single-file release, choose **Review download**, check the exact video and release, then **Download and import**. Cask checks the release again and requests an SRT file. OpenSubtitles may count the request even if validation fails. Cask accepts UTF-8 subtitles up to 512 KiB. A successful retry for the same selection reuses the stored track. After a connection failure, rescan before retrying. Multipart releases remain available through the provider website.

**Schedule a missing track.** After searching, choose **Schedule exact match** and confirm **Allow one download** for that video, language and track type. Catalog checks in the background for up to seven days. It checks about once a day when no release matches and backs off after search failures. Only one exact normalized filename match on the returned page with one downloadable file qualifies. Renamed movies and episodes can miss matches. Check timing and translation after import.

Use **Library → Subtitle queue → Scheduled checks** to review results or cancel future checks. Cancellation cannot recall a download already requested. An uncertain download stops for review, even after restart. Check tracks and provider quota before authorizing another attempt. Disabling downloads pauses checks without extending the seven-day window. Catalog keeps up to 100 pending checks and 256 total records. Completed records stay at least through their original search window.

**Check subtitles.** On a local title with multiple episodes or versions, administrators can select **Check subtitles** and choose a language and track type. Each page checks up to 24 files. Full dialogue includes SDH and closed captions. Forced tracks count only when requested. Choose **Manage** on a missing file to import captions without changing the playback selection. Refresh to retry unavailable files. Coverage uses track labels and cannot verify timing or translation quality.

**Import episode files.** In **Check subtitles**, choose the exact language and track type, then select up to 24 files named like `Series.S01E02.en.srt`, `Series.1x02.en.srt` or `S01E03.en.sdh.vtt`. Review the show and episode before importing. Matching uses episode numbers within the open title. Cask skips duplicate matches, combined episodes and files outside the current page of missing tracks. Successful imports remain saved if another file fails.

**Import subtitles.** As an administrator, open a local title in **Library**, choose the exact episode or movie version, then select **Subtitles → Choose a subtitle file**. Review its language and type before importing. Cask accepts UTF-8 SRT and WebVTT files up to 512 KiB and stores the cleaned cues in the catalog database. Viewers with playback access can use the track immediately in Cask. This works on read-only shares and leaves Plex, Jellyfin, Emby and adjacent files alone.

A video can have up to 16 imported tracks, one per language and type. Repeating the same import is safe. To replace a track, upload a new file with the same language and type. Preview the text and confirm **Replace this shared track**. A failed validation or save keeps the old version. If someone changed it in the meantime, reopen the title to review the current track. Captions belong to the specific video file, so check the timing and import them again after replacing the video with a different cut.

**Continue watching** shows up to 12 recently watched local titles on the first page of **Library** when no filters are active. Select a card to resume or start the next available consecutive episode. Each Cask account has its own history. Completed movies and files removed from the index disappear from the row.

Owners and configured admins can play local files. For a member, include their account ID in both `CASK_CATALOG_VIEWERS` and `CASK_PLAYBACK_VIEWERS` (comma-separated) and recreate the container. This grants access to all indexed local videos. Keep playback access empty if members should only see metadata.

See [storage and recovery](docs/storage.md) for the SQLite databases, backup steps, Unraid appdata and future PostgreSQL options.

### Monitor a movie or selected episodes

1. In **Settings → Sources & clients**, configure a Torznab source that returns magnets or public v1 torrent files and Deluge Web, qBittorrent or Transmission. For Usenet, pair Newznab with SABnzbd or NZBGet. For SABnzbd, NZBGet, qBittorrent or Transmission, check **Allow new downloads**. Use sources you are authorized to access. Leave manager delegation off for the title type.
2. Open a title in **Discover** as an administrator. Choose **Monitor movie** or **Monitor series**. Keep **Entire series** to follow every regular season, or use **Select episodes** to choose up to 250 announced episodes in one season. Select all to optionally follow newly announced episodes for that season. You can also select episodes on an approved series request. Each monitor runs independently of the request and stays active if the request is later cancelled.
3. Choose a source, client, resolution, seed and size limits. Verify the optional copy setting before selecting **Start monitoring**. This allows Cask to submit matching releases automatically. Enabling the separate movie approval rule is unnecessary. Re-adding an existing monitor leaves its rule unchanged.
4. Open **Wanted** to review the release calendar, pause or resume searches, retry blocked jobs and inspect transfers. Stop a pending search before removing its monitor. Removing a monitor keeps existing files and client jobs.

Use **Preview releases** to check a movie before starting a monitor. For TV, select an aired episode. If you select several, the preview button names the first selected aired episode. The preview ranks matches across up to ten pages from the selected source and never creates a monitor, follow or transfer. It shows the top match, preferred or fallback resolution, eligible count and skipped results grouped by the first failed check. It shows the number of pages when it reads more than one and warns if the search hits its limit or stops advancing. The scheduler verifies availability and rechecks the selected release before sending it to the client.

In **Wanted**, use **Edit** to change a single searching, scheduled, paused or blocked movie or episode. Changing an active rule starts a new search after date and library checks. A paused or blocked job waits for **Resume** or **Retry**. Pause a queued search before editing. Submitted transfers, other episodes and the defaults for future episodes in a followed season stay unchanged.

In **Wanted**, search across every page by title, episode name, year or quality. Use `S02E04` or `2x04` to match one episode number exactly. Combine the search with media type and status filters. **Needs attention** includes blocked searches, items awaiting review and failed imports. **Upcoming** includes titles with no confirmed date.

Cask rotates scheduled searches across sources. When a source has both a backlog and episodes that aired today or yesterday in UTC, the scheduler alternates first searches for those episodes with other due jobs. Each group takes the oldest deadline first. Cask saves the last source, each active source’s next turn and separate client positions for imports and conversions with the next discovery state update. Restarts resume that rotation and preserve job deadlines, query counts and provider cooldowns. A crash before the next save can repeat a turn. Older installations start with an empty rotation on first upgrade.

For direct movie and episode monitors, Cask checks the selected release date on TMDB before each scheduled search and again before sending a new download to Acquisition. The default is midnight UTC. It waits for a known date, requires an exact episode match unless you explicitly select a combined file and skips local episodes already indexed under the same TMDB identity. When a series matches on Plex, Jellyfin or Emby, Cask checks its episode list before submitting a download. Virtual and missing episodes do not count as present. If a configured library is unavailable or Cask cannot verify a complete episode list, the download waits. For series with a continuous TMDB absolute order, you can require an episode identity check before each search and submission. Movie rules for household approvals are separate.

**Air date changes.** If an episode moves, Cask discards the pending release choice and updates the monitor. A combined file waits for every episode in its range. A season pack waits for every listed episode, including ones you chose to skip during import. Unverified dates and metadata outages leave a visible retry in **Wanted**. After a client confirms a pack, other aired episodes in the group can join it after their own checks. Cask checks receipts separately if a submission was interrupted.

**Custom format exceptions.** Put phrases to ignore everywhere in **Exclude entire format if present**. With alternatives, you can also skip just the primary conditions or one alternative. For example, accept WEB with HDR or BluRay with Atmos, but skip the BluRay alternative for dubbed releases. A dubbed WEB HDR release can still qualify. Cask applies the first eligible match once. **Test release labels** shows which match counted before you save.

**Release labels** are optional filters on the release name after the title. Use comma-separated alternatives such as `English, ENG` under Language and `Atmos, TrueHD` under Audio. Each filled requirement must match. Exclusions take priority. Custom score matches add their points once per release. These checks cannot verify the actual audio tracks in a file.

**Audio verification** checks embedded audio tags after download and before import. Enable library imports and enter up to eight comma-separated codes in **Required audio languages**. For example, `en, ja` requires both English and Japanese tracks. Common two- and three-letter codes such as `en` and `eng` match each other. A track tagged `pt-BR` satisfies `pt`, while `pt` alone cannot satisfy `pt-BR`. Leave the field blank to keep existing behavior.

Cask checks each selected video separately, including upgrades. It also checks the output of import conversions. If a required tag is missing or unreadable, the import fails and the download and existing library file stay in place. Check the tracks before retrying or choosing another release. Cask excludes tracks marked with the commentary flag or recognized labels such as `Director Commentary` in the track title or handler name. Conversions keep the track and mark it as commentary. Cask cannot identify unmarked commentary or prove which language is spoken.

**Specials** are opt-in. Under **Monitor series → Select episodes**, choose **Specials** when TMDB lists them. Select individual episodes for exact S00E01-style matching. They import into `Season 00` and appear after regular episodes in the player. Season packs and subscriptions cover regular seasons only.

**Combined episodes** share one file and one playback position. In **Monitor series → Select episodes**, choose two to eight consecutive, aired episodes from one regular season. Enable **Search for one combined file** and use **Preview combined file** to check the results. Cask accepts labels such as `S01E01E02`, `S01E01-E03` and `S01E01-03` only when the release and downloaded video match your exact selection. Size limits apply to the entire file. If only part of the range is already available, review the missing episodes individually. Subscriptions keep separate episode monitors. In the player, **Next episode** skips past the entire file.

**Prefer season packs** is available when following a season or entire series with library imports enabled. For each fully aired regular season added in one batch, Cask checks your library and tries one pack when at least two episodes are missing. Only missing episodes use the shared transfer. Your size limits apply to the whole pack. When no pack qualifies, Cask searches for individual episodes instead. Ongoing seasons, previously monitored episodes and later additions keep their individual searches. Automatic upgrades and automatic replacement are unavailable with this option. Existing subscriptions keep their settings.

**Change a movie’s release window** in **Wanted → Bulk actions → Change release window**. Select up to 100 active or paused movie searches. Review the current dates and select **Original release** or a release type and country. Cask clears the previous date for changed movies and checks TMDB before the next search. If the date is unknown it checks daily. Paused movies wait until you resume them. Existing transfers, upgrade monitors and approval rules stay untouched.

**Group existing searches** in **Wanted → Bulk actions → Try season pack**. Pick an aired episode, then select matching searches on this page or across pages. Review 2–100 active episodes from one regular season with identical quality rules, indexer, client and library imports enabled. Transfers, upgrades, automatic replacements and searches with a release skip history are excluded. A stale selection cancels the whole change. Cask checks the season has finished airing and at least two selected episodes are still missing before trying one pack. The entire download counts toward size limits. Only selected missing episodes use the pack. Individual searches resume if no pack qualifies. This leaves subscription settings unchanged.

**Season packs** are opt-in. Select the episodes you want from a fully aired season with at least two episodes, then choose **Search for a season pack**. Preview the result first. Partial selections require library imports. The whole pack is downloaded, and only the selected missing episodes are imported. Your size limits apply to the entire download. Cask looks for a season label like `S02` and sends one transfer to the client. It imports missing episodes only, matching a single video per episode by `S02E01` style filenames. Missing, duplicate or combined episodes require review. Use individual monitors instead for an ongoing season or to avoid downloading episodes you already have. Review any existing monitors before starting a pack.

**Multi-season packs** use an explicit range such as `S02-S03`. Cask also recognizes labels such as `Seasons 2-3` and `Season 2 to Season 3`. A short range such as `S02-03` needs a `Complete` or `Pack` marker. If the exact search succeeds but yields no eligible release, Cask tries the series title alone under the same timeout. Each query can read up to ten pages of 50 listings. Each page counts against the source's query limit, including the fresh check before submission.

Enable library imports, choose a season pack, then use **Include season 3** to add the next season. Select at least one episode in the first and last seasons and preview the range. For example, to import from seasons 2 and 4, include seasons 3 and 4 and leave season 3 unchecked. The transfer still downloads the entire `S02-S04` release. Cask checks the identities and air dates of every episode in the download, including skipped ones. You can select up to 250 episodes across ten consecutive regular seasons. If a transfer fails, the replacement review lists full episode numbers so you can tell S02E01 from S03E01.

**Exact season lists.** For a release containing only seasons 2 and 4, start with season 2, enable **Match an exact season list** before adding any seasons, enter `4` under **Season to add**, then choose **Add listed season**. Choose at least one episode in each listed season. Preview `S02+S04` to check the match. Cask also recognizes `S02 & S04`, `S02, S04`, `S02 and S04` and `Seasons 2 and 4`. Enter seasons in ascending order. Release labels can use a different order and combine ranges with individual seasons. For `S02-S04 + S06`, enter 2, 3, 4 and 6. `Seasons 6 and 2-4` matches the same selection. Cask rejects duplicate seasons, overlapping ranges and descending ranges. A list may contain two to ten regular seasons and up to 250 selected episodes. Air dates and episode identities are checked for every listed season. In the `S02+S04` example, season 3 is outside the download and stays available for separate monitoring.

**Add episodes later.** In **Wanted**, choose **Add from pack** on an imported episode. For a multi-season release, choose any season in the release. This includes skipped seasons within an inclusive range. Select unmonitored aired episodes from one season at a time. Switching seasons clears unsaved selections. Cask checks the original transfer and skips episodes already in your library. Keep that transfer and its files available. Missing or ambiguous files require review. This action never starts a new download.

Under **Entire series**, use **Start at season** to follow a continuing show from a particular season onward. **Next season** starts at the number after the highest listed regular season. Cask saves that number so it stays fixed when a new season appears. Earlier seasons are skipped, including any filled in later by TMDB. Existing episode monitors keep running. To change the starting season, stop following and create a new subscription.

**Entire series** checks TMDB for new seasons and episodes about every six hours. Cask checks one regular season per scheduler tick and saves progress between restarts. It skips specials, waits for a premiere year, and checks air dates and library availability before searching. Existing monitors keep their rules. Removed episodes stay removed while the subscription is active. Each series remembers up to 5,000 episodes, subject to the shared monitor limit. Stop following under **Wanted → Following** to keep current monitors and stop adding new ones.

In **Wanted → Following**, choose **Pause discovery** to suspend new episode checks without losing your place. **Resume discovery** queues the next check, including unfinished seasons. **Check now** brings a scheduled check forward. These controls leave existing monitors, air-date updates, downloads and files alone. **Stop following** removes the subscription and its history of previously identified episodes.

**Continue a series.** Under **Monitor series → Start from**, choose a regular season and the first episode you want. For example, starting at S02E03 monitors episode 3 onward in season 2 and every later regular season, including episodes announced later. Earlier episodes stay outside the subscription even if their air dates change. If you prefer packs, a season starting after episode 1 uses individual searches. Existing monitors keep their settings. To change the starting point, stop following under **Wanted → Following** and create a new subscription. Review any existing monitors separately.

**Filename template** appears when you enable imports on a new movie or series monitor. Leave it blank for the standard Cask name or choose **Use short name**. Start a custom name with `{title}`. Optionally add `{year}` or `{id}` once each. Use spaces, dots, dashes or underscores between fields. The year can use parentheses or square brackets. TV names must end with `{episode}`, which includes the full range for a combined file.

| Template | Example file |
| --- | --- |
| `{title} ({year})` | `Night Garden (2024).mp4` |
| `{title}.{id}.{episode}` | `Night Garden.{tmdb-123}.S02E03.mkv` |
| `{title} [{year}] - {episode}` | `Night Garden [2024] - S02E03-E04.mkv` |

Folders retain their standard title, year and TMDB identity. Cask supplies the extension. Each monitor keeps its template for imports, restoration and upgrades. A subscription passes it to new monitors. Existing files stay in place. For approved movie requests, set a template in the automatic movie rule or choose one under **Import movie**. Use **Preview library names** with a test movie or the submitted download. Conversion keeps the same stem and uses MKV. Changing the automatic rule stops pending automatic imports and leaves the download in the client for manual review.

**Preview library names** shows the relative directory and filenames the importer would use for a movie or selected episodes. Enable copying or hardlinking in a monitor, then choose the button. For automatic movie rules, select a test movie with importing enabled. A combined file gets one range name. Separately imported episodes each get a name, even from a pack. Examples use MKV. Unconverted videos retain the source extension. Preview uses the current title details and layout, makes no indexer request and does not reserve a path. Import checks the actual destination before writing.

**Add episodes to a linked series folder.** Match an existing `TV/Show (2024)` folder (`tv/Show (2024)` on shared storage) to the exact TMDB series in **Library → Match local titles**. When creating a monitor, enable copying or hardlinking and select **Import into the linked series folder**. This option starts off. It applies to the selected episodes and future episodes added by that subscription. Existing monitors keep their destinations. The default filename is `Show - S01E03` with the original extension. Custom templates must omit `{id}` because a new TMDB tag would invalidate the manual link.

Cask can create a missing `Season 01` subfolder inside the matched series. It stops if the series folder is missing, the link changes or the inventory is ambiguous. It checks again before download and publication. If the link is removed during a transfer, the download stays intact. Review the link and retry from **Wanted**. Replacing an existing episode still requires separate upgrade approval.

**Anime and absolute numbering.** Choose a regular season and select **Match absolute episode numbers**. If TMDB lists several absolute orders, choose one to preview the season’s numbers. You can switch between previews before applying an order. Cask remembers the chosen group and pauses if it disappears. For a continuous group with consecutive numbers this season, **Use TMDB order** fills in the starting number and enables verification. This order can include specials in earlier positions. Cask checks the selected season against the [TMDB episode group](https://developer.themoviedb.org/reference/tv-episode-group-details) and saves each monitored episode’s TMDB ID. It checks again before searches and submissions. A provider outage delays the search. A changed order or episode identity blocks it for review. Season subscriptions verify the group before adding new episodes. To switch a saved verified monitor to manual numbering, stop monitoring it and create a new one.

**Gaps and reordered episodes.** When a season has a complete TMDB order but its release numbers skip or change places, choose **Use TMDB episode numbers**. The episode list shows the release beside each title. For example, if release 14 is a special, Cask can take releases 13 and 15 as S02E01 and S02E02. With library imports enabled you can search for a batch even if episode two comes before episode one in release order. Cask checks that each intervening release is an aired special, includes it in the download size calculation and leaves it out of the library. For a partial batch with this mapping, enter the lowest and highest **release numbers** in the download. Both ends must be regular episodes. If episodes one and two are releases 15 and 13, enter 13 through 15. Playback still starts with episode one. A subscription accepts new episodes only if all previously reviewed numbers still match. If a number moves, review the subscription in Wanted.

**Manual numbering.** When there is no usable absolute group, Cask adds up TMDB episode counts from earlier regular seasons, excluding specials. If season one has twelve episodes, **Use 13** sets season two’s first number to 13 and S02E03 searches for `Series 15`. Compare the suggested range against your source and preview before saving. A gap, duplicate or invalid season count can prevent an estimate. You can always enter a starting number manually.

Cask accepts a single number after a spaced dash, such as `[Group] Series - 015v2 [1080p]`. The downloaded filename must also match. Cask keeps S02E03 for the library, calendar and request. A manual season subscription applies the same offset to new episodes. Set each season separately. For gaps in numbering, edit the individual manual monitor. Daily dates, specials and combined files cannot use this mode.

**Absolute-number season batches.** Select the episodes you need, enable **Match absolute episode numbers** and enter the release number for episode 1. Enable **Search for a season pack**. For a fully aired season the default is the whole season. Choose **Use part of this season** to narrow it. If later episodes are still unaired, Cask shows the batch fields automatically.

For consecutive numbering, enter the first and last *season episode numbers* in the download. For example, if episode 1 is release 13, episodes 2 through 4 give **Preview batch 14–16**. Cask accepts exact matches such as `[Group] Series - 014-016 [Batch] [1080p]`. It rechecks every episode in the batch before submission, including any you skipped. Episodes outside the batch can still be unaired.

The client downloads the full batch. With library imports enabled you can choose just the episodes you need. Each selected episode must have one matching video, such as `Series - 014.mkv` for episode 2. Cask checks the title before import and keeps season-based names for playback. Missing or duplicate files require review. This mode requires 2–250 consecutive aired releases starting and ending with episodes of one regular season, with no release number above 9999. It does not infer the numbering from a filename or combine multiple seasons.

**Daily shows.** Choose **Match daily shows by air date** for individual regular episodes, a season or a whole series. Cask searches for the series name and the listed date, for example `Evening News 2026.03.08`, even when that indexer normally uses structured TV search. Broadcast times affect when a search starts. They never change the date in the query. A dated video must match the series name and one date, separated by dots, hyphens, spaces or underscores. Cask verifies the date against the season before searching and again before submission. It imports to the usual numbered season folder. For separate files sharing a date within a season, Cask checks for part numbers at the end of each episode name. It accepts **Part** or **Pt** with consecutive numbers from 1 through the number of episodes that day, up to 99. It checks the entire day even if you select just one episode. Each part needs its own release and video with the part immediately after the date, for example `Evening.News.2026.03.08.Pt02.1080p.WEB.mkv`. If TMDB changes the part assignment, Cask discards any pending selection and checks again. Before publishing a daily video, Cask checks the schedule again. If the provider is unavailable or the date, required label or pinned identity no longer matches, the original stays in downloads for review. Specials and season packs require numbered matching.

**Same-day episodes without parts.** When TMDB supplies distinct episode IDs and titles, use the full episode title immediately after the date in both the listing and the video, for example `News.2026.03.08.Morning.Report.1080p.WEB.mkv`. Cask ignores case and punctuation when comparing titles. A title can end at the file extension or be followed by a recognized release tag such as `1080p` or `WEB`. Cask rejects ambiguous titles such as “Morning” alongside “Morning Report”. It stops for review if the saved identity or title changes. A date alone cannot identify which broadcast to import.

**Numbered episodes on a shared date.** If titles and parts cannot distinguish the broadcasts and TMDB supplies distinct episode IDs, leave the part fields empty. Cask searches for standard episode numbers such as `News S02E01` and requires the same episode number in the video filename. Season and series subscriptions use this fallback automatically. **Wanted** shows **Match by episode number**. Cask saves the TMDB episode ID and keeps using numbered releases even if titles change later. If that ID moves to another episode, Cask stops for review.

**Assign same-day parts manually.** If TMDB cannot distinguish broadcasts by title or part but supplies distinct episode IDs, select individual episodes from one date and enable **Match daily shows by air date**. Turn off season following. Check your source before assigning each broadcast a unique part from 1 through the number of broadcasts that day (up to 99). Include unchecked episodes in the mapping. Only checked episodes are monitored. For example, when the second episode appears as `News.2026.03.08.Part.1` and the first as `News.2026.03.08.Part.2`, enter `2` for episode one and `1` for episode two. Both the release and video filename must contain the corresponding part after the date. Cask rechecks all names, dates, episode numbers and identities before search, submission and publication. If a lineup changes, review the episodes in **Wanted** before retrying. Changing to numbered matching clears the assignment.

**Combined daily broadcasts.** Select two to eight consecutive aired episodes with the same date and enable both **Match daily shows by air date** and **Search for one combined file**. The release and video must each identify the full range, for example `Evening.News.2026.03.08.S01E07-E08.mkv`. If TMDB also lists the episodes as consecutive parts in the same order, `Evening.News.2026.03.08.Parts.1-2.mkv` works as well. Cask imports one video and tracks both episodes. A date alone is ambiguous.

**Alternate series names.** In **Monitor series**, pick an original or translated title from **Choose a TMDB title** when available, or type the name directly into **Indexer title**. Cask adds the appropriate episode or pack label. Preview, scheduled searches, recent-release matching and the final release check use this name. A release must include a matching TMDB ID even if the quality profile normally allows missing IDs. Clear the field for sources without IDs. The original series name still controls library folders and filenames. Subscriptions pass the name to new episodes. Edit an individual episode in Wanted to change or clear its override. Episodes grouped for a pack must use the same name.

**Broadcast times.** When creating an episode monitor or following a season or series, choose **Set broadcast time** and enter the station’s local time and time zone. Cask applies that time to each listed TMDB date, including newly announced episodes. Wanted shows the broadcast time and the next check in your browser’s time zone. For example, 20:30 in Denver on January 1 is 03:30 UTC on January 2. If the clock repeats, Cask waits for the later occurrence. A skipped time moves forward by the clock change. Missing dates stay on hold. The first search still checks the date and library when due.

**Automatic broadcast times.** Choose **Use TVmaze broadcast times** when monitoring individual episodes or following a season or series. This opt-in setting uses the TVDB ID supplied by TMDB to find the show on [TVmaze](https://www.tvmaze.com/). Cask checks each regular episode’s season, number, title and air date before using its timestamp. Wanted displays that time in your browser’s time zone. For daily shows the search still uses the listed local date.

Upcoming automatic monitors recheck about once an hour and at the scheduled time. Before a search or submission, Cask checks the series identity and episode again. If the time changes, a previous selection is discarded. Missing times, provider outages or mismatches keep the search on hold. [TVmaze’s public API](https://www.tvmaze.com/api) can cache updates for an hour. Its schedule data is provided under CC BY-SA. Only the TVDB ID, TVmaze show ID and episode coordinates are used for these read-only requests. Cask sends no TMDB credentials to TVmaze.

Existing monitors keep their own schedule. Use single episode files for timed monitors. Season packs and combined releases use the default date rules.

**Schedule changes.** For upcoming single episodes, Cask reuses season and series refreshes to pick up revised dates and episode names. It also checks distant dates daily, one season per idle subscription tick. An earlier date advances the search and a postponement moves it back. Missing episodes and provider outages preserve the last known date and trigger another check. Cask still confirms the date before the first search. Pauses, source cooldowns, packs and active transfers keep their own schedules.

**Following a season** checks TMDB roughly every six hours for new episode numbers in that season only. New episodes inherit the source, client, quality rule, upgrade target and failed-download settings you selected. Removed episodes stay removed. Under **Wanted → Following**, review refresh errors or stop following without cancelling any existing monitors, transfers or imports. The combined limit is 250 season and series subscriptions. Cask pauses additions if more than 250 episodes appear in a single refresh.

Direct monitors use the same single-writer discovery state file as requests, with up to 5,000 additional monitors. Unmatched searches stay active. The first 47 checks schedule another search in about 30 minutes, checks 48–119 in two hours, and later checks in six hours. **Wanted → Search now** advances a released title’s next check without changing the rule or its skipped releases. For jobs already stopped by the old search limit, use **Retry** in Wanted or **Apply movie rule** in Requests. Upgrading Cask never reactivates stopped jobs. Connection changes can invalidate a rule. Use **Change connections** for eligible searches after an indexer or download client changes. Configure import mounts below to copy eligible completed videos. Episode imports require a single matching season and episode label in the completed video filename. Ambiguous files stay in downloads for review. Series imports use `TV/Title (year) {tmdb-id}/Season 01/Title (year) {tmdb-id} - S01E01.mkv` with the actual file extension.

### System health

Open **Settings → System health** as an administrator. Review unavailable library sources, inventory snapshots older than 24 hours, disconnected download clients, failed transfers, recorded source errors, Wanted issues, conversion failures and retained notification failures. Select a row to open the corresponding controls. If monitors need attention, the Wanted row opens that filter.

**Refresh** reads the services again. Source checks show recorded results and do not issue test searches. A service that cannot respond appears separately so you can still inspect the others. **Check storage** runs the existing temporary file checks on demand and reports available space. Manage the storage reserve in **Automation**.

### Recent releases

Cask automatically checks the Torznab and Newznab feeds used by active movie and series searches, including approved movies and upgrade monitors. After the first title search, the reader checks each source and media type independently. It waits about 15 minutes normally, 5 minutes after a full page of new items or a gap, and 30 minutes after three quiet checks. A new release resets the quiet count. Title searches rotate among due indexers and transfer checks rotate among due download clients. Restarting resets the rotation position but keeps scheduled times. It uses your configured categories and connection method. Pause the monitors or stop the searches to stop checking an unused feed.

**Wanted → Release feeds** shows the last check, next check, new releases, triggered searches and connection problems. A matching title advances a normal search. Quality rules, skipped releases, exact identity checks and the final library check still apply. A feed entry alone cannot submit a download.

The first check reads the latest 50 items. Later checks look back up to 200 entries by default. In **Settings → Sources & clients**, set **Feed page limit** to 1–20 pages of 50 releases per source. Each page counts toward the hourly query budget. Reads stop at the previous checkpoint, the end of the feed or the configured limit. The entire check has a 45-second deadline. If the indexer repeats a page or the limit leaves a gap, Wanted shows a warning. Review page usage under **Wanted → Release feeds** before raising the limit. Editing a source changes its revision and requires reviewing pinned rules. Cask saves opaque release IDs with any newly scheduled checks. Incomplete reads keep the previous checkpoint. During outages, feed retries back off to an hour and ordinary title searches continue. Busy or unsupported feeds may miss announcements, so keep the title searches enabled.

Enable **Resume missed feed pages across up to five checks** to continue from the next page after a busy period. With a two-page limit, each check reads at most 100 entries and five checks cover at most 500. **Wanted → Release feeds** shows the next page. Completed batches survive restarts. Failed batches retry from the same page and consume the normal query budget. New arrivals at the top may wait until backfill finishes. Offset-based feeds can shift between reads, so Cask skips repeated IDs and keeps normal title searches running. The first check still reads only the newest page.

### Quality profiles

In **Settings → Automation** or the monitor dialog, set a preferred resolution and up to two different fallbacks. Choose **Save profile** to reuse these settings for movies and episodes. For example, choose 2160p first and 1080p as the fallback. Cask selects an eligible 1080p release immediately if no 2160p release qualifies. Leave both fallbacks empty for an exact match. Existing rules retain their original resolution.

Choose **Update** to compare each changed setting with the saved value before confirming. **Discard edits** restores the selected profile locally. Use **Save as** to keep both versions.

Open **Settings → Quality profiles** to edit defaults before configuring any source or client. **Starter profiles** offers HD movie and series settings, UHD movies and compact episodes. **Export JSON** saves the current profiles in Cask's versioned format, without credentials, connection bindings, history or import permissions. **Import JSON** reviews a Cask file up to 256 KiB. New profiles are preselected. Replacements require an explicit selection, preserve local name casing and enter profile history. Unselected settings, existing rules, active monitors and your draft stay unchanged.

**Profile history** retains the last 20 replaced or deleted profiles across the installation. Versions are labeled with the revision of the saved list before each change. Review the differences and confirm to restore one profile, including a deleted one. Restoring a previous version archives the one it replaces. The editor keeps its draft. Select the restored profile again or discard edits to use the saved settings. Existing monitors and download rules remain unchanged.

**Organize Wanted with tags.** Choose **Bulk actions → Add tag** or **Remove tag** for up to 100 movie or episode monitors. Review the affected count before saving. Use up to eight tags per monitor and 128 distinct tags across Wanted. Names accept 1–32 lowercase letters, digits, hyphens and underscores, starting with a letter or digit. Click a tag to filter the calendar, or use **All tags → Untagged** to find unorganized titles. Tags combine with title, status and media filters. They stay on the selected monitors and leave downloads, rules and future episodes unchanged.

**Apply profiles by tag.** Open the quality settings in Automation or a monitor editor. Save a profile, expand **Wanted tag routes**, and map a tag such as `cinema` to the saved profile. Each tag can point to one profile. Multiple tags can point to the same profile. Routes stay local to this installation. Deleting a profile removes its routes.

In **Wanted → Bulk actions → Apply profiles by tag**, select up to 100 individual searches. Use the existing tags or add one mapped tag to all selected titles as part of the change. Review each title’s profile and quality changes. If any title has no matching profile, matches different profiles or changes during review, the entire batch stays unchanged.

Cask copies the reviewed quality settings once. Editing a tag or profile later won’t change searches until you apply the routes again. Paused and blocked searches keep their status. Sources, clients, import permissions and subscriptions stay unchanged. Transfers, pack searches and upgrades are excluded.

**Route new subscription additions automatically.** When following a movie list, collection, season or series, choose **Automatic tag route** after saving a mapping. For an existing subscription in Wanted, choose **Route by tag**. Each new monitor gets the tag and a copy of the quality profile mapped to it at that time. Changing the profile or mapping can affect future downloads. The subscription still controls the source, client, import permissions and upgrade target.

For a movie selection or a single season, the titles selected now use the fixed settings. Routing applies to later additions. Whole-series subscriptions add episodes in the background, so routing starts with the first batch, including when you start partway through a series.

If the route disappears, the profile cannot meet the upgrade target or Wanted has no space for another tag, the subscription shows a warning and holds additions. Restore the mapping or use **Change route** to select another tag or return to **Use fixed subscription settings**. Movie lists and collections also offer **Check now**. Existing monitors keep their settings and tags.

**Schedule metadata refresh** in **Wanted → Bulk actions** to check up to 100 selected movie searches daily or weekly. The first check is due after a full interval. Choose **Manual** to disable the schedule. The default is manual. The row shows the next check, the last successful scheduled check and any retry notice. Cask checks one due movie every ten seconds, oldest first. If TMDB is unavailable, it keeps the current details and retries that movie in about an hour. Only active or paused individual searches qualify. Paused movies stay paused.

**Refresh movie metadata** from **Wanted → Bulk actions**. Select up to 12 active or paused movie searches and review the titles. Cask checks TMDB for title, year, release date, poster, runtime, rating and collection changes. Each movie keeps its selected release type and region. Title, year or date changes reschedule active searches with the usual date and library checks. Paused movies stay paused and skipped releases stay excluded. A failed lookup, missing premiere year or stale selection leaves the whole batch unchanged. Transfers, upgrades, files and household requests are outside this action.

**Apply a saved profile** from **Wanted → Bulk actions → Apply profile**. Select up to 100 searching, upcoming, paused or blocked monitors, review the titles, then choose a saved profile. Cask copies the quality limits. Sources, clients, import permissions and release dates are preserved. Active transfers, season packs and automatic upgrade monitors are excluded. Changes to the profile or selected monitors invalidate a pending review.

For a season or series subscription using fixed settings, open **Following → Future episodes** instead. New episodes inherit the selected quality settings on the next refresh. Existing episodes keep their current profiles. Incompatible upgrade targets are rejected. Later profile edits and deletion do not change either copy.

**Runtime and delays** adds optional limits to a profile. Cask requires both the absolute size range and the configured MiB per minute range. A 100-minute movie at 5–20 MiB/min must be 500–2,000 MiB. Combined episodes use their summed runtime, and a pack uses the whole season. Missing applicable runtimes block the match. Set a minimum publication age for torrents and Usenet separately. Unknown or future dates cannot pass a delay. Eligible alternatives can win immediately. If nothing qualifies, a monitor can recheck when the first delay expires, subject to a one-minute minimum interval and normal worker scheduling. Blank or zero disables each limit. Manual searches without a profile are unchanged.

**Movie edition.** When monitoring a movie or selecting a list or collection, choose Theatrical, Extended, Director’s Cut, Final Cut or Unrated to require that edition. A followed list uses the same choice for future movies. **Any edition** preserves the existing behavior. A profile’s **Edition** text field remains a separate release label filter. Both filters apply when configured.

For an explicit cut, Cask requires one recognized edition after the movie title and year in the release name. For import, exactly one completed video must also identify the title, year and requested cut. For example, `Film.2025.Extended.1080p.mkv` qualifies for Extended. Cask appends ` {edition-Extended}` to the library filename, including custom names. The folder keeps its usual TMDB identity. Playback displays recognized edition labels.

Labels cannot verify the actual scenes. Conflicting labels, opaque filenames and duplicate matching videos require review. To keep multiple cuts, open the movie in Discover and start a separate monitor for each cut. You can also follow the same list or collection once per cut. **Any edition** overlaps every cut and cannot coexist with a specific monitor for that movie or a specific subscription for that source. Cask adds a missing cut only when every existing copy has a distinct recognized local edition label, all relevant sources are healthy and no connected manager or playback server claims the movie. Use the edition selector before starting the monitor. Subsequent upgrades keep the same edition.

For connected servers, Cask recognizes standalone Plex edition titles and Jellyfin or Emby media source names such as `Extended Edition` or `Director's Cut`. Open **Library details** to see the primary source’s reported editions. Player links show the cuts reported for each destination. When a server groups several versions under one link, choose the version on that server. A matching label can satisfy a monitor. If the server lists the movie without the requested label, Cask blocks the search for review. It never assumes a cut is missing from an external library.

**Test release labels** checks a sample such as `1080p.WEB-DL.HDR10` against your draft without contacting an indexer or starting a transfer. It shows the normalized suffix, matching formats, score breakdown and first failed label check. It cannot verify identity, age, size, seeders or actual stream metadata.

Select **Regular expression** to use a Go pattern like `web (dl|rip)` instead of the primary phrase list. Matching uses lowercase words separated by spaces. Patterns are case-insensitive by default, limited to 100 bytes and 256 compiled instructions, and must not match empty text. Extra conditions and exceptions still take literal phrases.

**Add alternative** lets one format accept several combinations. For example, match `WEB` with an extra condition of `HDR, HDR10`, or accept `BluRay, Remux` with `Atmos, TrueHD`. A WEB release with Atmos alone satisfies neither combination. Add up to three alternatives, each with up to three required groups. The primary rule and alternatives share one action. Each can have its own exception list alongside format-wide exclusions. **Test release labels** shows the first matching branch. Matching multiple branches earns points once.

**Custom formats** let you name up to eight rules per profile. Select any or all comma-separated phrases. Use **Add condition** up to three times. Each extra condition needs at least one match. For example, start with any of `WEB, BluRay`, add `HDR, HDR10` and then `Atmos, TrueHD` as separate conditions, and exclude `DV`. A release must match all three groups without the exception to earn the points. Require, block, or score a matching format once. A required format with an exception present fails the requirement. Preview uses the same checks as automatic selection and submission. The optional **Minimum upgrade gain** applies to same-resolution replacements with a score target. Zero keeps the one-point default.

**Release scoring** is optional in movie and episode profiles. Within each resolution, add or subtract up to 1,000 points per matching label. Use the minimum score to exclude results. For example, giving WEB 30 points and Atmos 10 with a minimum of 30 accepts a WEB release and prefers one with Atmos. A rule with no weights keeps the previous order. Matching uses labels after the title and year or episode. Labels describe the release name and cannot guarantee the actual tracks. Preview a title to compare the leading four eligible releases. Manual movie picks remain independent of automation profiles.

Profiles include the resolution order, optional codec, seeder and size limits, and TMDB ID requirement. Codec matching uses release names. A strict codec skips missing or conflicting labels. **Any** accepts unlabeled releases. Cask does not inspect the video stream before download.

Administrators can save up to 16 profiles. Selecting one copies its values into the form. Check the source, client and library copy setting separately. Updating or deleting a profile leaves existing approvals, monitors and followed seasons unchanged.

### Automatic upgrades

In **Discover**, choose **Monitor movie** or **Monitor series → Select episodes**, enable library imports, then select **Automatically upgrade this monitor’s imports**. For **Entire series** or a followed season, choose **Automatically upgrade each episode’s imports**. New episodes inherit the target and optional failed-download recovery independently, including episodes announced later. Existing monitors keep their previous settings. Season packs and household approval rules do not support automatic upgrades. Already available files require separate approval for upgrades.

- Choose a preferred resolution and a fallback. For example, use 1080p with 720p as a fallback. Cask can import 720p immediately and keep searching for 1080p.
- Leave **Target score** empty to stop at the preferred resolution. To improve releases at the same resolution, assign format weights and set a positive target. A WEB weight of 40, Atmos weight of 10 and a target of 50 allow 1080p WEB to upgrade to 1080p WEB Atmos. Resolution order comes first. Equal scores at the same resolution never cause another transfer.
- After the first import, **Wanted** shows the installed quality and score. Cask checks roughly every 30 minutes until it reaches the target or you pause it. Upgrade rules are fixed per monitor. Removing one stops tracking and keeps its files.

For monitors with automatic upgrades enabled, Cask uses FFprobe to verify the selected resolution before the first import and every replacement. It checks the installed file against its recorded resolution before swapping. If the original has audio, a silent or commentary-only replacement fails. A failed check leaves the original and download in place. Inspect the failure in **Wanted** before retrying or skipping the release.

**Upgrade an existing video.** Start an individual monitor with library imports enabled. When its status is **Available** or **Imported**, open **Wanted → Upgrade file**. Cask looks for one unambiguous file in the standard TMDB folder, a verified linked movie or series folder, or a matched movie directly under the movies root, including the exact episode range for TV. FFprobe checks a single video stream, with widths of 1280, 1920 or 3840 pixels and supported heights. A remote playback match alone cannot authorize a change. Use the account that manages the library and check that no other software writes to this folder.

**Keep an existing filename.** With the default naming settings, Cask can recognize other filenames it can reproduce exactly, such as `Film (2023).mkv` inside `Film (2023) {tmdb-12}` or `Show - S01E03-E04.mkv` in the correct season folder. Movies need the exact title and year or TMDB ID. Series need the exact title and episode number or range. Any year, ID or edition label must match. Review the filename and detected template before approving. Cask saves the template on that monitor only. A custom template you already set must match exactly.

**Upgrade an episode in a linked folder.** For an existing series organized as `TV/Show (2024)/Season 01/Show - S01E03.mkv` (or `tv` on shared storage), first match the series in **Library → Match local titles**. Use the exact title and year. Open **Wanted → Upgrade file** and review the filename before granting replacement rights. The match alone grants no permission. Cask checks the link and every affected episode again before submitting or replacing a file. Removing the link, duplicate local series or overlapping episode files can block upgrades and version switches. Resolve the conflict and review the match before retrying.

**Upgrade a linked movie.** For a single file like `Movies/Film (2023)/Film (2023).mkv` (or `movies` on shared storage), match the movie in **Library → Match local titles**. Review the filename in **Wanted → Upgrade file** and grant replacement rights separately. Before each upgrade or version switch, Catalog checks for conflicts and records the identities of the current and incoming files. Either file can remain active after a restart. Removing the match blocks further exchanges. If a completed upgrade disappears, use **Wanted → Check files** and review **Restore file**. Cask requires the original download, the same folder and a saved match for the missing file. Older upgrades without a recorded folder identity require manual recovery. For a linked folder with multiple cuts, select the exact **Movie edition** when creating its monitor. Cask checks the other cuts before upgrading or restoring one. A missing or changed cut suspends the group match until recovery or a new review.

**Upgrade a movie directly under the movies root.** Match a file such as `Movies/Film (2023).mkv` or `movies/Film (2023).mkv` in Library. Choose **Upgrade file** on its monitor and confirm the review says the movie will stay directly in the movies root. Cask keeps the same filename stem during upgrade, restore and rollback. Use one video per title and year. A second file with the same name and another extension or a conflicting title folder can block review.

Select a higher target resolution and explicitly grant Cask control of that file. This replaces the monitor’s resolution order with the selected target and the detected baseline, keeping the other release filters. The search stops on reaching the target. A changed original, manager conflict or mismatched replacement resolution stops the upgrade. This workflow does not take over a Sonarr or Radarr record.

Before you grant control, expand the track counts to see embedded audio and subtitles, reported languages, codecs, channels and default, forced and commentary markers. Cask blocks a replacement with no recognized audio track other than commentary if the original contained audio. This checks stream metadata only. It cannot confirm the actual dialogue, preserve every language, or guarantee subtitle coverage.

**Upgrade several videos.** Choose **Wanted → Bulk actions → Upgrade files** and select up to 12 eligible monitors. Cask inspects each video and checks for manager conflicts. Each selection starts on **Skip**. Choose the resolutions individually or use the batch controls, then explicitly authorize replacement. Cask checks the files and monitors again before enrolling the group. A changed selection stops the whole update. Once enrolled, searches and downloads run independently for each monitor.

This requires individual movie or episode monitors with imports enabled and one verified file per monitor in a standard TMDB folder or verified linked location. A combined episode range counts as one video. Season packs, files already at 2160p and filenames outside the supported templates cannot be enrolled this way. Matching a title in Library never grants permission to replace it.

**Switch versions.** When an upgrade has created a backup, choose **Versions** on the monitor. Select a verified previous file and confirm. The current file becomes a backup, the selected file becomes active and the monitor pauses so it cannot immediately download another upgrade. Review the result before resuming. Each monitor tracks up to 20 backups. At that limit Cask stops new upgrades and compatible copies. You can still switch versions. Removing a monitor loses its history and leaves the files on disk.

**Managing backup space** · In Versions, select a backup and choose **Move to Trash**. This marks the record and keeps the file in place. Reopen Versions to restore it or separately confirm **Delete permanently**. Cask checks the active file, the fingerprinted backup and another verified backup outside Trash. Keep an independent copy of anything irreplaceable. A backup may be your original adopted file. Hardlinked downloads can still occupy the same space after removal.

If removal is interrupted, check storage and reopen Versions. Only a new confirmation can finish the removal. Cask never empties Trash on startup. After freeing a slot, resume a blocked monitor. Backups already outside the panel from older installations remain on disk.

**Check your mounts.** In **Settings → Automation**, select **Check storage**. Cask uses temporary files to verify library writes and atomic swaps. Shared mode also tries a hardlink from downloads. Copy mode leaves downloads read-only. This checks the configured folders, not the identity of the underlying disk. If a shared folder disappears, monitored imports wait five minutes before checking again.

Before sending an upgrade for an installed file to a download client, Cask tests an atomic swap with temporary files in that title's actual folder. A failed swap, failed cleanup or changed original blocks submission. Check the mount and original before retrying. Initial imports can still run on mounts without atomic swaps.

**Hardlink permission denied** can occur even when the storage check passes. The check links a file Cask created. A download client may have written the actual video under another user. Check the completed file's ownership, the client and Cask user/group settings, and the library folder permissions. After correcting access, use **Retry** on the failed import to reuse the transfer.

**Keep free space available.** In **Settings → Automation → Storage**, set a reserve in GiB for each mounted filesystem. Zero (the default) disables it. Before submitting automatic downloads with library imports enabled, Cask budgets the full reported size of each pending transfer once, including season packs. Copies on the same filesystem need room for both files. Shared hardlinks need one. Cask also checks space at import time, including manual copies and transcodes.

If space runs low, **Wanted → Needs attention** shows held monitors. Cask checks again in about five minutes or you can select **Check space** for one monitor or a group under **Bulk actions**. Accepted transfers keep their original client identity. No second download is submitted. Check that both mounts are readable if capacity is unknown. The estimate covers the mounted folders, excludes manual download submissions and cannot reserve blocks against other writers. Allow extra headroom for client scratch files, Usenet extraction and Unraid pool limits.

**Recover one episode from a failed pack import.** In **Wanted → Failed imports**, use **Search separately** to detach an episode and confirm a new individual search under its existing quality rule. This can start a new download. Other episodes and the original client transfer stay in place. The option requires a confirmed transfer shared by all remaining pack monitors. Use **Retry** instead to recheck the original pack.

**Replace a failed season pack.** Wait for all imports from the confirmed pack to finish. Choose **Replace pack** on a failed episode in **Wanted**. Review the failed and preserved episode numbers, then choose **Search for another pack**. Cask checks the saved connections, air dates and library again. A changed selection or an episode that is already available stops the whole change. If the check passes, all failed episodes share a new search using the same rule. This can download another full season. Cask imports only the missing episodes, keeps existing files and leaves the original client transfer alone.

The original pack appears in **Blocklist → Skipped releases**. The skip follows the season across indexers and restarts. It does not affect individual episode searches. Use **Allow again** to make a pack eligible in future searches. Cask retains up to 20 skipped packs per season and 512 seasons with pack skips. At either limit, review the Blocklist before replacing another pack. Older jobs without a verifiable release identity cannot use this action.

If **Wanted** hides **Remove** because a monitor holds the only record of a pack submission, wait for the remaining episodes to join the transfer. To stop tracking the whole pack, remove the other monitors first. This keeps a paused or pending episode from submitting the same pack again. If the client response was uncertain, check the client before starting a new search.

**Recover failed imports.** In **Wanted**, filter by **Failed imports** after fixing the underlying problem. Choose **Bulk actions → Retry imports**, select up to 100 monitors and review their failure messages. Cask rechecks the original transfers, including shared season packs, without starting new downloads. A stale or ineligible selection cancels the entire batch. Each accepted import reports its own outcome. Separate filters show stalled downloads, failed transfer checks and low space.

**Bulk actions.** In **Wanted**, filter the list, open **Bulk actions** and choose an action. You can pause or resume monitoring, advance eligible searches, check transfers that lost contact with a client or restore missing imports. **Select page** picks only eligible rows. Move between pages to select up to 100 monitors, then review the exact titles and episode numbers. Changing filters clears the selection. If a selected monitor changes before confirmation, Cask rejects the entire update. Once queued, transfers and restores complete independently. Pausing a monitor leaves active downloads and files in place.

**Change connections.** Under **Wanted → Bulk actions → Change connections**, select up to 100 individual searches and review the current indexer and download client for each. Choose both replacements. Cask lists compatible clients, flags unavailable connections and shows how many rows will change. It checks the pair again before saving. If any selected revision is stale, the whole batch stays unchanged.

Active monitors recheck their release date and library before searching. Paused and blocked titles still require **Resume** or **Retry**. Quality settings, import permissions and skipped releases stay in place. Transfers, grouped season searches and upgrade monitors are excluded. Use **Wanted → Following → Connections** separately to change where a season or series looks for newly added episodes. Existing episode monitors keep their own settings.

**Checking monitored files.** In **Wanted**, use **Check files** to inspect completed imports and videos managed for upgrades. This includes adopted, switched and recovered videos while paused, watching for upgrades, blocked or waiting for review after a failed upgrade import. Checks skip active transfers, restores and version changes. A paused video with a problem appears under both **Paused** and **Needs attention**. Checking it leaves monitoring paused. Cask compares the file’s device, inode, size and modification time with the active file record. New records also include a fingerprint of up to 12 KiB from the beginning, middle and end of the file. This catches some replacements even if the filesystem reuses the same identity and timestamp. Changes outside the sampled areas can go undetected. Existing records without a fingerprint still use filesystem metadata. Older imports without a record are counted separately. Review missing, changed and inaccessible files under **Needs attention**.

For a missing file, **Restore file** checks the original transfer with the configured client and verifies the source before copying or hardlinking it again. It requires the original download and an accessible destination folder on the original filesystem. It never submits a new download or overwrites an existing file. If the folder or mount is unavailable, reconnect it and check again. The check excludes external libraries and request-only jobs.

**Recover a requested movie** · In **Requests**, administrators can choose **Check movie file** on an approved movie imported with this version of Cask. The dialog checks the library video and its original download. If the video is missing and the original folder and source still match, **Restore movie** queues the original transfer for another import. No new download starts. For converted MKVs, Cask repeats the recorded conversion mode, filename template, embedded subtitle choice and size cap. The current encoder, queue pause and storage reserve apply. A rebuilt file can differ from the first encode.

Changed or occupied destinations, conflicting managers and missing originals prevent restoration. If you stop a conversion during restoration, check the movie again to retry. Earlier request imports without saved file identities cannot use this action.

**Recover from a backup** · If the download is gone, open **Versions** on an upgrade monitor. Select a verified backup, check its quality and format, and confirm **Recover video**. If the backup is in Trash, restore its record first. Cask moves the selected file to the vacant video path with its recorded extension, removes that entry from Versions and pauses monitoring. This consumes the backup without creating another copy. The original folder must still be accessible. Changed files, occupied paths, unverified backups and manager conflicts block recovery.

**Find a replacement** · If neither recovery option works, run **Check files** and choose **Find replacement → Confirm new search**. This explicitly authorizes a new download using the monitor’s existing source, client, quality rules and exclusions. Cask replaces the previous transfer reference on that monitor. Existing client jobs, files and recorded backups stay in place. Check the client first to avoid duplicates. You can also start this search after a failed restore or when the original transfer check reports the client is unavailable.

The video must have a fingerprint and an accessible folder. Cask checks for another video at that name, rechecks library and manager ownership and verifies the downloaded resolution and main audio. A different extension requires approval for that transfer. This works for individual copy and hardlink monitors. Converted imports are excluded. A linked movie also needs a saved match from a prior exchange.

**Replace one missing episode from a pack** · Try **Restore file** first if the shared download still contains the episode. Otherwise choose **Replace episode separately** and confirm the new search. Cask checks that every tracked pack member has joined the same transfer. It detaches just the missing episode, keeps its reviewed episode numbering and individual blocklist, and turns off automatic pack retries for that episode. The other monitors and files stay in place. If this was the last monitor for that pack, Cask loses the reference used by **Add from pack**. The download remains in your client.

**Scheduled checks.** Use the calendar beside **Check files** to choose daily or weekly checks. The schedule uses UTC, with the last and next times displayed in your browser’s local time. The default is **Manual only**. Missed runs count as one check at startup. A manual scan leaves the next scheduled time unchanged. Open the last check to see totals or use **File missing**, **File changed** and **Inaccessible** in the status filter. Scheduled checks never download, restore or delete files. Open **Check history** in the schedule dialog for the last 12 runs, including the trigger, duration, file totals and scheduled timeouts. A timeout preserves the last complete report and retries in about 30 minutes.

**Changing the extension of an upgrade.** If an otherwise eligible movie or episode upgrade changes between MKV, MP4, M4V or WebM, Cask keeps the original in place and pauses the import. In **Wanted**, choose **Review extension change** and confirm that download. Cask checks the file again and keeps the original filename stem. A different download needs a new review. Switching back in **Versions** restores the earlier extension.

The Linux filesystem must support moves that refuse to replace existing files. Cask records both file identities, publishes the new filename, then moves the previous video to a hidden backup. A scanner can briefly see both names. After interruption Cask recognizes a completed change or attempts to put the incoming file back under its hidden name. Check both names and hidden backups before retrying an interrupted import. External player libraries and sidecar metadata may need a refresh.

**Storage and recovery.** The Linux container requires atomic file exchange on the library filesystem. Each successful change leaves a hidden `.cask-<id>.previous` beside the new file. These backups have no automatic expiry and can consume disk space. For older backups outside the Versions panel, stop monitoring, move the current video aside, then rename the chosen backup to the original video filename. Never edit hardlinked video contents in place. A changed or missing original, a manager conflict or an unsupported swap stops automatic replacement. Check **Wanted** before retrying.


### Local library

The default Compose mount maps `./library` to `/library`. Use `CASK_LIBRARY_PATH` to select another host directory. Cask reads files under `Movies`, `TV`, `TV Shows` and `Series` on inventory refresh, with a 30-second cache. Only optional imports write to the destination. A separate read-only `/data` mount is not scanned.

- `Movies/Arrival (2016) {tmdb-329865}/Arrival.mkv`
- `TV/Example (2020) {tmdb-123}/Season 01/Example.S01E01.mkv`

Use a folder per title. Movie files directly under `Movies` are also recognized. For a single episode, use `S01E02`, `S1E2`, `1x02` or `01x02`. The x form accepts one or two season digits and exactly two episode digits. Cask recognizes these names in the library, returned releases, RSS feeds and completed downloads. Indexer queries use `S01E02` by default. Choose an alternate spelling per source under **Episode query format**. Mixed or repeated labels require review. Use the S/E format for combined episodes. Counts represent files, not episode completeness. Untagged titles appear in Library but cannot participate in exact identity checks. Symlinks, hidden files, empty files and common extras folders are skipped. An unreadable directory, a scan deeper than eight levels or over 250,000 entries reports an unavailable source and blocks automatic acquisition.

Discover defaults to titles with a known premiere on or before today UTC. Choose **Upcoming** for future premieres or **All dates** to include undated titles. Press `/` to search across both media types. Genre, rating and release filters apply to each search result page. A premiere does not guarantee a matching release on your sources.

## Unraid

For a new torrent library, use the [single-share Unraid setup](docs/unraid.md) and [shared template](deploy/unraid/cask-shared.xml). Cask can hardlink completed movies and episodes while the client keeps seeding. The setup below retains separate mounts and independent copies.

The [Unraid template](deploy/unraid/cask.xml) uses `ghcr.io/flagon-io/cask:edge` and defaults to host port 8788. CI publishes this amd64 image only after its Go, web, combined and split deployment tests pass. It also publishes an immutable commit-tagged image for reproducible upgrades. Registry publication requires the organization to allow package creation/publishing, and a first-time GHCR package may require a maintainer to [make the package public](https://github.com/flagon-io/cask/pkgs/container/cask) before anonymous pulls work. The same CI job publishes a checksummed [Unraid image archive in GitHub Releases](https://github.com/flagon-io/cask/releases) so installation does not depend on registry permissions.

### Install using Unraid's Add Container form

Open **Docker → Add Container**, enable Advanced View if needed, and configure:

| Setting | Value |
| --- | --- |
| Name | `cask` |
| Repository | `ghcr.io/flagon-io/cask:edge` |
| Network type | bridge (or your shared media Docker network) |
| Host port → container port | `8788 → 8080/tcp` |
| Host appdata → container path | `/mnt/user/appdata/cask → /config` (read/write) |
| Host media → container path | your media root → `/data` (read-only in the preview) |
| `CASK_TMDB_READ_TOKEN` (optional) | your own TMDB Read Access Token, masked in the template; otherwise use the wizard |
| `CASK_BASE_URL` | exact browser origin, e.g. `http://192.168.1.50:8788` |
| `PUID` | `99` (or the account owning your appdata) |
| `PGID` | `100` (or the appropriate group) |
| `UMASK` | `002` |

Leave `CASK_ALLOW_SIGNUP` false. Click Apply. Open Cask using the URL configured above, then open the container's Unraid Console and run `cat /config/setup-token` to retrieve the setup code. The same fields are provided in the local XML template; installing that template is optional. Cask is **not** listed in Community Applications yet.

### Install from a release archive if GHCR is unavailable

Choose a tested edge prerelease in [Releases](https://github.com/flagon-io/cask/releases), download both `cask-linux-amd64.tar.gz` and `cask-linux-amd64.tar.gz.sha256` into the same directory on your Unraid server, and run:

```sh
sha256sum -c cask-linux-amd64.tar.gz.sha256
docker load -i cask-linux-amd64.tar.gz
```

The archive contains the local image tag `cask:edge`. Run it without pulling from a registry (replace the base URL with your actual server URL and use your real media path):

```sh
docker run -d --name cask --pull=never --restart unless-stopped \
  -p 8788:8080 \
  -e CASK_BASE_URL=http://192.168.1.50:8788 \
  -e PUID=99 -e PGID=100 -e UMASK=002 \
  -v /mnt/user/appdata/cask:/config \
  -v /mnt/user/data:/data:ro \
  -v /mnt/user/data/cask-library:/library \
  cask:edge
```

The new container appears in the Unraid Docker tab. Open its console as above for the initial setup code. For an archive upgrade, stop and remove only the Cask container, load the new tested archive, and recreate the container with the same persistent configuration mount (do not delete the appdata directory).

Only the public HTTP port is needed; don't forward internal ports. Use an HTTPS reverse proxy if traversing an untrusted network, and keep `CASK_BASE_URL` equal to the browser origin. If your port changes, change the base URL as well. Preserve `/config` across container upgrades, and back it up with Cask stopped before moving versions. The image never recursively changes ownership of media.

## Plex sign-in and server setup

No Plex developer registration, OAuth client secret or pasted token is needed for the hosted flow. Use the same browser origin as `CASK_BASE_URL`.

- **New installation** — enter the setup code, select **Sign in with Plex** and approve in Plex. Cask creates the single owner automatically. No password, email form or Plex server connection is required. The setup code prevents a visitor claiming an unconfigured server. To start locally instead, choose **Use email and password**.
- **Existing account** — sign in with your password, select your avatar and choose **Link Plex account**. If a Plex server is already connected, the same action appears in **Settings → Media connections → Plex sign-in**. Approve the personal account you want to use. Your role, requests and playback history stay with your existing Cask account.
- **Library works but sign-in fails** — a server token gives Cask access to media. It cannot identify the person signing in. If Cask says the Plex account is unlinked, sign in with your password. Account settings will open so you can link Plex. If sign-in is already enabled, check which account is active in Plex Web before approving again. Cask never links accounts by matching email addresses.
- **Optional password** — within 15 minutes of signing in with Plex, select your avatar → **Add a password**. Sign in with Plex again if needed. Your Plex email becomes your local login and Plex remains available.
- **Playback server** — as an administrator, open **Settings → Media connections → Plex**. Approve discovery and choose an owned server. To enable personal sign-in during the same approval, check **Also enable Plex sign-in** before choosing the address. Review the Plex name and Cask email first. Leave the box unchecked for library access alone. Manual server tokens never enable sign-in. If the current Plex resource list has no usable addresses, Cask checks the original XML feed with the same ownership and security rules. Cask lists secure addresses first. If Plex advertises a private IPv4 address and permits HTTP, you can explicitly confirm that address on a trusted home network. Cask checks the server identity before sending the credential. HTTP is unencrypted. For custom addresses, use **Add connection** and supply a server token manually.

Plex authorizations expire after five minutes and are tied to the browser and session that started them. Keep the original tab open. Restarting Cask cancels pending attempts. Login tokens are discarded after identity verification. Protect `/config` and use HTTPS on untrusted networks. The TMDB read token is still needed for discovery.

### Invite your household

Keep `CASK_ALLOW_SIGNUP=false` and set `CASK_BASE_URL` to a trusted HTTPS address your guests can reach. In Unraid, this setting is **Public base URL**. In Compose, add it to `.env` and run `docker compose up -d`. Open **Settings → Members → Invite member** as an administrator. If you see **Invites only work on this device**, expand the notice before sharing. A guest opening a `localhost` link on their phone would connect to their own phone.

- **Choose from Plex** asks Plex for a fresh authorization to list shared accounts. Select **Invite** beside the person. Send them the ordinary Cask address. They choose **Sign in with Plex** with that account. An invitation checks the numeric Plex ID returned by Plex, never a matching name or email. Managed profiles without independent sign-in are unsupported.
- **Create invite link** makes a private single-use link. The label helps you identify the invitation. Anyone holding the link can accept it, so share it privately and copy it before leaving. The recipient can sign in with Plex or choose **Use email and password**. Cask does not send messages on your behalf.

Both invitations expire after seven days. **Revoke** cancels an unused invitation. An accepted invitation creates a member under your default request policy. In **Members**, search by name or email and select a person to see sign-in methods, library and playback access, and join date. Customize request approvals and rolling limits there or choose **Use default** to restore the household policy. **Request defaults** opens the shared policy editor. Review unclaimed invites in **Invitations**. Local playback permissions remain separate. Removing a Plex share does not delete an existing Cask account. Jellyfin and Emby remain optional playback connections.

## Observe your existing stack

For a first trial, set `CASK_MANAGERS_READ_ONLY=true` in `.env` before starting Compose. On Unraid, enable **Read-only Radarr and Sonarr**. This blocks manager creates even from previously queued jobs. Download clients and library writes have separate controls. Follow the [side-by-side checklist](docs/coexistence.md#first-side-by-side-trial) before connecting production services.

1. Sign in as owner and open **Settings → Media connections**.
2. Add any combination of Plex, Jellyfin, Emby, Radarr and Sonarr instances with a friendly name and reachable base URL. For Plex, use **Connect Plex**. For Jellyfin or Emby, create a server API key in the administration dashboard. Enter the server base URL including any reverse proxy prefix. Cask adds the standard /emby suffix for Emby if needed. These two connections sync inventory only. Local and Plex sign-in work independently of server inventory. These credentials may be privileged, so keep Cask and its configuration private.
3. Click **Test connection**, then **Save connection**. You can edit and remove connections without restarting Cask or changing the external applications.
4. Browse **Library** for search, media-type filters, source provenance, tracking state and reported file counts.
5. Open **Settings → Compare libraries** as an administrator to check manager write protection, compare provider IDs across sources and review [conflicts and possible duplicates](docs/coexistence.md#reading-the-comparison).

Connections are persisted under `/config/integrations/sources.json` (mode 0600). Credentials are never returned in API responses. The file can also be provisioned manually using [the example](deploy/integrations.example.json) before first startup. Use trusted networks or HTTPS for API credentials, and ensure Cask can reach the chosen source URLs from its container. A Docker service name requires a shared network; a LAN address is often simpler on Unraid.

The dashboard shows 30-second cached source inventories and independently reports failed sources. Up to eight connections are supported. Remote inventory requests use GET. The local library scan reads filenames and file metadata. Library groups records of the same media type with the same TMDB ID across sources. Local files take precedence. Search also matches alternate source titles. Conflicting TVDB IDs, multiple versions on a single source and unknown identities stay separate. The player filter shows the selected server’s entries. The API returns raw records unless `group_titles=true` is set. Grouping changes the view only. Each source keeps its own file counts and ownership.

### Upgrading from the original bootstrap

Existing Better Auth users are never silently promoted to owner. To recover or delegate administration, copy the existing account ID from the Library access panel or `/api/v1/me`, set `CASK_ADMIN_SUBJECTS=<subject-id>` (comma-separated exact IDs; no wildcard), and recreate the API container. New installations use the setup-code owner flow and do not need this setting.

See [progressive migration](docs/coexistence.md) for the adoption roadmap.

## Discover and request media

Movie details include regional **Release dates** for the selected streaming region. In **Monitor movie → Start searching**, keep the original date or wait for a regional premiere, limited theatrical, theatrical, digital, physical or TV release. The monitor remembers its region. Cask rechecks unknown and upcoming movie dates daily, or at the release date if sooner. This includes approved movies waiting on a regional release. An earlier date can advance a search and a postponement keeps it on hold. These metadata checks do not consume indexer queries. On startup Cask also brings older, distant movie release checks into this schedule. Dates use UTC. A date does not guarantee a matching download. For approved movies, set **Automation → Movie downloads → First search** separately. The default starts searching on approval. A regional rule waits for that release type in the chosen country, including when a member is automatically approved. Changing the rule stops outstanding automatic searches. Use **Apply movie rule** to restart an eligible request under the new settings.

**Check release date** lets an administrator advance a pending date check in **Wanted** or **Requests**. This keeps the existing rule and job history. If the selected date moves into the future, disappears or cannot be verified after a preview, Cask discards that choice and waits. It retries provider failures in an hour and unknown dates in a day. Feed announcements cannot override a release hold. Once the date is confirmed, Cask searches again before submission. Already submitted transfers continue normally. After an interrupted submission Cask checks for a receipt without sending another download.

In **Discover**, scroll past the shelves for more movies or series, or choose **View all** on a popular, new or top-rated shelf. Search results and streaming service grids also load as you scroll. Open a title and close it to return to your place. **Back to top** returns to the filters. If loading fails, **Retry** keeps the titles already shown. After three pages without new matches, choose **Load more** to continue or loosen your filters.

Use **Add to watchlist** in title details to save up to 100 movies and series privately across devices. Saving never submits a request. Open **Your Watchlist → View all** to filter by movies, series, upcoming dates or library matches. **Trending** switches between TMDB’s daily and weekly rankings across both media types.

In **Discover**, choose **Import TMDB list** beside the search box. Enter the numeric ID from a public TMDB list URL and preview up to 1,000 source entries across up to 50 pages. Your watchlist still holds 100 bookmarks. Select movies and series to add to your private watchlist. Long lists show 50 titles at a time. Scroll or choose **Show more titles** to reveal more. Filtering by title or year searches the entire list. **Select shown** and **Clear shown** apply to the filtered results and keep choices outside the filter. **Select all** is available when all remaining titles fit. Existing bookmarks stay put. Cask checks membership again before saving and adds the selection in one operation. If a title disappeared or there is too little room, preview again or select fewer titles. By default this runs once.

Administrators can choose **Set up movie monitoring** in the preview to make a separate selection for Wanted. This includes movies already bookmarked and excludes series and movies without a premiere year. When more than 100 movies qualify, the selection starts empty. Choose individual movies or use **Select all** for the entire list. Choose **Monitor selected**, review the titles and download rule, then **Start monitoring**. This can start downloads. It leaves personal watchlists and household requests unchanged.

**Monitor future movies daily** is an optional administrator setting for public TMDB lists and movie collections. Enable it while reviewing a selection, or clear the selection and choose **Follow future movies**. Only follow sources you trust. Whoever curates the list can add movies that trigger downloads with your saved source, client, quality, release and import settings. Movie delegation must remain disabled.

Cask remembers all movie IDs present at signup, even unchecked titles. Daily checks skip series, existing monitors, blocked titles, active requests, managed movies and library matches. New movies without a premiere year wait for one. Removing a movie from TMDB leaves its monitor intact. Removing and re-adding the same ID to a source does not create a second monitor.

Open **Wanted → Movie lists and collections** to see results, **Check now** or **Stop following**. Stopping keeps all monitors and downloads. To change a subscription rule, stop following and review the source again. Cask supports 50 subscriptions with up to 1,000 entries per public list or 500 per collection and remembers up to 5,000 distinct movies per subscription. If a source cannot be read or inventory cannot be verified, Wanted shows a problem and Cask retries in about an hour without advancing the saved list.

To save future additions, choose **Follow new titles** in the preview. Each member can follow one public list. This takes a snapshot without adding the current selection. Use **Add to watchlist** for those titles. Cask checks daily, keeps existing bookmarks and skips titles still on the source list that you declined or removed. If a title leaves the source and later returns, it counts as new. A failed fetch or insufficient space preserves the previous snapshot and retries in about an hour. Reopen **Import TMDB list** to see the next check, resolve a warning or **Stop following** without losing bookmarks.

**Recently Added** shows up to 16 library titles using Plex, Jellyfin or Emby addition dates and local file modification times. Manager registration dates are excluded. Open a poster for library details or use the arrow for the full list. **Recent Requests** shows the latest 12 requests you can access, with requester names, season scope, download progress and tracked episodes. Select a card for its private discussion and decision history. Members see their own requests. Administrators see all requests.

Administrators can open **Blocklist** or choose **Block requests** on a title in Discover. A block prevents new household requests, including automatic approvals and season requests, and stops pending approvals. Collection requests skip blocked movies. The optional note stays private to administrators. Existing transfers, monitors and playback are unchanged. Filter by title, year, type or note and choose **Unblock** to allow requests again, even if TMDB is offline. Up to 500 titles can be blocked.

In **Requests**, open **Discussion** to leave a comment or report a playback, audio, subtitle, file or other problem. Only the requester and administrators can read or reply. Expand **Request history** to see when the request was submitted, approved, declined or cancelled. For jobs attached directly to this request, the discussion also shows up to 50 recent fulfillment changes with timestamps. Older requests show only the timestamps Cask retained.

For approved series requests tracked in Cask, open **Episode history**. Search by episode name, code such as `S02E03`, or status such as `Needs attention`. Each episode shows its current status and up to 50 retained changes since approval. Episodes in a combined file share a timeline. Removed episodes remain visible while their history is retained. Whole-series requests cover regular seasons. Choose a separate **Specials** request for season zero.

If you have playback access, expand an available episode and select **Playback** to open that episode's local video. A combined file opens at its saved position or the beginning of the file. If the local file cannot be found, Cask leaves playback stopped. Release names, client details and diagnostic messages stay in administrator job history.

Use **Status → Open issues** to find unresolved reports. Either participant can resolve the issue with optional notes. **Needs reply** puts the oldest unanswered message first. Requester messages go to the other admins and an admin response sends the discussion back to the requester. Reading a thread leaves it in the queue. Resolving an issue clears it. Each request keeps its own discussion, even when another member requests the same title. Messages stay out of Discord. Each discussion supports one open issue at a time and up to 100 entries, with the last reserved for resolution.

Select the bookmark in Discover to save a title search or a filtered catalog. Give it a name, then pin it to show the first page as a live shelf on Discover. **View all** restores the filters, including the streaming service and region. Searches belong to the signed-in account across devices. Each account can save 20 searches and pin three. Pinned shelves make an extra metadata request each time you return home. Saving a search never requests or downloads a title.

Choose **Entire series**, one listed season or **Specials** on a series detail page. Use **Choose seasons** to submit up to 20 together. Each season uses one series request slot and has its own approval, discussion and progress. If any selection conflicts or exceeds your quota, Cask saves none of them. **Select regular seasons** leaves specials out. Pending and approved requests block overlapping selections. Separate seasons can be requested independently. After approval an administrator can select episodes in **Requests → Monitor season**. The request shows how many tracked episodes are available, scheduled, searching, active, submitted, paused or awaiting review. The total counts monitored episodes and can be smaller than the announced season. Cancelling the request leaves independent monitors running. Single seasons use native monitoring and never trigger whole-series Sonarr delegation. If series delegation is enabled, review that setting before monitoring.

Open **Seasons** on a series to browse regular seasons and listed specials. Cask compares air dates to the current UTC date. Members with catalog access also see episode matches from the current inventory. **Show aired gaps** filters to aired episodes with no match. Unknown inventories and series tracked by a manager do not count as gaps. This view never starts a search or download.

Open **Cast & crew** on a title to browse up to 100 cast members and 100 crew members. Choose a person to see their credited movies and series in order of TMDB popularity. Each person appears once per section with one role. Select **Biography** for more information from TMDB.

Select **Trailers** for up to 12 official trailers and teasers listed by TMDB. Cask opens YouTube in a new tab only when you choose a video. It loads no embedded player or YouTube thumbnails.

Open a movie or series and choose **Recommendations** or **Similar titles**. These TMDB lists are specific to the title and independent of your Discover filters. Open a result to check availability, play or request it. **Back** returns to the previous title and list page. Cask only fetches a list when you open it or return to it.

1. Open **Discover** as the owner and paste your own TMDB API Read Access Token from [TMDB API settings](https://www.themoviedb.org/settings/api). Cask tests the token before saving it; no rebuild or restart is necessary.
2. Browse popular movies or series, search by title, or browse a regional subscription streaming catalog (e.g. Netflix or Apple TV+). Select a service logo above the results or open **Browse** to find a service, pin favorites, or change your region. Pins are saved for your account in this browser. Use Tab and Shift+Tab to move through service and poster rows. Focused items scroll into view automatically. Select **All** to clear the service filter. JustWatch supplies availability data via TMDB. Streaming subscriptions and playback are separate. Select a title to see details, synopsis, rating, genres, runtime or season count when provided by TMDB, and confirm a request using the canonical provider ID.
3. Open **Requests** to review and approve, decline or cancel. Eligible members can submit requests, view only their own and cancel pending requests; administrators see all requests and decide them. Administrators can also cancel an approved request.
4. A title can have at most one active request (pending or approved), across accounts. Movie and TV IDs are distinct. Declined or cancelled titles can be requested again.

Members can leave **Requests** open while waiting for a decision. The list refreshes while visible and shows the next check during a release delay. Viewers with local playback access can open **Playback** on imported movies and approved series with available episodes. Season requests limit the player to that season. Playback positions belong to each viewer.

Approval is a decision, not proof of fulfillment. With no enabled automation route, approval records only the decision. When automatic downloads or manager delegation are enabled, Cask queues the matching workflow in the same atomic commit. Discovery reconciles title identities against local files and connected Plex, Jellyfin, Emby, Radarr and Sonarr inventories for authorized catalog viewers. Exact TMDB IDs (or compatible TVDB IDs on series details) determine matches; titles are never fuzzy-matched. A movie already observed on a media server cannot be requested by an authorized catalog viewer. Server presence does not independently prove playback or file integrity. A series may be incomplete, so series requests remain possible; an administrator can select individual episodes for direct monitoring after approval. If a source is unavailable, a missing match is reported as unknown rather than absent. Availability is hidden from members without catalog access. TMDB credentials, request permissions and request history persist in `/config/discovery/state.json` (0600, atomic writes; single service instance, up to 5,000 requests). Keep backups of the config mount. Split mode mounts the same directory exclusively into the discovery service. Search requests and poster URLs go to TMDB; posters load from TMDB's image CDN. For self-hosted non-commercial use supply your own token and comply with [TMDB terms and attribution](https://developer.themoviedb.org/docs/faq); commercial use requires the appropriate license. The TMDB API base URL defaults to the official HTTPS endpoint; `CASK_TMDB_URL` is an operator-only override for trusted integration fixtures.

### Request permissions

Open **Permissions** as an administrator. New members require approval by default. Set the member default to **Approval required**, **Automatic approval**, or **Requests disabled**. Administrators may enable automatic approval for their own requests independently.

In **Settings → Permissions**, enable **Set limits per member** to cap movies and series over a rolling window of 1–365 days. Zero is unlimited. An account override inherits both limits unless you enable **Customize request limits**. Administrators are exempt. Pending and approved titles count from the time of the original request. Cancellation or decline frees a slot. Collections skip existing titles and require enough room for all remaining movies. Members can check usage and the next available slot in **Requests**.

Use exact Better Auth account IDs to add member-specific overrides, either from the member's Requests page or directly from the administrator review queue. Overrides do not grant administrator or catalog access. Changes are enforced by Go on every request and affect new submissions, not existing request decisions. Review the queue by status; automatic approvals are explicitly labeled.

## Delegate approved requests

1. Connect your existing Radarr and Sonarr instances in **Connections**. No write access is used by connection setup or inventory.
2. In **Automation**, select a manager, quality profile and root folder for Movies or Series. Cask reads the manager's actual options; paths are paths in the manager's container, not Cask's filesystem. Enable a route deliberately. **Search immediately after adding** is optional and off by default. When enabled, the manager uses its own configured sources, privileges, indexers and download clients; only use sources you are authorized to access.
3. Make a request and approve it (or use the existing per-account automatic-approval rules). The approval and pinned fulfillment job persist together. The Requests page shows queued, delegated, already managed, blocked and review-required states. Administrators can queue previously approved requests individually, but enabling a route never backfills old requests.
4. If an unavailable manager prevents conflict checks, the job retries with bounded exponential backoff and jitter. After five preflight attempts it needs administrator attention. If a POST might have succeeded, the job performs read-only reconciliation (up to three checks); it never blindly adds again. Check the manager manually if review is required. An administrator may recheck; this remains read-only. Only after verifying the external state should you cancel and submit a fresh request.

Cask pins both the route revision and the selected endpoint binding, revalidates the profile and root and checks exact TMDB (movie) or TVDB (series) identity against fresh inventories of all configured managers of the same type. If a title already exists, Cask does not monitor, upgrade, search or otherwise modify that existing record. A conflicting duplicate or unavailable source blocks new creation until resolved. Independent external writers can still race Cask, so no distributed exactly-once guarantee is made.

Disabling or editing a route pauses outstanding writes on its previous revision. Reconcile-only work remains safe to finish against the original target. Connection edits cannot race a Cask manager operation. Cancel stops further Cask work, not a manager's already-started downloads. Cask never deletes, renames, transcodes or moves media in this workflow; the media mount stays read-only. Sonarr delegation requires an exact TVDB ID and supports whole-series requests only. A delegated title is not necessarily downloaded, complete or playable. Request-level Discord events still report approvals, not downstream acquisition outcomes.

Current scope: one route per media type, no season selection, automatic takeover, quality upgrades or native downloader. Use a disposable/test manager or a safe existing configuration when trialing a new route. The adapters are contract- and fixture-tested; actual live manager and Unraid hardware compatibility has not yet been independently verified.

## Notifications

Open **Notifications** as an administrator. Select Discord or Slack for incoming webhooks, Telegram for a bot and numeric chat ID, Pushbullet for account-wide notes, Pushover for an application token and user or group key, or ntfy.sh for an anonymous topic. Anyone with the ntfy topic can read it. Use a long random value and avoid it for private media. Subscribe to pending review, approval, decline or cancellation events. Each destination can receive movies, series or both. You can restrict approval notices to manual or automatic decisions without filtering the other selected events. Click **Send test** and check the delivery history for confirmation. A test is queued, not sent synchronously. Up to 16 distinct destinations are supported.

For **Email**, choose your SMTP host, a verified sender address and a single recipient. Cask supports Gmail, Yahoo, iCloud, Fastmail, SendGrid, Mailgun and Brevo submission hosts with SMTP PLAIN authentication over verified TLS. Use STARTTLS on port 587 or implicit TLS on 465 according to your provider. Use an app password where required. The username, password and addresses are write-only. Create a fresh destination to change hosts. Test messages use the same queue as request updates.

For **Gotify** and **Webhook**, add named receivers to the Compose `.env` file. With split services this setting goes to the notifications service. Recreate the container after a change.

```dotenv
CASK_NOTIFICATION_ENDPOINTS='{"home":{"provider":"gotify","url":"https://push.example.com/message"},"jobs":{"provider":"webhook","url":"https://events.example.com/cask"}}'
```

Choose the receiver by name in Notifications and enter a Gotify application token or webhook bearer token (8–256 characters). Up to 32 HTTPS receivers are supported. Credentials stay bound to the exact configured URL. If that URL changes, remove and recreate its destination. The service checks the binding before each send, including retries, and never follows redirects.

Gotify uses priority 5. Generic webhooks receive JSON with binary-mode CloudEvents headers, including `Ce-Id`, `Ce-Type`, `Ce-Time`, `Ce-Source` and `Ce-Specversion`. Verify the Authorization bearer token and deduplicate by source and event ID. Request events carry the [request payload](docs/events/request.v1.json). A `notification.test` contains only a title. Respond with HTTP 2xx to acknowledge.

Select **Movie imported** to notify a destination when Cask publishes an approved movie request to the library. Existing destinations keep their subscriptions. Direct monitors, delegated requests and failed imports do not send this event. An import can finish before the next library refresh. Browser playback also depends on the viewer's permissions and codec support.

Request decisions and completed imports commit together with their respective outbox entries. Notifications are dispatched asynchronously. Temporary failures retry with exponential backoff and jitter, and Discord rate limits are respected. Failed deliveries appear in the history and can be retried when the destination is unchanged. Invalidated Discord webhooks disable their destination, avoiding repeated unauthorized calls. Editing or removing a destination cancels queued deliveries. An already-started network call may still complete. New subscriptions do not backfill historic requests.

Cask transmits the media title, event type, time and event ID to Discord, not account IDs, emails, local paths, or account tokens. Provider credentials and recipient keys are write-only and persisted with mode 0600 in `/config/notifications/state.json`. Protect and back up the configuration directory. Only built-in providers and operator-configured receivers are accepted; redirects are not followed. Delivery is **at least once**: if Discord accepts a message before Cask can persist its acknowledgement, a repeated message is possible. Discord does not offer an idempotency key for ordinary incoming webhooks.

The queue is bounded to 2,000 pending deliveries, with 250 retained terminal records and 25,000 deduplication receipts. If the delivery queue is full, request events remain in discovery's durable outbox. Its count is shown independently in Notifications. The service is single-instance per state directory. The Discord transport fixture override is for trusted operators running tests only. Leave `CASK_DISCORD_FIXTURE_URL` unset in real deployments.

## Architecture

- `cmd/cask`: default composition root; starts Go HTTP services together.
- `cmd/api`, `cmd/catalog`, `cmd/discovery`, `cmd/notifications`: separately runnable service entrypoints.
- `services/api`: authoritative public HTTP gateway, not application business logic.
- `services/catalog`: internal catalog HTTP service, manager adapters and guarded delegation.
- `services/discovery`: metadata, approval policy, pinned fulfillment jobs, private state, internal HTTP contracts.
- `services/notifications`: Notification subscriptions, durable delivery queue, retry policies and delivery history.
- `web/cask`: Next.js server and Better Auth session handling.
- `deploy/docker`: combined image startup and optional service modes.

HTTP boundaries are preserved in the monolith. The public Go API is defined through Huma and serves interactive documentation at [`/api/v1/docs`](http://localhost:8080/api/v1/docs) and OpenAPI 3.1 at `/api/v1/openapi.json`. Better Auth owns sessions; Go verifies short-lived Ed25519 access tokens using its JWKS endpoint. `/api/v1/me` demonstrates the authenticated boundary. The read-only inventory endpoint requires the owner, an explicitly delegated administrator, or an allowed Better Auth subject. Connection settings require administration privileges. The catalog service requires an independent bearer secret on its internal inventory endpoint. The combined process generates an ephemeral service token; split Compose shares a generated mode-0600 token via a private volume. Connection settings and inventory remain read-only with respect to external services. The opt-in fulfillment route is the only external write capability: create an exact missing title through the selected Radarr or Sonarr manager. It does not transfer ownership of libraries, downloads, or filesystem operations.

## Development

Go 1.27.5, Node.js 26.15.1 (LTS), Next.js 16.5.3, TypeScript 7.1.2. The standalone OpenAPI code generator has its own pinned TypeScript 5.9.3 dependency to satisfy its peer dependency without downgrading the application.

- `make install`: install both npm lockfiles.
- `make generate`: regenerate the checked-in API specification and typed client.
- `make test`: Go vet/race tests and TypeScript checks.
- `make build`: compile Go and build Next.js.
- `make up`: start the combined image.
- `make split`: start independently deployed HTTP services using `compose.split.yml`. Stop the combined deployment before switching, since both bind port 8080 and use the same configuration mount.
- `make smoke`: exercise the full gateway/web/auth stack on a **fresh disposable** instance, with its setup token readable from the configured host path.
- `docker build --output=type=cacheonly -f tests/nzbget.Dockerfile .` runs the NZBGet integration test. Docker downloads the dependencies during setup. The test runs without external networking, uses a local news server and verifies the downloaded bytes and job identity after client restarts.
- Build `cask:local` with `docker build -t cask:local .` and run `docker build --output=type=cacheonly -f tests/transfer-browser.Dockerfile .` to exercise household requests, owner approval, downloads, restart recovery, hardlink imports and Chromium playback. Each installation uses generated media and runs without external networking. To run one case, add `--target nzbget`, `--target nzb-season`, `--target nzb-retry`, `--target transmission`, `--target skipped`, `--target season` or `--target replacement` before the final dot.
- To test service outages with that same local build, run `docker build --target split-fixture -t cask:test-split-browser -f tests/transfer-browser.Dockerfile .`, then `node tests/split-transfer.mjs` for a movie or `node tests/split-transfer.mjs --series` for a season pack. Each run creates its own split Compose project with disposable volumes, no published ports and an internal Docker bridge. The services use their normal Compose DNS names.
  Add `--lose-reply` to either command to route Discovery through a test relay. It drops the first successful submission response and restarts Acquisition before Discovery checks the saved receipt. The test fails if Discovery sends the download again.

The browser accesses Go and Better Auth on a single origin; domain requests go directly to the Go gateway. Do not expose the internal catalog, discovery, notifications, or Next.js ports publicly. CI is configured to exercise both deployment modes, the generated contract, authentication, connection operations, restart persistence, fixture-backed inventory, discovery and request smoke tests and a Chromium browser smoke test.

Read [architecture](docs/architecture.md), [engineering playbook alignment](docs/engineering-playbook.md), and [request-event contract](docs/events/README.md) for the agreed product direction and boundaries.

## License

[MIT](LICENSE) · Copyright © 2026 Flagon, Inc.

## Acquisition sources and transfer observation

**Settings → Sources & clients** shows the last successful check, last failure and consecutive failures for each indexer. Searches, recent feeds, release file reads and connection tests are tracked separately. A successful test confirms capabilities only. Check **Activity → Release search** to verify real searches. Results reflect actual requests, with no extra polling.

**Reserve for manual searches** protects part of an indexer's hourly budget for manual searches, rule previews and final checks on manually selected releases. With a limit of 100 and a reserve of 10, feeds and automation can spend up to 90 queries combined. Manual queries can use all remaining capacity. Reserving the full budget stops automation for that source. The default reserve is zero. Provider cooldowns apply to both groups.

**Indexer priority** ranks manual results from 1 (first) to 50 (last), default 25. Equal priorities retain the usual newest-first search and seeder-first torrent ordering. Duplicate swarms prefer a magnet, then source priority, then a stable listing ID. Scheduled searches keep their exact source binding. Editing an indexer changes its revision, so review pinned rules before resuming automation. After testing an indexer, **Fill advertised categories** fills blank movie and TV filters only when standard categories 2000 and 5000 are present. Existing custom IDs stay in place.

**Hourly query limit** is optional per source. Each search page, RSS page and pre-submission search costs one query, including failed attempts. The counter persists through edits and restarts and resets at the next UTC hour. Zero or blank disables accounting. If a scheduled search or its final release check hits a query limit, Cask waits for the next UTC hour or the indexer’s retry deadline plus up to a minute of jitter. When a scheduled title search confirms a limit, other due repeat searches on that same source revision wait together. This frees turns for other indexers. First searches still verify release dates and library status. Future deadlines and paused jobs stay unchanged. Pack searches stay grouped. Automatic submissions recheck the exact selection and library before retrying. Unconfirmed client submissions still require review. If Cask cannot verify a release, it does not submit it. Probes and downloading the selected torrent or NZB are outside this limit.

When an indexer responds directly with HTTP 429, Cask pauses that source across searches, recent feeds, tests and file reads. Other sources continue normally. Cask accepts a `Retry-After` duration in seconds or an HTTP date, bounded to one second through 24 hours. A missing or invalid value defaults to one minute. The pause survives restarts. Requests resume on the next scheduled or manual check after the deadline.

Health history resets when the connection changes. Cask stores timestamps, counts and failure categories beside the acquisition configuration in `state.json.health` by default. Repeated successes are saved at most once a minute after the first check. Failures and recoveries are saved immediately. Missing history does not block downloads.

Administrators can use **Settings → Sources & clients** to configure Torznab and Newznab indexers, qBittorrent, Transmission, SABnzbd, NZBGet and Deluge. Cask does not embed or install transfer clients; connect the separately managed clients you already use. Use only sources and media you are authorized to access.

Open **Activity → Transfers** to see the current queue. For torrents, Cask shows upload speed, total uploaded bytes and share ratio when the client reports them. Select **Refresh** for a new reading. Seeding limits and removal stay under the client's control.

| Adapter | Endpoint example | Authentication |
| --- | --- | --- |
| Torznab / Newznab | `http://indexer:9696/1/api` (full feed API) | Source API key, if required |
| qBittorrent | `http://qbittorrent:8080` (WebUI base) | qBittorrent API key or WebUI username/password |
| Transmission | `http://transmission:9091/transmission/rpc` | Optional HTTP Basic credentials |
| SABnzbd | `http://sabnzbd:8080` (WebUI base) | Full API key |
| NZBGet | `http://nzbget:6789` (Web UI base or full `/jsonrpc` endpoint) | Control username and password, or none if authentication is disabled |
| Deluge | `http://deluge:8112` (WebUI base) | Existing WebUI password; connect the WebUI to its daemon first |

The adapter list, supported protocols, authentication forms and search/observation capabilities are discovered via the authenticated API. Save a connection, then test it. Indexer capabilities are not proof that search credentials work; perform a release search to verify. In **Activity**, release search optionally filters one source or category ID and displays up to 25 results per source per page. **Activity → Transfers** shows up to 100 records per client, with a ten-second cache. Unavailable sources are reported separately. Credentials are write-only and persisted in `/config/acquisition/state.json` (mode 0600); configure trusted endpoints only. Deleting a connection never deletes upstream jobs.

Search exposes metadata and opaque observation IDs, not download URLs. Transfer observation does not pause, delete or add jobs. An administrator can submit a release in Requests or enable an automatic movie rule. The default root Compose file starts the gateway and all service modules automatically; split deployment also includes an independently runnable acquisition service.

### Sort new downloads by media type

In **Settings → Sources & clients**, edit Deluge, qBittorrent or Transmission and open **Download folders**. Choose **Use Unraid folders** for `/data/torrents/movies` and `/data/torrents/tv`, or supply your own client folder and relative subfolders. Leave a subfolder empty to use the client default. Existing transfers keep their locations. See [client path examples](docs/unraid.md#route-new-movie-and-tv-downloads) before changing existing rules.

### Enable Usenet downloads

1. Add a Newznab feed and an external SABnzbd or NZBGet server in **Settings → Sources & clients**. Test both. On the client connection, explicitly enable **Allow new downloads**. Without that grant Cask can only observe the queue.
2. Point the client's completed directory at the mounted downloads directory. With shared storage, use `/data/usenet/complete` and keep incomplete files in `/data/usenet/incomplete`. If the client sees another path, set **Client folder** to that path. The optional Cask subfolder is relative to the completed directory. With separate mounts use the normal download root and mapping.
3. Choose the client for an approved movie or pair it with Newznab in an automation rule or episode monitor. Resolution, scores, identity, codec and size still apply. Seed counts apply only to torrents. Your client controls categories and unpacking.

Cask fetches a plain NZB from a same-origin link or enclosure after rechecking the release. The URL must work directly without redirects or extra cookies. For standard API downloads, Cask uses the indexer's saved key as described below. The response is bounded to 8 MiB. Cask uploads the file after a release name check against queue and history, then tracks the returned job ID. Keep history available until import. For NZBGet, Cask matches the returned ID and original NZB filename.

Keep each job in a separate completed folder. The client can report the final video or the job directory. Cask searches up to four subfolder levels and 1,024 entries across that job, skipping `Sample` and `Samples` folders and videos named or ending in the word `sample`. It requires one video for a regular release, one matching file for an explicit movie edition or one exact episode match for a pack. Multiple matches, incomplete scans and symlinks encountered during the search stop the import for review. Cask leaves unpacking to the client and preserves all jobs and downloads.

### Enable Transmission downloads

1. In **Settings → Sources & clients**, enter the full Transmission RPC URL. Set **Username and password** if required by the daemon. Save and test the connection. Existing connections remain read-only.
2. In **Download folders**, map the completed directory to the Cask downloads mount. Choose optional movie and TV subfolders. Select **Allow new downloads** and save.
3. Pair the client with Torznab for manual requests or automatic monitoring. Cask sends a hash-only magnet or verified torrent file and honors the daemon’s start and pause settings. Check **Activity** if a new transfer is paused.

Cask checks for duplicate hashes and verifies the exact hash after adding. An uncertain response requires manual review. Existing transfers stay untouched. Imports require complete metadata and a fully downloaded, wanted video. For a season pack the requested episode must match exactly one video.

### Enable qBittorrent downloads

1. In **Settings → Sources & clients**, add a download client or edit your existing qBittorrent connection. Use its WebUI base URL and an API key if available, or choose **Username and password**.
2. Save and test the connection. Both new and existing qBittorrent connections start with read-only queue access.
3. Edit the connection and select **Allow new downloads**. You can now choose it for manual requests, movie automation and episode monitors. Enabling downloads alone starts no jobs.

Cask checks for an existing hash before sending a magnet or torrent file and verifies that it appeared in the queue. It never takes over existing transfers. Turning off the grant removes the client from download choices and stops completion checks for that connection. Review rules and monitors after editing the connection.

### Source routing and categories

Direct access is the default. For an authorized Torznab or Newznab feed that needs a browser, select **Settings → Sources & clients → Edit → Connection method → FlareSolverr**. Enter the address of your existing [FlareSolverr](https://github.com/FlareSolverr/FlareSolverr) service, including any reverse proxy prefix. Both `http://flaresolverr:8191` and `http://flaresolverr:8191/v1` work on a shared Docker network with that service name. On Unraid use the address reachable from Cask. The source endpoint must also be reachable from FlareSolverr. Cask does not start a browser service by default.

**The browser service receives the full source URL, search terms and any indexer API key.** Its logs may contain those values. Only use a trusted private instance, protect its logs and restrict its network access. Re-enter or clear the key when changing the route. Cask requests only the selected feed, discards cookies, and rejects results from a different URL. It cannot prevent the external browser from following redirects. Configure the final feed URL directly.

1. Save the source and choose **Test connection** to read its categories. Verify the credentials with **Activity → Release search**.
2. For Torznab or Newznab, expand **Movie and TV categories**. On a new source, enter the endpoint, credentials and optional FlareSolverr URL, then choose **Detect categories**. This reads capabilities without saving a connection. It fills blank fields only when one top-level category has a recognized movie or TV name. Detection recognizes exact names in multiple languages, including Películas, Séries TV, Filme, Serien, 电影 and 電視劇. Narrow labels such as Filme UHD, conflicting translations and IDs shared with a child category stay blank. Enter an ID manually for other names. Changing the endpoint, credentials or connection method clears unsaved suggestions and keeps manually entered IDs. On a saved source, use **Test connection**, then **Edit → Fill advertised categories**. Review the IDs before saving. Use **Add Movie ID** or **Add TV ID** to include up to eight distinct categories per media type. Cask sends one comma-separated filter for each search or feed page. To search specific subcategories, enter one of those IDs first and omit any broader parent. Pick the source’s own IDs or leave them blank for unrestricted searches. The settings apply to movie previews, monitored titles and the final release check. Activity searches retain their own category filter.
3. For an indexer that expects `1x02` or `01x02`, set **Episode query format** on that source. Cask sends one query per single episode, including previews and the final release check. This changes only the search text. Matching still verifies the exact series and episode. Combined files, packs and season or episode numbers over 99 use the standard format.
4. For a source that supports `tvsearch`, choose **Structured TV search** instead. Check **Test connection → Capabilities and categories** for TV support. Cask sends the series title, season and episode separately, including season zero for specials. It omits the episode for season packs and queries the first episode of a combined file before checking the full range. There is no automatic retry with a different format. Movie searches, feed reads and free-text searches in Activity stay unchanged.
5. Set routing, categories and query format before creating monitors. Editing a source revises its connection identity. Review rules and monitors pinned to the old revision.

The browser route accepts XML feeds only. A login page, invalid response, timeout or unreachable service reports an unavailable source. Cask never silently retries that source directly. Each acquisition process permits two simultaneous browser reads with up to 30 seconds of browser time each. Download clients and metadata requests remain independent.

### Download an approved movie

1. Enable a Torznab source that returns magnets or public v1 torrent files and a download client (Deluge Web connected to its daemon, qBittorrent or Transmission with **Allow new downloads**). Leave movie delegation off.
2. Open **Requests → Find releases** for an approved movie. Choose 720p, 1080p or 2160p. Cask ranks seeded torrents by source priority, then seeder count, then smaller size. You’ll see up to 50 matches per source after ranking and deduplication. Manual searches group torrents with the same info hash and size, preferring a magnet. Expand the skipped count to see why other listings did not match. If a different client has matches, switch to it without repeating the search.
3. Check the title and destination, select a release and choose **Queue download**. Follow the transfer in **Activity**. Cancelling a request leaves any submitted transfer alone.

Cask checks fresh library and manager identities, searches again for the exact selection and checks the selected client for duplicates. Unavailable libraries block submission. An ambiguous submission requires a manual check in the client and is never automatically replayed. For torrents, enable DHT and use a public swarm. Cask prefers hash-only v1 magnets. Tracker-only releases remain unsupported. The release match uses title, year and resolution, so review it before sending.

### Authenticated indexer downloads

For both Newznab and Torznab, Cask adds the saved indexer API key when a release points to the configured API endpoint with exactly `t=get` and one nonempty `id`. For example, a feed at `https://indexer.example/api` can return `/api?t=get&id=123`. Existing signed links keep their own query parameters. Other paths never receive the saved key from Cask. The download client receives file content only.

### Use Torznab torrent files

When a result has no magnet, the feed must provide an `infohash` attribute, the total payload size and a same-origin enclosure or link. Cask fetches the selected file only at submission and never follows redirects. It checks the original v1 info hash, size, piece count and file paths before uploading to Deluge, qBittorrent or Transmission. The client receives only the validated info dictionary. Trackers, web seeds and source URLs stay out of the upload.

Use standard public v1 files up to 8 MiB. Private torrents, v2 or hybrid files and unsupported info extensions are rejected. A failed check leaves the client queue unchanged.

### Automatically download approved movies

Automatic downloads are off by default. Start with a trusted Torznab source and Deluge, or a write-enabled qBittorrent or Transmission connection in **Settings → Sources & clients**. Use only authorized sources and downloads. Leave Radarr movie delegation disabled. A Sonarr series route can stay enabled.

1. In **Settings → Automation**, choose one source, a client, resolution, minimum seeder count and size range. The initial settings are 1080p, five seeders, 500 MiB to 20 GiB and a required TMDB ID.
2. Use **Preview a match** to try a movie. The preview searches the selected indexer without adding anything. Cask checks title, year and resolution. With the exact ID option enabled, the indexer must also include a matching `tmdbid` attribute. If you turn that option off, missing IDs are allowed. Conflicting IDs are always rejected.
3. If the import mounts below are configured, you can also select **Copy completed movies to the library**. Conversion remains a manual choice.
4. Select **Enable automatic downloads** and confirm. This applies to future approvals, including automatically approved requests. Review your member permissions first. Existing approvals stay untouched unless you choose **Apply movie rule** in Requests.

Cask requests up to ten pages of 50 listings per query. It keeps searching after a match so a preferred release on a later page can win. Each page uses one query from the source budget and shares the original search deadline. If a later page fails or exhausts the budget, Cask discards that source’s results. If a source repeats a page or reaches the ten-page limit with more results available, Cask flags the incomplete search and ranks the listings already checked. Results rank by your resolution order, then format score, then most seeders, then smallest size. Unmatched approvals follow the same continuous search schedule as direct monitors. A source outage retries after 2, 4, 8 and 16 minutes, then hourly, with up to 89 seconds of jitter. A changed source or client still blocks submission for review. **Requests** shows the next check or the reason a job stopped. **Stop search** keeps the approval and lets you pick a release manually.

Cask checks the release again before submission. The size limit applies to the indexer's reported size and does not enforce a disk quota. Changing the source or client invalidates the saved selection. Save the rule again after reviewing connection changes. Editing or disabling the rule stops pending searches and, by default, waiting automatic imports. It leaves submitted transfers and in-progress file operations alone.

When both the old and new rules enable imports, select **Finish waiting imports** during confirmation to keep following already submitted downloads. Each waiting import retains its original client, filename and processing settings. The choice applies only to that edit. Disabling the rule always stops waiting automatic imports. In **Requests**, the requester and administrators can see the download percentage when the client reports active progress.

If a transfer shows **Paused in the download client**, check the client and resume it there when ready. Cask keeps checking the same transfer. Paused checks reset the stall timer. A paused seeding job can still be imported once the client confirms the file is complete.

If Acquisition or the download client goes offline, Cask retries the original transfer check automatically. Once the service is back, an administrator can select **Check transfer** in **Requests** for an approved movie or **Wanted** for a monitored title to skip the wait. This checks the existing download without submitting it again.

Once permission and duplicate checks pass, Acquisition gives the client add and confirmation up to eight seconds to finish, even if Discovery disconnects during a graceful restart. An earlier operation deadline still applies. No add is replayed to recover a missing reply.

If Acquisition confirms a download but Discovery loses the response, Discovery checks for the saved confirmation up to three times. It resumes tracking only when the request, release and client still match. If the client itself never confirmed the download or the receipt cannot be verified, the job shows **Needs review**. Check the client before taking further action.

Acquisition keeps the latest 512 submission records in a private `.receipts` file alongside its configuration. Existing installations create this file on the first new submission. Include it in configuration backups. Older interrupted jobs without a submission ID still require manual review.

TMDB is optional for startup. Cask intentionally does not bundle a shared application credential. Follow the supplied steps in Setup or Discover to obtain and verify your own TMDB Read Access Token; it persists across upgrades. Alternatively provide `CASK_TMDB_READ_TOKEN` through Unraid or Compose (for example via a local, gitignored `.env`). When supplied, the deployment credential takes precedence and cannot be edited in the browser. Removing the environment variable restores any saved credential. Docker administrators can inspect environment variables; protect access to the host. Never commit an API credential. An environment-supplied token is not verified until the first metadata request.

### Optional imports and transcoding with isolated mounts

Imports are disabled by default. To try them with Compose, point two dedicated host directories at the same completed files that your download client sees and a separate, writable library. For example, add these values to your local `.env` and run `docker compose up -d --build` again.

```dotenv
CASK_DOWNLOAD_PATH=/mnt/user/data/downloads
CASK_DOWNLOAD_ROOT=/downloads
CASK_LIBRARY_PATH=/mnt/user/data/cask-library
```

Clients use the deployment path by default. To map a different Unix path into the mounted downloads directory, use **Settings → Sources & clients → Edit → Download folders**. The optional subfolder is relative to the downloads directory. Existing deployments can keep `CASK_DELUGE_DOWNLOAD_ROOT` as a fallback when `CASK_DOWNLOAD_ROOT` is empty.

In Unraid, the corresponding advanced settings are **Completed downloads**, **Client download root** and **Cask library**. The second value is the path *inside the download client*. If the client saves to `/downloads/complete`, the matching file must be under `complete` in the first directory. Give Cask's PUID and PGID read access to downloads and write access to the library. Use a destination that supports hard links within a directory. Keep both mounts separate from configuration and from each other.

1. In **Automation → Movie downloads**, enable **Import completed movies to the library** and choose an automatic import format. Original quality remains the default. Selective and full MKV conversion apply to new approvals and requests where you explicitly apply the movie rule. Changing the rule stops waiting automatic imports unless you select **Finish waiting imports**. Active jobs continue and direct monitors keep their own settings.
1. For an imported or paused MKV already managed by an upgrade monitor, open **Wanted → Versions → Prepare a compatible MKV**. Optionally cap the copy at 50–200% of the original size. Cask stops and removes the unfinished copy if it crosses that limit or reaches the free space reserve. The conversion worker stages a separate H.264/AAC version with embedded subtitles. The original remains active. Monitoring pauses until resumed. Review the file sizes in Versions, then switch if desired. Switch back to restore the original. Both files consume space. Extra video and attachments are excluded, and HDR may change.
1. Open **Requests → Conversions** as an administrator to view active work, waiting jobs, failures and recent completions. During processing the queue refreshes every five seconds with media time, speed and estimated progress when the duration is known. Use **Stop conversion** to discard unfinished work and return a movie to Requests for import from the same download. For a library copy, stopping leaves the original active and the monitor paused. Check **Wanted → Versions** to review a completed copy. The queue shows the latest copy result until the monitor changes. Once publication starts, the job can no longer be stopped. Pause holds queued conversions across restarts while the active job finishes. Copies and hardlinks have their own worker. With a free space reserve enabled, library writes run one at a time.
1. Under **Conversions**, the default is CPU (x264). For hardware H.264 encoding, expose the GPU to the Cask container (Discovery in split deployments). VA-API needs a compatible driver and read/write access to `/dev/dri/renderD128`. NVIDIA NVENC needs the NVIDIA container runtime and video driver libraries. Select the encoder and click **Test and use**. Cask encodes a short 720p sample before saving the choice. Active jobs keep their encoder. If the device fails later, the job fails with the original intact. Select CPU and retry the import. Hardware acceleration applies to video encoding only.
1. On a movie submitted by Cask, open **Requests → Import movie**. Choose **Keep original quality** to copy the file, or convert it to H.264/AAC in an MKV container. Choose **Reuse H.264 and AAC (MKV)** to copy compatible streams into the new container and encode only tracks with other codecs. Set **Maximum output size (GiB)** to bound the staged file, or leave it blank. Exceeding that limit removes the partial output and leaves the import ready for manual retry. Both MKV options keep one video and all audio tracks. **Keep embedded subtitles** copies subtitle tracks without re-encoding and checks codec, language, default and forced flags before publication. Unsupported subtitle formats can fail the job. Extra video and attachments such as fonts are excluded. Leave this option off to drop subtitles. Before publishing a conversion, Cask verifies H.264 video dimensions and checks every original audio track for an AAC counterpart with the same channel count. A failed check discards the staged conversion and keeps the download. CPU encoding can take hours and can lose HDR metadata. Keep the original to retain all tracks.
2. Choose **Queue import**. Cask waits for the client to report completion, verifies the selected file size and processes one movie at a time. Each download must contain exactly one supported video (MKV, MP4, M4V or WebM). Cask leaves downloads and existing library files untouched.
3. Point your media server at the library's `Movies` directory. The layout is `Movies/Title (Year) {tmdb-123}/Title (Year) {tmdb-123}.mkv` with the original extension for copies. Imported means the file is saved. Your media server controls its own scan.

Every completed transfer gets a fresh library and manager check before import. Copies and conversions repeat the check before publishing the staged file. If another manager claims the title, the inventory becomes unavailable or Cask detects a conflicting TMDB tag, review the failed import before retrying the same transfer. A movie download with an episode label also requires review. Cask checks movie filenames for a conflicting title or year when the year ends the name or immediately precedes a resolution such as `1080p`. Alternate titles can trigger review. These checks cannot identify the content of an unlabelled file.

A pending import can be cancelled with the request. Once writing starts, wait for it to finish. After interruption, inspect the destination before retrying. A forced shutdown can leave a hidden `.cask-*.partial` file. Remove stale partials only while processing is stopped. The original download remains available throughout.

### Request a movie collection

Open a film in **Discover** and choose its collection name. For collections of up to 100 films, Cask preselects released movies that have no visible library match, active request or monitor. Larger collections open with no selections. Use the title or year filter to narrow the list and **Select shown releases** to choose the released matches. Review the list and opt into upcoming films individually. Each film goes through the normal approval policy. A single submission records all new requests together and skips duplicates on retry. This is a snapshot of up to 500 films from TMDB. Future additions require a new request or an administrator’s movie subscription.

Administrators can also choose **Monitor selected** on the collection. As with public lists, Cask rechecks membership and library availability before saving independent movie monitors. Existing monitors keep their rules. If a new selection conflicts with a library match, manager, active request or block, or Cask cannot verify availability, no new monitors are saved. Resolve the conflict or exclude the affected movie and retry. Each monitor checks its own release date before searching.

### Open a title in your player

In **Library**, choose a player from **All sources** to see titles that open on that server, or keep all sources visible. Use **Watch** or **Choose player** to open the movie or series in a new tab. Discover also shows player links to viewers with library access. Plex opens its hosted web app. For Jellyfin or Emby, edit the connection and set **Player URL** to the base address viewers can reach, including any reverse proxy prefix. Leave it blank to hide that player. Keep credentials out of this public address.

Each player checks the viewer’s own sign-in and permissions. Cask never forwards the library administrator’s token. Links across libraries require matching media type and TMDB ID. Local files alone do not create a player link.
