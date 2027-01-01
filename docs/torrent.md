# Watch while downloading

Cask Torrent is an experimental, optional download client. The [standalone Go module](../plugins/torrent) builds its own container. The standard image contains only the HTTP adapter and player. There is no app store integration. Existing Transmission, Deluge and qBittorrent connections keep working independently.

Use only media you have permission to download and share. Public BitTorrent exposes peer addresses and torrent identifiers to the swarm. This client uses public DHT discovery and **continues seeding after completion**. It disables trackers, peer exchange, web seeds and automatic port mapping. Your network may prevent peer discovery or limit throughput. Stopping Cask or revoking submission permission does not stop the separate torrent process.

## Stream or keep a copy

With playback access, choose **Stream now** from a movie card or **Stream an episode** from series details. Select the season and episode. The player shows access, source search, peer discovery, verified startup pieces and playback separately. Stream requests use the saved movie or series automation rule. The rule must use Cask Torrent with a supported source. The episode action selects one aired episode without subscribing to its season. Access is limited to the requesting viewer.

New installations use automatic approval. [Household defaults and individual overrides](household.md) are independent for streaming and downloading. With manual review choose **Request stream**. An administrator can approve it under **Requests → Temporary streams**. Leave the player open or return there to start playback. A stream request expires after 24 hours. Reopen the title to renew access. New range and segment requests recheck permissions. Previously delivered data and open responses cannot be recalled.

### Start watching a download

- For movies choose **Request and watch**. For TV open **Stream an episode**, choose a season, then **Request season and watch** beside the aired episode you want. This requests the **whole selected season** using your normal download policy and follows just that episode in the player. To watch without keeping a season choose **Stream now** instead.
- For an existing series request open **Requests → Episode history**, expand the episode and choose **Watch when ready**. The player follows the exact season and episode. If a separate approval is required, use **Request stream**. For a file already in the library choose **Playback**.
- An open player with automatic streaming permission can wake idle season and search workers. It gives an eligible search priority for 15 seconds, refreshed while you wait. The background worker keeps at least three seconds between search starts. Sources still take turns and regular searches get the next turn on that source. This cannot skip approval, release dates, backoff, quality checks or storage limits. Closing the player leaves the download request intact.
- Once the requested Cask Torrent transfer is confirmed, the player waits for verified startup pieces. It can begin before the middle arrives. Choosing **Stream now** on your own active download can join the same transfer without fetching another torrent. Download automation can still retain, seed and import the file. Starting a temporary stream alone never requests a permanent copy.

Early playback requires a supported single-video Cask Torrent transfer. External download clients and multi-file season packs need a playable library import. Start time depends on approval, release availability, peer speed, the file layout and any server conversion. No player can start until the required data arrives.

Temporary playback still transfers and shares real data with peers. The client requests the start, index and player read-ahead. Browsers can read the entire file. The cache holds up to four transfers and reserves their declared sizes against a combined `CASK_STREAM_CACHE_GIB` limit of 16 GiB by default. Set zero to disallow new temporary torrents. Allow separate disk headroom for downloads and imports. Idle caches are released after ten minutes plus up to one sweep interval. An abrupt container stop may leave private `.stream-*` directories behind. Review them with the plugin stopped before reclaiming disk space.

## Optional setup for standard Compose

Choose [direct or VPN routing](vpn.md) before starting the client. For VPN use the layered commands in that guide for **all** Docker operations, including reading the token.

1. Use a separate test installation. Leave the [read-only companion](companion.md) disconnected from this client. The plugin needs two new, private, writable subdirectories. Under the configured Cask configuration directory create `torrent`. Under the configured downloads directory create `cask-torrent`. Grant only the container UID and GID access as needed. Keep both out of library scans. Never put unrelated files or symlinks there.
2. For a fresh installation set `CASK_DOWNLOAD_ROOT=/downloads` in the private .env file. Choose the host [storage paths and budget](retention.md) before enabling automation. On an existing setup with a different remote root, configure the client folder mapping for this connection separately. Changing the global root can break imports from other clients.
3. Run the following commands from the repository. The second prints the generated secret to your local terminal. Keep it private.

