# Commandem shim: a login shell that still had the shim ZDOTDIR here gets the
# user's .zlogin and its ZDOTDIR restored.
if [[ -n ${__cm_shim+x} && ${ZDOTDIR-} == $__cm_shim ]]; then
	ZDOTDIR=$__cm_userz
	[[ -r $ZDOTDIR/.zlogin ]] && source "$ZDOTDIR/.zlogin"
	if (( __cm_userz_set )); then ZDOTDIR=$__cm_userz; else unset ZDOTDIR; fi
fi
