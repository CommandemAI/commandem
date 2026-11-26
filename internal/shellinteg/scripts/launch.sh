#!/bin/sh
# Commandem terminal launcher: the screen window program. It holds the shell
# back until the first display attaches, so the shell starts at the attached
# size instead of screen's 24x80 default (which left a blank gap above the
# first prompt). Then it execs the shell argv it was given. It starts the shell
# anyway after a cap so a holder nobody attaches still gets a working shell.
screen_bin=${COMMANDEM_TERM_SCREEN:-/usr/bin/screen}
unset COMMANDEM_TERM_SCREEN
# The attach path (terminals.Manager.Attach) creates this marker before any
# display connects. Unlike a sampled attach, it cannot be missed: it persists
# whether the launcher was slow to start, descheduled, or the display came and
# went between polls (the screen socket's baseline can even be taken after the
# attach). Once it exists the display is moments away, so wait briefly for it
# to land (resize first), then go.
marker=$COMMANDEM_TERM_ATTACH
unset COMMANDEM_TERM_ATTACH
extra=0
waited=0
# An attach changes the screen socket's ctime (screen chmods it) and a detach
# changes it again, so a ctime that moved proves a display attached even if it
# was gone before the next poll. Polling "(Attached)" alone missed a short
# attach and held the shell for the full cap (observed under load).
sock=${SCREENDIR:+$SCREENDIR/$STY}
base=
if [ -n "$sock" ]; then base=$(stat -f '%Fc' "$sock" 2>/dev/null); fi
# 200 polls of 0.1s: a 20 second cap.
while [ "$waited" -lt 200 ]; do
	# A holder closed before anyone attached must not leave this loop (and the
	# login above it) running to the cap: login starts us with SIGHUP ignored,
	# so the quit's hangup never reaches us. The screen server's pid is the
	# $STY prefix; when it is gone, so are we.
	if [ -n "$STY" ] && ! kill -0 "${STY%%.*}" 2>/dev/null; then
		exit 0
	fi
	now=
	if [ -n "$base" ]; then now=$(stat -f '%Fc' "$sock" 2>/dev/null); fi
	if [ -n "$marker" ] && [ -e "$marker" ]; then
		extra=$((extra + 1))
	fi
	# After the marker, 2 seconds for the display to show; then go regardless.
	if [ "$extra" -gt 20 ] ||
		{ [ -n "$base" ] && [ -n "$now" ] && [ "$now" != "$base" ]; } ||
		{ [ -n "$STY" ] && "$screen_bin" -c /dev/null -ls 2>/dev/null | grep -F "$STY" | grep -q '(Attached)'; }; then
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
