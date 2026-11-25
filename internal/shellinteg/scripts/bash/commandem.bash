# Commandem bash init file. Replaces ~/.bashrc loading for this tab only: it
# emulates a login shell (the same files bash reads for `bash -l`), then
# installs the hooks. macOS /bin/bash is 3.2, so the hooks use a DEBUG trap
# plus PROMPT_COMMAND. Known difference: `shopt login_shell` is off, so the
# `logout` builtin fails (use `exit`).

# Keep the integration variables out of every child's environment.
__cm_marks=${COMMANDEM_TERM_MARKS-}
__cm_nonce=${COMMANDEM_TERM_NONCE-}
unset COMMANDEM_TERM_ID COMMANDEM_TERM_MARKS COMMANDEM_TERM_NONCE
__cm_login=${COMMANDEM_BASH_LOGIN-}
unset COMMANDEM_BASH_LOGIN

if [ -n "$__cm_login" ]; then
	[ -r /etc/profile ] && . /etc/profile
	if [ -r "$HOME/.bash_profile" ]; then
		. "$HOME/.bash_profile"
	elif [ -r "$HOME/.bash_login" ]; then
		. "$HOME/.bash_login"
	elif [ -r "$HOME/.profile" ]; then
		. "$HOME/.profile"
	fi
fi
unset __cm_login

if [ "${COMMANDEM_SHELL_INTEGRATION-}" = "0" ] || [ -z "$__cm_marks" ]; then
	unset __cm_marks __cm_nonce
	return 0 2>/dev/null
fi

__cm_running=0
__cm_ready=0
__cm_histn=$(HISTTIMEFORMAT= builtin history 1 2>/dev/null)
__cm_histn=${__cm_histn#"${__cm_histn%%[![:space:]]*}"}
__cm_histn=${__cm_histn%%[[:space:]]*}

# Sets __cm_ts to unix milliseconds.
if [ -n "${EPOCHREALTIME-}" ]; then
	__cm_now() { local t=${EPOCHREALTIME/[.,]/}; __cm_ts=${t:0:13}; }
elif printf '%(%s)T' -1 >/dev/null 2>&1; then
	__cm_now() { printf -v __cm_ts '%(%s)T' -1; __cm_ts=${__cm_ts}000; }
else
	# bash 3.2 has no clock builtin: one date process per mark.
	__cm_now() { __cm_ts=$(date +%s)000; }
fi

# Percent-encode %, TAB, CR, LF and other bytes below 0x20; cap at 2048 bytes.
__cm_enc() {
	local s=${1:0:2048} c i out= hex
	s=${s//%/%25}
	s=${s//$'\t'/%09}
	s=${s//$'\r'/%0D}
	s=${s//$'\n'/%0A}
	case $s in
	*[[:cntrl:]]*)
		for ((i = 0; i < ${#s}; i++)); do
			c=${s:i:1}
			case $c in
			[[:cntrl:]]) printf -v hex '%%%02X' "'$c"; out+=$hex ;;
			*) out+=$c ;;
			esac
		done
		s=$out
		;;
	esac
	__cm_encoded=$s
}

__cm_mark() { # kind [exit]
	if [ -n "${STY-}" ]; then
		printf '\033P\033]133;%s;n=%s%s\007\033\\' "$1" "$__cm_nonce" "${2:+;$2}"
	else
		printf '\033]133;%s;n=%s%s\007' "$1" "$__cm_nonce" "${2:+;$2}"
	fi
}

__cm_precmd() {
	local rc=$?
	__cm_in_prompt=1
	__cm_now
	if [ "$__cm_running" = 1 ]; then
		printf 'D\t%s\t%s\n' "$__cm_ts" "$rc" >>"$__cm_marks"
		__cm_mark D "$rc"
		__cm_running=0
	fi
	printf 'A\t%s\nB\t%s\n' "$__cm_ts" "$__cm_ts" >>"$__cm_marks"
	__cm_mark A
	__cm_mark B
	return $rc
}

# Last item of PROMPT_COMMAND: from here on the next command is the user's.
__cm_arm() {
	local rc=$?
	__cm_ready=1
	__cm_in_prompt=0
	return $rc
}

__cm_debug() {
	# Fire once per command line, never for the prompt hooks themselves.
	[ "$__cm_ready" = 1 ] || return 0
	[ "${__cm_in_prompt-0}" = 1 ] && return 0
	__cm_ready=0
	local line="[not in history]" h n
	# The newest history entry's number changes only when this line went into
	# history. When it did not (leading space with ignorespace or ignoreboth,
	# HISTIGNORE, set +o history), `history 1` would return the PREVIOUS
	# command: record no text. (A duplicate dropped by ignoredups also lands
	# here, which is safe.) HISTCMD is not used: bash 3.2 does not advance it.
	h=$(HISTTIMEFORMAT= builtin history 1 2>/dev/null)
	h=${h#"${h%%[![:space:]]*}"}
	n=${h%%[[:space:]]*}
	if [ -n "$n" ] && [ "$n" != "$__cm_histn" ]; then
		line=${h#"$n"}
		line=${line#"${line%%[![:space:]]*}"}
		[ -n "$line" ] || line="[not in history]"
	fi
	__cm_histn=$n
	__cm_now
	__cm_enc "$PWD"; local cwd=$__cm_encoded
	__cm_enc "$line"
	printf 'C\t%s\t%s\t%s\n' "$__cm_ts" "$cwd" "$__cm_encoded" >>"$__cm_marks"
	__cm_mark C
	__cm_running=1
}

# Newlines, not semicolons, so a user value ending in `;` or a comment is safe.
__cm_pc=${PROMPT_COMMAND-}
if [ -n "$__cm_pc" ]; then
	PROMPT_COMMAND="__cm_precmd"$'\n'"$__cm_pc"$'\n'"__cm_arm"
else
	PROMPT_COMMAND="__cm_precmd"$'\n'"__cm_arm"
fi
unset __cm_pc
# A DEBUG trap the user already set stays theirs; then C marks are not emitted.
if [ -z "$(trap -p DEBUG)" ]; then
	trap '__cm_debug' DEBUG
fi
# bash 5.1+ supports bracketed paste; the app records that from the version.
