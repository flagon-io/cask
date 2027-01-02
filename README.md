# Cask

Cask is a self-hosted media manager. It can [play local media](docs/playback.md) and [stream movies or episodes](docs/torrent.md) with optional [VPN routing](docs/vpn.md). Your household can browse and request movies and TV shows. You can approve requests, follow new episodes, and import completed downloads.

Cask also catalogs local music, ebooks, audiobooks, magazines, and comics. Search and downloads from external sources are currently limited to movies and TV.

> [!WARNING]
> **Cask is in heavy development and is not ready for use.** Keep your existing stack running. Try Cask in a disposable directory with sample media on a trusted local network. Check the [replacement audit](docs/replacement.md) before relying on any workflow.

![Cask Discover showing a featured movie, streaming filters and trending titles](docs/images/cask-discover.jpg)

*Discover with fictional titles, sample artwork, and fallback service icons. [See the mobile layout](docs/images/cask-mobile.jpg).*

Cask runs in one container without Radarr, Sonarr, Seerr, or a separate playback server. [Watch local files in your browser](docs/playback.md) using direct play or on-demand conversion. You can also [run it alongside Plex and your existing managers](docs/companion.md) with a separate configuration and read-only media, or [try a disposable comparison](docs/coexistence.md#first-side-by-side-trial).

The [public website](web/www/README.md) for `cask.flagon.io` runs separately from the household app in `web/cask`.

## Quick start

You need Docker with the Compose plugin. Save [compose.image.yml](https://raw.githubusercontent.com/flagon-io/cask/main/compose.image.yml) in an empty directory, open a terminal there, and start the published edge image.

```sh
docker compose -f compose.image.yml up -d
docker exec cask sh -c "cat /config/setup-token"
```

Open [localhost:8080](http://localhost:8080) and use the one-time code to create the owner account. Keep the code and the `config` directory private. If the code file is still being created, retry the second command after startup.

Already have movies or TV shows? [Connect your folders](docs/library.md#connect-existing-media-folders) and open **Library**. New libraries start watching automatically. Separate read-only mounts let you keep your existing files in place.

## Try your first request

1. In guided setup, add a [TMDB API Read Access Token](https://www.themoviedb.org/settings/api) for movie and TV listings. You can skip the other connections and resume later from **Settings → Guided setup**.
2. Open **Discover**, find a movie, and request it.
3. Open **Requests** to review the decision. Approval alone doesn't download anything. For downloads, connect [an indexer](docs/sources.md) and [a download client](docs/clients.md) such as [Deluge](docs/deluge.md), then configure [automation and imports](docs/automation.md).

To stop Cask and keep your local files, run `docker compose -f compose.image.yml down`.

## Guides

| I want to… | Start here |
| --- | --- |
| Set up Cask | [Docker, source builds, and phones](docs/setup.md) · [Unraid](docs/install-unraid.md) · [Shared storage](docs/unraid.md) |
| Manage requests | [Discovery and watchlists](docs/discovery.md) · [Household access](docs/household.md) · [Notifications](docs/notifications.md) |
| Organize and watch media | [Local library](docs/library.md) · [Playback](docs/playback.md) · [Subtitles](docs/subtitles.md) |
| Check other collections | [Music, books, audiobooks, magazines, and comics](docs/collections.md) |
| Follow new releases | [Wanted](docs/wanted.md) · [Release feeds](docs/feeds.md) · [Quality profiles](docs/quality.md) · [Upgrades](docs/upgrades.md) |
| Work with existing tools | [Connect media managers](docs/connections.md) · [Tested Deluge workflows](docs/replacement.md#deluge-replacement-progress) |
| Fix a problem | [Downloads and imports](docs/recovery.md) · [Storage and recovery](docs/storage.md) |

## Development

See [build and test instructions](docs/development.md), [architecture](docs/architecture.md), and the [OpenAPI contract](docs/openapi.json).

## License

[MIT](LICENSE) · Copyright © 2026 Flagon, Inc.
