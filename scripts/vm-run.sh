#!/bin/bash
# Run a command inside the Tart QA VM so a GUI/UI test never touches the
# owner's desktop (owner directive 2026-11-28, "Never take the owner's desktop
# for UI test runs"). The VM boots headless (`tart run --no-graphics`), so no
# window appears on the host. Every step is bounded and fails with a message
# that names the step.
#
#   scripts/vm-run.sh [--bare] [--share NAME:HOSTPATH[:ro]]... [--stage-extra DIR]... [--fetch REMOTE:LOCALDIR]... [--env K=V]... [--run-timeout S] -- CMD...
#
# CMD runs in the guest at ~/commandem-vm/run/repo, a mini checkout holding the
# staged debug app (menubar/.build/debug/...), menubar/Resources/Info.plist and
# scripts/, with COMMANDEM_IN_VM=1 and HOME-relative go/bin/commandem. --fetch
# copies a path under ~/commandem-vm/run/ back into LOCALDIR (after the run,
# pass or fail). Build the debug app on the host first (through
# `commandem slot run`, see docs/testing.md); this script never builds Swift.
#
# --share mounts a host directory into a guest this run boots (tart --dir), visible in the
# guest at "/Volumes/My Shared Files/NAME" (swift-test-batch-vm shares Xcode read-only so the
# guest can run xctest). An existing lease can reuse the mounts the VM booted with.
#
# Environment:
#   COMMANDEM_TEST_VM       VM to use (alias COMMANDEM_VM_NAME; default commandem-tahoe27-qa, macOS 27;
#                           commandem-sequoia-qa is the macOS 15 alternative)
#   COMMANDEM_VM_USER       guest user (default admin)
#   COMMANDEM_VM_PASSWORD   guest password (default admin, the public default of
#                           the Cirrus base image; never printed)
#   COMMANDEM_QA_VM         pin a specific local VM instead of using the QA pool
#   COMMANDEM_VM_KEY        ssh private key for key-only guests. Default: if
#                           ~/Library/Application Support/commandem/vm-<name>/id_ed25519
#                           exists (<name> = VM name minus "commandem-" and "-qa"),
#                           that key is used and password auth is off.
#   COMMANDEM_VM_BOOT_TIMEOUT (180) COMMANDEM_VM_SSH_TIMEOUT (240)
#   COMMANDEM_VM_COPY_TIMEOUT (300) COMMANDEM_VM_STOP_TIMEOUT (90)
#   COMMANDEM_VM_LABEL      owner-record label (default: the command's basename)
#   COMMANDEM_VM_KEEP=1     leave the VM running when this run started it
#
# Exit: the guest command's status; 70 boot/ssh/copy/stop harness failures
# (each message starts "commandem: vm-run FAILED at <step>").
set -uo pipefail
here="$(cd "$(dirname "$0")" && pwd)"; repo="$(cd "$here/.." && pwd)"
# Owner record per VM (pid, start time, label, session): see vm-owner.sh. Absent in
# the guest copy of scripts/, where vm-run.sh is never run, so the source is soft.
[ -f "$here/vm-owner.sh" ] && . "$here/vm-owner.sh"
. "$here/vm-gate-guard.sh"
VMUSER="${COMMANDEM_VM_USER:-admin}"
BOOT_T="${COMMANDEM_VM_BOOT_TIMEOUT:-180}"; SSH_T="${COMMANDEM_VM_SSH_TIMEOUT:-240}"
COPY_T="${COMMANDEM_VM_COPY_TIMEOUT:-300}"; STOP_T="${COMMANDEM_VM_STOP_TIMEOUT:-90}"
RUN_T=1500
fetches=(); envs=(); extras=(); bare=0; shares=()
while [ $# -gt 0 ]; do
  case "$1" in
    --fetch) fetches+=("${2:?--fetch REMOTE:LOCALDIR}"); shift 2 ;;
    --env) envs+=("${2:?--env K=V}"); shift 2 ;;
    --stage-extra) extras+=("${2:?--stage-extra DIR}"); shift 2 ;;
    --run-timeout) RUN_T="${2:?}"; shift 2 ;;
    --bare) bare=1; shift ;;
    --share) shares+=(--dir "${2:?--share NAME:HOSTPATH[:ro]}"); shift 2 ;;
    --) shift; break ;;
    *) echo "commandem: vm-run: unknown option $1 (use -- before the command)" >&2; exit 2 ;;
  esac
