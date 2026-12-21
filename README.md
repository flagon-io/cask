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

HTTP boundaries are preserved in the monolith. The gateway's only implemented public endpoints are `/healthz` and `/api/v1/status`; the frontend uses Better Auth for sessions. JWT issuance is configured, **but authenticated domain endpoints and gateway JWT verification are not implemented yet**. No domain endpoint should be added until the gateway's token verification and service authorization are implemented.

Read [architecture](docs/architecture.md) for the agreed product direction and boundaries.
