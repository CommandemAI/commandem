package agents

import (
	"os"
	"strings"
)

// approveAllAdmitted reports whether a session may opt into approve-all: only
// a watched interactive session, never an unattended run, an agent run or a
// plugin (COMMANDEM_AGENT_RUN, COMMANDEM_PLUGIN).
func approveAllAdmitted(opts ChatOpts) bool {
	if !opts.ApproveAll || !opts.InteractiveApproval || opts.Unattended {
		return false
	}
	return strings.TrimSpace(os.Getenv("COMMANDEM_AGENT_RUN")) == "" &&
		strings.TrimSpace(os.Getenv("COMMANDEM_PLUGIN")) == ""
}

// approveAllProtected reports why a call stays protected under approve-all
// (it keeps its card or refusal), or "" when approve-all may allow it. This
// is deterministic policy, never model output. The hard floor and posture
// files are checked by the caller from the gate's own matchers; this adds
// going public, hook tampering and destructive commands, which the floor
// does not list.
func approveAllProtected(tool, command, filePath string) string {
	cmd := " " + strings.Join(strings.Fields(strings.ToLower(command)), " ") + " "
	path := strings.ToLower(filePath)
	has := func(parts ...string) bool {
		for _, p := range parts {
			if !strings.Contains(cmd, p) {
				return false
			}
		}
		return true
	}
	switch {
	case has(" gh repo edit ", "--visibility") && (has("public") || has("internal")),
		has(" gh repo create ", "--public"),
		has(" gh api ", "private=false"), has(" gh api ", `"private":false`):
		return "going public"
	case strings.Contains(cmd, ".git/hooks") || strings.Contains(cmd, "core.hookspath") ||
		strings.Contains(path, "/.git/hooks/") || strings.HasSuffix(path, "/.claude/settings.json") ||
		strings.HasSuffix(path, "/.claude/settings.local.json") || strings.Contains(cmd, ".claude/settings"):
		return "hook change"
	case has(" rm ", " -rf") || has(" rm ", " -fr") || has(" rm ", " -r ") || has(" rm ", " --recursive"),
		has(" git push ", "--force") || has(" git push ", " -f ") || has(" git push ", "--force-with-lease"),
		has(" git clean ", " -f"), has(" git checkout ", " -- . "), has(" git restore ", " . "),
		has(" dd ", " of=/dev/"), has(" mkfs"), has(" diskutil ", "erase"),
		has(" commandem ", " workbench rm "), has(" commandem ", " prune "), has(" commandem ", " kill "):
		return "destructive command"
	}
	_ = tool
	return ""
}
