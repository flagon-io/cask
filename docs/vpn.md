# Choose where torrent and source traffic goes

Cask can use [Gluetun](https://github.com/qdm12/gluetun) as a separate VPN gateway. This optional Docker setup needs Linux TUN support and grants network administration only to the gateway. Keep Plex, your browser, Cask and existing external clients on their own networks. Configure those clients independently.

| Goal | Configuration |
| --- | --- |
| Choose a provider, import a profile and manage routes in Settings | Add only `compose.vpn-managed.yml` to base Compose |
| Direct traffic | Standard Compose and the optional [torrent client](torrent.md) |
| Torrent peers and DHT through a VPN | Add `compose.vpn.yml` |
| Torrent peers plus Cask's Torznab, Newznab and RSS requests through a VPN | Add both VPN files in the order below |
| Only Cask's source requests through an existing proxy | Set `CASK_SOURCE_PROXY` on Cask or split Acquisition |

Source routing includes searches, feed reads and fetching release metadata from those adapters. It does not route TMDB, IRC, external downloaders or requests made by another server. If a local Prowlarr or FlareSolverr instance connects to trackers, configure **that instance** to use the VPN too. A proxy on Cask can only cover the connection from Cask to that service. The torrent plugin currently uses DHT and ignores tracker URLs.

## Manage the gateway from Cask

Use a trusted Docker host with `/dev/net/tun` and a private Compose network. Keep the gateway, HTTP proxy and worker ports unpublished. Access Cask over localhost or HTTPS. The gateway has network administration privileges in its container. The two unprivileged torrent workers share one locked state directory. Only one can run the torrent engine at a time.

1. Prepare the two private writable directories and folder mapping in [torrent setup](torrent.md#optional-setup-for-standard-compose). For a new installation use `CASK_DOWNLOAD_ROOT=/downloads`. Keep existing client mappings intact. Stop any earlier Cask Torrent service using those directories before changing overlays.
2. Generate a secret with `openssl rand -hex 32` and put it in the private `.env` as `CASK_VPN_TOKEN`. This authenticates the control service. The torrent API has a separate token. Keep Docker access, rendered Compose output and backups private.
3. Use this pair of Compose files for every operation. Omit the static torrent, VPN, source proxy and PIA overlays. Managed routing supersedes `CASK_SOURCE_PROXY`.

```sh
docker compose -f compose.yml -f compose.vpn-managed.yml up -d --build
```

4. Open **Settings → VPN & routing** as an administrator. Until the first save, all four managed routes are blocked. Select a provider and protocol or choose **Custom provider**. Choose **Require VPN** for Cask Torrent and check any additional services that should use the tunnel. Unchecked services use direct connections after saving. Leave peer traffic paused if you only need the proxy.
5. **Protect all four routes** selects peers, indexers, direct torrent feeds and TMDB together. For peers only, choose **Require VPN** for Cask Torrent and leave all three service boxes clear. The connection panel reports the last saved routing policy. Check each line after saving.
6. Save and wait for **Connected**, an exit IP and a blocked direct connection test. Once the worker has started, read its token locally and add **Cask Torrent (optional)** at `http://torrent:8091` in **Sources & clients**. Use this same endpoint for both routes. Cask selects the active worker internally.

```sh
docker compose -f compose.yml -f compose.vpn-managed.yml exec torrent /torrent show-token
```

### Pick a provider

Start typing in **Country** or **Region** to see suggestions from the gateway image. Setup reads the directory locally without sending searches or credentials to a provider. Names can change. You can type a newer name or a PIA WireGuard region ID even if it is absent from the list.

- For PIA WireGuard, supply your account login and one region such as `Netherlands`. The suggested names come from Gluetun’s PIA OpenVPN list. During connection Cask checks the [PIA directory](https://github.com/pia-foss/manual-connections) for WireGuard servers in the chosen region and registers a key there. It never substitutes a different region. For [PIA OpenVPN](https://github.com/qdm12/gluetun-wiki/blob/main/setup/providers/private-internet-access.md), enter service credentials and optionally a region. The managed provider ID accepts `PIA`, `Private Internet Access` or `PrivateInternetAccess` in any case.
- For other WireGuard presets, enter the provider-issued private key and IPv4 address with prefix. NordVPN and Proton VPN have address defaults. AirVPN requires the preshared key. For OpenVPN presets use the provider's manual connection credentials. Country, region and hostname are optional filters. Leave them empty for automatic selection. Availability depends on your plan and [Gluetun's provider settings](https://github.com/qdm12/gluetun-wiki/tree/main/setup/providers).
- For an unlisted service, export a standalone client profile. Select **Custom provider**, choose the protocol, then upload the file or paste its contents. Use a trusted provider. Custom hostnames are resolved before the tunnel starts. The gateway stores the profile and credentials in a private file in the `gateway-settings` volume. They are unencrypted on disk and omitted from API responses. Use **Replace saved credentials** to rotate the whole set.

### If PIA WireGuard stays blocked

| Status | What to check |
| --- | --- |
| Cannot reach the PIA region directory | Check DNS and outbound HTTPS from the gateway before tunnel startup. |
| No WireGuard server for this region | Verify the spelling or use a current PIA region ID. |
| Could not sign in | Verify the account credentials and HTTPS connectivity. Replace both saved login fields together. |
| Registration failed | Check outbound TCP 1337 to the selected region or try a different PIA region. |

Protected routes remain unavailable during retries. A failed login or registration never changes the route to direct. Changing the provider or protocol clears credential inputs. Switching between PIA protocols retains the region, so check it before saving.

### Compatible custom profiles

| File | Requirements |
| --- | --- |
| WireGuard `.conf` | One interface with a private key and an IPv4 address with prefix, one peer with a public key, public endpoint and port, and `0.0.0.0/0` in AllowedIPs. Preshared key, MTU and persistent keepalive are optional. The gateway uses its own DNS and IPv4 routing. |
| OpenVPN `.ovpn` | Client mode, tun device, TCP or UDP, one public remote with a port, `remote-cert-tls server` and an inline CA. Inline client certificates, keys, tls-auth and tls-crypt are supported. For `auth-user-pass`, remove the filename and fill in both login fields. |

Profiles are limited to 64 KiB. Scripts, plugins, external files, extra peers or remotes and unsupported directives are rejected. Request a compatible export or use an independently managed gateway for other configurations. Keep your original file.

### What the checks cover

The gateway checks Gluetun health every few seconds and verifies the public IPv4 address over HTTPS to [ipify](https://www.ipify.org/) through the tunnel at startup. While any route requires the VPN, the next HTTPS check is due 24 seconds after the last successful verification. Otherwise it is due after two minutes. A one-way outage can leave local health green until that request times out. Allow for the three-second polling interval, up to nine seconds for the check and a short worker shutdown. The firewall stays active during detection. At startup and on **Test kill switch** it checks the firewall output policy and attempts a direct TCP connection to the same destination without sending application data. A successful direct connection can reveal the host IP to that destination. This is one path check. It cannot certify every protocol, DNS route or other application.

Protected requests are blocked while connecting, testing, unhealthy or missing a fresh health check. The gateway retries automatically. **Reconnect** restarts the tunnel. The worker checks permission every second and stops on a lost lease. Retained downloads resume from saved state when allowed again. Temporary playback can be interrupted. Route changes apply to new requests, and worker shutdown can take several seconds. Explicitly switching to direct peer traffic can expose every retained torrent to peers.

**Indexers** covers Torznab and Newznab, **Torrent RSS** covers direct feeds and enclosures, and **TMDB** covers server-side TMDB queries. Configure external clients, IRC, browser traffic, tracker proxies and solvers separately. The proxy must be able to reach each selected destination. A local service may be unreachable through the tunnel.

### Offline startup test for contributors

On a Linux Docker host with TUN support, run from the repository root. This checks the actual gateway, a dummy network interface, firewall policy, suspension and restart. No external connection or provider account is involved.

```sh
docker build -t cask:managed-vpn -f deploy/docker/vpn.Dockerfile .
for pair in custom:wireguard custom:openvpn pia:wireguard pia:openvpn protonvpn:wireguard; do
  docker run --rm -i --network none --cap-add NET_ADMIN --device /dev/net/tun \
    --sysctl net.ipv6.conf.all.disable_ipv6=0 --sysctl net.ipv6.conf.default.disable_ipv6=0 \
    -e CASK_TEST_IPV6=true --entrypoint /bin/sh cask:managed-vpn -s -- "${pair%:*}" "${pair#*:}" < tests/vpn-startup.sh
done
```

The PIA WireGuard case verifies that an unavailable directory blocks all protected routes. Other cases start the tunnel interface or OpenVPN process with synthetic credentials, verify the firewall default and check all four route decisions. With the IPv6 test enabled, an off-subnet packet must increment the IPv6 firewall drop counter on the simulated uplink. These checks cannot verify an account, live exit IP, DNS path or successful peer traffic.

### Test a transfer through an isolated tunnel

After building the managed gateway above, use a Linux Docker engine with Compose, TUN and kernel WireGuard support. The test uses a private Docker network on `198.51.100.0/24`. Build steps download dependencies. The running lab has no Internet uplink, host mounts or published ports.

```sh
docker build -t cask:managed-peer-guard -f deploy/docker/peer-guard.Dockerfile .
sh tests/vpn-lab/run.sh
```

The lab generates short-lived credentials and a 4 MiB payload. For both WireGuard and OpenVPN over UDP, it serves DNS, a simulated HTTPS exit check and an RSS endpoint locally. Only the test gateway trusts the lab certificate and accepts an inbound fixture peer. The test reads a byte range while the download is incomplete, drops packets in one direction, checks all four protected routes and waits for the worker to stop. After restoring traffic it verifies a single resumed job and compares every byte. It checks for direct connections at the server and counts IPv4 DNS requests outside the tunnel and local resolver at the gateway. The script removes the test containers, network and volumes.

This does not verify provider credentials, public DNS or exit identity on your network, IPv6 routing, tracker behavior or external clients. The generated payload tests transport and range delivery. Browser playback uses separate video fixtures.

## Choose a provider for static Compose

Create a private `.env.vpn` beside compose.yml. Limit access to the Docker operator. Keep it and the VPN directory out of source control. Docker administrators can inspect container environment variables. Do not post rendered Compose configurations, tunnel logs or provider credentials.

For [Private Internet Access with OpenVPN](https://github.com/qdm12/gluetun-wiki/blob/main/setup/providers/private-internet-access.md), use the following file with your own VPN credentials and desired region.

```dotenv
VPN_SERVICE_PROVIDER=PIA
VPN_TYPE=openvpn
OPENVPN_USER=replace_me
OPENVPN_PASSWORD=replace_me
SERVER_REGIONS=Netherlands
```

For **PIA with WireGuard**, use this alternative `.env.vpn` and add `compose.pia-wireguard.yml` after `compose.vpn.yml`. Both PIA examples accept `PIA`, `pia` or mixed case. Choose one PIA region name or ID for WireGuard.

```dotenv
VPN_SERVICE_PROVIDER=PIA
VPN_TYPE=wireguard
PIA_USER=replace_me
PIA_PASS=replace_me
SERVER_REGIONS=Netherlands
```

The [pinned Gluetun version](https://github.com/qdm12/gluetun/blob/v3.41.0/internal/configuration/settings/provider.go) supports PIA directly with OpenVPN. For WireGuard, a one-shot helper uses [PIA's manual connection API](https://github.com/pia-foss/manual-connections) to obtain a login token and register a fresh public key. This requires direct HTTPS access to PIA before the tunnel starts, including TCP port 1337. Region and login calls use public HTTPS trust. The registration endpoint uses [PIA's CA](https://github.com/pia-foss/manual-connections/blob/master/ca.rsa.4096.crt) embedded in the helper. The helper supplies a custom profile to Gluetun in a private Docker volume. Protect the volume and backups as credentials. If registration fails, Compose blocks gateway startup.

```sh
docker compose -f compose.yml -f compose.torrent.yml -f compose.vpn.yml -f compose.pia-wireguard.yml up -d --build --wait
```

For source reads too, append `-f compose.vpn-sources.yml` before `up`. Keep the same file list when updating. To switch protocols, change regions or renew a stale registration, bring the existing stack down first with its previous file list and run the new command. Leave volumes intact. Registration runs at Compose startup. It does not renew a running connection or switch protocols on failure.

For a provider-issued [WireGuard configuration](https://github.com/qdm12/gluetun-wiki/blob/main/setup/options/wireguard.md), place the file under `vpn/wireguard/wg0.conf` inside your Cask configuration directory. The gateway mounts that directory as `/gluetun`. Use a full tunnel, a numeric endpoint address and the provider's assigned keys and addresses. Use the following `.env.vpn`.

```dotenv
VPN_SERVICE_PROVIDER=custom
VPN_TYPE=wireguard
```

Other supported providers can use their own [Gluetun provider settings](https://github.com/qdm12/gluetun-wiki/tree/main/setup/providers). Keep the firewall enabled. Do not grant broad outbound subnet exemptions, expose the HTTP proxy on the host or publish peer ports while testing.

## Start with a disposable installation

Complete the [torrent storage setup](torrent.md) first. Pick one command. Keep these same Compose files for future updates, recreations and shutdowns. Bringing the torrent client up without the VPN overlay can return it to direct networking.

**Torrent only**

```sh
docker compose -f compose.yml -f compose.torrent.yml -f compose.vpn.yml up -d --build --wait
```

**Torrent and source reads**

```sh
docker compose -f compose.yml -f compose.torrent.yml -f compose.vpn.yml -f compose.vpn-sources.yml up -d --build --wait
```

The torrent client uses the gateway's network namespace. Keep its API address at `http://torrent:8091`. The gateway has the `torrent` network alias. The second layout also enables Gluetun's internal HTTP proxy on port 8888. Only trusted containers should share this network. Prefer HTTPS source endpoints.

For an existing proxy, set `CASK_SOURCE_PROXY=http://your-gateway:8888` in the private deployment environment and recreate Cask. HTTP, HTTPS and SOCKS5 proxies are supported. Use a reachable hostname on your container network. For a split installation use the same variable on Acquisition. The source adapter ignores `NO_PROXY` and fails a request when the configured proxy cannot be used. Leave the variable empty for direct source traffic. Changing this setting never routes peer traffic.

## Verify before enabling downloads

1. Check gateway health and the VPN exit address from the gateway network namespace using a provider you trust. Compare against the expected VPN address. Verify DNS and IPv6 behavior on your own host.
2. Check **Settings → Sources & clients** for the configured source route and test the source. This label reports configuration only. It cannot certify a live VPN connection.
3. With no sensitive traffic active, interrupt the VPN tunnel while leaving the [gateway firewall](https://github.com/qdm12/gluetun-wiki/blob/main/faq/firewall.md) enabled. Confirm that a fresh external connection in that namespace fails. For the combined layout, confirm that a new external source test fails too. Restore the tunnel and repeat both checks. An already buffered video can keep playing during an outage.
4. Only after verification, enable scoped download submissions and use a public test torrent you have permission to share. Repeat the checks after VPN, Docker, firewall or host network changes.
