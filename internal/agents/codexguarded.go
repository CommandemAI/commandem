package agents

import (
	"path/filepath"
	"strings"

	"github.com/CommandemAI/commandem/internal/policy"
)

// Codex has no Claude --disallowedTools wall. Never call ShouldPrompt alone:
// hard-floor commands return false there because Claude walls them earlier.
// Unknown/compound shell shapes and native network/root requests remain human
// decisions. Auto approval is for this request only, never a policy amendment.
func codexGuardedAllows(opts ChatOpts, tool, command string, actions []policy.GrantAction, expanded bool) bool {
	if opts.Mode != "bypassPermissions" || !opts.Autonomy.isBypassTier() || expanded || len(actions) == 0 {
		return false
	}
	eff := policy.EffectiveMerge(policy.LoadGlobal(), policy.LoadProject(opts.WorkingDir))
	if _, ask := policyAskMatch(eff, tool, command); ask {
		return false
	}
	if sharedDenied(opts.WorkingDir, actions) {
		return false
	}
	if tool == "Edit" {
		return true
	}
	if tool != "Bash" || command == "" || strings.ContainsAny(command, ";|&`$<>\n\r") {
		return false
	}
	// A shell wrapper hides command boundaries from the shared prefix matcher.
	fields := strings.Fields(command)
	if len(fields) == 0 {
		return false
	}
	switch filepath.Base(fields[0]) {
	case "sh", "bash", "zsh", "fish", "env", "sudo":
		return false
	}
	if _, floor := MatchFloorTool(tool, command); floor {
		return false
	}
	if opts.Autonomy.ShouldPrompt(tool, command) {
		return false
	}
	// Prefix classification cannot establish what an arbitrary interpreter or
	// script does. Limit automatic native escalation to familiar local tools.
	// Other commands can still use the existing explicit permission grants.
	local := map[string]string{
		"go":    " test build vet fmt list version ",
		"swift": " test build package ",
		"git":   " status diff add commit log show ls-files rev-parse ",
	}
	if subcommands, ok := local[fields[0]]; ok && len(fields) > 1 {
		return strings.Contains(subcommands, " "+fields[1]+" ")
	}
	switch fields[0] {
	case "rg", "ls", "cat", "head", "tail", "wc", "pwd":
		return true
	}
	return false
}
