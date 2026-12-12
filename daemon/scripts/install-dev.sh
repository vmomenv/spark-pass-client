#!/usr/bin/env bash
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
DESTDIR="${DESTDIR:-}"
PREFIX="${PREFIX:-/usr}"
LIBDIR="${DESTDIR}${PREFIX}/lib/deepin-deepinid-daemon"
BINDIR="${DESTDIR}${PREFIX}/bin"
DBUSDIR="${DESTDIR}${PREFIX}/share/dbus-1/services"
SYSTEMDDIR="${DESTDIR}${PREFIX}/lib/systemd/user"

if [[ -z "$DESTDIR" && "$(id -u)" -ne 0 ]]; then
  echo "Please run with sudo (or set DESTDIR for a staged install)." >&2
  exit 1
fi

cd "$ROOT"
GO="${GO:-go}"
"$GO" build -trimpath -o "$ROOT/bin/spark-pass-deepin-sync-daemon" ./cmd/spark-pass-deepin-sync-daemon
"$GO" build -trimpath -o "$ROOT/bin/spark-pass-sync" ./cmd/spark-pass-sync

install -Dm755 "$ROOT/bin/spark-pass-deepin-sync-daemon" "$LIBDIR/deepin-deepinid-daemon"
install -Dm755 "$ROOT/bin/spark-pass-sync" "$BINDIR/spark-pass-sync"
install -Dm644 "$ROOT/data/com.deepin.sync.Daemon.service" "$DBUSDIR/com.deepin.sync.Daemon.service"
install -Dm644 "$ROOT/data/com.deepin.deepinid.service" "$DBUSDIR/com.deepin.deepinid.service"
install -Dm644 "$ROOT/data/spark-pass-deepin-sync.service" "$SYSTEMDDIR/spark-pass-deepin-sync.service"

echo "Installed Spark Pass sync daemon to ${DESTDIR:-/}"
