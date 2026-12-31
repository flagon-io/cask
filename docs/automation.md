# Download and import approved requests

[Quick start](../README.md#quick-start) · [Download clients](clients.md) · [Quality profiles](quality.md) · [Recovery](recovery.md)

- [Download an approved movie](#download-an-approved-movie)
- [Automatically download approved movies](#automatically-download-approved-movies)
- [Rule changes and interrupted transfers](#rule-changes-and-interrupted-transfers)
- [Automatically download approved series](#automatically-download-approved-series)
- [Optional imports and transcoding with isolated mounts](#optional-imports-and-transcoding-with-isolated-mounts)

## Download an approved movie

1. Enable a Torznab source that returns magnets or supported v1 torrent files and a download client (Deluge Web connected to its daemon, qBittorrent or Transmission with **Allow new downloads**). Leave movie delegation off.
2. Open **Requests → Find releases** for an approved movie. Choose 720p, 1080p or 2160p. Cask ranks seeded torrents by source priority, then seeder count, then smaller size. You’ll see up to 50 matches per source after ranking and deduplication. Manual searches group torrents with the same info hash and size, preferring a magnet. Expand the skipped count to see why other listings did not match. If a different client has matches, switch to it without repeating the search.
3. Check the title and destination, select a release and choose **Queue download**. Follow the transfer in **Activity**. Cancelling a request leaves any submitted transfer alone.

Cask checks fresh library and manager identities, searches again for the exact selection and checks the selected client for duplicates. Unavailable libraries block submission. An ambiguous submission requires a manual check in the client and is never automatically replayed. For torrents, enable DHT and use a public swarm. Cask prefers hash-only v1 magnets. Tracker-only releases remain unsupported. The release match uses title, year and resolution, so review it before sending.

## Automatically download approved movies

Automatic downloads are off by default. Start with a trusted Torznab source and Deluge, or a write-enabled qBittorrent or Transmission connection in **Settings → Sources & clients**. Use only authorized sources and downloads. Leave Radarr movie delegation disabled. A Sonarr series route can stay enabled.

1. In **Settings → Automation**, choose a primary source, optional additional indexers, one matching client per protocol, resolution, minimum seeder count and size range. The initial settings are 1080p, five seeders, 500 MiB to 20 GiB and a required TMDB ID.
2. Use **Preview a match** to try a movie. The preview searches the selected indexers without adding anything. Cask checks title, year and resolution. With the exact ID option enabled, the indexer must also include a matching `tmdbid` attribute. If you turn that option off, missing IDs are allowed. Conflicting IDs are always rejected.
3. If the import mounts below are configured, you can also select **Copy completed movies to the library**. Conversion remains a manual choice.
4. Select **Enable automatic downloads** and confirm. This applies to future approvals, including automatically approved requests. Review your member permissions first. Existing approvals stay untouched unless you choose **Apply movie rule** in Requests.

By default, Cask requests up to ten pages of 50 listings per query. It keeps searching after a match so a preferred release on a later page can win. Each page uses one query from the source budget and shares the original search deadline. If a later page fails or exhausts the budget, Cask discards that source’s results. If a source repeats a page or reaches the configured page limit with more results available, Cask flags the incomplete search and ranks the listings already checked. Results rank by your resolution order, then format score, then most seeders, then smallest size. Unmatched approvals follow the same continuous search schedule as direct monitors. A source outage retries after 2, 4, 8 and 16 minutes, then hourly, with up to 89 seconds of jitter. A changed source or client still blocks submission for review. **Requests** shows the next check or the reason a job stopped. **Stop search** keeps the approval and lets you pick a release manually.

Cask checks the release again before submission. The size limit applies to the indexer's reported size and does not enforce a disk quota. Changing the source or client invalidates the saved selection. Save the rule again after reviewing connection changes. Editing or disabling the rule stops pending searches and, by default, waiting automatic imports. It leaves submitted transfers and in-progress file operations alone.

## Rule changes and interrupted transfers

When both the old and new rules enable imports, select **Finish waiting imports** during confirmation to keep following already submitted downloads. Each waiting import retains its original client, filename and processing settings. The choice applies only to that edit. Disabling the rule always stops waiting automatic imports. In **Requests**, the requester and administrators can see the download percentage when the client reports active progress.

If a transfer shows **Paused in the download client**, check the client and resume it there when ready. Cask keeps checking the same transfer. Paused checks reset the stall timer. A paused seeding job can still be imported once the client confirms the file is complete.

If Acquisition or the download client goes offline, Cask retries the original transfer check automatically. Once the service is back, an administrator can select **Check transfer** in **Requests** for an approved movie or **Wanted** for a monitored title to skip the wait. This checks the existing download without submitting it again.

Once permission and duplicate checks pass, Acquisition gives the client add and confirmation up to eight seconds to finish, even if Discovery disconnects during a graceful restart. An earlier operation deadline still applies. No add is replayed to recover a missing reply.

If Acquisition confirms a download but Discovery loses the response, Discovery checks for the saved confirmation up to three times. It resumes tracking only when the request, release and client still match. If the client itself never confirmed the download or the receipt cannot be verified, the job shows **Needs review**. Check the client before taking further action.

For an unconfirmed torrent, an administrator may see **Review torrent** in Requests or Wanted. Check the queue first. Choose **Follow torrent** only if you recognize the transfer Cask requested. Cask checks the saved selection, the exact torrent on the original client and current library ownership. It sends no new download. Configured automatic imports can resume, including eligible episodes sharing a season pack. If the original client changed, the torrent is missing or the library check fails, tracking stays on hold. Unconfirmed Usenet jobs and submissions without a saved candidate still require manual investigation.

Acquisition keeps the latest 512 submission records in a private `.receipts` file alongside its configuration. Existing installations create this file on the first new submission. Include it in configuration backups. Older interrupted jobs without a submission ID still require manual review.

TMDB is optional for startup. Cask intentionally does not bundle a shared application credential. Follow the supplied steps in Setup or Discover to obtain and verify your own TMDB Read Access Token; it persists across upgrades. Alternatively provide `CASK_TMDB_READ_TOKEN` through Unraid or Compose (for example via a local, gitignored `.env`). When supplied, the deployment credential takes precedence and cannot be edited in the browser. Removing the environment variable restores any saved credential. Docker administrators can inspect environment variables; protect access to the host. Never commit an API credential. An environment-supplied token is not verified until the first metadata request.

## Automatically download approved series

In **Automation**, open **Configure series downloads**. Choose a source, a compatible client such as Deluge and quality limits. Enable **Import completed episodes to the library** for playback in Cask. Optionally prefer season packs or retry confirmed download failures. Review the client and quality, then confirm the rule. Leave Sonarr delegation disabled.

- **Approve** now starts monitoring the requested scope. A season includes new episodes in that season. Specials use individual searches. An entire series includes current and future regular seasons.
- Automatic approvals use the same rule. Check household permissions before enabling it. To choose specific episodes or different settings on a pending request, use **Review and monitor** instead.
- Check **Wanted** for subscriptions marked **Created by series approval**. Pack searches need a fully aired regular season and multiple missing episodes. Size limits apply to the entire pack.
- Changing or disabling the rule affects future approvals. Existing subscriptions keep their settings. Cancelling an approved request stops its subscription and pauses outstanding searches created for it. Confirmed downloads can finish and import. Independently added monitors stay in place.

## Optional imports and transcoding with isolated mounts

Imports are disabled by default. To try them with Compose, point two dedicated host directories at the same completed files that your download client sees and a separate, writable library. For example, add these values to your local `.env` and run `docker compose up -d --build` again.

```dotenv
CASK_DOWNLOAD_PATH=/mnt/user/data/downloads
CASK_DOWNLOAD_ROOT=/downloads
CASK_LIBRARY_PATH=/mnt/user/data/cask-library
```

For local videos that are already on disk, see [Import files from disk](library.md#import-files-from-disk). No download client or indexer is needed for this workflow.

Clients use the deployment path by default. To map a different Unix path into the mounted downloads directory, use **Settings → Sources & clients → Edit → Download folders**. The optional subfolder is relative to the downloads directory. Existing deployments can keep `CASK_DELUGE_DOWNLOAD_ROOT` as a fallback when `CASK_DOWNLOAD_ROOT` is empty.

In Unraid, the corresponding advanced settings are **Completed downloads**, **Client download root** and **Cask library**. The second value is the path *inside the download client*. If the client saves to `/downloads/complete`, the matching file must be under `complete` in the first directory. Give Cask's PUID and PGID read access to downloads and write access to the library. Use a destination that supports hard links within a directory. Keep both mounts separate from configuration and from each other.

1. In **Automation → Movie downloads**, enable **Import completed movies to the library** and choose an automatic import format. Original quality remains the default. Selective and full MKV conversion apply to new approvals and requests where you explicitly apply the movie rule. Changing the rule stops waiting automatic imports unless you select **Finish waiting imports**. Active jobs continue and direct monitors keep their own settings.
1. For an imported or paused MKV already managed by an upgrade monitor, open **Wanted → Versions → Prepare a compatible MKV**. Optionally cap the copy at 50–200% of the original size. Cask stops and removes the unfinished copy if it crosses that limit or reaches the free space reserve. The conversion worker stages a separate H.264/AAC version with embedded subtitles. Before publishing any converted file, Cask checks stream metadata and uses FFmpeg to decode the video and audio from start to finish. This uses additional CPU time, even with a hardware encoder. A failed verification leaves the original in place. Review the failure in Conversions before retrying. The original remains active. Monitoring pauses until resumed. Review the file sizes in Versions, then switch if desired. Switch back to restore the original. Both files consume space. Extra video and attachments are excluded, and HDR may change.
1. Open **Requests → Conversions** as an administrator to view active work, waiting jobs, failures and recent completions. During processing the queue refreshes every five seconds with media time, speed and estimated progress when the duration is known. Use **Stop conversion** to discard unfinished work and return a movie to Requests for import from the same download. For a library copy, stopping leaves the original active and the monitor paused. Check **Wanted → Versions** to review a completed copy. The queue shows the latest copy result until the monitor changes. Once publication starts, the job can no longer be stopped. Pause holds queued conversions across restarts while the active job finishes. Copies and hardlinks have their own worker. With a free space reserve enabled, library writes run one at a time.
1. Under **Conversions**, the default is CPU (x264). For hardware H.264 encoding, expose the GPU to the Cask container (Discovery in split deployments). VA-API needs a compatible driver and read/write access to `/dev/dri/renderD128`. NVIDIA NVENC needs the NVIDIA container runtime and video driver libraries. Select the encoder and click **Test and use**. Cask encodes a short 720p sample before saving the choice. Active jobs keep their encoder. If the device fails later, the job fails with the original intact. Select CPU and retry the import. Hardware acceleration applies to video encoding only.
1. On a movie submitted by Cask, open **Requests → Import movie**. Choose **Keep original quality** to copy the file, or convert it to H.264/AAC in an MKV container. Choose **Reuse H.264 and AAC (MKV)** to copy compatible streams into the new container and encode only tracks with other codecs. Set **Maximum output size (GiB)** to bound the staged file, or leave it blank. Exceeding that limit removes the partial output and leaves the import ready for manual retry. Both MKV options keep one video and all audio tracks. **Keep embedded subtitles** copies subtitle tracks without re-encoding and checks codec, language, default and forced flags before publication. Unsupported subtitle formats can fail the job. Extra video and attachments such as fonts are excluded. Leave this option off to drop subtitles. Before publishing a conversion, Cask verifies H.264 video dimensions and checks every original audio track for an AAC counterpart with the same channel count. Cask decodes the staged file. When the source reports a duration, the decoded timeline must reach the end within 0.1% of that duration, with a minimum allowance of half a second and a maximum of two seconds. Cask also compares packet timestamps for the selected video and each audio track independently. A long video cannot mask an audio track that ends early. These checks read the original and staged files again and cannot identify missing scenes inside a track. When a storage reserve is configured, conversion checks free space at least every 64 MiB of output and again before publication. Other writers can still use space between checks. A failed check discards the staged conversion and keeps the download. CPU encoding can take hours and can lose HDR metadata. Keep the original to retain all tracks.
2. Choose **Queue import**. Cask waits for the client to report completion, verifies the selected file size and processes one movie at a time. Each download must contain exactly one supported video (MKV, MP4, M4V or WebM). Cask leaves downloads and existing library files untouched.
3. Point your media server at the library's `Movies` directory. The layout is `Movies/Title (Year) {tmdb-123}/Title (Year) {tmdb-123}.mkv` with the original extension for copies. Imported means the file is saved. Your media server controls its own scan.

Every completed transfer gets a fresh library and manager check before import. Copies and conversions repeat the check before publishing the staged file. If another manager claims the title, the inventory becomes unavailable or Cask detects a conflicting TMDB tag, review the failed import before retrying the same transfer. A movie download with an episode label also requires review. Cask checks movie filenames for a conflicting title or year when the year ends the name or immediately precedes a resolution such as `1080p`. Alternate titles can trigger review. These checks cannot identify the content of an unlabelled file.

A pending import can be cancelled with the request. Once writing starts, wait for it to finish. After interruption, inspect the destination before retrying. A forced shutdown can leave a hidden `.cask-*.partial` file. Remove stale partials only while processing is stopped. The original download remains available throughout.
