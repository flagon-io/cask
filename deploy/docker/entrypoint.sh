#!/bin/sh
set -eu
case "$PUID" in ''|*[!0-9]*) echo "Invalid PUID" >&2; exit 1;; esac
case "$PGID" in ''|*[!0-9]*) echo "Invalid PGID" >&2; exit 1;; esac
umask "$UMASK"
mkdir -p /config /data
if [ "$(id -u)" -eq 0 ]; then
  case "${CASK_MODE:-all}" in
    all|web) chown "$PUID:$PGID" /config ;;
    discovery) chown "$PUID:$PGID" /discovery ;;
    notifications) chown "$PUID:$PGID" /notifications ;;
    acquisition) chown "$PUID:$PGID" /acquisition ;;
    catalog)
      if [ "${CASK_INTERNAL_TOKEN_FILE:-}" = "/internal/token" ]; then chown "$PUID:$PGID" /internal; fi
      if [ "${CASK_INTEGRATIONS_FILE:-}" = "/integrations/sources.json" ]; then chown "$PUID:$PGID" /integrations; fi ;;
  esac
  exec gosu "$PUID:$PGID" node /opt/cask/supervisor.mjs
fi
exec node /opt/cask/supervisor.mjs
