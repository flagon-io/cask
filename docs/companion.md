# Run Cask alongside Plex and the *arr stack

Use this setup to evaluate Cask for your household without changing your media or handing over downloads. Keep the existing stack running. Start in a checkout of the version you want to try, with Docker Compose and a recent Node.js on the Docker host. Use a trusted machine. The browser address is local to that machine.

## Start with an empty library

```sh
docker compose -f compose.companion.yml up -d --build --wait
node tools/companion.mjs check
docker compose -f compose.companion.yml exec companion cat /config/setup-token
```

1. Keep the token private. Open [Cask on port 18081](http://127.0.0.1:18081). Use **Use email and password** to create the local owner. Skip optional providers to test the local library first. If the port is taken, set `CASK_COMPANION_PORT` before starting. The default base URL follows that port. Keep the browser origin consistent.
2. In **Settings → Guided setup**, verify that manager writes and client submissions are blocked. The companion has its own named configuration volume, no writable downloads, no shared appdata, and no host library by default. It ignores normal install paths, credentials and automation settings in your shell or .env. It can still contact network services. These locks do not disable other integrations such as notifications. Leave them disconnected.
3. Optionally add Plex, Radarr and Sonarr under **Settings → Media connections**, one at a time. Use addresses reachable from the container. Its localhost belongs to Cask. Use dedicated credentials with the least access available. Leave indexers, download clients, automation, ownership transfers and webhooks disconnected.
4. Check **System health** after each change. In **Library**, filter by source. Compare a known movie, a missing movie and a partially available series with their records in each manager. Investigate mismatches and unavailable sources before relying on counts. A Plex inventory entry alone does not let Cask stream the video.

## Verify shared playback

After mounting the sample below, connect Plex and open a title on both servers. Select an episode known to be missing from Plex and confirm local playback is still offered. If the container paths differ, [map the Plex root](playback.md#share-a-library-with-plex) with `CASK_PLEX_LIBRARY_ROOT` before starting the companion. The mapping changes how names are compared. It does not mount any folders. Use **System health** to check Plex reachability without sending external alerts.

## Try local playback without Plex

To expose media, set `CASK_COMPANION_LIBRARY` to an existing absolute media directory in your shell or a private .env. Start with a small representative sample using the [library layout](library.md). The optional file mounts that directory read-only at `/library`. Never select the host root, appdata, a download folder or an upstream database. The container user needs read and directory traversal access. Leave existing ownership and permissions intact.

```sh
docker compose -f compose.companion.yml -f compose.companion-library.yml up -d --build --wait
node tools/companion.mjs check
```

Confirm the check reports a read-only library. Open a local movie and an episode in **Library**, select **Watch in Cask**, try captions, seek, close the player and resume. Test your usual formats on every device you plan to use. See [playback](playback.md) for device limitations and member access. An owner can read all indexed videos. Keep playback access limited to trusted viewers. Cask stores viewing progress under its own configuration.

Repeat the same pair of Compose files whenever recreating this setup. Running just the first file with `up -d --wait` returns to an empty library. To stop the companion while retaining its data, run `docker compose -f compose.companion.yml down` without the volume removal flag. The check inspects Docker settings and container health. It cannot certify library permissions, codec support or upstream availability.

## Back up before changing versions

Close active sessions. Keep the configuration offline until copying finishes. Do not run other Docker maintenance against these volumes during the copy.

```sh
docker compose -f compose.companion.yml stop
node tools/companion.mjs backup
docker compose -f compose.companion.yml start
```

Record the printed backup volume name and the checkout commit together. The helper copies regular files and directories, including SQLite sidecars and secrets, into a new Docker volume. It checks file contents, names, modes and ownership on readback. This is a local snapshot with plaintext secrets. Protect Docker access and keep an encrypted off-host [backup](storage.md) of your state and deployment settings. Media, container images, connection targets and Compose files are outside this snapshot.

## Rehearse recovery

Use the original version first. Stop the original companion. Create a new project with a fresh volume and no published ports or external network. Replace `BACKUP_VOLUME` with the printed name. Use a unique project name for each attempt.

```sh
docker compose -f compose.companion.yml stop
docker compose -p cask-companion-restore -f compose.companion.yml -f tests/companion-isolation.yml create --build
node tools/companion.mjs restore cask-companion-restore BACKUP_VOLUME
docker compose -p cask-companion-restore -f compose.companion.yml -f tests/companion-isolation.yml up -d --no-build --wait
node tools/companion.mjs check cask-companion-restore
docker compose -p cask-companion-restore -f compose.companion.yml -f tests/companion-isolation.yml down
docker compose -f compose.companion.yml start
```

The isolated rehearsal checks startup only. It retains the restored volume. The helper refuses running configurations, nonempty destinations and a restore to the source project. On failure leave the original and backup intact and retry in another fresh project. For actual recovery review the connections and network settings before enabling access, keep the original stopped, and recreate the restored project with the intended companion files, origin and read-only media path. Verify the existing owner can sign in, check connections, and resume a known file. Stop if setup asks for a new owner.

The [automated rehearsal](../tests/companion.mjs) uses disposable credentials, local fake services and two isolated projects. It verifies owner sign-in, three inventories, byte-range access and a saved playback position after both restart and restore. It also checks that the generated video on the read-only share stayed unchanged.