```sh
docker compose -f compose.yml -f compose.torrent.yml up -d --build
docker compose -f compose.yml -f compose.torrent.yml exec torrent /torrent show-token
```

4. In **Settings → Sources & clients**, add **Cask Torrent (optional)** with endpoint `http://torrent:8091` and paste the token in **API key**. Keep the service on the internal Docker network. There is no published API port or built-in TLS. Save and test queue access. Enable **Allow new downloads** only when ready.
5. Add an authorized [Torznab source](sources.md), such as a compatible Prowlarr endpoint. Select the source and client under [Movie downloads](automation.md), enable import, review quality and size limits and confirm. For episodes also configure **Series downloads** for individual releases. Check **Permissions** before inviting other users.

## Playback and limits

- The initial implementation accepts a hash-matched public v1 torrent file with one WebM, MP4, M4V or MKV video. No magnet-only listings, private trackers, packs, extras or custom destination folders. A source must serve the torrent within the existing source restrictions. Some indexers redirect to a different origin or return only magnets.
- Choose **Request and watch** in Discover and leave the player open. The usual permissions, approval, release, storage and quality checks still apply. Closing the player keeps the request. Return through **Requests → Watch when ready** or **Watch while downloading**. Activity also shows the buffer.
- The player shows the download percentage separately from verified opening and index pieces. The optional client prioritizes the first MiB and final 512 KiB, then requested ranges and read-ahead. Only authorized viewers can stream a confirmed transfer on the original connection. Playback starts once those pieces verify. Some browsers require pressing play. An index or seek outside the buffer can still wait for peers.
- MP4, M4V and WebM use direct browser playback. For MKV with a known duration, Cask starts [server conversion](playback.md#server-conversion) on compatible browsers. Choose **Try original** to switch to direct playback. Conversion uses up to 720p H.264 and stereo AAC, in two-second segments. The source file stays unchanged. Disable with `CASK_PLAYBACK_TRANSCODE=false` on Cask or the split Catalog service.
- Missing pieces, unsupported formats or slow encoding can interrupt playback. Retry from the last position or wait for import. The [library player](playback.md) also supports subtitles. Plex can remain connected or run independently.
- Your position saves periodically, on pause and when closing the player. The stream can stay open through import. Cask links saved positions to the exact imported file, retrying if Catalog is offline. A position already saved in the library takes precedence. Choose **Watch without saving progress** while waiting or **Watch privately** on a buffered transfer to skip progress updates and viewing counts.
- The service accepts up to 100 transfers and four simultaneous range reads. It retains the payload and a sanitized info dictionary across restarts. Imports copy from the read-only download mount. Budget for both copies. Library cleanup leaves the seeding copy intact. No automatic pruning or ratio controls are included.
- To stop all traffic, run `docker compose -f compose.yml -f compose.torrent.yml stop torrent`. Back up private state before changing it. To retire a specific transfer, stop the service and move its matching `<hash>.torrent` state file to a private archive outside the state directory. Restart only after reviewing remaining transfers. Removing state alone leaves the downloaded data in place. Do not reuse an occupied hash directory.

## Local verification

The plugin build uses a loopback seeder and random data. Browser tests use generated WebM and 10-bit HEVC/E-AC-3 MKV files, an isolated Torznab source and a peer that withholds the middle until Chromium plays the beginning. They check approval, private viewing, converted seeking, viewer isolation, reopening a partial download, keeping the player open through import and resuming in the library. The instant playback fixture also checks automatic approval, a separate member override, episode-only playback and no persistent submissions. No test uses public discovery.

```sh
docker build -t cask:local .
docker build -t cask:test-plugin plugins/torrent
docker build --target engine --output=type=cacheonly -f tests/transfer-browser.Dockerfile .
```
