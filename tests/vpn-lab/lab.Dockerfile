FROM node:26.15.1-alpine
RUN apk add --no-cache wireguard-tools-wg iproute2 openvpn openssl iptables dnsmasq
WORKDIR /test
COPY tools/browser/torrent-peer.mjs tests/vpn-lab/lab.sh tests/vpn-lab/lab.mjs ./
ENTRYPOINT ["timeout","165","sh","lab.sh"]
