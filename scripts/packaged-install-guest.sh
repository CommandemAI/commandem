#!/bin/bash
# Guest half of scripts/packaged-install-check-vm.sh (runs inside the Tart VM via vm-run.sh
# --bare). Payload: ../payload/Commandem.app. Output: ../pkg-out/ (result.txt, sw_vers.txt,
# preflight.txt, run-N/{app.log,census.txt,...}).
#
# Aliveness is judged on the PID of the child this script launched, never on a path match: a
# second Commandem (the guest auto-launches one at login) makes the app's singleton guard exit
# the test instance with status 0 by design, and that must not read as a crash or as "alive".
# Knobs (env): RUNS=N repeat the launch smoke N times in this boot (default 1);
#   ISOLATE_SUPPORT=1 give the app a private COMMANDEM_SUPPORT_DIR (set INSIDE the wrapper,
#     because sudo strips the environment) so the singleton lock cannot collide with anything;
#   HANG_RECOVER_OFF=1 sets COMMANDEM_HANG_RECOVER_SECONDS=0 (freeze-recovery exit off);
#   SKIP_LOGIN_ITEM_DISABLE=1 RED control: keep the old preflight (stop once, leave the app installed
#     so the next boot auto-launches it); a reboot-then-check run must then show the boot-time
#     instance running at preflight.
#   KEEP_INSTALLED=1 leave /Applications/Commandem.app in place after the run.
#   PREEXISTING=1 positive control: do NOT stop other instances, start one with `open` first
#     and require the check to go red the same way a handoff does.
set -u
[ "${COMMANDEM_IN_VM:-}" = 1 ] || { echo "commandem: packaged-install-guest.sh runs only inside the VM" >&2; exit 64; }
cd "$(dirname "$0")/.."
root="$(cd .. && pwd)"; out="$root/pkg-out"; rm -rf "$out"; mkdir -p "$out"
res="$out/result.txt"; : > "$res"
note() { echo "$*" | tee -a "$res"; }
fail() { note "FAIL $1"; exit 1; }
sw_vers > "$out/sw_vers.txt" 2>&1
note "sw_vers: $(tr '\n' ' ' < "$out/sw_vers.txt")"
dest="/Applications/Commandem.app"
uid="$(id -u)"; user="$(id -un)"
real_support="$HOME/Library/Application Support/commandem"
census() { ps -axo pid,ppid,lstart,command | grep -E 'Contents/MacOS/Commandem|[C]ommandem.app' | grep -v grep; }
locks() { lsof 2>/dev/null | grep -E 'ui\.lock|singleton\.lock' ; }

# --- who auto-launches Commandem in this guest? (evidence for the preflight line) ---
{
  echo "== census at script start"; census
  echo "== locks held at script start"; locks
  echo "== sfltool dumpbtm (commandem)"; sudo -n sfltool dumpbtm 2>&1 | grep -i -B2 -A6 commandem | head -40
  echo "== loginwindow TALAppsToRelaunchAtLogin"; defaults -currentHost read com.apple.loginwindow TALAppsToRelaunchAtLogin 2>&1 | grep -i -B3 -A3 commandem | head -20
  echo "== uptime"; uptime
} > "$out/preflight.txt" 2>&1

stop_all() {
  pkill -x Commandem 2>/dev/null; for _ in $(seq 1 10); do pgrep -x Commandem > /dev/null || break; sleep 1; done
  pkill -9 -x Commandem 2>/dev/null; sleep 1
}
pf() { echo "$*" | tee -a "$out/preflight.txt" >> "$res"; }
if [ "${PREEXISTING:-}" = 1 ]; then
  :
elif [ "${SKIP_LOGIN_ITEM_DISABLE:-}" = 1 ]; then
  # RED control: the pre-fix preflight.
  if pgrep -x Commandem > /dev/null; then stop_all; pf "preflight: boot-time instance was running ($(sed -n '2p' "$out/preflight.txt" | tr -s ' ')); stopped once, login item NOT disabled (SKIP_LOGIN_ITEM_DISABLE=1)"
  else pf "preflight: no instance running at script start (login item NOT disabled)"; fi
