# Cask

Your media, on your terms.

Cask is an early, self-hosted media automation platform with a Go modular backend, HTTP service boundaries, and a Next.js frontend. This bootstrap is not yet a functional media acquisition or processing application.

## Local installation

```sh
docker compose up -d --build
```

Open http://localhost:8080. The default Compose configuration binds to loopback only. It enables local registration for initial account creation; set `CASK_ALLOW_SIGNUP=false` in a local `.env` after creating your account. When changing the host or port, update `CASK_BASE_URL` to match the browser URL. Do not expose this development bootstrap publicly.

`/config` persists identity data and the generated Better Auth signing secret. `/data` is reserved for a unified media and download filesystem mount. Cask never recursively changes ownership of your media.

## Unraid

Build the same image on the target host with `docker build -t cask:local .`, use the included `deploy/unraid/cask.xml` as a local Docker template, and set the public base URL to your NAS's actual URL. The template references the locally built image; it is not a published Community Applications listing. For a registry-distributed build, publish an authorized image and update the template's repository field.

## Architecture

- `cmd/cask`: default composition root; starts Go HTTP services together.
- `cmd/api`, `cmd/catalog`: separately runnable service entrypoints.
- `services/api`: authoritative public HTTP gateway, not application business logic.
- `services/catalog`: internal catalog HTTP service.
- `web/cask`: Next.js server and Better Auth session handling.
- `deploy/docker`: combined image startup and optional service modes.

HTTP boundaries are preserved in the monolith. The public Go API is defined through Huma and serves interactive documentation at [`/api/v1/docs`](http://localhost:8080/api/v1/docs) and OpenAPI 3.1 at `/api/v1/openapi.json`. Better Auth owns sessions; Go verifies short-lived Ed25519 access tokens using its JWKS endpoint. `/api/v1/me` demonstrates the authenticated boundary. Domain-specific permissions and internal service authentication must be implemented before adding protected media operations.

## Development

Go 1.27.5, Node.js 26.15.1 (LTS), Next.js 16.5.3, TypeScript 7.1.2. The standalone OpenAPI code generator has its own pinned TypeScript 5.9.3 dependency to satisfy its peer dependency without downgrading the application.

- `make install`: install both npm lockfiles.
- `make generate`: regenerate the checked-in API specification and typed client.
- `make test`: Go vet/race tests and TypeScript checks.
- `make build`: compile Go and build Next.js.
- `make up`: start the combined image.
- `make split`: start independently deployed HTTP services using `compose.split.yml`. Stop the combined deployment before switching, since both bind port 8080 and use the same configuration mount.
- `make smoke`: exercise the full gateway/web/auth stack on a **disposable** instance with registration enabled.

The browser accesses Go and Better Auth on a single origin; domain requests go directly to the Go gateway. Do not expose the internal catalog or Next.js ports publicly. CI validates both deployment modes, the generated contract and authentication smoke tests.

Read [architecture](docs/architecture.md) for the agreed product direction and boundaries.

Read [progressive migration and coexistence](docs/coexistence.md) for the planned incremental adoption of existing media stacks.
