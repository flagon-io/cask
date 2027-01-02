# Troubleshoot downloads and imports

[Quick start](../README.md#quick-start) · [Storage and recovery](storage.md) · [Upgrades](upgrades.md)

- [System health](#system-health)
- [Recover a failed download](#recover-a-failed-download)
- [Check mounts and free space](#check-mounts-and-free-space)
- [Recover failed imports and packs](#recover-failed-imports-and-packs)
- [Repair monitored files and folders](#repair-monitored-files-and-folders)
- [Restore or replace missing videos](#restore-or-replace-missing-videos)
- [Schedule file checks and Deluge recovery](#schedule-file-checks-and-deluge-recovery)

## System health

Open **Settings → System health** as an administrator. Review unavailable library sources, inventory snapshots older than 24 hours, disconnected download clients, failed transfers, recorded source errors, Wanted issues, conversion failures and retained notification failures. Select a row to open the corresponding controls. If monitors need attention, the Wanted row opens that filter.

**Refresh** reads the services again. Source checks show recorded results and do not issue test searches. A service that cannot respond appears separately so you can still inspect the others. **Check storage** runs the existing temporary file checks on demand and reports available space. Manage the storage reserve in **Automation**.

An incomplete library scan can still show readable files. Cask reports the source as unavailable until the scan completes. A failed refresh may show the last scan while the service is running. Playback verifies the selected file before serving it. Check the library mount, folder permissions and paths deeper than eight levels. If requests are paused, see [Discovery recovery](storage.md#discovery-startup-and-recovery).

### Reverse proxy and sign-in

For direct connections leave `CASK_TRUSTED_PROXIES` empty. When using a controlled reverse proxy, list its exact network addresses as comma-separated CIDRs, for example `192.0.2.10/32,2001:db8::10/128`. Configure each listed proxy to overwrite the client header or append the observed peer to `X-Forwarded-For`. Restrict the gateway port to your proxy. Avoid trusting a shared network where other machines can reach the gateway. Restart the gateway after changing this setting.

Better Auth applies its client limits to the first untrusted address walking back from the gateway. Each web process also allows up to 12 email sign-in attempts per account per minute across addresses. Web forms accept up to 64 KiB and have a ten-second read deadline. Public API operations have their own limits.

## Recover a failed download

Open **Wanted → Job history** as an administrator to trace a movie or episode across searches, transfers and imports. Search by title, episode code, release or error. **Failures and interruptions only** includes client outages, stalled transfers, blocked jobs and failed imports, even when the original download later succeeded. Repeated polls during one outage produce a single entry. Removing a monitor leaves its recent history intact.

Cask records changes from this version onward. Discovery keeps up to 2,048 changes across the installation, dropping older entries sooner if its state file approaches the size limit. Release skips are stored separately, so an expired history entry never makes a skipped release eligible again.

For a movie, episode or series subscription with imports enabled, optionally select **Try up to two other releases**. A confirmed client failure skips that release and starts a new ranked search after a short delay. Two exclusions exhaust the automatic budget. This leaves the original transfer in your client. Search, submission and import still check the library and your saved settings.

In **Wanted**, **Retry** checks the original transfer. **Skip release** asks for confirmation before excluding it and looking for an alternative. Cask remembers up to 20 skips for the same TMDB movie or exact season and episode range. Across indexers it compares the torrent info hash or the normalized Usenet release name. For new monitored downloads, Acquisition also compares the complete set of Usenet article IDs before sending a renamed NZB. Reordering files or changing the subject does not bypass a skip. It remembers up to four alternate names per skipped NZB so the search can move on. Another matching name beyond that limit stops for review. **Allow again** lifts the exclusion for the original and its aliases.

This extra check depends on the original confirmed submission remaining among the last 512 receipts. Older receipts, evicted submissions and NZBs with a different article set have only the name check. Season packs and individual episodes have separate searches.

**Blocklist → Skipped releases** lets administrators review skips from active and removed monitors. Use **Allow again** while searching, paused, blocked or after removing a monitor. This preserves the automatic replacement limit and starts no download. If you remove tracking, Cask keeps skip history for the most recent 512 removed monitors with skips or used retries. Recreating one restores its exclusions and used retries with the newly selected automation settings. Manual movie selection, previews and automatic searches also check retained skips. Older exclusions may lack release details. Monitors removed before this update have no recoverable history.

When a confirmed transfer disappears or the client stops responding, Cask keeps its original ID across restarts and retries the status check with increasing delays up to about an hour. After five consecutive unavailable checks, look in **Wanted → Needs attention**. Choose **Check transfer** to poll sooner. A missing response resets the stall timer and never triggers another submission. Exclude active Cask jobs and their source folders from external cleanup rules. Cask cannot prevent a different application from removing them. A changed client binding still requires administrator review.

By default, after two hours of unchanged active download progress a monitor appears under **Needs attention**. Check available space and client errors before skipping. Ambiguous submissions and import errors require manual review.

For NZBGet and SABnzbd the timer needs an active download, confirmation that the queue is running and a valid remaining size. Fetching, unpacking, a missing queue status or a rounded percentage alone cannot trigger a replacement.

**Recover a stalled download.** In **Wanted**, choose **Set stall recovery** on an actively downloading individual movie or episode, then **Allow one automatic skip**. After two hours of unchanged active progress following approval, Cask skips this release and searches for an alternative. Progress, pauses, missing samples and outages reset the timer. The original stays in the client and may still finish. Budget for both downloads.

**Cancel automatic skip** withdraws permission before the skip. The setting survives restarts and expires when the transfer leaves the waiting state. The next download needs its own approval. Automatic skips share the two-alternative limit with confirmed download failures. Missing-file recovery is excluded.

**Recover a stalled season pack.** In **Wanted**, select **Set pack stall recovery** on a downloading episode. Review the waiting episodes and any existing files, then choose **Allow one pack replacement**. The action appears once Cask can verify the shared download and read active progress for every waiting episode. No individual episode can skip the pack on its own.

Cask starts new timers after approval. All waiting episodes must show the same unchanged progress for two hours, with no observation gap over three minutes. Cask then checks release dates, the download client and the library again. If a file has appeared, Cask keeps it. If all episodes are now available, no replacement is needed. Otherwise one new search covers only the remaining gaps. A replacement can download another full pack while the original is still running. Both may finish.

Choose **Cancel pack recovery** on any waiting episode to withdraw permission for the whole pack. Permission survives restarts and applies only to the reviewed transfer. A new pack requires separate approval for stalls. The two-alternative budget includes both stalls and confirmed download failures. Enabling stall recovery leaves the separate failure retry setting unchanged.

When explicitly selecting a season pack with imports enabled, you can opt into **Try up to two other packs**. Every selected episode must have a confirmed client failure on the same transfer. Cask rechecks the season, library, client and monitor settings before scheduling one shared search. Each alternative can download a full season. The two-retry limit survives restarts. If any episode succeeded, review the pack in **Wanted**. **Replace pack** and **Search separately** turn off automatic retries for the new searches.

## Check mounts and free space

**Check your mounts.** In **Settings → Automation**, select **Check storage**. Cask uses temporary files to verify library writes and atomic swaps. Shared mode also tries a hardlink from downloads. Copy mode leaves downloads read-only. This checks the configured folders, not the identity of the underlying disk. If a shared folder disappears, monitored imports wait five minutes before checking again.

Before sending an upgrade for an installed file to a download client, Cask tests an atomic swap with temporary files in that title's actual folder. A failed swap, failed cleanup or changed original blocks submission. Check the mount and original before retrying. Initial imports can still run on mounts without atomic swaps.

**Hardlink permission denied** can occur even when the storage check passes. The check links a file Cask created. A download client may have written the actual video under another user. Check the completed file's ownership, the client and Cask user/group settings, and the library folder permissions. After correcting access, use **Retry** on the failed import to reuse the transfer.

**Keep free space available.** In **Settings → Automation → Storage**, set a reserve in GiB for each mounted filesystem. Zero (the default) disables it. Before submitting automatic downloads with library imports enabled, Cask budgets the full reported size of each pending transfer once, including season packs. Copies on the same filesystem need room for both files. Shared hardlinks need one. Cask also checks space at import time, including manual copies and transcodes.

If space runs low, **Wanted → Needs attention** shows held monitors. Cask checks again in about five minutes or you can select **Check space** for one monitor or a group under **Bulk actions**. Accepted transfers keep their original client identity. No second download is submitted. Check that both mounts are readable if capacity is unknown. The estimate covers the mounted folders, excludes manual download submissions and cannot reserve blocks against other writers. Allow extra headroom for client scratch files, Usenet extraction and Unraid pool limits.

## Recover failed imports and packs

**Recover one episode from a failed pack import.** In **Wanted → Failed imports**, use **Search separately** to detach an episode and confirm a new individual search under its existing quality rule. This can start a new download. Other episodes and the original client transfer stay in place. The option requires a confirmed transfer shared by all remaining pack monitors. Use **Retry** instead to recheck the original pack.

**Replace a failed season pack.** Wait for all imports from the confirmed pack to finish. Choose **Replace pack** on a failed episode in **Wanted**. Review the failed and preserved episode numbers, then choose **Search for another pack**. Cask checks the saved connections, air dates and library again. A changed selection or an episode that is already available stops the whole change. If the check passes, all failed episodes share a new search using the same rule. This can download another full season. Cask imports only the missing episodes, keeps existing files and leaves the original client transfer alone.

The original pack appears in **Blocklist → Skipped releases**. The skip follows the season across indexers and restarts. It does not affect individual episode searches. Use **Allow again** to make a pack eligible in future searches. Cask retains up to 20 skipped packs per season and 512 seasons with pack skips. At either limit, review the Blocklist before replacing another pack. Older jobs without a verifiable release identity cannot use this action.

If **Wanted** hides **Remove** because a monitor holds the only record of a pack submission, wait for the remaining episodes to join the transfer. To stop tracking the whole pack, remove the other monitors first. This keeps a paused or pending episode from submitting the same pack again. If the client response was uncertain, check the client before starting a new search.

**Recover failed imports.** In **Wanted**, filter by **Failed imports** after fixing the underlying problem. Choose **Bulk actions → Retry imports**, select up to 100 monitors and review their failure messages. Cask rechecks the original transfers, including shared season packs, without starting new downloads. A stale or ineligible selection cancels the entire batch. Each accepted import reports its own outcome. Separate filters show stalled downloads, failed transfer checks and low space.

**Bulk actions.** In **Wanted**, filter the list, open **Bulk actions** and choose an action. You can pause or resume monitoring, advance eligible searches, check transfers that lost contact with a client or restore missing imports. **Select page** picks only eligible rows. Move between pages to select up to 100 monitors, then review the exact titles and episode numbers. Changing filters clears the selection. If a selected monitor changes before confirmation, Cask rejects the entire update. Once queued, transfers and restores complete independently. Pausing a monitor leaves active downloads and files in place.

**Change connections.** Under **Wanted → Bulk actions → Change connections**, select up to 100 individual searches and review the current indexer and download client for each. Choose both replacements. Cask lists compatible clients, flags unavailable connections and shows how many rows will change. It checks the pair again before saving. If any selected revision is stale, the whole batch stays unchanged.

Active monitors recheck their release date and library before searching. Paused and blocked titles still require **Resume** or **Retry**. Quality settings, import permissions and skipped releases stay in place. Transfers, grouped season searches and upgrade monitors are excluded. Use **Wanted → Following → Connections** separately to change where a season or series looks for newly added episodes. Existing episode monitors keep their own settings.

## Repair monitored files and folders

**Checking monitored files.** In **Wanted**, use **Check files** to inspect completed imports and videos managed for upgrades. This includes adopted, switched and recovered videos while paused, watching for upgrades, blocked or waiting for review after a failed upgrade import. Checks skip active transfers, restores and version changes. A paused video with a problem appears under both **Paused** and **Needs attention**. Checking it leaves monitoring paused. Cask compares the file’s device, inode, size and modification time with the active file record. New records also include a fingerprint of up to 12 KiB from the beginning, middle and end of the file. This catches some replacements even if the filesystem reuses the same identity and timestamp. Changes outside the sampled areas can go undetected. Existing records without a fingerprint still use filesystem metadata. Older imports without a record are counted separately. Review missing, changed and inaccessible files under **Needs attention**.

**Restore a missing fallback while watching for upgrades.** Run **Check files** in Wanted. If the original download is still available, choose **Restore file** and confirm. After a successful restore the monitor continues looking for a better version. This works for new fallback imports that recorded their original transfer. Older records without that reference cannot be matched to a download automatically. A changed file must be reviewed manually.

For a missing file, **Restore file** checks the original transfer with the configured client and verifies the source before copying or hardlinking it again. It requires the original download and an accessible destination folder on the original filesystem. It never submits a new download or overwrites an existing file. If the folder or mount is unavailable, reconnect it and check again. The check excludes external libraries and request-only jobs.

**Repair a monitored folder.** If the storage mount is healthy but a Cask movie or season directory is gone, run **Check files → Review folder**. Confirm the number of affected monitors. Cask can recreate a title directory and its selected season, recreate a single missing folder or accept an empty replacement at the recorded location. It checks every affected movie or episode with connected libraries and managers. It leaves other seasons, transfers and backup records alone. Use **Restore file** or **Find replacement** separately afterward. Repair requires an existing movie or TV root on the recorded device and fingerprinted imports. Linked or adopted folders need manual review.

**Recover a requested movie** · In **Requests**, administrators can choose **Check movie file** on an approved movie imported with this version of Cask. The dialog checks the library video and its original download. If the video is missing and the original folder and source still match, **Restore movie** queues the original transfer for another import. No new download starts. For converted MKVs, Cask repeats the recorded conversion mode, filename template, embedded subtitle choice and size cap. The current encoder, queue pause and storage reserve apply. A rebuilt file can differ from the first encode.

If the movie’s title folder is gone, verify that your storage is mounted, then choose **Recreate movie folder** in the file check. If an empty directory has taken its place, **Use empty folder** approves that directory. Cask checks the movie library and connected managers first. This step only prepares the recorded location. It never creates a missing library root, moves a video or starts a transfer. Choose the recovery action separately after reviewing the updated file check.

If both files are missing, **Find replacement** opens the release picker. Select a resolution, client and release, then choose **Download replacement** to authorize a new transfer and automatic import with the saved settings. Cask checks that the original folder is still vacant at the recorded filename, rechecks connected libraries and managers, and verifies the downloaded resolution and main audio before publishing. If a copy or hardlink changes the extension, Cask pauses before publishing. Open **Check movie file** to compare the old and new extensions. Approve that file once or choose another release. A different file requires fresh approval. If the replacement import fails, **Retry import** checks the same transfer again. Choosing a different release leaves any previous transfers in the client.

Changed or occupied destinations, conflicting managers and missing originals prevent restoration. If you stop a conversion during restoration, check the movie again to retry. Earlier request imports without saved file identities cannot use this action.

## Restore or replace missing videos

**Recover from a backup** · If the download is gone, open **Versions** on an upgrade monitor. Select a verified backup, check its quality and format, and confirm **Recover video**. If the backup is in Trash, restore its record first. Cask moves the selected file to the vacant video path with its recorded extension, removes that entry from Versions and pauses monitoring. This consumes the backup without creating another copy. The original folder must still be accessible. Changed files, occupied paths, unverified backups and manager conflicts block recovery.

**Find a replacement** · If neither recovery option works, run **Check files** and choose **Find replacement → Confirm new search**. This explicitly authorizes a new download using the monitor’s existing source, client, quality rules and exclusions. Cask replaces the previous transfer reference on that monitor. Existing client jobs, files and recorded backups stay in place. Check the client first to avoid duplicates. You can also start this search after a failed restore or when the original transfer check reports the client is unavailable.

The video must have a fingerprint and an accessible folder. Cask checks for another video at that name, rechecks library and manager ownership and verifies the downloaded resolution and main audio. A different extension requires approval for that transfer. This works for individual copy and hardlink monitors. Converted imports are excluded. A linked movie needs its original reviewed recovery watch or a saved match from a prior exchange.

**Replace one missing episode from a pack** · Try **Restore file** first if the shared download still contains the episode. Otherwise choose **Replace episode separately** and confirm the new search. Cask checks that every tracked pack member has joined the same transfer. It detaches just the missing episode, keeps its reviewed episode numbering and individual blocklist, and turns off automatic pack retries for that episode. The other monitors and files stay in place. If this was the last monitor for that pack, Cask loses the reference used by **Add from pack**. The download remains in your client.

## Schedule file checks and Deluge recovery

**Check streams now** in Wanted inspects monitored imports and approved movie imports with recorded file identities. This includes split movies, even when automatic restoration is off. Ordinary **Check files** still checks file identities only. Neither manual action downloads, restores or converts videos.

For daily or weekly inspections, enable **Inspect video and audio streams** in **File check schedule**. This setting also includes approved movie imports and individual discs on existing schedules. Each run checks up to 1,000 verified files. Stream probes run for up to ten seconds on demand or two minutes on a schedule. Unchecked files go first, followed by the oldest results. If the report shows deferred files, run another check to continue. A manual check leaves the schedule unchanged.

Administrators can open **Import checks** on the movie in Requests or on a split movie in Wanted to see each file's health, stream inspection time, codec and track counts. Filter Wanted by **Stream warnings** for unreadable formats or files without a recognized main audio track. The check reads metadata. It cannot verify spoken dialogue or guarantee playback. For existing library videos and files added through **Library > Import files**, use [File history](library.md#inspect-video-and-audio-streams) to inspect the indexed files.

**Scheduled checks.** Use the calendar beside **Check files** to choose daily or weekly checks. The schedule uses UTC, with the last and next times displayed in your browser’s local time. The default is **Manual only**. Missed runs count as one check at startup. A manual scan leaves the next scheduled time unchanged. Open the last check to see totals or use **File missing**, **File changed** and **Inaccessible** in the status filter. By default, scheduled checks only report problems. Open **Check history** in the schedule dialog for the last 12 runs, including the trigger, duration, file totals and scheduled timeouts. A timeout preserves the last complete report and retries in about 30 minutes.

**Recover missing videos watched from Library** applies only to [files enrolled for recovery](upgrades.md#watch-for-loss-without-upgrading). These files have no original Cask download. Choose a limit of 1 to 20 new Deluge searches per scheduled check. The default is off. You can still run **Check files** and choose **Find replacement** for an individual missing file.

Cask keeps the reviewed resolution and release filters. It checks the original folder identity and skips changed files and inaccessible folders. A different extension requires approval. Check history shows how many searches started or were deferred. Remove a watch in Wanted before intentionally deleting its video. Disabling the schedule leaves searches already started in Wanted. After a successful import, the new download is recorded and the original torrent settings below govern future recovery.

**Restore missing videos from original torrents** is an optional setting in the daily or weekly schedule. It also brings approved movie requests into those checks. Enable it only if you want Cask to recreate deleted copies or hardlinks, including individual episodes from a season pack. Manual checks remain read-only.

**Split movies** with recorded disc identities count once per disc in file checks. **Wanted > Check files** reports missing, changed or inaccessible files without starting a repair. Scheduled torrent restoration handles one missing disc per set by default. Enable **Restore multiple missing discs in a split movie** to include larger gaps, or [choose discs manually](clients.md#restore-a-missing-movie-disc). Cask verifies the original downloads and surviving files before each repair. A missing or replaced folder, extra videos or a changed source stop restoration. Older sets remain untracked. Stream checks inspect the surviving verified discs independently. Split movies remain excluded from new replacement searches.

Cask queues a restore only for a missing, original-quality import in its recorded folder with a matching download. The worker checks the transfer, source fingerprint and connected libraries and managers again before importing. Restoring from a verified download never starts another transfer, overwrites a video or recreates a folder. This also works after a recovery watch has imported a replacement into a matched folder or directly into the movies root. Converted videos, adopted upgrades, other linked files, paused monitors and Usenet imports need review. Disabling the option stops new restores on subsequent checks. Check history shows how many restores were queued. Review the individual results in **Requests** and **Wanted**.

**Allow new Deluge downloads when both files are missing** is a separate permission under **Restore missing videos from original torrents**. It is off by default. Choose a limit of 1 to 20 new searches per scheduled check. A missing episode from a pack gets its own search. If the download still matches, Cask restores it without spending a search.

A fresh search requires a missing library video in its original folder, a missing download on accessible storage and confirmation that the original torrent is absent from the saved Deluge client. Cask checks again before submission. A disconnected client, changed connection, conflicting manager or returning file prevents automatic submission. Cask never removes torrents.

Eligible monitors use their existing source and quality rules. Requested movies require the same automatic movie rule that acquired them. Mixed torrent and Usenet rules, upgrade monitors, linked files outside this recovery workflow, converted files and manually selected movie releases need review. Cask checks the replacement resolution and audio before import. A changed extension requires approval.

**Check history** reports new searches and skipped files. Searches above the limit can start on later checks. Disabling the option prevents future checks from starting searches. Pause a monitor in **Wanted** or stop a movie search in **Requests** to interrupt a pending search.
