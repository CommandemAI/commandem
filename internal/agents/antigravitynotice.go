package agents

import (
	"github.com/CommandemAI/commandem/internal/secrets"
	"strings"
)

// Redact the complete diagnostic before clipping: clipping first can expose
// a credential prefix that no longer matches the redactor's token shape.
func antigravityRedactedNotice(text string) string {
	clean, _ := secrets.Redact(strings.Join(strings.Fields(text), " "))
	const maxRunes = 2048
	if runes := []rune(clean); len(runes) > maxRunes {
		clean = string(runes[:maxRunes-3]) + "..."
	}
	return clean
}
