# Cask

Your media, on your terms.

Cask is an early, self-hosted media automation platform with a Go modular backend, HTTP service boundaries, and a Next.js frontend. Cask can now observe existing Radarr and Sonarr inventories without modifying them. Native acquisition, processing and active ownership transfer are still under development.

## Local installation

```sh
docker compose up -d --build
```

Open http://localhost:8080. The default Compose configuration binds to loopback only. It enables local registration for initial account creation; set `CASK_ALLOW_SIGNUP=false` in a local `.env` after creating your account. When changing the host or port, update `CASK_BASE_URL` to match the browser URL. Do not expose this early development version publicly.

`/config` persists identity data and the generated Better Auth signing secret. `/data` is reserved for a unified media and download filesystem mount. Cask never recursively changes ownership of your media.

## Observe your existing stack

1. Start Cask and create your account. Disable further registration using `CASK_ALLOW_SIGNUP=false` in `.env` after setup.
2. Open the Library page, copy your account ID, and set `CASK_CATALOG_VIEWERS=<account-id>` in `.env` (comma-separated for multiple accounts; `*` explicitly allows every authenticated account). Catalog access is denied by default.
3. Create the integration configuration on your host:

   ```sh
   mkdir -p config/integrations
   cp deploy/integrations.example.json config/integrations/sources.json
   chmod 600 config/integrations/sources.json
   ```

   Edit the file with the reachable base URL and API key of each existing Radarr or Sonarr instance. Up to eight independently named instances are supported. Delete sources you do not use. Keep the file private and readable by the configured PUID/PGID. If using a custom `CASK_CONFIG_PATH`, create `integrations/sources.json` under that directory instead. Docker service names work only when Cask shares the source's Docker network; otherwise use reachable LAN URLs. Use trusted networks or HTTPS; API keys sent over HTTP are not encrypted.
4. Run `docker compose up -d --force-recreate` to apply the configuration. In split mode use `docker compose -f compose.split.yml up -d --force-recreate`.

The dashboard shows live, 30-second cached inventory from the connected sources, including title search, movie/series filters, source attribution, monitoring and reported file counts. Sources with connection or authentication errors are reported independently. Files are not scanned or changed, upstream credentials stay server-side, and Cask never sends write requests. Source records are not yet deduplicated into a persistent native catalog; file presence is not a completeness guarantee.

See [progressive migration](docs/coexistence.md) for the adoption roadmap.

## Unraid

Build the same image on the target host with `docker build -t cask:local .`, use the included `deploy/unraid/cask.xml` as a local Docker template, and set the public base URL to your NAS's actual URL. The template references the locally built image; it is not a published Community Applications listing. For a registry-distributed build, publish an authorized image and update the template's repository field.

## Architecture

- `cmd/cask`: default composition root; starts Go HTTP services together.
- `cmd/api`, `cmd/catalog`: separately runnable service entrypoints.
- `services/api`: authoritative public HTTP gateway, not application business logic.
- `services/catalog`: internal catalog HTTP service.
- `web/cask`: Next.js server and Better Auth session handling.
- `deploy/docker`: combined image startup and optional service modes.

HTTP boundaries are preserved in the monolith. The public Go API is defined through Huma and serves interactive documentation at [`/api/v1/docs`](http://localhost:8080/api/v1/docs) and OpenAPI 3.1 at `/api/v1/openapi.json`. Better Auth owns sessions; Go verifies short-lived Ed25519 access tokens using its JWKS endpoint. `/api/v1/me` demonstrates the authenticated boundary. The read-only inventory endpoint requires an allowed Better Auth subject. The catalog service requires an independent bearer secret on its internal inventory endpoint. The combined process generates an ephemeral service token; split Compose shares a generated mode-0600 token via a private volume. Additional domain authorization and ownership enforcement are required before introducing mutation routes.

## Development

Go 1.27.5, Node.js 26.15.1 (LTS), Next.js 16.5.3, TypeScript 7.1.2. The standalone OpenAPI code generator has its own pinned TypeScript 5.9.3 dependency to satisfy its peer dependency without downgrading the application.

- `make install`: install both npm lockfiles.
- `make generate`: regenerate the checked-in API specification and typed client.
- `make test`: Go vet/race tests and TypeScript checks.
- `make build`: compile Go and build Next.js.
- `make up`: start the combined image.
- `make split`: start independently deployed HTTP services using `compose.split.yml`. Stop the combined deployment before switching, since both bind port 8080 and use the same configuration mount.
- `make smoke`: exercise the full gateway/web/auth stack on a **disposable** instance with registration enabled.

The browser accesses Go and Better Auth on a single origin; domain requests go directly to the Go gateway. Do not expose the internal catalog or Next.js ports publicly. CI is configured to exercise both deployment modes, the generated contract, authentication and fixture-backed inventory smoke tests.

Read [architecture](docs/architecture.md) for the agreed product direction and boundaries.

## License

[MIT](LICENSE) · Copyright © 2026 Flagon, Inc.
