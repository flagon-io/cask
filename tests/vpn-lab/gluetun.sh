#!/bin/sh
# Only the fixture accepts an inbound seed. No external lists in the lab.
export FIREWALL_VPN_INPUT_PORTS=42069 BLOCK_MALICIOUS=off
exec /gluetun-real
