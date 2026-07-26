package agents

// Denial explainer: a --disallowedTools denial reaches the transcript as an
// opaque claude-side error ("Permission to use Bash with command aws ... has
// been denied.") with no why and no next step -- unlike the gate tiers, which
// get Allow/Deny UI. The proxy recognizes that text, classifies the command
// against the SAME tiers that produced the wall, and answers inline: which
// rule, whether an override exists, and where to go (elevated approvals for
// the liftable set; your own shell for the hard floor; `commandem policy
// test` for the full decision chain).

import (
	"fmt"
	"regexp"
	"strings"
)

// denialRe matches claude's disallowed-tool refusal. The command group is
// optional: a flagless tool denial reads "Permission to use WebFetch has been
// denied." Non-greedy up to the closing phrase so trailing shell noise
// ("2>&1") stays part of the captured command.
var denialRe = regexp.MustCompile(`Permission to use (\w+)(?: with command (.+?))? has been denied`)

// explainDenial returns the inline explainer for a denied tool_result's text,
// or "" when the text is not a disallowed-tool denial. Pure; unit-tested.
func explainDenial(text string) string {
	m := denialRe.FindStringSubmatch(text)
	if m == nil {
		return ""
	}
	tool := m[1]
	cmd := strings.TrimSpace(m[2])
	display := cmd
	if display == "" {
		display = tool
	}

	// Liftable outward set (git push / gh / curl / wget / WebFetch): denied by
	// default, but a human-gated path exists. MatchElevatedTool never matches
	// a hard-floor entry, so this split is exactly the liftable/walled line.
	if friendly, ok := MatchElevatedTool(tool, cmd); ok {
		return fmt.Sprintf(
			"Why that was denied: %q is in the guardrail floor's LIFTABLE outward set (%s). "+
				"It is denied by default, but an override exists: enable elevated approvals for "+
				"this chat (the autonomy setting, or `commandem chat --approve --allow-elevated`) "+
				"and each call becomes an Allow/Deny prompt instead of a wall. Or run it yourself "+
				"in the Shell tab. Full decision chain: commandem policy test \"%s\"",
			display, friendly, display)
	}

	return fmt.Sprintf(
		"Why that was denied: %q matches a never-run rule -- the guardrail HARD FLOOR "+
			"(git history rewrite, remote shells, publishers, cloud CLIs) or a policy "+
			"never-tier entry. No agent override exists by design: the floor's value is "+
			"that it cannot be argued with in this session. If you intend this command, "+
			"run it yourself in the Shell tab -- or arm ONE-TIME overrides (each such "+
			"call then prompts you Allow/Deny, logged): set chat_allow_override = true "+
			"via `commandem prefs --edit`, or `commandem chat --approve --allow-override`. "+
			"Full decision chain: commandem policy test \"%s\"",
		display, display)
}