done
[ $# -gt 0 ] || { echo "commandem: vm-run: no command after --" >&2; exit 2; }
cmd=("$@")

fail() { echo "commandem: vm-run FAILED at $1: $2" >&2; exit 70; }
# bounded SECS cmd... : run with a wall-clock limit (no GNU timeout on macOS); 124 on expiry.
bounded() { local s="$1"; shift; perl -e '$SIG{ALRM}=sub{kill "TERM",-$$;exit 124}; alarm shift; setpgrp(0,0); exec @ARGV or exit 127' "$s" "$@"; }

work="$(mktemp -d /tmp/commandem-vm-run.XXXXXX)"
askpass="$work/askpass.sh"
printf '#!/bin/sh\nprintf "%%s\\n" "${COMMANDEM_VM_PASSWORD:-admin}"\n' > "$askpass"; chmod 700 "$askpass"
started_vm=0; vmpid=""; VM=""
cleanup() {
  if [ "$started_vm" = 1 ] && [ "${COMMANDEM_VM_KEEP:-}" = 1 ]; then
    command -v vm_owner_keep >/dev/null && vm_owner_keep
  else
    command -v vm_owner_remove >/dev/null && vm_owner_remove
  fi
  if [ "$started_vm" = 1 ] && [ "${COMMANDEM_VM_KEEP:-}" != 1 ]; then
    bounded "$STOP_T" tart stop "$VM" >/dev/null 2>&1 \
      || echo "commandem: vm-run WARNING: tart stop $VM did not finish in ${STOP_T}s; check 'tart list'" >&2
    [ -n "$vmpid" ] && kill "$vmpid" 2>/dev/null
  fi
  rm -rf "$work"
  vm_gate_release
}
trap cleanup EXIT
trap 'exit 129' HUP
trap 'exit 130' INT
trap 'exit 143' TERM

command -v tart >/dev/null || fail preflight "tart is not installed (brew install cirruslabs/cli/tart)"
if ! vm_gate_inherited; then
  vm_gate_slot yield || exit 1
  . "$here/vm-load-gate.sh"
  vm_load_gate "$(vm_gate_pin)" vm-run || exit $?
  vm_gate_acquire_pool || exit $?
fi
VM="$COMMANDEM_VM_LEASE_NAME"

vmkey="${COMMANDEM_VM_KEY:-}"
if [ -z "$vmkey" ]; then
  short="${VM#commandem-}"; short="${short%-qa}"
  [ "$VM" != commandem-tahoe27-qa-2 ] || short=tahoe27
  cand="$HOME/Library/Application Support/commandem/vm-$short/id_ed25519"
  [ -f "$cand" ] && vmkey="$cand"
fi
sshopts=(-o ConnectTimeout=10 -o ServerAliveInterval=15 -o ServerAliveCountMax=4
         -o StrictHostKeyChecking=no -o UserKnownHostsFile=/dev/null -o LogLevel=ERROR)
if [ -n "$vmkey" ]; then
  [ -f "$vmkey" ] || fail preflight "COMMANDEM_VM_KEY=$vmkey does not exist"
  sshopts+=(-o IdentitiesOnly=yes -i "$vmkey" -o PasswordAuthentication=no -o BatchMode=yes)
else
  sshopts+=(-o PubkeyAuthentication=no -o PreferredAuthentications=password,keyboard-interactive)
fi
vssh() { SSH_ASKPASS="$askpass" SSH_ASKPASS_REQUIRE=force DISPLAY=none ssh "${sshopts[@]}" "$VMUSER@$ip" "$@"; }

tart list 2>/dev/null | awk -v n="$VM" '$1=="local" && $2==n {f=1} END{exit !f}' \
  || fail preflight "VM '$VM' does not exist locally (tart list). Set COMMANDEM_QA_VM."

# --- boot (headless) ---
state="$(tart list 2>/dev/null | awk -v n="$VM" '$1=="local" && $2==n {print $NF}')"
if [ "$state" = running ]; then
  [ "${COMMANDEM_VM_LEASE_STOPPED:-0}" = 0 ] || fail boot "$VM started outside the reserved run"
  echo "commandem: vm-run: $VM already running; reusing it and leaving it running"
  command -v vm_owner_write >/dev/null && vm_owner_write "$VM" "${COMMANDEM_VM_LABEL:-${cmd[0]##*/}}" 1
else
  # macOS allows two running VMs; another lane (for example the Pathem lane's
  # sequoia-qa) may hold both slots. Wait for a free one instead of failing.
  slot_deadline=$((SECONDS + ${COMMANDEM_VM_SLOT_TIMEOUT:-1800})); announced=0
  running_vms() { tart list 2>/dev/null | awk '$1=="local" && $NF=="running" {print $2}' | tr '\n' ' '; }
  while :; do
    while [ "$(tart list 2>/dev/null | awk '$1=="local" && $NF=="running"' | wc -l | tr -d ' ')" -ge 2 ]; do
      [ $SECONDS -lt $slot_deadline ] || fail vm-slot "both Tart VM slots stayed taken for ${COMMANDEM_VM_SLOT_TIMEOUT:-1800}s: $(running_vms)"
      [ $announced = 1 ] || { echo "commandem: vm-run: both VM slots are taken ($(running_vms)); waiting for one to free up"; announced=1; }
      sleep 15
    done
    echo "commandem: vm-run: booting $VM headless (timeout ${BOOT_T}s)"
    nohup tart run --no-graphics ${shares[@]+"${shares[@]}"} "$VM" > "$work/tart-run.log" 2>&1 &
    vmpid=$!
    sleep 6
    if kill -0 "$vmpid" 2>/dev/null; then
      started_vm=1
      command -v vm_owner_write >/dev/null && vm_owner_write "$VM" "${COMMANDEM_VM_LABEL:-${cmd[0]##*/}}" 0
      break
    fi
    # tart exited at once. A slot race with another lane is retried; anything else is a real failure.
    if grep -q 'exceeds the system limit' "$work/tart-run.log" 2>/dev/null; then
      [ $SECONDS -lt $slot_deadline ] || fail vm-slot "both Tart VM slots stayed taken: $(running_vms)"
      echo "commandem: vm-run: lost the slot race to another lane; waiting"; announced=1; sleep 15; continue
    fi
    fail boot "tart run exited immediately: $(tail -3 "$work/tart-run.log" 2>/dev/null | tr '\n' ' ')"
  done
  ip=""
  ip="$(bounded "$BOOT_T" tart ip --wait "$BOOT_T" "$VM" 2>/dev/null)" \
    || fail boot "no IP for $VM within ${BOOT_T}s. tart run log: $(tail -3 "$work/tart-run.log" 2>/dev/null | tr '\n' ' ') (macOS allows 2 running VMs; check 'tart list')"
fi
[ -n "${ip:-}" ] || ip="$(bounded 30 tart ip "$VM" 2>/dev/null)" || fail boot "$VM is running but has no IP"

# --- ssh ---
echo "commandem: vm-run: waiting for ssh on $ip (timeout ${SSH_T}s)"
deadline=$((SECONDS + SSH_T)); ok=0
while [ $SECONDS -lt $deadline ]; do
  if vssh true >/dev/null 2>&1; then ok=1; break; fi
  if [ -n "$vmpid" ] && ! kill -0 "$vmpid" 2>/dev/null; then fail boot "the VM process exited while waiting for ssh: $(tail -3 "$work/tart-run.log" 2>/dev/null | tr '\n' ' ')"; fi
  sleep 3
done
[ $ok = 1 ] || fail ssh "ssh to $VMUSER@$ip unreachable after ${SSH_T}s (wrong COMMANDEM_VM_PASSWORD, or the guest has not finished booting)"
# A real, unlocked desktop session must exist or no window can be created.
# ssh comes up before autologin finishes, so give the session time to appear.
gui_deadline=$((SECONDS + ${COMMANDEM_VM_GUI_TIMEOUT:-180})); gui_why=""
while :; do
  if ! vssh 'pgrep -q Finder || pgrep -q Dock' >/dev/null 2>&1; then gui_why="the guest has no logged-in desktop session (no Finder/Dock). Log the guest user in (autologin) and retry."
  elif ! vssh '[ "$(stat -f %Su /dev/console)" = "$(id -un)" ]' >/dev/null 2>&1; then gui_why="the console session does not belong to $VMUSER (logged out or at the login window). Log in and retry."
  elif ! vssh '! ioreg -n Root -d1 -a | grep -q CGSSessionScreenIsLocked && ! pgrep -q ScreenSaverEngine' >/dev/null 2>&1; then gui_why="the guest screen is locked or the screensaver is running. Unlock it (or disable lock/screensaver in the guest) and retry."
  else gui_why=""; break; fi
  [ $SECONDS -lt $gui_deadline ] || fail gui-session "$gui_why"
  sleep 4
done

# --- stage and copy in ---
stage="$work/stage"; mkdir -p "$stage/repo/menubar/.build/debug" "$stage/repo/menubar/Resources" "$stage/go/bin"
dbg="$repo/menubar/.build/debug"
if [ "$bare" = 1 ]; then
  # --bare: no debug app and no CLI build; the command brings its own payload via --stage-extra
  # (packaged-app install checks stage a built Commandem.app, not the SwiftPM debug binary).
  cp -R "$repo/scripts" "$stage/repo/scripts"
else
  [ -x "$dbg/CommandemMenuBar" ] || fail stage "no debug app at $dbg/CommandemMenuBar. Build it first: commandem slot run --label vm-debug-build -- ./menubar/swiftpm.sh build -c debug"
  cp "$dbg/CommandemMenuBar" "$stage/repo/menubar/.build/debug/"
  cp -R "$dbg"/*.bundle "$dbg"/*.framework "$stage/repo/menubar/.build/debug/" 2>/dev/null
  # libswiftCompatibilitySpan is back-deployed: older macOS has no copy in /usr/lib/swift.
  span="$(ls /Applications/Xcode.app/Contents/Developer/Toolchains/XcodeDefault.xctoolchain/usr/lib/swift-*/macosx/libswiftCompatibilitySpan.dylib 2>/dev/null | head -1)"
  [ -n "$span" ] && cp "$span" "$stage/repo/menubar/.build/debug/"
  [ -x "$repo/menubar/.build/activation_observer" ] && cp "$repo/menubar/.build/activation_observer" "$stage/repo/menubar/.build/"
  cp "$repo/menubar/Resources/Info.plist" "$stage/repo/menubar/Resources/"
  cp -R "$repo/scripts" "$stage/repo/scripts"
  if [ -n "${COMMANDEM_VM_CLI:-}" ]; then cp "$COMMANDEM_VM_CLI" "$stage/go/bin/commandem"
  else (cd "$repo" && bounded 300 go build -o "$stage/go/bin/commandem" ./cmd/commandem) \
         || fail stage "go build of the commandem CLI failed (or set COMMANDEM_VM_CLI to a prebuilt arm64 binary)"; fi
