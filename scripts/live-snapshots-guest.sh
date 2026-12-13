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
diag="$live/diagnostics"; mkdir -p "$diag"
# Contention evidence: the installed release app auto-launches at guest login (login item)
# and shares the guest's 4 CPUs with the debug harness. Record what is running and the
# load per core for the whole run. GUEST_QUIT_INSTALLED=1 quits the installed app first
# (controlled variable for hang diagnosis).
{ date -u +%FT%TZ; /usr/sbin/sysctl -n hw.ncpu; ps -axo pid,etime,pcpu,rss,command | grep -i '[c]ommandem' | cut -c1-160; } > "$diag/processes-before.txt" 2>&1
if [ "${GUEST_QUIT_INSTALLED:-}" = 1 ]; then
  osascript -e 'tell application "Commandem" to quit' >/dev/null 2>&1
  pkill -f '/Applications/Commandem.app/' 2>/dev/null
  for _ in $(seq 1 20); do pgrep -f '/Applications/Commandem.app/' >/dev/null || break; sleep 1; done
  echo "guest: installed Commandem.app quit (GUEST_QUIT_INSTALLED=1)" >> "$diag/processes-before.txt"
  # let the boot-time load settle before the run starts
  for _ in $(seq 1 60); do l="$(uptime | sed 's/.*averages: *//; s/ .*//; s/,//')"; awk -v l="$l" 'BEGIN{exit !(l<1.5)}' && break; sleep 3; done
fi
# GUEST_STOP_MEDIAANALYSISD=1 (Mission m-aa38f554, arms C-E): keep mediaanalysisd stopped for the
# whole run. First try to boot out its user agent (it respawns under launchd, so the result is
# logged); if the agent will not go, a background `pkill -STOP` loop re-stops it every second.
# diagnostics/mediaanalysisd.log records what was tried; diagnostics/ps-1s.log is the per-second
# ps census (top CPU rows plus every mediaanalysisd/sample row) that the experiment reads as
# delivery proof: no mediaanalysisd row above 1% CPU around the mount.
stoppid=""
if [ "${GUEST_STOP_MEDIAANALYSISD:-}" = 1 ]; then
  uid0="$(id -u)"
  for label in com.apple.mediaanalysisd com.apple.mediaanalysisd.service; do
    launchctl bootout "gui/$uid0/$label" >> "$diag/mediaanalysisd.log" 2>&1 \
      && echo "bootout gui/$uid0/$label: ok" >> "$diag/mediaanalysisd.log" \
      || echo "bootout gui/$uid0/$label: failed (see above)" >> "$diag/mediaanalysisd.log"
  done
  sleep 1
  if pgrep -x mediaanalysisd >/dev/null; then
    echo "bootout did not remove it: falling back to a pkill -STOP loop (1 s)" >> "$diag/mediaanalysisd.log"
    ( while :; do pkill -STOP -x mediaanalysisd 2>/dev/null; sleep 1; done ) >/dev/null 2>&1 &
    stoppid=$!
  else
    echo "mediaanalysisd not running after bootout" >> "$diag/mediaanalysisd.log"
  fi
fi
# 1 s ps log around the mount (cheap enough to run always when asked; set GUEST_PS_LOG=1 or stopping).
pspid=""
if [ "${GUEST_PS_LOG:-}" = 1 ] || [ "${GUEST_STOP_MEDIAANALYSISD:-}" = 1 ]; then
  ( while :; do
      echo "== $(date -u +%FT%TZ)"
      ps -axo pid,state,pcpu,comm | awk 'NR>1 && ($3+0 >= 5 || $4 ~ /mediaanalysisd|\/sample$/)' | sort -k3 -nr | head -12
      sleep 1
    done ) > "$diag/ps-1s.log" 2>&1 &
  pspid=$!
