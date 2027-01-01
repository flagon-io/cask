# Choose where torrent and source traffic goes

Cask can use [Gluetun](https://github.com/qdm12/gluetun) as a separate VPN gateway. This optional Docker setup needs Linux TUN support and grants network administration only to the gateway. Keep Plex, your browser, Cask and existing external clients on their own networks. Configure those clients independently.

| Goal | Configuration |
| --- | --- |
| Direct traffic | Standard Compose and the optional [torrent client](torrent.md) |
| Torrent peers and DHT through a VPN | Add `compose.vpn.yml` |
| Torrent peers plus Cask's Torznab, Newznab and RSS requests through a VPN | Add both VPN files in the order below |
| Only Cask's source requests through an existing proxy | Set `CASK_SOURCE_PROXY` on Cask or split Acquisition |

Source routing includes searches, feed reads and fetching release metadata from those adapters. It does not route TMDB, IRC, external downloaders or requests made by another server. If a local Prowlarr or FlareSolverr instance connects to trackers, configure **that instance** to use the VPN too. A proxy on Cask can only cover the connection from Cask to that service. The torrent plugin currently uses DHT and ignores tracker URLs.

## Choose a provider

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
