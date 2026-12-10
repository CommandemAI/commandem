package codex

import "strings"

// injectedContextTags are the wrappers Codex stores as user-role items at turn
// start. They are provider context, not something the owner typed.
var injectedContextTags = []string{
	"environment_context", "user_instructions", "turn_context",
	"permissions instructions", "collaboration_mode",
}

// IsInjectedContext reports whether the whole body of a user-role text is one
// or more known injected-context wrappers and nothing else. A real message
// that merely mentions a wrapper tag is not injected context.
func IsInjectedContext(text string) bool {
	rest := strings.TrimSpace(text)
	if rest == "" {
		return false
	}
	for rest != "" {
		matched := false
		for _, tag := range injectedContextTags {
			open, closing := "<"+tag+">", "</"+tag+">"
			if !strings.HasPrefix(rest, open) {
				continue
			}
			end := strings.Index(rest, closing)
			if end < 0 {
				return false
			}
			rest = strings.TrimSpace(rest[end+len(closing):])
			matched = true
			break
		}
		if !matched {
			return false
		}
	}
	return true
}
