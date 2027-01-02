# Persistence and recovery

One persistent config directory is enough for a single Cask installation. Compose maps `./config` (or `CASK_CONFIG_PATH`) to `/config`. On Unraid map the Cask appdata folder to `/config`. Keep it on local storage with reliable file locking. Do not share a live SQLite database over SMB or NFS or run two copies against one config directory.

For drive selection, percentage limits and optional removal rules, see [storage budgets and library cleanup](retention.md).

## What survives a container replacement

| Under the config directory | Owner | Contents |
| --- | --- | --- |
| `auth.sqlite` and its sidecar files | Better Auth | Accounts, sessions, pending invitations and signing keys |
| `integrations/playback.sqlite` | Catalog | Per-viewer position, duration, completion and revision, [daily viewing totals](playback.md#server-viewing), [personal and household filters](library.md#save-a-collection) and shared imported captions for individual video files |
| `integrations/library-matches.json` | Catalog | Manual TMDB matches, review revisions and optional metadata for linked or tagged titles. Created on first save. Existing records load without a snapshot. Back up before downgrading as older versions can discard snapshots on write |
| `integrations/sources.json` | Catalog | Connections and credentials |
| `discovery/state.json` | Discovery | Requests, monitoring, approvals and import records |
| `acquisition/state.json` | Acquisition | Sources, clients and transfers |
| `notifications/state.json` | Notifications | Delivery configuration and state |

Keep the **whole directory**, including generated secrets. Split Compose mounts the same subdirectories into their owning services. The catalog rebuilds its in-memory index from your library and connected servers. The database holds no video. Back up media, the deployment settings, any externally supplied secrets and your download clients separately. A changed file path, size or modification time can give a video a new playback ID.

On first playback access after an update, Catalog adds the `imported_subtitles` table to the existing SQLite database. It leaves playback history intact. Embedded tracks and separate files on the media share stay in their original locations. Cask does not copy them into its database. Catalog adds a SQLite table named `subtitle_downloads` to record successful provider selections in the same transaction as the imported cues. It stores video, selection and track IDs. Removing an imported track deletes the stored copy for that video and its associated receipt. Imports for replaced or removed videos remain in the database and are hidden until the same file identity returns.

## Discovery startup and recovery

Before every image change, take the [complete stopped backup](#take-a-consistent-backup) below. Discovery accepts the original unversioned file and writes schema version 1 on the next change. It checks that the serialized data is readable before replacing the file. On the first write after a restart it preserves the validated startup file as `discovery/state.json.previous` and retains the preceding copy as `state.json.older`. Protect both like the active file. They can contain credentials.

If Discovery cannot read the file, recognizes a newer schema or finds invalid settings, it pauses requests and all Discovery workers. The gateway reports `services.discovery` as `degraded` at `/healthz`. The library and browser player remain available. Check the service log for the affected section, mount, permissions, available space and image version. Stop all services and preserve the current configuration before attempting repairs. Verify a matching complete backup in isolation. Reconcile pending jobs with the download clients before resuming. Cask never automatically replays an earlier copy. An older image may discard newer fields, so roll back the configuration with the image.

## Take a consistent backup

1. Let active imports finish. Stop Cask from the Unraid Docker tab or run `docker compose stop` from your deployment directory. Use the same Compose files you used to start it, including overrides. Stop every Cask service before copying.
2. Snapshot or copy the entire config directory with permissions intact. Keep an encrypted copy off the host. A live copy of a single SQLite file can miss committed writes, and it cannot capture a consistent point across the other services.
3. Start the same containers with `docker compose start` or the Unraid Docker tab. Record the image digest or commit alongside the backup.

For a restore drill, use an isolated host with outbound access blocked to avoid duplicate downloads or notifications. Restore a copy into an empty directory. Match the original UID/GID, secrets, base URL and mount layout. Start the same image version first. Verify sign-in, a known request and resume on a known video. If you see initial setup, stop and check the mount before creating another owner. For a real rollback, stop all services and restore the matching image and complete snapshot together. Retain the failed directory separately.

## Planning for PostgreSQL

**Cask has no PostgreSQL adapter or migration command yet.** Setting `DATABASE_URL` today has no effect. A managed service such as Neon could take on database operations and recovery, at the cost of an internet dependency and moving household information off the host. Self-hosted PostgreSQL would keep that traffic local. Neither replaces a media backup.

Before moving a deployment, require support for the specific service you want to move. Follow that version's migration instructions. The intended rollout is one service at a time.

1. Provision a dedicated PostgreSQL database or isolated schema per owner. Separate migration privileges from the runtime role. Require TLS with certificate verification for remote connections. Keep credentials in service secrets.
2. On Neon, use the dashboard's direct endpoint for migrations and backups. Consider the [pooled endpoint](https://neon.com/docs/connect/connection-pooling) for compatible runtime clients. Test cold starts, timeouts, connection limits and the provider's restore policy. For self-hosted PostgreSQL, test a restore to another machine.
3. Stop writes, back up the config directory and run a versioned import on a disposable copy first. Compare record counts, user identifiers, revisions and timestamps. Test session continuity, isolation between users and playback resume before enabling writes.
4. Keep the original snapshot available. If verification fails before writes resume, revert the service and its config together. After new writes, reconcile them before rollback to avoid losing activity. Keep backing up all state that remains local.
