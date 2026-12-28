# Unraid storage for Cask

For new installations that seed torrents, use the [shared storage template](../deploy/unraid/cask-shared.xml). It follows the [TRaSH Unraid guide](https://trash-guides.info/File-and-Folder-Structure/How-to-set-up/Unraid/) and [hardlink guidance](https://trash-guides.info/File-and-Folder-Structure/Hardlinks-and-Instant-Moves/). Use a single share for downloads and media. Keep application state on a separate appdata mount.
See [persistence, backup and recovery](storage.md) before replacing a container or moving appdata.


## Prepare the share

1. Create a `data` user share. Enable hardlink support under **Settings → Global Share Settings** if your Unraid release exposes that switch.
2. Create `torrents/movies`, `torrents/tv`, `media/movies` and `media/tv` under that share. Paths are case-sensitive. Keep `usenet/incomplete` and `usenet/complete` separate for SABnzbd or NZBGet. Mount the host folder `/mnt/user/data/usenet` at `/data/usenet` in the Usenet client, with separate incomplete and complete folders. Cask reads only the completed folder for Usenet imports.
3. Give Cask and the downloader compatible user and group permissions. The templates use UID 99, GID 100 and umask 002. Verify these against your installation. The importer needs directory traversal, read access to completed downloads and write access under `media`. Linux can also require ownership of the source file or read/write access to it for a hardlink. A link retains the original file permissions.
4. If your share uses a cache pool, plan enough free space for active seeds. Mover can skip open files. Pause seeding in your client before moving those files, then resume and check the client. Cask never pauses the client or runs Mover.

## Container paths

| Container | Host path | Container path | Access |
| --- | --- | --- | --- |
| Cask | `/mnt/user/appdata/cask` | `/config` | Read/write |
| Cask | `/mnt/user/data` | `/data` | Read/write |
| Deluge, qBittorrent or Transmission | `/mnt/user/data/torrents` | `/data/torrents` | Read/write |
| Plex, Jellyfin or Emby | `/mnt/user/data/media` | `/data/media` | Read-only |

The shared template sets `CASK_SHARED_DATA_DIR=/data` and uses `/data/torrents` as the default client path. Give Cask one data mount. Separate Docker mounts for the download and library folders can prevent hardlinks even on the same disk. Configure the downloader’s default save directory under its torrents mount. A shared user-defined Docker network lets Cask reach a client by its container name.

For an existing Deluge container that reports `/downloads` for the same host directory, use **Settings → Sources & clients → Edit → Download folders**. Enter `/downloads` as **Client folder** and leave **Cask subfolder** empty. If that client sees only `/mnt/user/data/torrents/deluge`, use `deluge` as the subfolder. The mapping translates paths within the existing mount. It cannot mount files or enable imports. Configure mappings before saving automation rules. A connection change invalidates prior selections and completion checks.

### Route new movie and TV downloads

In **Download folders**, select **Use Unraid folders** to fill in `/data/torrents`, `movies` and `tv`. If you already entered the client folder, **Use movies and tv subfolders** keeps it. The two subfolders are optional and relative to that client folder. Leave either blank to keep the client’s own policy for that media type. The Cask subfolder is only for translating the client path into the mounted storage.

Check the two previews before saving. Each shows the path reported by the client, followed by its location relative to Cask’s downloads mount. Nested names such as `finished/TV Shows` are valid. Omit the trailing slash. Cask checks path syntax before saving. The preview cannot verify that the client and Cask actually see the same files.

| Setting | Standard Unraid | Existing Deluge container |
| --- | --- | --- |
| Client folder | `/data/torrents` | `/downloads` |
| Cask subfolder | empty | `deluge` |
| Movie subfolder | `movies` | `movies` |
| TV subfolder | `tv` | `series` |
| TV file seen by client | `/data/torrents/tv/Show.S01E01.mkv` | `/downloads/series/Show.S01E01.mkv` |
| TV file seen by Cask | `/data/torrents/tv/Show.S01E01.mkv` | `/data/torrents/deluge/series/Show.S01E01.mkv` |

Deluge keeps its incomplete directory when **Move completed** is on. Cask sets the final location for that transfer. If the setting cannot be read, Cask blocks the submission. With the option off, Cask sets the download location directly. Transmission and qBittorrent receive an explicit save path for each routed transfer, overriding automatic folder selection for that transfer. This feature sets folders only. It leaves existing downloads, global settings, labels and categories alone.

## Compose

Set `CASK_DATA_PATH=/mnt/user/data` in `.env` and prepare the directories above. With a current Compose plugin that supports [volume overrides](https://docs.docker.com/reference/compose-file/merge/), run one of these commands.

```sh
# Combined container
docker compose -f compose.yml -f compose.shared.yml up -d --build

# Split services
docker compose -f compose.split.yml -f compose.split-shared.yml up -d --build
```

Use the same files for upgrades and shutdown. To keep using `docker compose up -d --build` on Unraid, put `COMPOSE_FILE=compose.yml:compose.shared.yml` in the local `.env`. The image-only install can pair `compose.image.yml` with `compose.shared.yml`.

## Verify a test import

Import a small authorized torrent with **Keep original quality**. Check for the hardlink confirmation. Run `stat -c '%d:%i %h %n'` with the two quoted filenames inside the container. The device and inode should match, with at least two links. Confirm playback and seeding. Library names start with `media/movies` and `media/tv`.

Both names reference the same bytes. Removing one name keeps the other. In-place edits through either name affect both and can invalidate a seed. Keep media tools read-only where practical. Transcoding always writes an independent file. When hardlinking fails, Cask reports an import failure and leaves the download in place. Check mounts, permissions and filesystem support before retrying. Cask never silently allocates a full duplicate or overwrites an existing library file.

## Existing installations

The [original template](../deploy/unraid/cask.xml) and default Compose configuration retain independent copies and isolated mounts. Switching to shared storage gives Cask write access to the data share and changes which library it scans. Finish pending transfers, back up configuration, and verify that existing media is visible under `data/media` before switching. Cask does not migrate files or consolidate existing duplicates. Keep your previous mount settings available for rollback.
