#!/bin/bash
# Guard for `make live-snapshots-vm`: one gate run per VM at a time. Source this file and call
#   vm_gate_acquire <vm-name>    (returns 0 and holds the lock, or prints why and returns 1)
# Two runs on one VM collided on 2026-11-29: the second reused the first's running VM and the
# first's cleanup then stopped it under the second. Two detections:
#   1. a lock directory /tmp/commandem-vm-gate-<vm>.lock holding the owner's pid (this script);
#   2. any other process whose command line matches $VM_GATE_PGREP_PATTERN (default
#      live-snapshots-vm.sh), which also catches an older run without a lock.
#      Registered waiters cannot own the VM and must not block one another.
# Pool-aware callers use vm_gate_acquire_pool after yielding the slot and checking load.
# COMMANDEM_VM_GATE_WAIT=<seconds> waits for a guest instead of refusing at once.
# The slot runner owns these pipes. Acknowledgment is required in both directions:
# a VM waiter may yield its build slot, but must regain admission before Swift.
vm_gate_slot() {
  [ "${COMMANDEM_SLOT_CONTROL:-}" = 1 ] || return 0
  local reply
  if ! printf '%s\n' "$1" >&4 || ! IFS= read -r reply <&5 || [ "$reply" != ok ]; then
    echo "commandem: VM gate could not $1 the build slot; refusing to continue." >&2
    return 1
  fi
}

vm_gate_is_waiter() {
  local waiters="$1" pid="$2" started waiting_since
  waiting_since="$(cat "$waiters/$pid" 2>/dev/null)" || return 1
  started="$(ps -o lstart= -p "$pid" 2>/dev/null)" || return 1
  [ -n "$started" ] && [ "$waiting_since" = "$started" ]
}

# The inherited lease lets a wrapper reserve a guest before building, then
# hand that exact guest to vm-run without acquiring a second lock.
vm_gate_inherited() {
  local vm="${COMMANDEM_VM_LEASE_NAME:-}" owner="${COMMANDEM_VM_LEASE_PID:-}"
  [ -n "$vm" ] && [ -n "$owner" ] || return 1
  [ "$(cat "${VM_GATE_LOCK_DIR:-/tmp}/commandem-vm-gate-$vm.lock/pid" 2>/dev/null)" = "$owner" ] &&
    kill -0 "$owner" 2>/dev/null
}

vm_gate_pin() { printf '%s\n' "${COMMANDEM_QA_VM:-${COMMANDEM_TEST_VM:-${COMMANDEM_VM_NAME:-${1:-}}}}"; }

vm_gate_acquire_pool() {
  local pin vm lock left
  pin="$(vm_gate_pin)"
  local wait="${COMMANDEM_VM_GATE_WAIT:-0}"
  local candidates=(commandem-tahoe27-qa commandem-tahoe27-qa-2)
  [ -z "$pin" ] || candidates=("$pin")
  case "$wait" in ''|*[!0-9]*) wait=0 ;; esac
  local deadline=$((SECONDS + wait))
  while :; do
    for vm in "${candidates[@]}"; do
      case "$vm" in ''|*[!a-zA-Z0-9._-]*) continue ;; esac
      lock="${VM_GATE_LOCK_DIR:-/tmp}/commandem-vm-gate-$vm.lock"
      vm_gate_reap "$lock"
      mkdir "$lock" 2>/dev/null || continue
      VM_GATE_HELD="$lock"
      if ! printf '%s\n' "$$" > "$lock/pid"; then
        vm_gate_release
        return 1
      fi
      # Check Tart while holding the reservation. Standalone or older
      # runners may already have booted a guest without holding this lock.
      if ! tart list | awk -v vm="$vm" '$1=="local" && $2==vm && $NF=="stopped" {found=1} END{exit !found}'; then
        vm_gate_release
        continue
      fi
      export COMMANDEM_VM_LEASE_NAME="$vm" COMMANDEM_VM_LEASE_PID="$$" COMMANDEM_VM_LEASE_STOPPED=1
      echo "commandem: reserved QA VM $vm" >&2
      if ! vm_gate_slot resume; then
        vm_gate_release
        return 1
      fi
      return 0
    done
    if [ "$SECONDS" -ge "$deadline" ]; then
      echo "commandem: VM gate REFUSED (exit 75): no stopped, unlocked QA VM (${candidates[*]}). Set COMMANDEM_VM_GATE_WAIT to wait." >&2
      return 75
    fi
    left=$((deadline - SECONDS))
    if [ "$left" -gt 5 ]; then left=5; fi
    [ "$left" -le 0 ] || sleep "$left"
  done
}

