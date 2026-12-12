#!/usr/bin/env bash
set -euo pipefail

DESTDIR="${DESTDIR:-}"
PREFIX="${PREFIX:-/usr}"

if [[ -z "$DESTDIR" && "$(id -u)" -ne 0 ]]; then
  echo "Please run with sudo (or set DESTDIR)." >&2
  exit 1
fi

rm -f "${DESTDIR}${PREFIX}/lib/deepin-deepinid-daemon/deepin-deepinid-daemon"
rm -f "${DESTDIR}${PREFIX}/bin/spark-pass-sync"
rm -f "${DESTDIR}${PREFIX}/share/dbus-1/services/com.deepin.sync.Daemon.service"
rm -f "${DESTDIR}${PREFIX}/share/dbus-1/services/com.deepin.deepinid.service"
rm -f "${DESTDIR}${PREFIX}/lib/systemd/user/spark-pass-deepin-sync.service"

echo "Removed Spark Pass sync daemon."
