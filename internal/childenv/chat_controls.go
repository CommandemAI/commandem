package childenv

import (
	"slices"
	"strings"
)

// WithoutChatLauncherControls removes inputs that configure a chat proxy.
// Identity and incognito markers stay on children for owner-only verb checks,
// privacy and coordination. The caller supplies a disposable environment copy.
func WithoutChatLauncherControls(env []string) []string {
	return slices.DeleteFunc(env, func(entry string) bool {
		name, _, _ := strings.Cut(entry, "=")
		name = strings.ToUpper(name)
		if control, ok := strings.CutPrefix(name, "COMMANDEM_CHAT_"); ok {
			name = control
		} else if control, ok := strings.CutPrefix(name, "POLARIS_CHAT_"); ok {
			name = control
		} else {
			return false
		}
		switch name {
		case "ADDRESS", "AGENT", "PROJECT", "PREFERENCE_KEY", "ROLE", "ACCOUNT",
			"INCOGNITO", "LANE_ROLE", "PRIOR_LANE_ROLE":
			return false
		default:
			return true
		}
	})
}
