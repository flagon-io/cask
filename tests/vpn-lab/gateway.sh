#!/bin/sh
set -eu
test -z "$(ip route show default)"
ip route add default via 198.51.100.7
until test -f /setup/ready; do sleep 1; done
cat /setup/cert.pem >>/etc/ssl/certs/ca-certificates.crt
cp /setup/gateway.json /settings/
# Observe IPv4 DNS before Docker's loopback resolver can rewrite it.
# Count only. A test rule must never provide the protection being measured.
iptables -t raw -N DNS_OUTSIDE
for proto in udp tcp; do
  iptables -t raw -A OUTPUT ! -o tun0 ! -d 127.0.0.1 -p "$proto" --dport 53 -j DNS_OUTSIDE
done
iptables -t raw -A DNS_OUTSIDE -j RETURN
exec /gateway
