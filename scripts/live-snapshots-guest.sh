#!/bin/bash
# Guest half of `make live-snapshots-vm`: runs inside the Tart VM (via
# scripts/vm-run.sh), where taking key focus is harmless. Same harness as
# `make live-snapshots` with COMMANDEM_LIVE_SNAPSHOT_ACTIVATE=1, so the
# vm-only checks run for real instead of reporting SKIP.
#
# The app is launched into the user's GUI session with `launchctl asuser`, not
# from the bare SSH session, so window and screen-recording attribution match
# a real desktop launch.
#
# GUEST_MODE=full (default): the whole harness; exit status mirrors the Makefile.
# GUEST_MODE=activate-red: the control "an activating launch must go red": the
#   same launch watched by the external activation observer, which must report
#   VIOLATION. Exit 0 only when it does (control red as required).
# Output: ./live (PNGs, live-snapshots.log, guest-result.txt).
set -u
[ "${COMMANDEM_IN_VM:-}" = 1 ] || { echo "commandem: live-snapshots-guest.sh runs only inside the VM (scripts/vm-run.sh)" >&2; exit 64; }
cd "$(dirname "$0")/.."
repo="$(pwd)"; root="$(cd .. && pwd)"          # root = ~/commandem-vm/run
live="$root/live"; support="$root/live-support"; hang="${LIVEHANG:-2400}"
mode="${GUEST_MODE:-full}"
rm -rf "$live"; mkdir -p "$live"
rm -f "$root/app.pid" "$root/app.status"
# The fixture registry is seeded on the host and staged in (the guest may have no git).
if [ ! -d "$support/projects" ]; then
  rm -rf "$support"; mkdir -p "$support"
  ./scripts/soak-seed-registry.sh "$support" || exit 1
fi
log="$live/live-snapshots.log"; : > "$log"
uid="$(id -u)"; user="$(id -un)"

# Wrapper run inside the GUI session: records its pid and the app's exit status.
{
  echo '#!/bin/sh'
  echo "echo \$\$ > '$root/app.pid'"
  echo "export COMMANDEM_SUPPORT_DIR='$support' COMMANDEM_HOME='$support' COMMANDEM_LIVE_SNAPSHOT='$live' COMMANDEM_LIVE_SNAPSHOT_ACTIVATE=1"
  [ -n "${COMMANDEM_LIVE_SNAPSHOT_PLANT:-}" ] && echo "export COMMANDEM_LIVE_SNAPSHOT_PLANT='$COMMANDEM_LIVE_SNAPSHOT_PLANT'"
  [ -n "${COMMANDEM_LIVE_SNAPSHOT_MIN_STATES:-}" ] && echo "export COMMANDEM_LIVE_SNAPSHOT_MIN_STATES='$COMMANDEM_LIVE_SNAPSHOT_MIN_STATES'"
  [ -n "${COMMANDEM_LIVE_SNAPSHOT_ONLY:-}" ] && echo "export COMMANDEM_LIVE_SNAPSHOT_ONLY='$COMMANDEM_LIVE_SNAPSHOT_ONLY'"
  echo "'$repo/menubar/.build/debug/CommandemMenuBar' > '$log' 2>&1"
  echo "echo \$? > '$root/app.status'"
} > "$root/app-wrapper.sh"
chmod +x "$root/app-wrapper.sh"
sudo -n launchctl asuser "$uid" sudo -n -u "$user" -H "$root/app-wrapper.sh" &
launcher=$!
for _ in $(seq 1 50); do [ -s "$root/app.pid" ] && break; sleep 0.2; done
[ -s "$root/app.pid" ] || { echo "commandem: guest FAILED: the app wrapper never started in the GUI session (launchctl asuser $uid)" >&2; exit 1; }
apppid="$(cat "$root/app.pid")"

obs="$live/activation-observer.log"
if [ "$mode" = activate-red ]; then
  "$repo/menubar/.build/activation_observer" --root-pid "$apppid" --build-dir "$repo/menubar/.build" --out "$obs" --kill > "$obs.ready" 2>&1 &
  opid=$!
  for _ in $(seq 1 50); do grep -q READY "$obs.ready" 2>/dev/null && break; sleep 0.1; done
  grep -q READY "$obs.ready" || { echo "commandem: guest FAILED: activation observer did not start" >&2; exit 1; }
fi

killed=0
for _ in $(seq 1 "$hang"); do [ -s "$root/app.status" ] && break; sleep 1; done
if [ ! -s "$root/app.status" ]; then
  pkill -f "$repo/menubar/.build/debug/CommandemMenuBar" 2>/dev/null; killed=1; status=1
else
  status="$(cat "$root/app.status")"
fi
wait "$launcher" 2>/dev/null
n=$(ls -1 "$live"/*.png 2>/dev/null | wc -l | tr -d ' ')
echo "guest: mode=$mode states=$n status=$status killed=$killed" > "$live/guest-result.txt"

if [ "$mode" = activate-red ]; then
  kill -TERM "$opid" 2>/dev/null; sleep 1
  verdict="$(tail -1 "$obs" 2>/dev/null)"
  echo "guest: observer: $verdict" | tee -a "$live/guest-result.txt"
  case "$verdict" in *"VERDICT VIOLATION"*) echo "CONTROL activate-red: observer reported VIOLATION (red, as required)"; exit 0 ;; esac
  echo "CONTROL activate-red FAILED: an activating launch was not flagged ($verdict)" >&2; exit 1
fi
[ $killed = 1 ] && { echo "commandem: guest TRUNCATED -- killed after ${hang}s with $n state(s)" >&2; exit 1; }
exit "$status"
