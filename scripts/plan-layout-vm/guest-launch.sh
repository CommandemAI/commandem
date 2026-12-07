#!/bin/bash
# Launch the staged debug Commandem on the Harbor example fleet in the GUI session. Runs in the guest.
set -u
root="$HOME/commandem-vm/run"; support="$root/live-support"
defaults write -g AppleInterfaceStyle -string Dark
defaults write CommandemMenuBar commandem.userName -string "Harbor Demo"
"$HOME/go/bin/commandem" admiral tick --once >/tmp/admiral-tick.log 2>&1 </dev/null
export COMMANDEM_SUPPORT_DIR="$support" COMMANDEM_HOME="$support"
pkill -f 'commandem-vm/run/repo/menubar/.build/debug/CommandemMenuBar' 2>/dev/null
sleep 7200 >/dev/null 2>&1 </dev/null &
sl=$!; started="$(ps -p "$sl" -o lstart= | sed 's/^ *//; s/ *$//')"
sed -i '' -e "s|\"owner_pid\": [0-9]*|\"owner_pid\": $sl|" -e "s|\"proc_started\": \"[^\"]*\"|\"proc_started\": \"$started\"|" "$support/approvals/appr-h1.json"
ln -sfn "$HOME/go" "$root/cw-home/go"
mkdir -p "$root/cw-bin"
for cli in claude codex agy; do
  printf '#!/bin/sh\ncase "$1" in --version|-v) echo "1.0.0 (demo stand-in)";; *) exec sleep 86400;; esac\n' > "$root/cw-bin/$cli"; chmod +x "$root/cw-bin/$cli"
done
tp="$root/cw-home/.claude/projects"
find "$tp" -name '7c1e2a90-*.jsonl' -exec touch -t "$(date -v-48M +%Y%m%d%H%M.%S)" {} +
find "$tp" -name '5a7d0e11-*02.jsonl' -exec touch -t "$(date -v-2M +%Y%m%d%H%M.%S)" {} +
find "$tp" -name '5a7d0e11-*04.jsonl' -exec touch -t "$(date -v-4M +%Y%m%d%H%M.%S)" {} +
cat > "$root/app-wrapper.sh" <<W
#!/bin/sh
echo \$\$ > '$root/app.pid'
export COMMANDEM_SUPPORT_DIR='$support' COMMANDEM_HOME='$support' HOME='$root/cw-home' COMMANDEM_TEMP_ATTENTION=1 PATH='$root/cw-bin':\$PATH COMMANDEM_CLAUDE_BIN='$root/cw-bin/claude'
exec '$root/repo/menubar/.build/debug/CommandemMenuBar' > '$root/app.log' 2>&1
W
chmod +x "$root/app-wrapper.sh"
nohup sudo -n launchctl asuser "$(id -u)" sudo -n -u "$(id -un)" -H "$root/app-wrapper.sh" >/dev/null 2>&1 </dev/null &
sleep 15; echo "pid $(cat $root/app.pid)"; tail -5 "$root/app.log"
