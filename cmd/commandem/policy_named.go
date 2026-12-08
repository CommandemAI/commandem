package main

import (
	"os"

	"github.com/CommandemAI/commandem/internal/agentpolicy"
	"github.com/CommandemAI/commandem/internal/policy"
	"github.com/CommandemAI/commandem/internal/registry"
	"github.com/CommandemAI/commandem/internal/support"
	"github.com/CommandemAI/commandem/internal/workbench"
)

// namedVerdictFor applies the FA-10 named floor entries (critical-rm,
// protected-paths and the approval list) to a command for `policy test`. The
// classifier lives in internal/agentpolicy; this only gathers the workspace
// facts. "ask" is an unlifted approval-list hit, "deny" an unlifted floor hit.
func namedVerdictFor(eff policy.Effective, command, workingDir string) (string, *agentpolicy.Hit) {
	home, _ := os.UserHomeDir()
	cwd := workingDir
	if cwd == "" {
		cwd, _ = os.Getwd()
	}
	q := agentpolicy.ProtectedQuery{
		PostureQuery: agentpolicy.PostureQuery{
			SupportDir: support.Dir(), Home: home, Cwd: cwd, Tool: "Bash", Command: command,
		},
		ProjectRoot: workingDir,
	}
	if cfgs, err := registry.Load(); err == nil {
		q.OwnWorkbenches = workbench.OwnRegisteredDirs(workingDir, cfgs)
		for _, c := range cfgs {
			if c.WorkingDir != "" && c.WorkingDir != workingDir {
				q.OtherRoots = append(q.OtherRoots, c.WorkingDir)
			}
		}
	}
	return agentpolicy.NamedVerdict(eff, q)
}

// namedEntryState is one row of the named-entry listing in `policy ls`.
func namedEntryState(eff policy.Effective, e policy.NamedEntry) string {
	if eff.NamedLifted(e.Name) {
		return "LIFTED"
	}
	if e.Tier == policy.TierApproval {
		return "approval"
	}
	return "stopped"
}
