#!/bin/bash
# Guest side of `scripts/plan-layout-vm.sh`: launch the staged Harbor app, bring it frontmost, open Plan,
# dump the Accessibility frames, all from Terminal (it holds Accessibility). Result: measure-out/plan.dump.txt
d="$HOME/commandem-vm/run/plan-layout-vm"
chmod +x "$d"/*.sh "$d/axframes" 2>/dev/null
bash "$d/guest-launch.sh" >/dev/null 2>&1 </dev/null
sleep 10
cat > "$d/job.command" <<J
#!/bin/bash
out="\$HOME/commandem-vm/run/measure-out"; mkdir -p "\$out"
pid=\$(pgrep -f 'commandem-vm/run/repo/menubar/.build/debug/CommandemMenuBar' | head -1)
ax="\$HOME/commandem-vm/run/plan-layout-vm/axframes"
"\$ax" \$pid front; "\$ax" \$pid click 348 50; sleep 5
"\$ax" \$pid dump > "\$out/plan.dump.txt" 2>&1; "\$ax" \$pid focus > "\$out/plan.focus.txt" 2>&1
touch "\$HOME/commandem-vm/run/plan-layout-vm/.done"
J
chmod +x "$d/job.command"; rm -f "$d/.done"
sudo launchctl asuser $(id -u) open -g -a Terminal "$d/job.command"
for i in $(seq 120); do [ -e "$d/.done" ] && break; sleep 2; done
ls "$HOME/commandem-vm/run/measure-out"
