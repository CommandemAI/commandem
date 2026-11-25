#!/bin/sh
# Commandem terminal launcher: the screen window program. It holds the shell
# back until the first display attaches, so the shell starts at the attached
# size instead of screen's 24x80 default (which left a blank gap above the
# first prompt). Then it execs the shell argv it was given. It starts the shell
# anyway after a cap so a holder nobody attaches still gets a working shell.
screen_bin=${COMMANDEM_TERM_SCREEN:-/usr/bin/screen}
unset COMMANDEM_TERM_SCREEN
waited=0
# 200 polls of 0.1s: a 20 second cap.
while [ "$waited" -lt 200 ]; do
	if [ -n "$STY" ] && "$screen_bin" -c /dev/null -ls 2>/dev/null | grep -F "$STY" | grep -q '(Attached)'; then
		# Let the resize to the attached size land before the shell asks.
		sleep 0.2
		# Growing the window from 24 rows leaves the cursor part-way down a
		# blank screen; home it so the first prompt is at the top.
		printf '\033[H\033[2J'
		break
	fi
	sleep 0.1
	waited=$((waited + 1))
done
exec "$@"
