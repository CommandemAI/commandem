// Package termreq decides whether an agent's request to run or type a command
// in a terminal may be staged for the owner, and stages it as an inert file.
//
// The hard boundary lives in the app: only a click on a card that shows the
// exact text types anything. Everything here is the best-effort layer in front
// of that click (docs/design smart terminals, threat table T1, T2, T4, T8).
// No Go process in this package ever writes keystrokes into a terminal.
package termreq

import (
	"strings"
	"unicode/utf8"
)

// Refusal reasons are the terminal_refusal_reasons vocabulary
// (contract/vocab.json, asserted by internal/termshare).
const (
	ReasonNotShared      = "not_shared"
	ReasonPlanMode       = "plan_mode"
	ReasonUnattended     = "unattended"
	ReasonPlugin         = "plugin"
	ReasonPolicyDeny     = "policy_deny"
	ReasonRestrictedProj = "restricted_project"
	ReasonMultiline      = "multiline"
	ReasonControlChars   = "control_chars"
	ReasonTooLong        = "too_long"
	ReasonRateLimited    = "rate_limited"
	ReasonExpired        = "expired"
	ReasonTabGone        = "tab_gone"
	ReasonNotAtPrompt    = "not_at_prompt"
	ReasonSandboxed      = "sandboxed"
	MaxRunBytes          = 2048
	MaxTypeBytes         = 1024
	MaxLabelRunes        = 64
	kindRun              = "run"
	kindType             = "type"
)

// Normalize strips one leading "$ " when every non-empty line has it, then
// drops trailing newlines. It never changes anything else.
func Normalize(text string) string {
	text = strings.TrimRight(text, "\n")
	lines := strings.Split(text, "\n")
	all := false
	for _, ln := range lines {
		if strings.TrimSpace(ln) == "" {
			continue
		}
		if !strings.HasPrefix(ln, "$ ") {
			all = false
			break
		}
		all = true
	}
	if all {
		for i, ln := range lines {
			lines[i] = strings.TrimPrefix(ln, "$ ")
		}
		text = strings.Join(lines, "\n")
	}
	return text
}

// HasHiddenOrControl reports a character that must never reach a shell or a
// card unseen: any C0 control except tab (and newline, which the caller
// classifies as multiline), DEL, C1, bidirectional overrides and isolates,
// zero-width characters, line and paragraph separators, and BOM.
func HasHiddenOrControl(text string) bool {
	for _, r := range text {
		switch {
		case r == '\n' || r == '\t':
		case r < 0x20, r == 0x7f, r >= 0x80 && r <= 0x9f:
			return true
		case r == utf8.RuneError:
			return true
		case isInvisible(r):
			return true
		}
	}
	return false
}

// ValidateText returns a refusal reason ("" when fine) for text that must be
// a single visible line within the size cap. The order is size, hidden or
// control characters, then multiline, so a multi-line text carrying an ESC is
// reported as the more dangerous problem.
func ValidateText(kind, text string) string {
	limit := MaxRunBytes
	if kind == kindType {
		limit = MaxTypeBytes
	}
	if len(text) > limit {
		return ReasonTooLong
	}
	if HasHiddenOrControl(text) {
		return ReasonControlChars
	}
	if strings.Contains(text, "\n") {
		return ReasonMultiline
	}
	return ""
}

// ValidateLabel keeps an agent-chosen tab label short and visible.
func ValidateLabel(label string) string {
	if utf8.RuneCountInString(label) > MaxLabelRunes {
		return ReasonTooLong
	}
	if strings.ContainsRune(label, '\n') || HasHiddenOrControl(label) {
		return ReasonControlChars
	}
	return ""
}

// isInvisible lists zero-width characters (U+200B-200D, U+2060, U+FEFF),
// direction marks and overrides (U+200E, U+200F, U+202A-202E, U+2066-2069)
// and the line and paragraph separators (U+2028, U+2029).
func isInvisible(r rune) bool {
	switch {
	case r >= 0x200b && r <= 0x200f, r >= 0x2028 && r <= 0x202e, r >= 0x2066 && r <= 0x2069:
		return true
	}
	return r == 0x2060 || r == 0xfeff
}
