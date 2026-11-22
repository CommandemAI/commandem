package announce

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/CommandemAI/commandem/internal/agentspec"
)

// Auto-rename on an agent switch. A tab's @name is bound to the durable tab,
// not to its agent, so after the owner switches the agent a name such as
// @project1-codex-4 would keep naming the old provider. SwitchedName computes
// the replacement; the verb does the rename and posts the notices.

// ProviderWords are the agent names a tab name may carry as a segment
// (contract/vocab.json announce_provider_words).
var ProviderWords = []string{"claude", "codex", "gemini", "antigravity", "local", "grok", "copilot", "opencode", "cursor"}

// laneProviderWord shortens only declared presets. Arbitrary ACP profile
// names do not become reserved provider words in existing handles.
func laneProviderWord(agent string) string {
	if name, ok := strings.CutPrefix(agent, "acp:"); ok {
		if preset, found := agentspec.LookupACPPreset(name); found {
			return preset.Name
		}
	}
	return agent
}

func isProviderWord(s string) bool {
	for _, p := range ProviderWords {
		if s == p {
			return true
		}
	}
	return false
}

func allDigits(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

// SwitchedName returns the name a tab should take after its agent changes to
// newAgent, or false when the name must be left alone: it has no provider word
// as a whole hyphen-delimited segment, it already names newAgent, or newAgent
// is not a provider word. used holds every name already taken (aliases too).
// The first provider segment is swapped, a trailing number is dropped, and the
// next free number follows the highest one in use for the new base.
func SwitchedName(old, newAgent string, used map[string]bool) (string, bool) {
	newAgent = laneProviderWord(newAgent)
	if !isProviderWord(newAgent) {
		return "", false
	}
	segs := strings.Split(old, "-")
	at := -1
	for i, seg := range segs {
		if isProviderWord(seg) {
			at = i
			break
		}
	}
	if at < 0 || segs[at] == newAgent {
		return "", false
	}
	tail := segs[at+1:]
	if n := len(tail); n > 0 && allDigits(tail[n-1]) {
		tail = tail[:n-1]
	}
	parts := append(append(append([]string{}, segs[:at]...), newAgent), tail...)
	base := strings.Join(parts, "-")
	highest := 0
	if used[base] {
		highest = 1
	}
	for name := range used {
		if rest, ok := strings.CutPrefix(name, base+"-"); ok && allDigits(rest) {
			if n, err := strconv.Atoi(rest); err == nil && n > highest {
				highest = n
			}
		}
	}
	name := base
	if highest > 0 {
		name = fmt.Sprintf("%s-%d", base, highest+1)
	}
	for used[name] {
		highest++
		name = fmt.Sprintf("%s-%d", base, highest+1)
	}
	if !ValidName(name) {
		return "", false
	}
	return name, true
}

var noticeReplacer = func(old, name string) *strings.Replacer {
	return strings.NewReplacer("{old}", old, "{new}", name)
}

// RenameNoticeSelf is the note the renamed tab receives at its next turn.
// The wire strings live in contract/vocab.json (announce_rename_notices).
func RenameNoticeSelf(old, name string) string {
	return noticeReplacer(old, name).Replace("This tab is now @{new}. @{old} still reaches it.")
}

// RenameNoticeOthers is the note every other live lane in the project gets.
func RenameNoticeOthers(old, name string) string {
	return noticeReplacer(old, name).Replace("@{old} is now @{new}; @{old} still reaches it.")
}
