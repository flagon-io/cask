# Build and test Cask

[Quick start](../README.md#quick-start) · [System architecture](architecture.md) · [Engineering playbook](engineering-playbook.md)

## Architecture

- `cmd/cask`: default composition root; starts Go HTTP services together.
- `cmd/api`, `cmd/catalog`, `cmd/discovery`, `cmd/notifications`: separately runnable service entrypoints.
- `services/api`: authoritative public HTTP gateway, not application business logic.
- `services/catalog`: internal catalog HTTP service, manager adapters and guarded delegation.
- `services/discovery`: metadata, approval policy, pinned fulfillment jobs, private state, internal HTTP contracts.
- `services/notifications`: Notification subscriptions, durable delivery queue, retry policies and delivery history.
- `web/cask`: Next.js server and Better Auth session handling.
- `deploy/docker`: combined image startup and optional service modes.

HTTP boundaries are preserved in the monolith. The public Go API is defined through Huma and serves interactive documentation at [`/api/v1/docs`](http://localhost:8080/api/v1/docs) and OpenAPI 3.1 at `/api/v1/openapi.json`. Better Auth owns sessions; Go verifies short-lived Ed25519 access tokens using its JWKS endpoint. `/api/v1/me` demonstrates the authenticated boundary. The read-only inventory endpoint requires the owner, an explicitly delegated administrator, or an allowed Better Auth subject. Connection settings require administration privileges. The catalog service requires an independent bearer secret on its internal inventory endpoint. The combined process generates an ephemeral service token; split Compose shares a generated mode-0600 token via a private volume. Connection settings and inventory remain read-only with respect to external services. The opt-in fulfillment route is the only external write capability: create an exact missing title through the selected Radarr or Sonarr manager. It does not transfer ownership of libraries, downloads, or filesystem operations.

## Development

Go 1.27.5, Node.js 26.15.1 (LTS), Next.js 16.5.3, TypeScript 7.1.2. The standalone OpenAPI code generator has its own pinned TypeScript 5.9.3 dependency to satisfy its peer dependency without downgrading the application.

- `make install`: install both npm lockfiles.
- `make generate`: regenerate the checked-in API specification and typed client.
- `make test`: Go vet/race tests and TypeScript checks.
- `make build`: compile Go and build Next.js.
- `make up`: start the combined image.
- `make split`: start independently deployed HTTP services using `compose.split.yml`. Stop the combined deployment before switching, since both bind port 8080 and use the same configuration mount.
- `make smoke`: exercise the full gateway/web/auth stack on a **fresh disposable** instance, with its setup token readable from the configured host path.
- `docker build --output=type=cacheonly -f tests/nzbget.Dockerfile .` runs the NZBGet integration test. Docker downloads the dependencies during setup. The test runs without external networking, uses a local news server and verifies the downloaded bytes and job identity after client restarts.
- Build `cask:local` with `docker build -t cask:local .` and run `docker build --output=type=cacheonly -f tests/transfer-browser.Dockerfile .` to exercise household requests, owner approval, downloads, restart recovery, hardlink imports and Chromium playback. Each installation uses generated media and runs without external networking. To run one case, add `--target nzbget`, `--target nzb-season`, `--target nzb-retry`, `--target transmission`, `--target skipped`, `--target season` or `--target replacement` before the final dot.
- To test service outages with that same local build, run `docker build --target split-fixture -t cask:test-split-browser -f tests/transfer-browser.Dockerfile .`, then `node tests/split-transfer.mjs` for a movie or `node tests/split-transfer.mjs --series` for a season pack. Each run creates its own split Compose project with disposable volumes, no published ports and an internal Docker bridge. The services use their normal Compose DNS names.
  Add `--lose-reply` to either command to route Discovery through a test relay. It drops the first successful submission response and restarts Acquisition before Discovery checks the saved receipt. The test fails if Discovery sends the download again.

The browser accesses Go and Better Auth on a single origin; domain requests go directly to the Go gateway. Do not expose the internal catalog, discovery, notifications, or Next.js ports publicly. CI is configured to exercise both deployment modes, the generated contract, authentication, connection operations, restart persistence, fixture-backed inventory, discovery and request smoke tests and a Chromium browser smoke test.

Read [architecture](architecture.md), [engineering playbook alignment](engineering-playbook.md), and [request-event contract](events/README.md) for the agreed product direction and boundaries.
