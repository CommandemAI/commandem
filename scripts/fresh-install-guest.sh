#!/bin/bash
# Guest half of scripts/fresh-install-vm.sh. Runs inside the QA VM from ~/commandem-vm/run/repo,
# with the payload (Commandem.dmg or Commandem.app) staged in ../payload. Never posts HID events.
set -uo pipefail
root="$(cd .. && pwd)"; out="$root/fresh-out"; rm -rf "$out"; mkdir -p "$out"
res="$out/result.txt"; : > "$res"
failed=0
pf() { echo "PASS $*" >> "$res"; }
info() { echo "INFO $*" >> "$res"; }
fail() { echo "FAIL $*" >> "$res"; failed=1; }
user="$(id -un)"; uid="$(id -u)"
dest="/Applications/Commandem.app"
sw_vers > "$out/sw_vers.txt"

cat > "$out/cannot.txt" <<'TXT'
Assert the setup card and the Bridge empty state by element: the QA image has no Accessibility grant, so the run records the window image (window-latest.png) for a person or reviewer to read, not a programmatic verdict.
Click through setup or any first-run button: HID posting is denied in the guest (CGPreflightPostEventAccess=false; SIP on, TCC.db read-only even to root); owner decision filed on Mission #802.
Run as a brand-new macOS user: a new account has no GUI session in a headless VM until someone logs in, so this uses the logged-in QA user with an empty support dir and the app's saved preferences deleted.
Gatekeeper's first-open dialog for a downloaded (quarantined) app: answering it needs a click, so the run records spctl's assessment instead.
Real agent sign-in: the QA image has no provider accounts, so agent detection is limited to which CLIs the guest has and what the app logs about them.
TXT

# 1. Install: from the DMG when given one.
sudo -n rm -rf "$dest"
if [ -f "$root/payload/Commandem.dmg" ]; then
  mnt="$root/dmg"; mkdir -p "$mnt"
  hdiutil attach -nobrowse -readonly -mountpoint "$mnt" "$root/payload/Commandem.dmg" > "$out/hdiutil.txt" 2>&1 || fail "install: hdiutil attach failed (hdiutil.txt)"
  src="$(ls -d "$mnt"/*.app 2>/dev/null | head -1)"
  if [ -n "$src" ] && sudo -n ditto "$src" "$dest"; then pf "install: copied $(basename "$src") from the DMG to /Applications"
  else fail "install: no app in the DMG, or the copy failed"; fi
  hdiutil detach "$mnt" >> "$out/hdiutil.txt" 2>&1 || info "install: DMG detach failed (hdiutil.txt)"
else
  if sudo -n ditto "$root/payload/Commandem.app" "$dest"; then pf "install: copied the app bundle to /Applications (stand-in, no DMG given)"
  else fail "install: copy to /Applications failed"; fi
fi
trap 'pkill -x Commandem 2>/dev/null; sudo -n rm -rf "$dest"; sync' EXIT
if codesign --verify --deep --strict "$dest" > "$out/codesign.txt" 2>&1; then pf "codesign: verified"
else fail "codesign: verify failed (codesign.txt)"; fi
if spctl --assess -vv --type exec "$dest" > "$out/spctl.txt" 2>&1; then pf "gatekeeper: spctl accepts the app"
else info "gatekeeper: spctl rejects it ($(tail -1 "$out/spctl.txt")); expected for a non-notarized stand-in, a release-gate failure for the notarized DMG"; fi
bid="$(defaults read "$dest/Contents/Info.plist" CFBundleIdentifier 2>/dev/null)"
info "bundle: $bid $(defaults read "$dest/Contents/Info.plist" CFBundleShortVersionString 2>/dev/null) commit $(defaults read "$dest/Contents/Info.plist" CommandemGitCommit 2>/dev/null)"

# 2. Fresh state: an empty support dir and no saved preferences for the bundle id.
support="$root/fresh-support"; rm -rf "$support"; mkdir -p "$support"
# `defaults delete` alone left the domain readable in the first dry run (cfprefsd keeps a cached
# copy), so remove the plist files too and restart this user's cfprefsd before checking.
if defaults read "$bid" >/dev/null 2>&1; then
  defaults delete "$bid" >/dev/null 2>&1
  rm -f "$HOME/Library/Preferences/$bid.plist" "$HOME"/Library/Preferences/ByHost/"$bid".*.plist
  killall -u "$user" cfprefsd 2>/dev/null; sleep 1
  info "prefs: an earlier $bid domain existed in the guest and was deleted (plist removed, cfprefsd restarted)"