else
  # Disable the login item for this guest, then prove nothing is running and nothing holds the locks.
  # What works here: sfltool resetbtm needs interactive authorization (denied over ssh, hangs on a
  # GUI prompt) and System Events login items time out (no Automation grant), and the BTM database is
  # not edited by hand. So: (1) clear the app's own "launch at login wanted" preference so it does not
  # re-register itself, (2) stop every instance, (3) remove the installed bundle, so a login launch has
  # nothing to open (it is reinstalled below for the check and removed again at exit). The BTM entry
  # itself stays (dangling) in the guest.
  if pgrep -x Commandem > /dev/null; then pf "preflight: boot-time instance was running ($(sed -n '2p' "$out/preflight.txt" | tr -s ' ')); stopping it"; fi
  pf "login item before: $(sudo -n sfltool dumpbtm 2>/dev/null | grep -i -A8 'Name: Commandem' | grep -E 'Disposition|URL' | tr -s ' ' | tr '\n' ';')"
  pf "login item before: app pref loginItem.wanted=$(defaults read com.scarcrux.commandem.menubar loginItem.wanted 2>&1 | head -1)"
  defaults write com.scarcrux.commandem.menubar loginItem.wanted -bool false
  stop_all
  sudo -n rm -rf "$dest"
  left="$(pgrep -x Commandem | tr '\n' ' ')"; held="$(locks)"
  if [ -n "$left" ] || [ -n "$held" ]; then pf "FAIL preflight: after disabling, Commandem still running ($left) or locks held ($held)"; fail "preflight: could not clear Commandem and its locks"; fi
  pf "login item disabled for this guest: loginItem.wanted=false, bundle removed from /Applications, BTM entry untouched. Verified: no Commandem process, no ui.lock/singleton.lock holder."
fi
if [ "${KEEP_INSTALLED:-}" != 1 ] && [ "${SKIP_LOGIN_ITEM_DISABLE:-}" != 1 ]; then
  trap 'stop_all; sudo -n rm -rf "$dest"; sync; sudo -n sync; sleep 3; echo "cleanup: Commandem stopped and /Applications/Commandem.app removed and flushed to disk with sync (the VM is stopped right after; an unflushed delete came back at the next boot)" >> "$res"' EXIT
fi
sudo -n rm -rf "$dest"; sudo -n ditto "$root/payload/Commandem.app" "$dest" || fail "install: copy to /Applications failed"
sudo -n xattr -cr "$dest" 2>/dev/null
note "install: ok ($dest)"
if codesign --verify --deep --strict "$dest" > "$out/codesign.txt" 2>&1; then note "codesign: verified"
else fail "codesign: verify failed: $(head -2 "$out/codesign.txt" | tr '\n' ' ')"; fi
exe="$dest/Contents/MacOS/$(/usr/libexec/PlistBuddy -c 'Print :CFBundleExecutable' "$dest/Contents/Info.plist" 2>/dev/null)"
bid="$(/usr/libexec/PlistBuddy -c 'Print :CFBundleIdentifier' "$dest/Contents/Info.plist" 2>/dev/null)"
[ -x "$exe" ] || fail "launch: no executable at $exe"

if [ "${PREEXISTING:-}" = 1 ]; then
  sudo -n launchctl asuser "$uid" sudo -n -u "$user" -H /usr/bin/open -a "$dest"
  sleep 8
  note "control: started a first instance with open; census: $(census | wc -l | tr -d ' ') process(es)"
fi