# Serialize stale-lock removal, and leave unpublished owners alone.
vm_gate_reap() {
  local lock="$1" owner
  owner="$(cat "$lock/pid" 2>/dev/null)" || return 0
  case "$owner" in ''|*[!0-9]*) return 0 ;; esac
  if ! kill -0 "$owner" 2>/dev/null && mkdir "$lock.reap" 2>/dev/null; then
    if [ "$(cat "$lock/pid" 2>/dev/null)" = "$owner" ]; then
      rm -rf "$lock"
    fi
    rmdir "$lock.reap"
  fi
}

vm_gate_acquire() {
  local vm="$1" lock="${VM_GATE_LOCK_DIR:-/tmp}/commandem-vm-gate-$1.lock"
  local pat="${VM_GATE_PGREP_PATTERN:-live-snapshots-vm.sh}"
  local deadline=$((SECONDS + ${COMMANDEM_VM_GATE_WAIT:-0})) why=""
  local waiters="${VM_GATE_LOCK_DIR:-/tmp}/commandem-vm-gate-waiters"
  local marker="$waiters/$$" started
  vm_gate_slot yield || return 1
  started="$(ps -o lstart= -p "$$")" || return 1
  [ -n "$started" ] && mkdir -p "$waiters" && printf '%s\n' "$started" > "$marker" || return 1
  while :; do
    why=""
    if [ -d "$lock" ]; then
      local owner; owner="$(cat "$lock/pid" 2>/dev/null)"
      vm_gate_reap "$lock"
      [ ! -d "$lock" ] || why="lock $lock is held by pid ${owner:-pending}"
    fi
    if [ -z "$why" ]; then
      local other executable parent
      while IFS= read -r other; do
        [ "$other" = "$$" ] && continue
        # Slot wrappers can mention a VM script in argv without executing it.
        executable="$(ps -o comm= -p "$other" 2>/dev/null)" || continue
        case "${executable##*/}" in bash|sh|zsh) ;; *) continue ;; esac
        vm_gate_is_waiter "$waiters" "$other" && continue
        # A waiting shell's command substitution can retain the same argv.
        parent="$(ps -o ppid= -p "$other" 2>/dev/null | tr -d '[:space:]')"
        [ "$parent" = "$$" ] && continue
        [ -n "$parent" ] && vm_gate_is_waiter "$waiters" "$parent" && continue
        why="another live-snapshots-vm run is active (pid $other)"
        break
      done < <(pgrep -f "$pat" 2>/dev/null)
    fi
    if [ -z "$why" ] && mkdir "$lock" 2>/dev/null; then
      echo "$$" > "$lock/pid"
      VM_GATE_HELD="$lock"
      export COMMANDEM_VM_LEASE_NAME="$vm" COMMANDEM_VM_LEASE_PID="$$" COMMANDEM_VM_LEASE_STOPPED=0
      rm -f "$marker"
      if ! vm_gate_slot resume; then
        vm_gate_release
        return 1
      fi
      return 0
    fi
    [ -z "$why" ] && why="could not take $lock"
    if [ $SECONDS -ge $deadline ]; then
      rm -f "$marker"
      echo "commandem: live-snapshots-vm REFUSED: $why. One gate run per VM ($vm); wait for it to finish, or set COMMANDEM_VM_GATE_WAIT=<seconds> to wait." >&2
      return 1
    fi
    sleep 5
  done
}
vm_gate_release() { [ -n "${VM_GATE_HELD:-}" ] && rm -rf "$VM_GATE_HELD"; VM_GATE_HELD=""; }