fi
keys="$(defaults read "$bid" 2>/dev/null | grep -c ' = ')"
if [ "${keys:-0}" -gt 0 ]; then fail "prefs: $bid still has $keys keys before launch"; else pf "prefs: no saved preferences before launch"; fi
: > "$out/agent-clis.txt"
for cli in claude codex gemini agy grok; do
  p="$(command -v "$cli" 2>/dev/null)"; echo "$cli=${p:-absent}" >> "$out/agent-clis.txt"
done
info "agent CLIs on the guest PATH: $(tr '\n' ' ' < "$out/agent-clis.txt")"

# 3. Launch into the GUI session with the fresh support dir.
cat > "$root/fresh-wrapper.sh" <<WRAP
#!/bin/bash
export COMMANDEM_SUPPORT_DIR='$support' COMMANDEM_HOME='$support'
exec "$dest/Contents/MacOS/Commandem" > "$out/app.log" 2>&1
WRAP
chmod +x "$root/fresh-wrapper.sh"
sudo -n launchctl asuser "$uid" sudo -n -u "$user" -H "$root/fresh-wrapper.sh" &
sleep 25
pid="$(pgrep -x Commandem | head -1)"
if [ -n "$pid" ]; then pf "launch: running after 25s (pid $pid)"; else fail "launch: not running after 25s (app.log)"; fi

# 4. First-run state without HID: the app's own window capture, the files first run made, log lines.
sudo -n launchctl asuser "$uid" sudo -n -u "$user" -H /usr/bin/open -g "commandem://diagnostics/capture-window"
sleep 6
shot="$(find "$support" -name 'window-latest.png' 2>/dev/null | head -1)"
if [ -n "$shot" ] && cp "$shot" "$out/window-latest.png"; then pf "capture: first-run window recorded (window-latest.png)"
else info "capture: no window-latest.png (the self-capture route wrote none; see app.log)"; fi
# What holds keyboard focus on first run (class of the key window's first responder).
sudo -n launchctl asuser "$uid" sudo -n -u "$user" -H /usr/bin/open -g "commandem://diagnostics/input-state"
sleep 3
istate="$(find "$support" -name 'input-state.log' 2>/dev/null | head -1)"
if [ -n "$istate" ] && cp "$istate" "$out/input-state.log"; then
  info "focus: $(grep -o 'firstResponder=[^ ]*' "$out/input-state.log" | tail -1)"
else info "focus: no input-state.log written"; fi
( cd "$support" && find . -maxdepth 3 | sort ) > "$out/support-after-first-run.txt"
info "support: first run created $(($(wc -l < "$out/support-after-first-run.txt") - 1)) entries (support-after-first-run.txt)"
grep -iE "setup|first.?run|onboard|agent|detect|claude|codex|gemini" "$out/app.log" 2>/dev/null | head -40 > "$out/app-first-run-lines.txt"
info "log: $(wc -l < "$out/app-first-run-lines.txt" | tr -d ' ') setup/agent lines (app-first-run-lines.txt)"

# 5. Quit gracefully and look for a crash report.
if [ -n "$pid" ]; then
  kill -TERM "$pid"
  for _ in $(seq 1 20); do kill -0 "$pid" 2>/dev/null || break; sleep 0.5; done
  if kill -0 "$pid" 2>/dev/null; then fail "quit: still running 10s after SIGTERM"; kill -9 "$pid"; else pf "quit: exited after SIGTERM"; fi
fi
crashes="$(find "$HOME/Library/Logs/DiagnosticReports" -name 'Commandem*' -newer "$root/fresh-wrapper.sh" 2>/dev/null)"
if [ -z "$crashes" ]; then pf "crash: no new crash report"
else fail "crash: new crash report(s)"; for c in $crashes; do cp "$c" "$out/"; done; fi
exit $failed
