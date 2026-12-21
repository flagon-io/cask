# Cask

Your media, on your terms.

Cask is an early, self-hosted media automation platform with a Go modular backend, HTTP service boundaries, and a Next.js frontend. Cask can now observe existing Radarr and Sonarr inventories without modifying them. Native acquisition, processing and active ownership transfer are still under development.

## Quick start

> **Edge preview:** connect and inspect existing libraries. Cask does not replace acquisition or processing tools yet. Keep access on your trusted local network.

Use the included [published-image Compose file](compose.image.yml):

```sh
docker compose -f compose.image.yml up -d
```

Or build from the source repository:

```sh
docker compose up -d --build
```

Open http://localhost:8080. Retrieve your one-time setup code from the running container:

```sh
docker exec cask cat /config/setup-token
```

Create the owner account using the setup code. Additional registrations are disabled by default. The owner has administrative and catalog access automatically; the code is consumed during initial setup. Never share the code or your configuration directory. To allow additional users explicitly, set `CASK_ALLOW_SIGNUP=true`; by default new accounts are members with no catalog access. Use `CASK_CATALOG_VIEWERS` to grant read-only access by account ID, or `*` to allow all authenticated accounts.

## Unraid

The [Unraid template](deploy/unraid/cask.xml) uses `ghcr.io/flagon-io/cask:edge` and defaults to host port 8788. CI publishes this amd64 image only after its Go, web, combined and split deployment tests pass. It also publishes an immutable commit-tagged image for reproducible upgrades. Registry publication requires the organization to allow package creation/publishing, and a first-time GHCR package may require a maintainer to [make the package public](https://github.com/flagon-io/cask/pkgs/container/cask) before anonymous pulls work. The same CI job publishes a checksummed [Unraid image archive in GitHub Releases](https://github.com/flagon-io/cask/releases) so installation does not depend on registry permissions.

### Install using Unraid's Add Container form

Open **Docker → Add Container**, enable Advanced View if needed, and configure:

| Setting | Value |
| --- | --- |
| Name | `cask` |
| Repository | `ghcr.io/flagon-io/cask:edge` |
| Network type | bridge (or your shared media Docker network) |
| Host port → container port | `8788 → 8080/tcp` |
| Host appdata → container path | `/mnt/user/appdata/cask → /config` (read/write) |
| Host media → container path | your media root → `/data` (read-only in the preview) |
| `CASK_BASE_URL` | exact browser origin, e.g. `http://192.168.1.50:8788` |
| `PUID` | `99` (or the account owning your appdata) |
| `PGID` | `100` (or the appropriate group) |
| `UMASK` | `002` |

Leave `CASK_ALLOW_SIGNUP` false. Click Apply. Open Cask using the URL configured above, then open the container's Unraid Console and run `cat /config/setup-token` to retrieve the setup code. The same fields are provided in the local XML template; installing that template is optional. Cask is **not** listed in Community Applications yet.

### Install from a release archive if GHCR is unavailable

Choose a tested edge prerelease in [Releases](https://github.com/flagon-io/cask/releases), download both `cask-linux-amd64.tar.gz` and `cask-linux-amd64.tar.gz.sha256` into the same directory on your Unraid server, and run:

```sh
sha256sum -c cask-linux-amd64.tar.gz.sha256
docker load -i cask-linux-amd64.tar.gz
```

The archive contains the local image tag `cask:edge`. Run it without pulling from a registry (replace the base URL with your actual server URL and use your real media path):

```sh
docker run -d --name cask --pull=never --restart unless-stopped \
  -p 8788:8080 \
  -e CASK_BASE_URL=http://192.168.1.50:8788 \
  -e PUID=99 -e PGID=100 -e UMASK=002 \
  -v /mnt/user/appdata/cask:/config \
  -v /mnt/user/data:/data:ro \
  cask:edge
```

The new container appears in the Unraid Docker tab. Open its console as above for the initial setup code. For an archive upgrade, stop and remove only the Cask container, load the new tested archive, and recreate the container with the same persistent configuration mount (do not delete the appdata directory).

Only the public HTTP port is needed; don't forward internal ports. Use an HTTPS reverse proxy if traversing an untrusted network, and keep `CASK_BASE_URL` equal to the browser origin. If your port changes, change the base URL as well. Preserve `/config` across container upgrades, and back it up with Cask stopped before moving versions. The image never recursively changes ownership of media.

## Observe your existing stack

1. Sign in as owner and open **Connections**.
2. Add a Radarr or Sonarr instance with a friendly name, reachable base URL, and its API key.
3. Click **Test connection**, then **Save connection**. You can edit and remove connections without restarting Cask or changing the external applications.
4. Browse **Library** for search, media-type filters, source provenance, tracking state and reported file counts.

Connections are persisted under `/config/integrations/sources.json` (mode 0600). Credentials are never returned in API responses. The file can also be provisioned manually using [the example](deploy/integrations.example.json) before first startup. Use trusted networks or HTTPS for API credentials, and ensure Cask can reach the chosen source URLs from its container. A Docker service name requires a shared network; a LAN address is often simpler on Unraid.

The dashboard shows 30-second cached source inventories and independently reports failed sources. Up to eight connections are supported. Files are not scanned or changed, and every request to Radarr/Sonarr uses GET. Source records are not yet deduplicated into a persistent native catalog; file presence is not a completeness guarantee.

### Upgrading from the original bootstrap

Existing Better Auth users are never silently promoted to owner. To recover or delegate administration, copy the existing account ID from the Library access panel or `/api/v1/me`, set `CASK_ADMIN_SUBJECTS=<subject-id>` (comma-separated exact IDs; no wildcard), and recreate the API container. New installations use the setup-code owner flow and do not need this setting.

See [progressive migration](docs/coexistence.md) for the adoption roadmap.

## Architecture

- `cmd/cask`: default composition root; starts Go HTTP services together.
- `cmd/api`, `cmd/catalog`: separately runnable service entrypoints.
- `services/api`: authoritative public HTTP gateway, not application business logic.
- `services/catalog`: internal catalog HTTP service.
- `web/cask`: Next.js server and Better Auth session handling.
- `deploy/docker`: combined image startup and optional service modes.

HTTP boundaries are preserved in the monolith. The public Go API is defined through Huma and serves interactive documentation at [`/api/v1/docs`](http://localhost:8080/api/v1/docs) and OpenAPI 3.1 at `/api/v1/openapi.json`. Better Auth owns sessions; Go verifies short-lived Ed25519 access tokens using its JWKS endpoint. `/api/v1/me` demonstrates the authenticated boundary. The read-only inventory endpoint requires the owner, an explicitly delegated administrator, or an allowed Better Auth subject. Connection settings require administration privileges. The catalog service requires an independent bearer secret on its internal inventory endpoint. The combined process generates an ephemeral service token; split Compose shares a generated mode-0600 token via a private volume. Settings mutations change only Cask’s own connection configuration; external write operations still require explicit ownership enforcement.

## Development

Go 1.27.5, Node.js 26.15.1 (LTS), Next.js 16.5.3, TypeScript 7.1.2. The standalone OpenAPI code generator has its own pinned TypeScript 5.9.3 dependency to satisfy its peer dependency without downgrading the application.

- `make install`: install both npm lockfiles.
- `make generate`: regenerate the checked-in API specification and typed client.
- `make test`: Go vet/race tests and TypeScript checks.
- `make build`: compile Go and build Next.js.
- `make up`: start the combined image.
- `make split`: start independently deployed HTTP services using `compose.split.yml`. Stop the combined deployment before switching, since both bind port 8080 and use the same configuration mount.
- `make smoke`: exercise the full gateway/web/auth stack on a **fresh disposable** instance, with its setup token readable from the configured host path.

The browser accesses Go and Better Auth on a single origin; domain requests go directly to the Go gateway. Do not expose the internal catalog or Next.js ports publicly. CI is configured to exercise both deployment modes, the generated contract, authentication, connection operations, restart persistence, fixture-backed inventory smoke tests and a Chromium browser smoke test.

Read [architecture](docs/architecture.md) for the agreed product direction and boundaries.

## License

[MIT](LICENSE) · Copyright © 2026 Flagon, Inc.
