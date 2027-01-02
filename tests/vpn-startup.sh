#!/bin/sh
# Run ONLY inside the disposable gateway container using the command in docs/vpn.md.
set -eu
test -f /gateway && test ! -e /settings/gateway.json
test "$(ls /sys/class/net)" = lo
ip link add eth0 type dummy
ip addr add 192.0.2.2/24 dev eth0
ip link set eth0 up
ip route add default via 192.0.2.1
if [ "${CASK_TEST_IPV6:-}" = true ]; then
  ip -6 addr add 2001:db8:1::2/64 dev eth0 nodad
  ip -6 route add default via 2001:db8:1::1 dev eth0
  ip -6 route get 2001:db8:3::1 | grep -q 'dev eth0'
fi
mkdir -p /settings /profile
umask 077
export CASK_VPN_TOKEN="$(head -c 32 /dev/urandom | base64)"
provider=${1:-custom}
proto=${2:-wireguard}
if [ "$provider/$proto" = custom/wireguard ]; then
cat >/settings/gateway.json <<'JSON'
{"revision":1,"provider":"custom","protocol":"wireguard","routes":{"torrents":"vpn","sources":true,"feeds":true,"metadata":true},"profile":"[Interface]\nAddress=10.0.0.2/32\nPrivateKey=AQIDBAUGBwgJCgsMDQ4PEBESExQVFhcYGRobHB0eHyA=\n[Peer]\nPublicKey=IB8eHRwbGhkYFxYVFBMSERAPDg0MCwoJCAcGBQQDAgE=\nAllowedIPs=0.0.0.0/0\nEndpoint=198.51.100.7:51820\n"}
JSON
else
  # Fake credentials on a networkless gateway. Use the same settings and
  # start path as a restored installation. Never contact a real provider.
  case "$provider" in
    ''|*[!a-z]*) exit 1 ;;
  esac
  case "$proto" in
    openvpn) credentials='"username":"fixture","password":"fixture"' ;;
    wireguard)
      credentials='"private_key":"AQIDBAUGBwgJCgsMDQ4PEBESExQVFhcYGRobHB0eHyA="'
      case "$provider" in
        pia) credentials='"username":"fixture","password":"fixture","region":"Netherlands"' ;;
        nordvpn|protonvpn) ;;
        *) credentials="$credentials,"'"address":"10.0.0.2/32"' ;;
      esac
      if [ "$provider" = airvpn ]; then
        credentials="$credentials,"'"preshared_key":"IB8eHRwbGhkYFxYVFBMSERAPDg0MCwoJCAcGBQQDAgE="'
      fi ;;
    *) exit 1 ;;
  esac
  if [ "$provider/$proto" = pia/openvpn ]; then
    credentials="$credentials,"'"region":"Netherlands"'
  fi
  if [ "$provider/$proto" = custom/openvpn ]; then
    ca=$(awk '{printf "%s\\n",$0} /END CERTIFICATE/{exit}' /etc/ssl/certs/ca-certificates.crt)
    credentials="$credentials,"'"profile":"client\ndev tun\nproto udp\nremote 198.51.100.7 1194\nremote-cert-tls server\nauth-user-pass\n<ca>\n'"$ca"'</ca>\n"'
  fi
  cat >/settings/gateway.json <<JSON
{"revision":1,"provider":"$provider","protocol":"$proto","routes":{"torrents":"vpn","sources":true,"feeds":true,"metadata":true},$credentials}
JSON
fi
/gateway &
pid=$!
trap 'kill "$pid" 2>/dev/null || true' EXIT
assert_blocked() {
  for scope in torrents sources feeds metadata; do
    wget -SO- --header="Authorization: Bearer $CASK_VPN_TOKEN" "http://127.0.0.1:8094/v1/routes/$scope" 2>&1 | grep -q '503'
  done
}
# A missing route or broken ping would also look like a failed connection.
# Require the actual IPv6 output policy drop counter to increase.
ipv6_drops() {
  ip6tables -nvxL OUTPUT | awk 'NR==1 && $4=="DROP" {print $5}'
}
check_ipv6() {
  before=$(ipv6_drops)
  if ping -6 -I eth0 -c1 -W1 2001:db8:3::1 >/dev/null 2>&1; then exit 1; fi
  after=$(ipv6_drops)
  test "$after" -gt "$before"
  echo "PASS off-subnet IPv6 packet dropped"
}
started() {
  if [ "$proto" = openvpn ]; then
    pidof openvpn2.6 >/dev/null || pidof openvpn >/dev/null
  else
    ip link show tun0 >/dev/null 2>&1
  fi
}
if [ "$provider/$proto" = pia/wireguard ]; then
  for n in $(seq 1 30); do
    if wget -qO- --header="Authorization: Bearer $CASK_VPN_TOKEN" --header="X-Cask-Admin: true" http://127.0.0.1:8094/v1/vpn | grep -q 'PIA region directory'; then
      assert_blocked
      echo "PASS offline PIA WireGuard directory failure blocks all protected routes"
      exit 0
    fi
    sleep 1
  done
  exit 1
fi
check() {
  for n in $(seq 1 30); do
    kill -0 "$pid"
    if started && iptables -S OUTPUT | grep -q '^-P OUTPUT DROP'; then
      [ "$(pidof gluetun-entrypoint)" != "${previous:-}" ] || { sleep 1; continue; }
      wget -qO- --header="Authorization: Bearer $CASK_VPN_TOKEN" --header="X-Cask-Admin: true" http://127.0.0.1:8094/v1/vpn | grep -q '"managed":true'
      assert_blocked
      if [ "${CASK_TEST_IPV6:-}" = true ]; then check_ipv6; fi
      return
    fi
    sleep 1
  done
  echo 'Tunnel device or firewall unavailable' >&2
  exit 1
}
check
echo "PASS offline $provider $proto initialization, firewall and all protected routes blocked"
if [ "$provider/$proto" != custom/wireguard ]; then exit 0; fi
previous=$(pidof gluetun-entrypoint)
wget -qO- --header="Authorization: Bearer $CASK_VPN_TOKEN" --header="X-Cask-Admin: true" \
  --header="Content-Type: application/json" --post-data='{"revision":1,"action":"reconnect"}' \
  http://127.0.0.1:8094/v1/vpn/check | grep -q '"state":"connecting"'
check
echo "PASS offline reconnect with protected routes still blocked"