fi
( while :; do echo "$(date -u +%FT%TZ) ncpu=$(/usr/sbin/sysctl -n hw.ncpu) $(uptime | sed 's/.*load averages: *//') installed_app=$(pgrep -f '/Applications/Commandem.app/Contents/MacOS' | wc -l | tr -d ' ')"; ps -axo pid,etime,pcpu,rss,command | grep -i '[c]ommandem' | cut -c1-160 > "$diag/processes-during-last.txt" 2>&1; sleep 5; done ) > "$diag/load.log" 2>&1 &
loadpid=$!
if [ "${CW_HARBOR:-}" = 1 ]; then
  # System appearance Dark: custom-drawn colors (the Plan mission list's textBackgroundColor blocks)
  # resolve against the SYSTEM appearance, not the window's, so a Light guest drew them grey.
  defaults write -g AppleInterfaceStyle -string Dark
  # Harbor demo fleet (staged from the host): give the pending approval a live owner process
  # in THIS guest, or the registry drops it. Also record whether the guest has git.
  sleep 7200 >/dev/null 2>&1 &
  cw_sleeper=$!
  cw_started="$(ps -p "$cw_sleeper" -o lstart= | sed 's/^ *//; s/ *$//')"
  sed -i '' -e "s|\"owner_pid\": [0-9]*|\"owner_pid\": $cw_sleeper|" -e "s|\"proc_started\": \"[^\"]*\"|\"proc_started\": \"$cw_started\"|" "$support/approvals/appr-h1.json" || exit 1
  ln -sfn "$HOME/go" "$root/cw-home/go"   # the app finds the commandem CLI under HOME/go/bin
  # Stand-in agent CLIs for the demo environment: the VM has none installed, so the profile menu would
  # list no accounts and chats would read "disconnected". Each answers --version and otherwise idles.
  mkdir -p "$root/cw-bin"
  for cli in claude codex agy; do
    printf '#!/bin/sh\ncase "$1" in --version|-v) echo "1.0.0 (demo stand-in)";; *) exec sleep 86400;; esac\n' > "$root/cw-bin/$cli"
    chmod +x "$root/cw-bin/$cli"
  done
  # Claude transcripts for the stalled session: the app may hand the CLI the real home rather than
  # the exported HOME, so mirror them there too (disposable VM; fleet paths only).
  # Re-assert transcript mtimes (the staged copy may not keep them; a fresh mtime reads as a live
  # session and suppresses the stalled state). Ages match scripts/demo_fleet.py: 48m, 2m, 4m.
  tp="$root/cw-home/.claude/projects"
  find "$tp" -name '7c1e2a90-*.jsonl' -exec touch -t "$(date -v-48M +%Y%m%d%H%M.%S)" {} +
  find "$tp" -name '5a7d0e11-*02.jsonl' -exec touch -t "$(date -v-2M +%Y%m%d%H%M.%S)" {} +
  find "$tp" -name '5a7d0e11-*04.jsonl' -exec touch -t "$(date -v-4M +%Y%m%d%H%M.%S)" {} +
  mkdir -p "$HOME/.claude/projects" && cp -Rp "$tp/." "$HOME/.claude/projects/"
  # The Admiral chat resumes the staged synthetic session: set its two app preferences in the demo
  # HOME (the guest's own defaults, never the owner's). Seeded by scripts/demo_fleet.py.
  if [ -f "$support/demo_fleet/admiral_defaults.sh" ]; then
    HOME="$root/cw-home" sh "$support/demo_fleet/admiral_defaults.sh" >> "$diag/cw-harbor.txt" 2>&1 || true
  fi
  { echo "== transcript mtimes"; find "$tp" -name '*.jsonl' -exec stat -f '%Sm %N' -t %H:%M:%S {} +; date +%H:%M:%S; } >> "$diag/cw-harbor.txt"
  { echo "git: $(command -v git || echo none)"; echo "sleeper: $cw_sleeper started=$cw_started"; } >> "$diag/cw-harbor.txt"
  # Evidence: what the CLI counts for the staged fleet, with the app's env and with the real home.
  for h in "$root/cw-home" "$HOME"; do
    echo "== HOME=$h" >> "$diag/cw-harbor.txt"
    HOME="$h" COMMANDEM_SUPPORT_DIR="$support" COMMANDEM_HOME="$support" COMMANDEM_TEMP_ATTENTION=1 \
      "$HOME/go/bin/commandem" inbox --next --json --no-prs 2>&1 | grep -E '"(kind|project)"' >> "$diag/cw-harbor.txt"
    HOME="$h" COMMANDEM_SUPPORT_DIR="$support" COMMANDEM_HOME="$support" COMMANDEM_TEMP_ATTENTION=1 \
      "$HOME/go/bin/commandem" stalled 2>&1 | head -5 >> "$diag/cw-harbor.txt"
  done
