# Commandem zsh hooks: append command marks to the tab's marks file and emit
# OSC 133 marks (DCS-wrapped inside screen). No subprocess is spawned.
# Opt out with COMMANDEM_SHELL_INTEGRATION=0 in your own .zshenv.
zmodload zsh/datetime 2>/dev/null

__cm_now() { typeset -g __cm_ts; (( __cm_ts = EPOCHREALTIME * 1000 )); __cm_ts=${__cm_ts%.*}; }

# Percent-encode %, TAB, CR, LF and other bytes below 0x20; cap at 2048 bytes.
__cm_enc() {
	setopt localoptions nomultibyte
	local s=${1[1,2048]} c hex out
	s=${s//\%/%25}
	s=${s//$'\t'/%09}
	s=${s//$'\r'/%0D}
	s=${s//$'\n'/%0A}
	if [[ $s == *[[:cntrl:]]* ]]; then
		for c in ${(s::)s}; do
			if [[ $c == [[:cntrl:]] ]]; then printf -v hex '%%%02X' "'$c"; out+=$hex; else out+=$c; fi
		done
		s=$out
	fi
	typeset -g __cm_encoded=$s
}

__cm_mark() { # kind [exit]
	if [[ -n ${STY-} ]]; then
		printf '\eP\e]133;%s;n=%s%s\a\e\\' "$1" "$__cm_nonce" "${2:+;$2}"
	else
		printf '\e]133;%s;n=%s%s\a' "$1" "$__cm_nonce" "${2:+;$2}"
	fi
}

__cm_precmd() {
	local rc=$?
	[[ -n $__cm_marks ]] || return $rc
	__cm_now
	if (( __cm_running )); then
		printf 'D\t%s\t%s\n' "$__cm_ts" "$rc" >>"$__cm_marks"
		__cm_mark D $rc
		__cm_running=0
	fi
	printf 'A\t%s\nB\t%s\n' "$__cm_ts" "$__cm_ts" >>"$__cm_marks"
	__cm_mark A
	__cm_mark B
	return $rc
}

# A line the owner's history settings would not keep is timed but its text is
# never written: the leading space is the conventional way to type a secret.
__cm_hidden() {
	[[ -o histignorespace && $1 == ' '* ]] && return 0
	[[ -n ${HISTORY_IGNORE-} && $1 == ${~HISTORY_IGNORE} ]] && return 0
	[[ -o histnostore && $1 == (history|fc)( *|) ]] && return 0
	return 1
}

__cm_preexec() {
	[[ -n $__cm_marks ]] || return
	__cm_now
	__cm_enc "$PWD"; local cwd=$__cm_encoded
	if __cm_hidden "$1"; then __cm_encoded='[not in history]'; else __cm_enc "$1"; fi
	printf 'C\t%s\t%s\t%s\n' "$__cm_ts" "$cwd" "$__cm_encoded" >>"$__cm_marks"
	__cm_mark C
	__cm_running=1
}

# Runs once at the first prompt: prepend our precmd so it reads $? before any
# theme's, append our preexec, and remove this installer.
__cm_install() {
	precmd_functions=(${precmd_functions:#__cm_install})
	if [[ ${COMMANDEM_SHELL_INTEGRATION-} == 0 ]]; then
		unset __cm_marks __cm_nonce
		return 0
	fi
	typeset -gi __cm_running=0
	precmd_functions=(__cm_precmd $precmd_functions)
	preexec_functions+=(__cm_preexec)
	__cm_precmd
}
