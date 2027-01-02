# Playback and device access

[Quick start](../README.md#quick-start) · [Install on a phone](setup.md#install-on-a-phone) · [Subtitles](subtitles.md)

## Watch from the library

Open a local movie or series in **Library** and choose **Watch in Cask**. Choose a version or episode, seek, or resume on another device signed in as the same user. At the end of an episode you can cancel the countdown or skip ahead. Cask reads local video itself. No Plex account or playback server is required. The player tries direct playback for compatible files and offers [server conversion](#server-conversion) when needed. It cannot stream a file that only exists in another server’s inventory. Links to Plex, Jellyfin and Emby appear only when a connected server has a matching playable item.

Open **My viewing history** in the unfiltered Library to see the most recently saved track for each of up to 50 local titles, including finished movies. Each entry shows its last update in your local time. Only the current viewer with playback access can read their positions. Replaced or missing videos drop out. This list uses existing saved positions. Your progress also contributes to the administrator totals and optional cleanup checks below.

To leave your saved position unchanged, select **Watch without saving progress** in playback options before starting. **Progress off** stays visible as episodes or parts advance. Resume still starts at your previous position. This setting prevents progress writes for this player session. Opening the title again or launching from Continue watching uses normal saving. Streaming requests and server access logs are unaffected.

### Server viewing

Open **Settings → Automation → Server viewing → View analytics** as an administrator. Select **Starts**, **Finishes** or **Estimated time** and choose a day on the chart with the slider. The report covers today and the previous 29 UTC days. Refresh for the latest totals.

- Recent viewers are distinct accounts that saved a position during the last two minutes. A paused or recently closed player can still count. Unique viewers and video counts come from the current saved positions in the 30-day window. Different versions of a file can count separately.
- Daily counters begin when this version starts receiving progress updates. A first save, return after 30 minutes or replay after completion counts as a start. A change to completed counts as a finish. Repeated identical writes are ignored. Estimated time counts short forward movements between saves up to 30 seconds apart. It excludes the initial interval and large seeks, so short clips can show zero time.
- The report contains totals without names, titles or positions. In a small household, totals can still suggest activity. Saved [transfer playback](torrent.md) contributes to the same totals before and after import. Private playback and external players do not submit progress. The [optional watch rule](retention.md#require-viewing-before-removal) can show whether a specific import satisfies its viewing requirement.
- Catalog creates an additive daily totals table and indexes in `playback.sqlite` on first use. It keeps individual resume data unchanged. New saves prune totals older than the reporting window. Back up the database with the rest of the configuration.

### Resume and permissions

During a seek, Cask keeps the last playable position until the browser has data at the destination. Pausing while a torrent piece or converted segment is missing should leave your resume point at the earlier frame. If the peer returns while the read is pending, playback can continue. A longer outage may require a retry.

**Continue watching** shows up to 12 recently watched local titles on the first page of **Library** when no filters are active. Select a card to resume or start the next consecutive episode or movie part. Each Cask account has its own history. Completed movies and files removed from the index disappear from the row.

Owners and configured admins can play local files. For a member, include their account ID in both `CASK_CATALOG_VIEWERS` and `CASK_PLAYBACK_VIEWERS` (comma-separated) and recreate the container. This grants access to all indexed local videos. Keep playback access empty if members should only see metadata.

See [storage and recovery](storage.md) for the SQLite databases, backup steps, Unraid appdata and future PostgreSQL options.

## Server conversion

Use **Audio track** in the player for files with more than one track. Cask shows up to 32 tracks with language, codec, channel count and available labels for default audio, commentary and audio description. Tags can be absent or incorrect. Choosing a track starts server conversion, even for a file the browser can play directly.

Use **Playback quality** to request a smaller video on a constrained connection. The presets target 720p at up to 3 Mbps, 480p at 1.5 Mbps or 360p at 800 kbps for video, plus stereo AAC and transport overhead. These are encoder settings. Short bursts can exceed the indicated rates. Small sources stay at their original resolution or lower.

The controls work for library videos and verified incoming MKVs when server conversion is available. Switching restarts the stream at your position and may briefly buffer. Choices apply to the current video. For a direct-play file, return audio and quality to automatic to use the original stream. A browser that cannot start automatically may need another press of Play.

If the browser reports that a file is incompatible, look for **Server conversion** before starting playback. If direct playback fails after starting, choose **Try server conversion**. Both modes use the same account permissions, resume position and text captions. **Retry conversion** reopens the player after a failed segment. Check server load and read access if it keeps failing.

- For library playback Cask reads the indexed file through a pinned file handle. FFmpeg produces eight-second chunks on demand in memory. No converted copy is saved. Skipping ahead starts at the requested chunk.
- For [downloading MKV movies](torrent.md), Cask uses two-second chunks and reads verified ranges through Acquisition. A temporary loopback listener lets FFmpeg seek within that one transfer. Catalog shares its conversion slots between both players. In custom split deployments set Catalog’s `CASK_ACQUISITION_URL` to the internal Acquisition endpoint.
- Conversion requires a known duration and browser support for Media Source Extensions with fragmented H.264 MP4 and AAC for audio. The CPU preset targets up to 1280 × 720 at 24 fps and stereo audio from the selected stream. Direct play preserves the original quality.
- Catalog runs at most two conversions at a time. Each chunk has an 18-second deadline including queueing. On modest hardware, use direct play or set `CASK_PLAYBACK_TRANSCODE=false` and recreate Cask. In split mode set it on Catalog. On Unraid use **Playback conversion**.
- This preset has no adaptive bitrate, hardware acceleration, HDR tone mapping or bitmap subtitle burn-in. Large remuxes and high-resolution sources may exceed the available CPU. A successful format check cannot predict smooth playback on a specific device.

### Check your library before switching players

Use a [read-only companion](companion.md) and a local account. Leave Plex disconnected for this check. Try your usual movie, a multi-episode show, a high-bitrate title and a subtitled title on each browser. Check the time to first picture, sound and subtitle timing, forward and backward seeks, resume after a restart and playback with two viewers at once. Verify that a metadata-only member cannot play a file. Keep your existing player available until the devices and files you use work reliably.

The [offline Chromium test](../tools/browser/compatibility.mjs) covers direct WebM, MPEG-4/AC-3 and 10-bit HEVC/E-AC-3 in MKV, interrupted conversion, seeking, private viewing, per-viewer access and resume. It uses short generated clips on a mobile viewport. It does not establish device compatibility or sustained server capacity.

### Measure conversion on your Docker host

Run this optional check from the source checkout. It builds an image and runs a CPU-intensive test for several minutes. No live media, credentials or host ports are needed.

```sh
docker build -t cask:local .
docker build --progress=plain --no-cache-filter playback-benchmark --target playback-benchmark --output=type=cacheonly -f tests/transfer-browser.Dockerfile .
```

Look for six `RESULT` lines and six `SEEK` lines from [the benchmark](../tools/browser/local-benchmark.mjs). It generates 48-second clips by repeating eight seconds of 10-bit HEVC test patterns with silent E-AC-3 audio. Chromium plays 1080p and 2160p sources at 720p, first alone and then with a second signed-in viewer. Each result reports milliseconds from play to the first playing event, waiting events after startup, dropped frames and segment HTTP status and time in milliseconds. Each separate seek run pauses near the beginning, confirms second 41 is unbuffered and measures time from requesting that position to receiving a video frame there. A finished test confirms the clips reached the end. Review stalls and startup times separately. Both viewers run on the server host. Real network latency, audio quality, HDR and long-session stability need separate checks.

## Play a movie split across files

Keep the files together in one movie folder. Give each file the same name up to the part number, for example `Film (2024) - Disc 1 of 2.webm` and `Film (2024) - Disc 2 of 2.webm`. Use one label throughout the set, such as `CD1`, `Disc 1`, `Disk 1`, `Pt 1` or `Part 1`. For loose files directly under `movies/`, include a year in parentheses or a `{tmdb-42}` tag before the label so Cask can distinguish parts from sequels.

Cask orders parts numerically starting at 1. Include the total on each file to catch a missing final disc. With a complete sequence of 2 to 99 supported files, you can choose a part, cancel the countdown between parts or resume from **Continue watching**. Cask saves each viewer's position separately for each file. Use subtitles timed for each part. Whole-movie subtitle searches are disabled for these files.

If numbering conflicts, files repeat or a container is unsupported, you can select individual playable files. Check **Library > File history > Needs review** for numbering problems. Changing a file in a manually matched set requires reviewing the match again. For sets imported with recorded disc identities, an administrator can [restore a missing part](clients.md#restore-a-missing-movie-disc) from the complete torrent and keep each viewer's place. Automatic replacement and upgrades of a split movie are unavailable.

## Open a title in your player

In **Library**, choose a player from **All sources** to see titles that open on that server, or keep all sources visible. Use **Watch** or **Choose player** to open the movie or series in a new tab. Discover also shows player links to viewers with library access. Plex opens its hosted web app. For Jellyfin or Emby, edit the connection and set **Player URL** to the base address viewers can reach, including any reverse proxy prefix. Leave it blank to hide that player. Keep credentials out of this public address.

Each player checks the viewer’s own sign-in and permissions. Cask never forwards the library administrator’s token. Local files alone do not create a player link.

### Share a library with Plex

Connect Plex under **Settings → Media connections** and mount the same folders for Cask. Cask groups matching media types and TMDB IDs. When tags are missing, it can also match an exact Plex movie file or series folder beneath the shared root. If Plex sees `/nas/media/Movies` and Cask sees `/library/Movies`, set `CASK_PLEX_LIBRARY_ROOT=/nas/media` on Catalog or the single container. Leave it empty when both see the same root. This single mapping applies to all Plex connections. Relative names and case must match. Ambiguous paths and conflicting provider IDs prevent a path match. Matching grants no ownership or write access.

On a local title with another player, expand **Player preferences**, choose a preferred and fallback player, then save. The default order is Cask followed by Plex. Each account has its own settings, stored in an additive `player_preferences` table in Catalog's playback database. The first available choice appears first. You decide which player to open. Watch progress stays separate.

For series, select the episode. A server link requires a verified episode record for that season and number. In Discover's episode picker, episodes already in the library show available players. Before dispatching a temporary stream, Cask checks again for an existing copy. A timed-out check or an unidentified file can still leave availability unknown.

If Plex stops responding, the local title keeps its Cask controls and hides affected links when the check fails. Open details recheck remote choices about once a minute while a link is present or after an outage. Use [service notifications](notifications.md#notifications) for background outage and recovery alerts.
