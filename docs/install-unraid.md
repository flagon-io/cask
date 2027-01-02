# Install Cask on Unraid

[Quick start](../README.md#quick-start) · [Shared storage](unraid.md) · [First sign-in](setup.md#create-the-owner-account)

## Unraid

For a new torrent library, use the [single-share Unraid setup](unraid.md) and [shared template](../deploy/unraid/cask-shared.xml). Cask can hardlink completed movies and episodes while the client keeps seeding. The setup below retains separate mounts and independent copies.

The [Unraid template](../deploy/unraid/cask.xml) uses `ghcr.io/flagon-io/cask:edge` and defaults to host port 8788. Publishing is manual while Cask is in development. The edge image can lag behind main. A maintainer can run CI on main with **Publish the tested edge image and Unraid archive from main** enabled. All checks must pass before publishing. It also publishes an immutable commit-tagged image for reproducible upgrades. Registry publication requires the organization to allow package creation/publishing, and a first-time GHCR package may require a maintainer to [make the package public](https://github.com/flagon-io/cask/pkgs/container/cask) before anonymous pulls work. When a preview is published, the same CI job creates a checksummed [Unraid image archive in GitHub Releases](https://github.com/flagon-io/cask/releases) so installation does not depend on registry permissions.

## Install using Unraid's Add Container form

Open **Docker → Add Container**, enable Advanced View if needed, and configure:

| Setting | Value |
| --- | --- |
| Name | `cask` |
| Repository | `ghcr.io/flagon-io/cask:edge` |
| Network type | bridge (or your shared media Docker network) |
| Host port → container port | `8788 → 8080/tcp` |
| Host appdata → container path | `/mnt/user/appdata/cask → /config` (read/write) |
| Host media → container path | your media root → `/data` (read-only in the preview) |
| `CASK_TMDB_READ_TOKEN` (optional) | your own TMDB Read Access Token, masked in the template; otherwise use the wizard |
| `CASK_BASE_URL` | exact browser origin, e.g. `http://192.168.1.50:8788` |
| `PUID` | `99` (or the account owning your appdata) |
| `PGID` | `100` (or the appropriate group) |
| `UMASK` | `002` |

Leave `CASK_ALLOW_SIGNUP` false. Click Apply. Open Cask using the URL configured above, then open the container's Unraid Console and run `cat /config/setup-token` to retrieve the setup code. The same fields are provided in the local XML template; installing that template is optional. Cask is **not** listed in Community Applications yet.

## Install from a release archive if GHCR is unavailable

If no preview archive is listed, use the [source build](setup.md#start-with-docker-compose) instead.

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
  -v /mnt/user/data/cask-library:/library \
  cask:edge
```

The new container appears in the Unraid Docker tab. Open its console as above for the initial setup code. For an archive upgrade, stop and remove only the Cask container, load the new tested archive, and recreate the container with the same persistent configuration mount (do not delete the appdata directory).

Only the public HTTP port is needed; don't forward internal ports. Use an HTTPS reverse proxy if traversing an untrusted network, and keep `CASK_BASE_URL` equal to the browser origin. If your port changes, change the base URL as well. Preserve `/config` across container upgrades, and back it up with Cask stopped before moving versions. The image never recursively changes ownership of media.