fi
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
  [ "${COMMANDEM_PLAN_MOUNT_HOST_GATE:-}" = 1 ] && echo "export COMMANDEM_PLAN_MOUNT_HOST_GATE=1"
  [ "${CW_HARBOR:-}" = 1 ] && echo "export HOME='$root/cw-home' COMMANDEM_TEMP_ATTENTION=1 PATH='$root/cw-bin':\"\$PATH\" COMMANDEM_CLAUDE_BIN='$root/cw-bin/claude'"
  [ -n "${COMMANDEM_BUILD_COMMIT:-}" ] && echo "export COMMANDEM_BUILD_COMMIT='$COMMANDEM_BUILD_COMMIT'"
  [ -n "${COMMANDEM_LIVE_SNAPSHOT_SEED_TURNS:-}" ] && echo "export COMMANDEM_LIVE_SNAPSHOT_SEED_TURNS='$COMMANDEM_LIVE_SNAPSHOT_SEED_TURNS'"
  [ -n "${COMMANDEM_LIVE_SNAPSHOT_PLANT:-}" ] && echo "export COMMANDEM_LIVE_SNAPSHOT_PLANT='$COMMANDEM_LIVE_SNAPSHOT_PLANT'"
  [ -n "${COMMANDEM_LIVE_SNAPSHOT_PLAN_COLLAPSED:-}" ] && echo "export COMMANDEM_LIVE_SNAPSHOT_PLAN_COLLAPSED='$COMMANDEM_LIVE_SNAPSHOT_PLAN_COLLAPSED'"
  [ -n "${COMMANDEM_HANG_NO_SAMPLE:-}" ] && echo "export COMMANDEM_HANG_NO_SAMPLE='$COMMANDEM_HANG_NO_SAMPLE'"
  [ -n "${COMMANDEM_DASH_STRIP_COLUMNS:-}" ] && echo "export COMMANDEM_DASH_STRIP_COLUMNS='$COMMANDEM_DASH_STRIP_COLUMNS'"
  [ -n "${COMMANDEM_LIVE_SNAPSHOT_MIN_STATES:-}" ] && echo "export COMMANDEM_LIVE_SNAPSHOT_MIN_STATES='$COMMANDEM_LIVE_SNAPSHOT_MIN_STATES'"
  [ -n "${COMMANDEM_LIVE_SNAPSHOT_ONLY:-}" ] && echo "export COMMANDEM_LIVE_SNAPSHOT_ONLY='$COMMANDEM_LIVE_SNAPSHOT_ONLY'"
  # Click-window capture knobs (COMMANDEM_CW_STATES, _ONLY_STATES, scroll offsets).
  for cw in COMMANDEM_CW_STATES COMMANDEM_CW_BRIDGE_CANDIDATES COMMANDEM_CW_ONLY_STATES COMMANDEM_CW_ONLY_COORDINATION COMMANDEM_CW_EXPAND_SQUADRON COMMANDEM_CW_OVERVIEW_SCROLL COMMANDEM_CW_DUAL_SCROLL COMMANDEM_CW_RETINA COMMANDEM_CW_SKIP_REVIEW COMMANDEM_CW_REVIEW_EXPANDED_ONLY COMMANDEM_CW_ONLY_COMPACT_DUAL; do
    [ -n "${!cw:-}" ] && echo "export $cw='${!cw}'"
  done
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
kill "$loadpid" 2>/dev/null
[ -n "$stoppid" ] && { kill "$stoppid" 2>/dev/null; pkill -CONT -x mediaanalysisd 2>/dev/null; }
[ -n "$pspid" ] && kill "$pspid" 2>/dev/null
# Hang evidence must survive the run (vm-run.sh fetches ./live): the watchdog's stack
# samples, its log, its restart marker, and any crash reports.
for f in hang_samples render_storms.log last_auto_restart; do [ -e "$support/$f" ] && cp -R "$support/$f" "$diag/" 2>/dev/null; done
mkdir -p "$diag/installed-app"
inst="$HOME/Library/Application Support/commandem"
for f in hang_samples render_storms.log; do [ -e "$inst/$f" ] && cp -R "$inst/$f" "$diag/installed-app/" 2>/dev/null; done
mkdir -p "$diag/crash-reports"
# Only reports written during THIS run (newer than the app wrapper, which is written just
# before the launch) and only Commandem's own: the first main run copied two 13.5 h old
# reports for other processes (Dock, a jetsam event) and called them hang diagnostics.
find "$HOME/Library/Logs/DiagnosticReports" /Library/Logs/DiagnosticReports -maxdepth 2 \
  \( -name '*ommandem*.ips' -o -name '*ommandem*.crash' -o -name '*ommandem*.hang' -o -name '*ommandem*.spin' \) \
  -newer "$root/app-wrapper.sh" -exec cp {} "$diag/crash-reports/" \; 2>/dev/null
# The app has exited by now, so grepping for it here always came back empty. Say so, list
# what is still running (top CPU) so the file is evidence, and keep the last in-run census.
{
  echo "== after run $(date -u +%FT%TZ): app status=$status killed=$killed"
  echo "-- commandem processes still alive (none expected):"
  ps -axo pid,etime,pcpu,rss,command | grep -i '[c]ommandem' | cut -c1-160
  echo "-- top CPU processes now:"
  ps -axo pid,etime,pcpu,rss,command | sort -k3 -nr | head -12 | cut -c1-160
  echo "-- last in-run census (processes-during-last.txt):"
  cat "$diag/processes-during-last.txt" 2>/dev/null
} > "$diag/processes-after.txt" 2>&1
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
