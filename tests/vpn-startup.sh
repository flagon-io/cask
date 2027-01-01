#!/bin/sh
# Run ONLY inside the disposable gateway container using the command in docs/vpn.md.
set -eu
test -f /gateway && test ! -e /settings/gateway.json
test "$(ls /sys/class/net)" = lo
ip link add eth0 type dummy
ip addr add 192.0.2.2/24 dev eth0
ip link set eth0 up
ip route add default via 192.0.2.1
mkdir -p /settings /profile
umask 077
export CASK_VPN_TOKEN="$(head -c 32 /dev/urandom | base64)"
cat >/settings/gateway.json <<'JSON'
{"revision":1,"provider":"custom","protocol":"wireguard","routes":{"torrents":"vpn","sources":true,"feeds":true,"metadata":true},"profile":"[Interface]\nAddress=10.0.0.2/32\nPrivateKey=AQIDBAUGBwgJCgsMDQ4PEBESExQVFhcYGRobHB0eHyA=\n[Peer]\nPublicKey=IB8eHRwbGhkYFxYVFBMSERAPDg0MCwoJCAcGBQQDAgE=\nAllowedIPs=0.0.0.0/0\nEndpoint=198.51.100.7:51820\n"}
JSON
/gateway &
pid=$!
trap 'kill "$pid" 2>/dev/null || true' EXIT
check() {
  for n in $(seq 1 30); do
    kill -0 "$pid"
    if ip link show tun0 >/dev/null 2>&1 && iptables -S OUTPUT | grep -q '^-P OUTPUT DROP'; then
      [ "$(pidof gluetun-entrypoint)" != "${previous:-}" ] || { sleep 1; continue; }
      wget -qO- --header="Authorization: Bearer $CASK_VPN_TOKEN" --header="X-Cask-Admin: true" http://127.0.0.1:8094/v1/vpn | grep -q '"managed":true'
      wget -SO- --header="Authorization: Bearer $CASK_VPN_TOKEN" http://127.0.0.1:8094/v1/routes/torrents 2>&1 | grep -q '503'
      return
    fi
    sleep 1
  done
  echo 'Tunnel device or firewall unavailable' >&2
  exit 1
}
check
previous=$(pidof gluetun-entrypoint)
echo "PASS offline WireGuard initialization, firewall and suspended torrent route"
wget -qO- --header="Authorization: Bearer $CASK_VPN_TOKEN" --header="X-Cask-Admin: true" \
  --header="Content-Type: application/json" --post-data='{"revision":1,"action":"reconnect"}' \
  http://127.0.0.1:8094/v1/vpn/check | grep -q '"state":"connecting"'
check
echo "PASS offline reconnect with protected routes still blocked"
