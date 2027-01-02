# Upgrade and restore video versions

[Quick start](../README.md#quick-start) · [Quality profiles](quality.md) · [Recovery](recovery.md)

- [Automatic upgrades](#automatic-upgrades)
- [Start from a movie or episode in Library](#start-from-a-movie-or-episode-in-library)
- [Keep filenames and linked folders](#keep-filenames-and-linked-folders)
- [Upgrade several files and manage backups](#upgrade-several-files-and-manage-backups)
- [File extensions and storage requirements](#file-extensions-and-storage-requirements)

## Automatic upgrades

In **Discover**, choose **Monitor movie** or **Monitor series → Select episodes**, enable library imports, then select **Automatically upgrade this monitor’s imports**. For **Entire series** or a followed season, choose **Automatically upgrade each episode’s imports**. New episodes inherit the target and optional failed-download recovery independently, including episodes announced later. Existing monitors keep their previous settings. Subscriptions can combine **Prefer season packs** with automatic upgrades. For one-time downloads, select **Search for a season pack**, enable library imports and choose automatic episode upgrades. Already available files require separate approval for upgrades.

For household requests, open **Movie downloads** or **Series downloads** in Automation. Enable library imports, choose a fallback or target score, and select **Automatically upgrade approved downloads**. For movies, use the original format. A verified first import fulfills the request. If it falls short, manage upgrades and file recovery in **Wanted**. If a monitor already exists or the list is full, the movie stays with the request and Cask reports the conflict. For series, enable **Prefer season packs** to start with a pack and upgrade episodes individually.

This setting includes automatic approvals. Editing a rule leaves existing Wanted monitors alone. Cancelling the request pauses linked searches and lets confirmed upgrade transfers finish. It leaves the files in Deluge. Resume a paused search in Wanted to manage it independently.

- Choose a preferred resolution and a fallback. For example, use 1080p with 720p as a fallback. Cask can import 720p immediately and keep searching for 1080p.
- Leave **Target score** empty to stop at the preferred resolution or the selected group cutoff. To improve releases at the same resolution, assign format weights and set a positive target. A WEB weight of 40, Atmos weight of 10 and a target of 50 allow 1080p WEB to upgrade to 1080p WEB Atmos. The quality order comes first. Inside a tied group or a resolution-only match, the score must improve by at least the configured minimum gain.
- After the first import, **Wanted** shows the installed quality, group and score while monitoring. **Versions** keeps the group for each backup, including after rollback. Cask checks roughly every 30 minutes until it reaches the target or you pause it. Upgrade rules are fixed per monitor. Removing one stops tracking and keeps its files.

For monitors with automatic upgrades enabled, Cask uses FFprobe to verify the selected resolution before the first import and every replacement. It checks the installed file against its recorded resolution before swapping. If the original has audio, a silent or commentary-only replacement fails. A failed check leaves the original and download in place. Inspect the failure in **Wanted** before retrying or skipping the release.

## Start from a movie or episode in Library

**Start upgrades from Library.** As an administrator, choose **Library > Upgrade videos**. Match untagged titles first. Select up to 100 local videos across pages and tabs. Use **Select movie page** for movies or open a series under **Episodes** and choose **Select season**. Select individual videos to resolve overlapping episodes or multiple editions. A combined file such as `S02E02-E03` counts as one selection.

Inspect up to 12 files at a time to check streams, filenames and manager ownership. Inspection starts no transfers. **Set targets for this batch** applies a resolution to eligible files and skips those already at or above it. Review each choice and adjust individual targets or choose **Skip**. Pick a source and compatible client, check release filters, then explicitly authorize replacement.

Cask rechecks and saves the confirmed files in each batch together. **Inspect next** keeps the remaining selection and release filters. Each batch starts with no targets selected and needs its own confirmation. Closing the dialog clears pending selections. Previously confirmed upgrades continue in Wanted. If a file changed or Radarr or Sonarr now manages the title, review the selection again. Cask keeps the originals for rollback under **Wanted > Versions**. Budget space for both versions.

Select aired episodes with a known date and unambiguous numbering. Combined files can cover two to eight consecutive regular episodes. Cask checks every episode in the range. A duplicate episode or an uncertain series match blocks enrollment. Use Wanted for titles already monitored or followed.

**Upgrade an existing video.** Start an individual monitor with library imports enabled. When its status is **Available** or **Imported**, open **Wanted → Upgrade file**. Cask looks for one unambiguous file in the standard TMDB folder, a verified linked movie or series folder, or a matched movie directly under the movies root, including the exact episode range for TV. FFprobe checks a single video stream, with widths of 1280, 1920 or 3840 pixels and supported heights. A remote playback match alone cannot authorize a change. Use the account that manages the library and check that no other software writes to this folder.

**Automatic upgrades after a season pack.** You can use this with a subscription, a single season pack, a multi-season release or an absolute-number batch. For one-time packs, select all episodes you want before starting. Once individual searches take over, **Add from pack** is no longer available on those monitors. Cask verifies the resolution of each imported file and waits for all selected monitors to attach to the same transfer. Each episode below your target then searches independently. For example, a 720p season can pick up one 1080p release while the remaining episodes stay at 720p. The shared torrent stays in place. If a fallback file disappears, use **Check files** and **Restore file** to recover it from the original pack while it is still available.

### Watch for loss without upgrading

Choose **Recover if missing** for a movie or episode to keep its current resolution, including 2160p. You can also choose **Watch eligible files for loss** for the batch. Review the selections, choose a torrent source and a writable Deluge client, then confirm **Start monitoring**. You can mix these watches with resolution upgrades. Only the upgrade selections search immediately.

Use a TMDB-tagged folder or first use **Match local titles** for an existing movie or series. Supported locations include a matched movie directly under the movies root, a movie in its own title-and-year folder, and numbered episodes in season folders. For a name such as `Film (2025) [Bluray-1080p][x264]-Group.mkv`, confirm the proposed `Film (2025)` name. Only a replacement uses the clean name. The watch leaves the current video and subtitles untouched. Unrecognized release suffixes still need review.

Keep the match and the original directories in place. Cask checks the movie identity saved at review or the series directory attached to the match. Even if the last episode is gone, Cask can verify the series against its saved folder. A missing directory, a changed match or a competing manager blocks automatic recovery. Use [file checks in Wanted](recovery.md#schedule-file-checks-and-deluge-recovery) to report losses or opt into automatic downloads.

### Upgrade by score at the current resolution

Choose **Better score at 1080p** (or the measured resolution) in **Library > Upgrade videos** or **Wanted > Upgrade file**. The same choice is available under **Bulk actions > Upgrade files**. Use a profile without a source order. This mode always keeps the verified resolution, including 2160p.

1. Under **Release scoring**, assign points for the improvements you want. For example, give WEB 20 points and Atmos 10, and set **Minimum upgrade gain** to 10.
2. Enter **Current release labels** from the original release, including the resolution, for example `1080p.HDTV`. Choose **Check current score**. Check the result for each video. Changing the labels or scoring rules requires a new check.
3. Set a positive **Target score** above the minimum release score and at least the minimum gain above the current score. With these weights and a target of 30, a 0-point HDTV file can upgrade to WEB, then to WEB with Atmos. Review and confirm replacement. The original stays protected from automatic backup removal.

Use this only when you know the release labels. Cask verifies the resolution and checks any recognized filename source. It cannot prove every label from the video. A new release must pass the profile filters, even if the original would fail them. Cask recalculates the score before saving and keeps the score with the original for rollback. The entered labels are not saved.

### Upgrade by source

For example, you can replace a 1080p HDTV recording with a 1080p WEB release while keeping the recording as a protected backup.

1. In **Library > Upgrade videos**, inspect the video and check **Use source groups for upgrades**. For a one-time import in **Wanted**, open **Upgrade file** or **Bulk actions > Upgrade files** and choose an indexer and client. Monitors with an existing search rule keep its order.
2. Under **Release filters and profiles**, choose a profile or open **Choose sources by resolution**. Put WEBDL-1080p and WEBRip-1080p together in group 1, then HDTV-1080p in group 2. Set the cutoff to group 1. Review the whole order. Putting a lower resolution first permits a reduction in resolution.
3. Confirm **HDTV** as the current source only if you know it came from HDTV. Cask measures the resolution and checks recognized filename labels and any recorded import group. It cannot measure the source. Conflicting labels block the choice. Leave uncertain files on **Skip**.
4. Confirm replacement. Cask only starts searches for files below the cutoff. A higher group can replace the original, even at the same resolution. Score-based replacements within a group become possible after Cask imports a release with a known score.

### One-time imports and packs

**Upgrade a one-time Deluge import.** In **Wanted**, choose **Upgrade file** or **Bulk actions > Upgrade files**. Choose a higher resolution, improve the score at the current resolution or use the source order above. Select an indexer and compatible writable client under **Search settings for one-time imports**. Review release filters before confirming. In a mixed batch, these settings apply only to the one-time imports. Other monitors keep their own source, client and release settings.

A read-only Deluge queue cannot receive new downloads. You can choose a different writable client for upgrades without granting the original queue write access. For recovery while searching, **Restore file** requires the same verified original client connection and download. If you change clients, keep the original torrent available for manual recovery. After a successful upgrade, the previous version is protected in **Versions**.

**Upgrade episodes from a pack manually.** After import, choose **Upgrade file** for an episode in Wanted or review several local upgrades together. Cask waits until all monitors in the pack have attached to the same transfer. Review the file and upgrade target before granting permission to replace it. Each approved episode starts its own search. The client keeps the original pack for seeding, and other episodes keep their existing monitors.

## Keep filenames and linked folders

**Keep an existing filename.** With the default naming settings, Cask can recognize other filenames it can reproduce exactly, such as `Film (2023).mkv` inside `Film (2023) {tmdb-12}` or `Show - S01E03-E04.mkv` in the correct season folder. Movies need the exact title and year or TMDB ID. Series need the exact title and episode number or range. Any year, ID or edition label must match. Review the filename and detected template before approving. Cask saves the template on that monitor only. A custom template you already set must match exactly.

**Upgrade files with release tags.** With default naming, Library and Wanted can inspect names such as `Film (2025) [WEBDL-720p][x264]-Group.mkv` or `Show - S01E03.720p.WEB-DL.x264-Group.mkv` in matched folders. Cask checks that the resolution label agrees with the video stream and that the remaining name still identifies the exact movie or episodes. Recognized audio and video tags include DTS-HD MA, DD+, TrueHD, FLAC, Opus, Dolby Vision, DoVi and HDR10+. Check the proposed filename before granting control. New upgrades use that name without the old quality, codec or group. Changing the extension still requires a separate approval or an enabled extension policy.

The original video stays in Versions. Switching back restores the video under the new name. External subtitles keep their original filenames and may need to be matched again. Unrecognized suffixes, conflicting editions and duplicate videos require manual review.

**Upgrade an episode in a linked folder.** For an existing series organized as `TV/Show (2024)/Season 01/Show - S01E03.mkv` (or `tv` on shared storage), first match the series in **Library → Match local titles**. Use the exact title and year. Open **Wanted → Upgrade file** and review the filename before granting replacement rights. The match alone grants no permission. Cask checks the link and every affected episode again before submitting or replacing a file. Removing the link, duplicate local series or overlapping episode files can block upgrades and version switches. Resolve the conflict and review the match before retrying.

**Upgrade a linked movie.** For a single file like `Movies/Film (2023)/Film (2023).mkv` (or `movies` on shared storage), match the movie in **Library → Match local titles**. Review the filename in **Wanted → Upgrade file** and grant replacement rights separately. Before each upgrade or version switch, Catalog checks for conflicts and records the identities of the current and incoming files. Either file can remain active after a restart. Removing the match blocks further exchanges. If a completed upgrade disappears, use **Wanted → Check files** and review **Restore file**. Cask requires the original download, the same folder and a saved match for the missing file. Older upgrades without a recorded folder identity require manual recovery. For a linked folder with multiple cuts, select the exact **Movie edition** when creating its monitor. Cask checks the other cuts before upgrading or restoring one. A missing or changed cut suspends the group match until recovery or a new review.

**Upgrade a movie directly under the movies root.** Match a file such as `Movies/Film (2023).mkv` or `movies/Film (2023).mkv` in Library. Choose **Upgrade file** on its monitor and confirm the review says the movie will stay directly in the movies root. Cask keeps the same filename stem during upgrade, restore and rollback. Use one video per title and year. A second file with the same name and another extension or a conflicting title folder can block review.

For SD files, Cask recognizes common 480-line and 576-line frame sizes. A stream flagged as interlaced requires review. Cask keeps cropped 1280-wide HD releases in the 720p group. A verified 480p or 576p file can target 720p, 1080p or 2160p. Neither SD format automatically replaces the other.

Select a higher target resolution and explicitly grant Cask control of that file. This replaces the monitor’s resolution order with the selected target and the detected baseline, keeping the other release filters. For a 720p movie or episode, choose **2160p, accept 1080p while waiting** to allow an intermediate upgrade. Cask can still go straight to 2160p. Choosing plain **2160p** skips 1080p. The search stops on reaching the target. A changed original, manager conflict or mismatched replacement resolution stops the upgrade. This workflow does not take over a Sonarr or Radarr record.

## Upgrade several files and manage backups

**Keep searching for a better release.** With positive points configured under **Release scoring**, you can set a **Target score** when starting upgrades. In Library the score applies to all selected movies. In Wanted each file can have its own target. Leave it blank to stop at the selected resolution or group cutoff. For example, with 20 points for **Proper / repack** and a target of 20, Cask can import a regular 2160p release first and then upgrade to a 2160p repack. The score comes from release labels. It does not measure the picture or sound. Cask requires the configured minimum gain for a same-resolution upgrade and only replaces an existing original for points alone when you explicitly select **Better score** and review its labels. A target that no release can satisfy keeps the monitor searching.

Before you grant control, expand the track counts to see embedded audio and subtitles, reported languages, codecs, channels and default, forced and commentary markers. Cask blocks a replacement with no recognized audio track other than commentary if the original contained audio. This checks stream metadata only. It cannot confirm the actual dialogue, preserve every language, or guarantee subtitle coverage.

**Upgrade several videos.** Choose **Wanted → Bulk actions → Upgrade files** and select up to 12 eligible monitors. Cask inspects each video and checks for manager conflicts. Each selection starts on **Skip**. Choose the resolutions individually or use the batch controls, then explicitly authorize replacement. Cask checks the files and monitors again before enrolling the group. A changed selection stops the whole update. Once enrolled, searches and downloads run independently for each monitor.

This requires individual movie or episode monitors with imports enabled and one verified file per monitor in a standard TMDB folder or verified linked location. A combined episode range counts as one video. Season packs, files already at 2160p and filenames outside the supported templates cannot be enrolled this way. Matching a title in Library never grants permission to replace it.

**Switch versions.** When an upgrade has created a backup, choose **Versions** on the monitor. Select a verified previous file and confirm. The current file becomes a backup, the selected file becomes active and the monitor pauses so it cannot immediately download another upgrade. Review the result before resuming. Each monitor tracks up to 20 backups. At that limit Cask stops new upgrades and compatible copies. You can still switch versions. Removing a monitor loses its history and leaves the files on disk.

**Managing backup space** · In Versions, select a backup and choose **Move to Trash**. This marks the record and keeps the file in place. Reopen Versions to restore it or separately confirm **Delete permanently**. Cask checks the active file, the fingerprinted backup and another verified backup outside Trash. Keep an independent copy of anything irreplaceable. A backup may be your original adopted file. Hardlinked downloads can still occupy the same space after removal.

**Exclude a backup.** In **Versions**, choose a verified backup and select **Pin backup**. The pin blocks Trash and automatic removal, including after a restart. It stays with the version when switching. Pinned backups count toward the limit, so a different eligible version may be removed after an upgrade. **Unpin backup** leaves the file in place and keeps any original protections. No playback activity influences retention.

**Optional backup retention.** After the first upgrade, open **Wanted** and choose **Versions** on a Cask-managed movie or episode. Choose **Backup retention**, select how many previous versions to keep (1 to 19), confirm permanent deletion and choose **Save retention**. Manual cleanup is the default. The limit must cover all existing backups. Saving leaves all files in place. Select **Manual cleanup** and confirm to turn the policy off.

When a successful upgrade takes the count one above the limit, Cask rechecks ownership and file identities before permanently removing the oldest eligible backup. It keeps the active video and at least one other verified version. This affects only the library backup, leaving the download alone. The adopted original and older backups whose origin is unknown count toward the limit and are protected from automatic cleanup. For example, with a limit of one and a 720p original, upgrading through 1080p to 2160p removes the 1080p library backup and keeps 720p available for rollback. Trash, compatible copies and unverifiable files prevent automatic removal. If the limit is exceeded, review **Versions**. Cask does not automatically catch up on missed deletions.

If removal is interrupted, check storage and reopen Versions. Only a new confirmation can finish the removal. Cask never empties Trash on startup. After freeing a slot, resume a blocked monitor. Backups already outside the panel from older installations remain on disk.

## File extensions and storage requirements

**Changing the extension of an upgrade.** By default, if an otherwise eligible movie or episode upgrade changes between MKV, MP4, M4V or WebM, Cask keeps the original in place and pauses the import. In **Wanted**, choose **Review extension change** and confirm that download. Cask checks the file again and keeps the original filename stem. A different download needs a new review. Switching back in **Versions** restores the earlier extension.

For unattended upgrades, select **Allow verified upgrades to change the file extension** when setting up automatic upgrades. This also applies to future additions from that subscription. In **Wanted**, choose **Allow automatic extension changes** or **Require extension review** on an idle upgrade monitor to change that title or episode alone. Cask checks the existing file, resolution, audio, destination and library ownership before replacing a copy or hardlink. The previous video stays in **Versions**. An extension change during missing-file recovery still requires separate approval.

The Linux filesystem must support moves that refuse to replace existing files. Cask records both file identities, publishes the new filename, then moves the previous video to a hidden backup. A scanner can briefly see both names. After interruption Cask recognizes a completed change or attempts to put the incoming file back under its hidden name. Check both names and hidden backups before retrying an interrupted import. External player libraries and sidecar metadata may need a refresh.

**Storage and recovery.** The Linux container requires atomic file exchange on the library filesystem. Each successful change leaves a hidden `.cask-<id>.previous` beside the new file. These backups have no automatic expiry and can consume disk space. For older backups outside the Versions panel, stop monitoring, move the current video aside, then rename the chosen backup to the original video filename. Never edit hardlinked video contents in place. A changed or missing original, a manager conflict or an unsupported swap stops automatic replacement. Check **Wanted** before retrying.
