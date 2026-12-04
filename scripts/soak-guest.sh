#!/bin/bash
# Guest half of `make soak-vm`. Runs inside the Tart VM via scripts/vm-run.sh. Launches the
# debug app with COMMANDEM_SOAK=1 into the GUI session (launchctl asuser, as
# live-snapshots-guest.sh does) against the staged throwaway support dir. Output: ../soak-out.
# SOAK_PLANT=nopass: the app is not started, so there can be no PASS line (control).
# SOAK_PLANT=mainsleep: the app blocks its main thread 3 x 2.5 s; the soak must read FAIL.
set -u
[ "${COMMANDEM_IN_VM:-}" = 1 ] || { echo "commandem: soak-guest.sh runs only inside the VM (scripts/vm-run.sh)" >&2; exit 64; }
cd "$(dirname "$0")/.."
repo="$(pwd)"; root="$(cd .. && pwd)"
out="$root/soak-out"; support="$root/soak-support"
rm -rf "$out"; mkdir -p "$out"; rm -f "$root/app.status"
log="$out/soak.log"; : > "$log"
if [ "${SOAK_PLANT:-}" = nopass ]; then echo "guest: SOAK_PLANT=nopass, app not started" | tee -a "$log"; exit 1; fi
uid="$(id -u)"; user="$(id -un)"
{
  echo '#!/bin/sh'
  echo "export COMMANDEM_SOAK=1 COMMANDEM_SOAK_SECONDS='${SOAKSECS:-90}' COMMANDEM_SOAK_SESSIONS='${SOAKSESSIONS:-40}' COMMANDEM_SOAK_SECOND='${SOAKSECOND:-diff}'"
  [ "${SOAK_PLANT:-}" = mainsleep ] && echo "export COMMANDEM_SOAK_PLANT=mainsleep"
  echo "export COMMANDEM_SUPPORT_DIR='$support' COMMANDEM_HOME='$support' COMMANDEM_RENDER_NO_NOTIFY=1"
  echo "'$repo/menubar/.build/debug/CommandemMenuBar' > '$log' 2>&1"
  echo "echo \$? > '$root/app.status'"
} > "$root/soak-wrapper.sh"
chmod +x "$root/soak-wrapper.sh"
sudo -n launchctl asuser "$uid" sudo -n -u "$user" -H "$root/soak-wrapper.sh" &
launcher=$!
limit=$(( ${SOAKSECS:-90} + 300 ))
for _ in $(seq 1 "$limit"); do [ -s "$root/app.status" ] && break; sleep 1; done
if [ ! -s "$root/app.status" ]; then
  pkill -f "$repo/menubar/.build/debug/CommandemMenuBar" 2>/dev/null
  echo "commandem: guest TRUNCATED -- soak app killed after ${limit}s" >&2; status=1
else status="$(cat "$root/app.status")"; fi
wait "$launcher" 2>/dev/null
for f in render_storms.log hang_samples last_auto_restart; do [ -e "$support/$f" ] && cp -R "$support/$f" "$out/" 2>/dev/null; done
echo "guest: soak status=$status" >> "$out/guest-result.txt"
exit "$status"
