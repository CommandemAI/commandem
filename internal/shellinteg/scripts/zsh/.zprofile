# Commandem shim: source the user's .zprofile, then hand ZDOTDIR back to the
# user for the rest of startup (so /etc/zshrc, the user's .zshrc, history and
# nested shells all see the real value). The hooks install on the first prompt,
# after every user rc file has run.
if [[ -n ${__cm_shim+x} ]]; then
	ZDOTDIR=$__cm_userz
	[[ -r $ZDOTDIR/.zprofile ]] && source "$ZDOTDIR/.zprofile"
	if [[ $ZDOTDIR != $__cm_userz ]]; then
		__cm_userz=$ZDOTDIR __cm_userz_set=1
	fi
	if (( __cm_userz_set )); then ZDOTDIR=$__cm_userz; else unset ZDOTDIR; fi
	source "$__cm_shim/commandem.zsh"
	typeset -ga precmd_functions
	precmd_functions=(__cm_install $precmd_functions)
fi
