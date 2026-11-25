package agents

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/CommandemAI/commandem/internal/policy"
)

func ownerlessPosture(mode string, tier AutonomyTier) string {
	switch mode {
	case "acceptEdits":
		return mode
	case "bypassPermissions":
		if tier == AutonomyFull {
			return "full"
		}
		return "bypass"
	default:
		return "default"
	}
}

func explicitCommandDenied(eff policy.Effective, command string) bool {
	explicit := explicitPolicyView(eff)
	for _, candidate := range codexDenyCandidates(command) {
		if verdict, rule := explicit.Test(candidate); verdict == "deny" && rule.Source != "unavailable" {
			return true
		}
	}
	return false
}

// DecideOwnerlessClaudeHook is the degraded policy for a failed socket dial.
// Connected proxies remain authoritative, including on rejection or timeout.
func DecideOwnerlessClaudeHook(payload []byte, posture, dir, project string, private bool) (string, string) {
	var p struct {
		ToolName  string          `json:"tool_name"`
		ToolInput json.RawMessage `json:"tool_input"`
		Cwd       string          `json:"cwd"`
	}
	if json.Unmarshal(payload, &p) != nil {
		return "deny", ownerGoneApprovalReason
	}
	decision, reason := ownerlessClaudeDecision(p.ToolName, bashCommand(p.ToolName, p.ToolInput), posture, dir, p.Cwd)
	evidence := newApprovalEvidence(randomNonce(), project, "", "claude", "", p.ToolName, private)
	recordApproval(evidence, "resolved", decision, "ownerless", "", "provider")
	return decision, reason
}

func ownerlessClaudeDecision(tool, command, posture, dir, cwd string) (string, string) {
	switch posture {
	case "default", "acceptEdits", "bypass", "full":
	default:
		return "deny", ownerGoneApprovalReason
	}
	if !filepath.IsAbs(dir) {
		return "deny", ownerGoneApprovalReason
	}
	actual, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return "deny", ownerGoneApprovalReason
	}
	if info, err := os.Stat(actual); err != nil || !info.IsDir() {
		return "deny", ownerGoneApprovalReason
	}
	if cwd != "" {
		observed, err := filepath.EvalSymlinks(cwd)
		if err != nil || observed != actual {
			return "deny", ownerGoneApprovalReason
		}
	}
	eff := policy.EffectiveMerge(policy.LoadGlobal(), policy.LoadProject(actual))
	query := command
	if tool == "WebFetch" {
		query = tool
	}
	if explicitCommandDenied(eff, query) {
		return "deny", "Explicit project/global deny rule. " + ownerGoneApprovalReason
	}
	if _, floor := MatchFloorTool(tool, command); floor || sharedCommandRestriction(command) == "floor" {
		return "deny", "A hard-floor command requires a live owner. " + ownerGoneApprovalReason
	}
	if _, elevated := MatchElevatedTool(tool, command); elevated || sharedCommandRestriction(command) == "elevated" {
		return "deny", "An elevated command requires a live owner. " + ownerGoneApprovalReason
	}
	if _, ask := policyAskMatch(eff, tool, command); ask {
		return "deny", ownerGoneApprovalReason
	}
	if eff.ApprovalSourceError() != nil || eff.NarrowExceptionReason(query) != "" {
		return "deny", "The approval policy could not be verified. " + ownerGoneApprovalReason
	}
	if tool == "Bash" && posture != "default" && ownerlessReadOnlyBash(command) && ordinaryFullCommandAllowed(eff, command) {
		return "allow", "Read-only command allowed by the configured posture while Commandem is not running."
	}
	return "deny", ownerGoneApprovalReason
}

// This is a small positive grammar, not a shell parser. It excludes shell
// composition, file redirection, substitutions, assignments and options
// that can select external commands, write an output file, or use a pager.
var ownerlessWord = regexp.MustCompile(`^[A-Za-z0-9_./:@+-]+$`)

func ownerlessReadOnlyBash(command string) bool {
	if strings.ContainsAny(command, "\r\n") {
		return false
	}
	words := strings.Fields(command)
	if len(words) == 0 || len(words) > 32 {
		return false
	}
	for _, word := range words {
		if !ownerlessWord.MatchString(word) {
			return false
		}
	}
	if words[0] == "git" {
		// Only fixed read operations. No git options, arbitrary revision
		// selectors, pagers or extra argument interpretation are authorized here.
		return len(words) == 2 && slices.Contains([]string{"status", "log", "diff", "show"}, words[1])
	}
	if !slices.Contains([]string{"ls", "cat", "rg", "grep", "head", "wc"}, words[0]) {
		return false
	}
	for _, arg := range words[1:] {
		if strings.HasPrefix(arg, "-") {
			return false
		}
	}
	switch words[0] {
	case "ls":
		return true
	case "rg", "grep":
		return len(words) >= 3
	default:
		return len(words) >= 2
	}
}
