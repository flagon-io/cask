# Storage budgets and library cleanup

Open **Settings → Automation → Check storage** as an administrator after configuring imports. Storage budgets control future work. Cleanup is a separate opt-in policy that can permanently remove files. Both are disabled by default.

## Choose storage on the host

**Desktop with a spare drive.** Create dedicated folders on the spare drive for downloads and the library. For example, set `CASK_LIBRARY_PATH=D:/Cask/Media` and `CASK_DOWNLOAD_PATH=D:/Cask/Downloads` in the private .env file for standard Compose. Set `CASK_DOWNLOAD_ROOT` to the completed directory as reported by the client, and point the client at the same physical download folder. Recreate the container. Keep configuration on reliable persistent storage. Changing a mount does not migrate existing files. The browser cannot discover or select an unmounted host disk.

**Unraid.** Choose the host paths in the [Unraid template](unraid.md). A share may expose pooled capacity, a cache volume, or a different device from the final destination. Check the capacity that Cask reports before applying a limit. Set allocation, minimum free space and disk exclusions on the host. Cask has no per-disk control behind a pooled mount.

## Set a budget

- Set **Maximum drive usage (%)** to 50 to keep at least half the reported capacity free for other uses. With a 1,000 GiB disk and 300 GiB already occupied, the remaining budget is at most 200 GiB.
- **Maximum used space (GiB)** sets an absolute ceiling on usage. **Free space reserve (GiB)** keeps room for other work even when disk capacity changes. The strictest limit applies. Zero disables an individual limit.
- These are per-filesystem thresholds. Other applications, filesystem reservations and existing data count toward the limit. The storage check reports a snapshot before pending jobs. Copies on one filesystem need room for the download and library file. Shared hardlinks count once at dispatch.
- Cask checks known release sizes before dispatch and checks capacity during managed imports. Missing required capacity information blocks new work. Existing transfers and independent external clients can still consume disk space. Set client limits or host quotas where you need a hard guarantee. No budget authorizes removal.

## Review active imports

Expand **Library cleanup** and choose movies, episodes or both. For example, set 80% usage, three files per batch and a minimum age of 30 days. **Preview cleanup** shows the oldest qualifying files first, with reasons for exclusions. Age runs from the last import job change. The optional viewing rule adds a separate condition.

Use **Keep movie** or **Keep series** to protect that provider identity across editions or seasons. Use **Find member** to search by name and check the account ID before selecting **Protect**. You can also enter an exact Cask account ID. **Always keep** protects all their requested titles, including a title requested by someone else. Clear it to give that requester a different minimum age. Rules are stored against the account ID so a name change preserves protection. Save protection rules even when cleanup is disabled.

### Require viewing before removal

Check **Require requester to finish watching** and choose **Days since last saved viewing**. With seven days selected, the original requester must have completed this exact file in Cask since import and every saved household position for it must be complete and at least seven days old. A paused rewatch protects the file. The existing minimum age, requester protections, capacity threshold, batch size and review period still apply.

Catalog checks saved progress during preview, scheduling and again immediately before removal. Missing requester history, an unknown file generation or an unavailable check blocks eligibility. Completion is based on a player progress report. It cannot prove someone watched every minute. Saved [transfer progress](torrent.md) follows the exact import. A finish recorded before publication alone does not qualify the file for cleanup. Private sessions and external players leave no record and cannot reset the timer. Use **Keep** to protect those titles. Zero or an absent `watch_days` keeps existing policies unchanged.

### Automatic removal

Automatic removal requires enabling the checkbox, previewing the policy, acknowledging permanent deletion and saving. A worker checks disk usage every 15 minutes. At or above the threshold it schedules at most the configured number of files for a **24-hour review period**. The files stay playable during that time. Reopen cleanup to see deadlines. Save a changed policy or disable it to cancel the batch. If pressure clears, the batch is cancelled. Each subsequent batch gets its own 24 hours.

Only a verified, single-link video imported by Cask for an approved request can qualify. The worker checks the exact recorded file, settings revision, current filesystem pressure and fresh manager availability before each removal. An offline manager, ownership change or changed file blocks that removal. The worker excludes unassigned files, hardlinks, linked folders, adopted files, split movies, season packs, upgrades and version history. Use [backup retention](upgrades.md) for old versions.

After the review window, removal is permanent. There is no post-removal undo. Cask never removes the source download, parent directory, sidecars or upstream records. Maintain separate backups. An interrupted removal stops further cleanup. Inspect the affected library and any hidden `.cask-*.retiring` file before disabling and reviewing the policy again.
