#!/bin/sh
set -eu
case "$PUID" in ''|*[!0-9]*) echo "Invalid PUID" >&2; exit 1;; esac
case "$PGID" in ''|*[!0-9]*) echo "Invalid PGID" >&2; exit 1;; esac
umask "$UMASK"
mkdir -p /config /data
if [ "$(id -u)" -eq 0 ]; then
  chown "$PUID:$PGID" /config
  exec gosu "$PUID:$PGID" node /opt/cask/supervisor.mjs
fi
exec node /opt/cask/supervisor.mjs
