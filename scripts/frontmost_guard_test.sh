#!/bin/bash
# Controls for frontmost_guard.sh using a fake `lsappinfo` on PATH (no real app,
# no focus change). RED control: the fake reports the watched pid as frontmost,
# so the guard must kill it and exit 3. GREEN control: another pid is frontmost,
# so the guard must leave it alone and exit 0 once it ends.
set -u
here="$(cd "$(dirname "$0")" && pwd)"
d="$(mktemp -d /tmp/frontguard-test.XXXXXX)"; trap 'rm -rf "$d"' EXIT
cat > "$d/lsappinfo" <<'F'
#!/bin/bash
if [ "$1" = front ]; then echo "ASN:0x0-0x1:"; else echo "pid = $(cat "$FAKE_FRONT_PID_FILE")"; fi
F
chmod +x "$d/lsappinfo"
export FAKE_FRONT_PID_FILE="$d/front"
fail=0
sleep 30 & victim=$!
echo $victim > "$d/front"
PATH="$d:$PATH" "$here/frontmost_guard.sh" $victim "$d/red.txt" 0.05; rc=$?
sleep 0.2
if [ $rc = 3 ] && ! kill -0 $victim 2>/dev/null && grep -q FRONTMOST "$d/red.txt"; then echo "red control: guard killed the frontmost app (ok)"; else echo "red control FAILED rc=$rc"; fail=1; kill $victim 2>/dev/null; fi
sleep 1 & calm=$!
echo 1 > "$d/front"
PATH="$d:$PATH" "$here/frontmost_guard.sh" $calm "$d/green.txt" 0.05; rc=$?
if [ $rc = 0 ] && grep -q "frontmost=0 killed=0" "$d/green.txt"; then echo "green control: guard left a background app alone (ok)"; else echo "green control FAILED rc=$rc"; fail=1; fi
exit $fail