fi
extra_names=()
for x in ${extras[@]+"${extras[@]}"}; do cp -R "$x" "$stage/$(basename "$x")" && extra_names+=("$(basename "$x")") || fail stage "could not stage extra $x"; done
echo "commandem: vm-run: copying $(du -sh "$stage" | cut -f1) into the guest (timeout ${COPY_T}s)"
# A freshly booted guest can drop a connection (banner timeout) while it is still settling: retry.
prep_ok=0
for _try in 1 2 3 4 5 6; do
  if vssh 'mkdir -p ~/commandem-vm/archive ~/go/bin; [ -d ~/commandem-vm/run ] && mv ~/commandem-vm/run ~/commandem-vm/archive/run-$(date +%Y%m%dT%H%M%S); ls -1dt ~/commandem-vm/archive/run-* 2>/dev/null | tail -n +4 | xargs rm -rf; mkdir -p ~/commandem-vm/run' 2>/dev/null; then prep_ok=1; break; fi
  sleep 10
done
[ $prep_ok = 1 ] || fail copy-in "could not prepare ~/commandem-vm/run in the guest after 6 tries"
EXTRA_NAMES="${extra_names[*]:-}" bounded "$COPY_T" bash -c 'tar cf - -C "$1" repo ${EXTRA_NAMES:-} | SSH_ASKPASS="$2" SSH_ASKPASS_REQUIRE=force DISPLAY=none ssh "${@:4}" "$3" "tar xf - -C ~/commandem-vm/run"' _ "$stage" "$askpass" "$VMUSER@$ip" "${sshopts[@]}" \
  || fail copy-in "copying the staged app into the guest failed or exceeded ${COPY_T}s"
