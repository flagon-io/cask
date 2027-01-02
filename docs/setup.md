# Set up Cask

[Quick start](../README.md#quick-start) · [Household access](household.md) · [Unraid installation](install-unraid.md)

- [Start with Docker Compose](#start-with-docker-compose)
- [Create the owner account](#create-the-owner-account)
- [Your Cask workspace](#your-cask-workspace)
- [Install on a phone](#install-on-a-phone)
- [Upgrading from the original bootstrap](#upgrading-from-the-original-bootstrap)

## Start with Docker Compose

While Cask is in development, edge images are published manually. Build from source for changes since the last published preview.

Use the included [published-image Compose file](../compose.image.yml):

```sh
docker compose -f compose.image.yml up -d
```

Or build from the source repository:

```sh
docker compose up -d --build
```

Open http://localhost:8080. Retrieve your one-time setup code from the running container (Linux, macOS, Windows PowerShell or Git Bash):

```sh
docker exec cask sh -c "cat /config/setup-token"
```

## Create the owner account

Create the owner account using the setup code. Local account passwords need at least six characters with no complexity rules. Use a longer, unique password and HTTPS for remotely accessible installations. Integration credentials follow their upstream service requirements, not the Cask account policy. The browser then opens a guided setup wizard for your TMDB credential, media servers, acquisition connections and request permissions. Choose **Finish later** to resume from **Settings → Guided setup**. The browser remembers only the last step for your account. Additional registrations are disabled by default. The owner has administrative and catalog access automatically; the code is consumed during initial setup. Never share the code or your configuration directory. To allow additional users explicitly, set `CASK_ALLOW_SIGNUP=true`; by default new accounts are members with no catalog access. Use `CASK_CATALOG_VIEWERS` to grant read-only access by account ID, or `*` to allow all authenticated accounts.

If Cask restarts while you’re signed in, the browser retries temporary session and permission failures before opening the requested page. If you see **Account check unavailable**, choose **Retry access check** once the server is ready. This checks access again without resubmitting a download or other action.

## Your Cask workspace

Cask opens to Discover after sign-in. Browse movies and series, explore regional streaming catalogs, and create requests. Library presents connected titles and availability; Requests tracks approvals and fulfillment; Activity shows release search and external transfer queues. Administrators configure optional media servers, download clients, sources, request permissions, delegation, and notifications in Settings. Arr applications are **not required** for discovery, requests, transfer observation or manual movie downloads.

## Install on a phone

1. Give Cask a trusted HTTPS origin reachable from the phone. For example, proxy `https://cask.home.example` to the published Cask port and set `CASK_BASE_URL=https://cask.home.example`. Preserve the original host, scheme and byte-range headers. The default Compose bind is loopback. If the proxy runs on another host, bind `CASK_BIND_ADDRESS` to an appropriate LAN interface and restrict access to the proxy. Recreate the container after changing settings.
2. Open that exact URL on the phone and sign in. Tap your avatar → **Install Cask**. In iPhone Safari, use **Share → Add to Home Screen**, enable **Open as Web App** if offered, then tap **Add**. On Android, use **Install app** or **Add to Home screen** in the browser menu.
3. Launch Cask from the home screen. It still needs a connection to your server. Cask does not cache authenticated pages or video for offline use.

## Upgrading from the original bootstrap

Existing Better Auth users are never silently promoted to owner. To recover or delegate administration, copy the existing account ID from the Library access panel or `/api/v1/me`, set `CASK_ADMIN_SUBJECTS=<subject-id>` (comma-separated exact IDs; no wildcard), and recreate the API container. New installations use the setup-code owner flow and do not need this setting.

See [progressive migration](coexistence.md) for the adoption roadmap.
