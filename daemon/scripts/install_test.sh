#!/usr/bin/env bash
set -euo pipefail
ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
STAGE="$(mktemp -d)"
trap 'rm -rf "$STAGE"' EXIT
DESTDIR="$STAGE" "$ROOT/scripts/install-dev.sh" >/dev/null
test -x "$STAGE/usr/lib/deepin-deepinid-daemon/deepin-deepinid-daemon"
file "$STAGE/usr/lib/deepin-deepinid-daemon/deepin-deepinid-daemon" | grep -q ELF
test -f "$STAGE/usr/share/dbus-1/services/com.deepin.sync.Daemon.service"
grep -q 'Exec=/usr/lib/deepin-deepinid-daemon/deepin-deepinid-daemon' "$STAGE/usr/share/dbus-1/services/com.deepin.sync.Daemon.service"
test -f "$STAGE/usr/share/dbus-1/services/com.deepin.deepinid.service"
test -x "$STAGE/usr/bin/spark-pass-sync"
test -f "$STAGE/usr/lib/systemd/user/spark-pass-deepin-sync.service"
test ! -e "$STAGE/usr/lib/deepin-deepinid-daemon/.env"
echo "install test passed"
