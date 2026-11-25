# Commandem shell integration shim for zsh. It never edits your dotfiles: it
# sources your own .zshenv (and the later files) from your real ZDOTDIR, in the
# order zsh would, and then restores ZDOTDIR.
if [[ -n ${COMMANDEM_TERM_ID-} ]]; then
	# Keep the integration variables out of the environment of everything
	# that runs later: copy them to plain (unexported) shell variables.
	typeset -g __cm_marks=${COMMANDEM_TERM_MARKS-} __cm_nonce=${COMMANDEM_TERM_NONCE-}
	unset COMMANDEM_TERM_ID COMMANDEM_TERM_MARKS COMMANDEM_TERM_NONCE
	typeset -g __cm_shim=${ZDOTDIR-}
	if (( ${+COMMANDEM_USER_ZDOTDIR} )); then
		typeset -g __cm_userz=$COMMANDEM_USER_ZDOTDIR __cm_userz_set=1
	else
		typeset -g __cm_userz=$HOME __cm_userz_set=0
	fi
	unset COMMANDEM_USER_ZDOTDIR
	ZDOTDIR=$__cm_userz
	[[ -r $ZDOTDIR/.zshenv ]] && source "$ZDOTDIR/.zshenv"
	# The user's .zshenv may have moved ZDOTDIR; later files follow it.
	if [[ $ZDOTDIR != $__cm_userz ]]; then
		__cm_userz=$ZDOTDIR __cm_userz_set=1
	fi
	ZDOTDIR=$__cm_shim
fi
