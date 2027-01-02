#!/bin/sh
set -eu
test -z "$(ip route show default)"
test ! -e /setup/ready
umask 077
chown 1000:1000 /state
case "$PROTOCOL" in
wireguard)
  wg genkey >/tmp/server.key
  wg genkey >/tmp/client.key
  ip link add tun0 type wireguard
  ip address add 10.2.0.1/24 dev tun0
  wg set tun0 listen-port 51820 private-key /tmp/server.key peer "$(wg pubkey </tmp/client.key)" allowed-ips 10.2.0.2/32
  ip link set tun0 up
  cat >/tmp/profile <<EOF
[Interface]
Address=10.2.0.2/32
PrivateKey=$(cat /tmp/client.key)
[Peer]
PublicKey=$(wg pubkey </tmp/server.key)
AllowedIPs=0.0.0.0/0
Endpoint=198.51.100.7:51820
EOF
  ;;
openvpn)
  openssl req -new -x509 -newkey rsa:2048 -nodes -days 1 -subj /CN=lab-ca -keyout ca.key -out ca.crt 2>/dev/null
  for name in server client; do
    openssl req -new -newkey rsa:2048 -nodes -subj "/CN=$name" -keyout "$name.key" -out "$name.csr" 2>/dev/null
    printf 'keyUsage=digitalSignature,keyEncipherment\nextendedKeyUsage=%sAuth\n' "$name" >extensions
    openssl x509 -req -in "$name.csr" -CA ca.crt -CAkey ca.key -CAcreateserial -days 1 -extfile extensions -out "$name.crt"
  done
  openvpn --daemon --dev tun0 --proto udp --port 51820 --topology subnet --server 10.2.0.0 255.255.255.0 \
    --dh none --ca ca.crt --cert server.crt --key server.key --push "redirect-gateway def1" --keepalive 10 120
  until ip link show tun0 >/dev/null 2>&1; do sleep 1; done
  cat >/tmp/profile <<EOF
client
dev tun
proto udp
remote 198.51.100.7 51820
remote-cert-tls server
nobind
<ca>
$(cat ca.crt)
</ca>
<cert>
$(cat client.crt)
</cert>
<key>
$(cat client.key)
</key>
EOF
  ;;
*) exit 1 ;;
esac
# Serve every upstream in this namespace. No forwarding to real destinations.
for ip in 203.0.113.1 1.1.1.1 1.0.0.1 8.8.8.8; do
  ip address add "$ip/32" dev lo
done
openssl req -new -x509 -newkey rsa:2048 -nodes -days 1 -subj /CN=fixture \
  -addext 'subjectAltName=DNS:api.ipify.org,DNS:cloudflare-dns.com,DNS:one.one.one.one,DNS:cloudflare.com,DNS:github.com,IP:1.1.1.1,IP:1.0.0.1' \
  -keyout /tmp/server.pem -out /setup/cert.pem 2>/dev/null
# Count any DNS, proxy or peer traffic arriving outside the encrypted tunnel.
iptables -N OUTSIDE
iptables -I INPUT -i eth0 -m conntrack --ctstate NEW ! -p udp -j OUTSIDE
iptables -I INPUT -i eth0 -p udp ! --dport 51820 -j OUTSIDE
iptables -I FORWARD -i eth0 -j OUTSIDE
iptables -A OUTSIDE -j DROP
dnsmasq --log-queries --log-facility=/tmp/dns.log --no-resolv --no-hosts --port=53 --address=/#/203.0.113.1 --interface=tun0 --interface=lo --bind-interfaces
exec node lab.mjs
