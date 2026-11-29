#!/bin/bash
# Only the VM runner invokes this inside the guest. Never alter host audio.
set -uo pipefail
[ "${COMMANDEM_IN_VM:-}" = 1 ] || { echo "commandem: vm-guest-audio runs only inside the VM" >&2; exit 64; }
settings="$(osascript -e 'set volume output volume 0' -e 'set volume with output muted' -e 'get volume settings')" || {
  echo "commandem: guest audio mute failed" >&2; exit 1;
}
case "$settings" in
  *"output volume:0,"*"output muted:true"*) echo "commandem: guest audio verified output_volume=0 output_muted=true" ;;
  *) echo "commandem: guest audio mute verification failed: expected zero output volume and muted output" >&2; exit 1 ;;
esac
