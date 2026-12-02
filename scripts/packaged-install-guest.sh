#!/bin/bash
# Guest half of scripts/packaged-install-check-vm.sh (runs inside the Tart VM via vm-run.sh
# --bare). Payload: ../payload/Commandem.app. Output: ../pkg-out/{sw_vers.txt,result.txt,app.log}.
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
# A previously installed Commandem may auto-launch at guest login (login item); the app is a
# singleton, so a second copy would exit 0 at once and the smoke would measure the wrong process.
if pgrep -x Commandem > /dev/null; then
  pkill -x Commandem; for _ in $(seq 1 10); do pgrep -x Commandem > /dev/null || break; sleep 1; done
  pkill -9 -x Commandem 2>/dev/null
  note "preflight: stopped a running Commandem left over in the guest"
fi
[ -d "$root/payload/Commandem.app" ] || fail "payload: no Commandem.app was copied in"
sudo -n rm -rf "$dest"; sudo -n ditto "$root/payload/Commandem.app" "$dest" || fail "install: copy to /Applications failed"
sudo -n xattr -cr "$dest" 2>/dev/null
note "install: ok ($dest)"
if codesign --verify --deep --strict "$dest" > "$out/codesign.txt" 2>&1; then note "codesign: verified"
else fail "codesign: verify failed: $(head -2 "$out/codesign.txt" | tr '\n' ' ')"; fi
exe="$dest/Contents/MacOS/$(/usr/libexec/PlistBuddy -c 'Print :CFBundleExecutable' "$dest/Contents/Info.plist" 2>/dev/null)"
bid="$(/usr/libexec/PlistBuddy -c 'Print :CFBundleIdentifier' "$dest/Contents/Info.plist" 2>/dev/null)"
[ -x "$exe" ] || fail "launch: no executable at $exe"
uid="$(id -u)"; user="$(id -un)"
mark="$out/.start"; touch "$mark"
rm -f "$root/app.pid" "$root/app.status"
{
  echo '#!/bin/sh'
  echo "echo \$\$ > '$root/app.pid'"
  echo "exec_status=0; '$exe' > '$out/app.log' 2>&1; echo \$? > '$root/app.status'"
} > "$root/pkg-wrapper.sh"; chmod +x "$root/pkg-wrapper.sh"
sudo -n launchctl asuser "$uid" sudo -n -u "$user" -H "$root/pkg-wrapper.sh" &
launcher=$!
for _ in $(seq 1 50); do [ -s "$root/app.pid" ] && break; sleep 0.2; done
[ -s "$root/app.pid" ] || fail "launch: the wrapper never started in the GUI session"
alive=0
for _ in $(seq 1 40); do pgrep -f "$exe" > /dev/null && { alive=1; break; }; [ -s "$root/app.status" ] && break; sleep 1; done
[ $alive = 1 ] || fail "launch: the app is not running (exit status $(cat "$root/app.status" 2>/dev/null || echo none); log: $(tail -2 "$out/app.log" 2>/dev/null | tr '\n' ' '))"
sleep 15
[ -s "$root/app.status" ] && fail "launch: the app exited by itself within 15s (status $(cat "$root/app.status"))"
note "launch: running after 15s (bundle id $bid)"
osascript -e "tell application id \"$bid\" to quit" > /dev/null 2>&1
for _ in $(seq 1 40); do [ -s "$root/app.status" ] && break; sleep 1; done
if [ ! -s "$root/app.status" ]; then pkill -TERM -f "$exe"; sleep 3; note "quit: graceful quit did not finish in 40s; sent TERM"; wait "$launcher" 2>/dev/null; fail "quit: app did not exit on a graceful quit"; fi
wait "$launcher" 2>/dev/null
st="$(cat "$root/app.status")"
note "quit: app exit status $st"
crash="$(find "$HOME/Library/Logs/DiagnosticReports" /Library/Logs/DiagnosticReports -maxdepth 2 \( -name '*ommandem*.ips' -o -name '*ommandem*.crash' \) -newer "$mark" 2>/dev/null | head -3)"
[ -z "$crash" ] || { cp $crash "$out/" 2>/dev/null; fail "crash report written during the run: $(basename "$(echo "$crash" | head -1)")"; }
[ "$st" = 0 ] || fail "quit: nonzero exit status $st after a graceful quit"
note "PASS launch-and-quit smoke"
exit 0