# One launch-and-quit smoke. Returns 0 on pass; on any failure prints the evidence and returns 1.
run_once() {
  local n="$1" rd="$out/run-$n" pid="" st="" support="" sentinel
  mkdir -p "$rd"; rm -f "$root/app.pid" "$root/app.status"
  [ "${ISOLATE_SUPPORT:-}" = 1 ] && support="$root/support-$n" && mkdir -p "$support"
  sentinel="$rd/.start"; touch "$sentinel"
  {
    echo '#!/bin/sh'
    [ -n "$support" ] && echo "export COMMANDEM_SUPPORT_DIR='$support' COMMANDEM_HOME='$support'"
    [ "${HANG_RECOVER_OFF:-}" = 1 ] && echo "export COMMANDEM_HANG_RECOVER_SECONDS=0"
    echo "'$exe' > '$rd/app.log' 2>&1 &"
    echo "echo \$! > '$root/app.pid'"
    echo "wait \$!; echo \$? > '$root/app.status'"
  } > "$root/pkg-wrapper.sh"; chmod +x "$root/pkg-wrapper.sh"
  { echo "== census before launch"; census; echo "== locks before launch"; locks; } > "$rd/before.txt" 2>&1
  sudo -n launchctl asuser "$uid" sudo -n -u "$user" -H "$root/pkg-wrapper.sh" &
  local launcher=$!
  for _ in $(seq 1 50); do [ -s "$root/app.pid" ] && break; sleep 0.2; done
  pid="$(cat "$root/app.pid" 2>/dev/null)"
  [ -n "$pid" ] || { note "FAIL launch: run $n: the wrapper never started in the GUI session"; return 1; }
  local died=""
  for i in $(seq 1 15); do
    sleep 1
    if [ -s "$root/app.status" ] || ! kill -0 "$pid" 2>/dev/null; then died="$i"; break; fi
  done
  if [ -n "$died" ]; then
    sleep 1; st="$(cat "$root/app.status" 2>/dev/null || echo unknown)"
    {
      echo "== app.log"; cat "$rd/app.log"
      echo "== instance-guard.log tail (real support dir)"; tail -8 "$real_support/instance-guard.log" 2>&1
      [ -n "$support" ] && { echo "== instance-guard.log tail (isolated)"; tail -8 "$support/instance-guard.log" 2>&1; }
      echo "== census after exit"; census
      echo "== locks after exit"; locks
    } > "$rd/census.txt" 2>&1
    local why="no signature in app.log"
    grep -qi 'another instance' "$rd/app.log" "$rd/census.txt" 2>/dev/null && why="singleton signature: another instance"
    note "FAIL launch: run $n: pid $pid exited by itself after ${died}s with status $st ($why)"
    sed 's/^/    /' "$rd/census.txt" | head -40 | tee -a "$res" > /dev/null
    wait "$launcher" 2>/dev/null; return 1
  fi
  note "launch: run $n: pid $pid alive after 15s (bundle id $bid)"
  osascript -e "tell application id \"$bid\" to quit" > /dev/null 2>&1
  for _ in $(seq 1 40); do [ -s "$root/app.status" ] && break; sleep 1; done
  if [ ! -s "$root/app.status" ]; then kill -TERM "$pid" 2>/dev/null; sleep 3; wait "$launcher" 2>/dev/null; note "FAIL quit: run $n: no exit within 40s of a graceful quit"; return 1; fi
  wait "$launcher" 2>/dev/null
  st="$(cat "$root/app.status")"
  note "quit: run $n: exit status $st"
  local crash; crash="$(find "$HOME/Library/Logs/DiagnosticReports" /Library/Logs/DiagnosticReports -maxdepth 2 \( -name '*ommandem*.ips' -o -name '*ommandem*.crash' \) -newer "$sentinel" 2>/dev/null | head -3)"
  [ -z "$crash" ] || { cp $crash "$rd/" 2>/dev/null; note "FAIL crash: run $n: report written during the run: $(basename "$(echo "$crash" | head -1)")"; return 1; }
  [ "$st" = 0 ] || { note "FAIL quit: run $n: nonzero exit status $st after a graceful quit"; return 1; }
  return 0
}

runs="${RUNS:-1}"; pass=0; bad=0
for n in $(seq 1 "$runs"); do
  [ "${PREEXISTING:-}" != 1 ] && [ "$n" -gt 1 ] && stop_all
  if run_once "$n"; then pass=$((pass + 1)); else bad=$((bad + 1)); fi
done
note "runs: $runs, passed $pass, failed $bad"
[ "$bad" = 0 ] || exit 1
note "PASS launch-and-quit smoke"
exit 0
