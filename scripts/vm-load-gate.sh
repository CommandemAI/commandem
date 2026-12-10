#!/bin/bash
# Source this file, then call `vm_load_gate <vm-name> <label>` before booting a Tart VM.
# Refuses (returns 75, "inconclusive: environment") when
#   - the 1-minute load average is at or above COMMANDEM_VM_MAX_LOAD (default 14), or
#   - two VMs are already running (macOS allows two) and <vm-name> is not one of them.
# A VM run on a saturated host measures the host, and a third VM cannot boot at all, so the
# gate fails closed: an unreadable load average is also a refusal.
# COMMANDEM_VM_GATE_WAIT=<seconds> waits for the condition to clear instead of refusing at once;
# after the wait it still refuses (75) and the message says how long it waited. Every script that
# boots a VM must call this gate (scripts/vm-load-gate-test.sh checks that). Test seams:
# COMMANDEM_VM_LOADAVG_CMD (fake load source printing `{ 1m 5m 15m }`), COMMANDEM_VM_GATE_POLL (seconds, default 20).
vm_load_gate() {
  local vm="$1" label="${2:-vm run}" max="${COMMANDEM_VM_MAX_LOAD:-14}"
  local start=$SECONDS wait_s="${COMMANDEM_VM_GATE_WAIT:-0}" poll="${COMMANDEM_VM_GATE_POLL:-20}"
  local deadline why load running vm_running left listing
  case "$wait_s" in ''|*[!0-9]*) wait_s=0 ;; esac
  deadline=$((start + wait_s))
  while :; do
    why=""
    load="$(${COMMANDEM_VM_LOADAVG_CMD:-/usr/sbin/sysctl -n vm.loadavg} 2>/dev/null | awk '{print $2}')"
    case "$load" in ''|*[!0-9.]*) why="could not read the 1-minute load average" ;;
      *) awk -v l="$load" -v m="$max" 'BEGIN{exit !(l+0 >= m+0)}' && why="1-minute load $load is at or above the limit $max" ;;
    esac
    if [ -z "$why" ]; then
      if listing="$(tart list 2>/dev/null)"; then
        running="$(printf '%s\n' "$listing" | awk '$1=="local" && $NF=="running" {n++} END {print n+0}')"
        vm_running="$(printf '%s\n' "$listing" | awk -v n="$vm" '$1=="local" && $2==n && $NF=="running" {found=1} END {print found+0}')"
        if [ "$vm_running" = 0 ] && [ "$running" -ge 2 ]; then
          why="two VMs are already running ($(printf '%s\n' "$listing" | awk '$1=="local" && $NF=="running" {print $2}' | tr '\n' ' '))"
        fi
      else
        why="could not list local Tart VMs"
      fi
    fi
    [ -z "$why" ] && return 0
    if [ $SECONDS -ge $deadline ]; then
      echo "commandem: $label REFUSED (inconclusive, exit 75): $why; waited $((SECONDS - start))s of COMMANDEM_VM_GATE_WAIT=$wait_s. Set COMMANDEM_VM_GATE_WAIT=<seconds> to wait longer." >&2
      return 75
    fi
    left=$((deadline - SECONDS)); [ "$left" -lt "$poll" ] && poll=$left
    sleep "$poll"; poll="${COMMANDEM_VM_GATE_POLL:-20}"
  done
}
