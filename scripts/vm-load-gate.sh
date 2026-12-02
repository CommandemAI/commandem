#!/bin/bash
# Source this file, then call `vm_load_gate <vm-name> <label>` before booting a Tart VM.
# Refuses (returns 75, "inconclusive: environment") when
#   - the 1-minute load average is at or above COMMANDEM_VM_MAX_LOAD (default 14), or
#   - two VMs are already running (macOS allows two) and <vm-name> is not one of them.
# A VM run on a saturated host measures the host, and a third VM cannot boot at all, so the
# gate fails closed: an unreadable load average is also a refusal.
# COMMANDEM_VM_GATE_WAIT=<seconds> waits for the condition to clear instead of refusing at once.
vm_load_gate() {
  local vm="$1" label="${2:-vm run}" max="${COMMANDEM_VM_MAX_LOAD:-14}"
  local deadline=$((SECONDS + ${COMMANDEM_VM_GATE_WAIT:-0})) why load running vm_running
  while :; do
    why=""
    load="$(/usr/sbin/sysctl -n vm.loadavg 2>/dev/null | awk '{print $2}')"
    case "$load" in ''|*[!0-9.]*) why="could not read the 1-minute load average" ;;
      *) awk -v l="$load" -v m="$max" 'BEGIN{exit !(l+0 >= m+0)}' && why="1-minute load $load is at or above the limit $max" ;;
    esac
    if [ -z "$why" ]; then
      running="$(tart list 2>/dev/null | awk '$1=="local" && $NF=="running"' | wc -l | tr -d ' ')"
      vm_running="$(tart list 2>/dev/null | awk -v n="$vm" '$1=="local" && $2==n && $NF=="running"' | wc -l | tr -d ' ')"
      if [ "$vm_running" = 0 ] && [ "${running:-0}" -ge 2 ]; then
        why="two VMs are already running ($(tart list 2>/dev/null | awk '$1=="local" && $NF=="running" {print $2}' | tr '\n' ' '))"
      fi
    fi
    [ -z "$why" ] && return 0
    if [ $SECONDS -ge $deadline ]; then
      echo "commandem: $label REFUSED (inconclusive, exit 75): $why. Set COMMANDEM_VM_GATE_WAIT=<seconds> to wait." >&2
      return 75
    fi
    sleep 20
  done
}