bounded 60 bash -c 'tar cf - -C "$1/go" bin | SSH_ASKPASS="$2" SSH_ASKPASS_REQUIRE=force DISPLAY=none ssh "${@:4}" "$3" "tar xf - -C ~/go"' _ "$stage" "$askpass" "$VMUSER@$ip" "${sshopts[@]}" \
  || fail copy-in "copying the commandem CLI into the guest failed"
vssh 'xattr -cr ~/commandem-vm/run >/dev/null 2>&1; codesign --force --sign - ~/commandem-vm/run/repo/menubar/.build/debug/CommandemMenuBar >/dev/null 2>&1; true'
# Every gate runs silently in the guest; the host never calls osascript.
vssh 'env COMMANDEM_IN_VM=1 bash ~/commandem-vm/run/repo/scripts/vm-guest-audio.sh' \
  || fail guest-audio "could not mute and verify guest output before the test run"

# --- run ---
envstr="COMMANDEM_IN_VM=1"
for e in ${envs[@]+"${envs[@]}"}; do envstr+=" $(printf '%q' "$e")"; done
quoted="$(printf '%q ' "${cmd[@]}")"
echo "commandem: vm-run: running in the guest (timeout ${RUN_T}s): ${cmd[*]}"
bounded "$RUN_T" bash -c 'SSH_ASKPASS="$1" SSH_ASKPASS_REQUIRE=force DISPLAY=none ssh "${@:4}" "$2" "cd ~/commandem-vm/run/repo && env $3"' _ "$askpass" "$VMUSER@$ip" "$envstr $quoted" "${sshopts[@]}"
rc=$?
[ $rc = 124 ] && echo "commandem: vm-run FAILED at run: the guest command exceeded ${RUN_T}s and was stopped" >&2

# --- fetch back (even after a failed run) ---
for f in ${fetches[@]+"${fetches[@]}"}; do
  remote="${f%%:*}"; local_dir="${f#*:}"
  mkdir -p "$local_dir"
  bounded "$COPY_T" bash -c 'SSH_ASKPASS="$1" SSH_ASKPASS_REQUIRE=force DISPLAY=none ssh "${@:5}" "$2" "tar cf - -C ~/commandem-vm/run/$3 ." | tar xf - -C "$4"' _ "$askpass" "$VMUSER@$ip" "$remote" "$local_dir" "${sshopts[@]}" \
    || echo "commandem: vm-run FAILED at copy-out: could not fetch $remote into $local_dir" >&2
done
exit $rc
