#!/bin/bash
# Wrapper around scripts/activation_observer.swift (see its header).
#   activation_observer.sh build
#   activation_observer.sh start <root-pid> <build-dir> <log>   # returns once READY; fails if the observer cannot start
#   activation_observer.sh stop <log>                           # exit 0 GREEN, 3 VIOLATION, 2 INCONCLUSIVE (also: observer died)
set -u
here="$(cd "$(dirname "$0")" && pwd)"; repo="$(cd "$here/.." && pwd)"
bin="${COMMANDEM_ACTIVATION_OBSERVER_BIN:-$repo/menubar/.build/activation_observer}"
case "${1:-}" in
  build)
    if [ ! -x "$bin" ] || [ "$here/activation_observer.swift" -nt "$bin" ]; then
      mkdir -p "$(dirname "$bin")"
      swiftc -O -target arm64-apple-macos14.0 -o "$bin" "$here/activation_observer.swift" 2>/dev/null || { echo "commandem: activation observer failed to compile" >&2; exit 1; }
    fi ;;
  start)
    "$bin" --root-pid "$2" --build-dir "$3" --out "$4" --kill > "$4.ready" 2>&1 &
    opid=$!; echo $opid > "$4.pid"
    for _ in $(seq 1 50); do grep -q READY "$4.ready" 2>/dev/null && exit 0; kill -0 $opid 2>/dev/null || break; sleep 0.1; done
    echo "commandem: activation observer did not become READY (refusing to run unobserved)" >&2; exit 1 ;;
  stop)
    opid="$(cat "$2.pid" 2>/dev/null)"
    if [ -z "$opid" ] || ! kill -0 "$opid" 2>/dev/null; then
      # It may have exited on its own after a violation (it writes its verdict first).
      if [ -f "$2" ] && grep -q 'VERDICT VIOLATION' "$2"; then tail -1 "$2"; exit 3; fi
      echo "commandem: activation observer is dead; INCONCLUSIVE" >&2; exit 2
    fi
    kill -TERM "$opid"
    for _ in $(seq 1 30); do kill -0 "$opid" 2>/dev/null || break; sleep 0.1; done
    v="$(tail -1 "$2" 2>/dev/null)"; echo "commandem: activation observer: $v"
    case "$v" in *"VERDICT GREEN"*) exit 0 ;; *"VERDICT VIOLATION"*) exit 3 ;; *) exit 2 ;; esac ;;
  *) echo "usage: activation_observer.sh build|start|stop" >&2; exit 64 ;;
esac
