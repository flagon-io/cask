#!/bin/sh
# Run from the repository root with the two managed images already built.
set -eu
project="cask-vpn-lab-$(openssl rand -hex 6)"
lab() {
  docker compose -p "$project" -f tests/vpn-lab/compose.yml "$@"
}
cleanup() {
  lab down --volumes --timeout 3
}
trap cleanup EXIT
for protocol in wireguard openvpn; do
  export LAB_PROTOCOL="$protocol"
  lab up --build -d
  result=$(docker wait "$(lab ps -aq lab)")
  lab logs
  test "$result" = 0
  lab exec -T vpn iptables -t raw -nvxL DNS_OUTSIDE | grep -E '^[[:space:]]*0[[:space:]]+0[[:space:]]+RETURN'
  echo "PASS no IPv4 DNS requests outside the tunnel or local resolver"
  cleanup
done
trap - EXIT
