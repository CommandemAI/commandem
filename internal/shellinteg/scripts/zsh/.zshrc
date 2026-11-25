# Commandem shim, reached only by a shell that skipped .zprofile (not a login
# shell). Source the user's .zshrc from the real ZDOTDIR, install the hooks,
# and restore ZDOTDIR. A login shell never gets here: .zprofile already handed
# ZDOTDIR back, so zsh reads the user's own .zshrc directly.
if [[ -n ${__cm_shim+x} ]]; then
	ZDOTDIR=$__cm_userz
	# /etc/zshrc derives HISTFILE from ZDOTDIR, which was the shim here.
	[[ ${HISTFILE-} == $__cm_shim/.zsh_history ]] && HISTFILE=$__cm_userz/.zsh_history
	[[ -r $ZDOTDIR/.zshrc ]] && source "$ZDOTDIR/.zshrc"
	if [[ $ZDOTDIR != $__cm_userz ]]; then
		__cm_userz=$ZDOTDIR __cm_userz_set=1
	fi
	if (( __cm_userz_set )); then ZDOTDIR=$__cm_userz; else unset ZDOTDIR; fi
	source "$__cm_shim/commandem.zsh"
	__cm_install
fi
