package snapshot

import (
	"path/filepath"
	"time"

	"github.com/CommandemAI/commandem/internal/agentaccount"
	"github.com/CommandemAI/commandem/internal/project"
	"github.com/CommandemAI/commandem/internal/sources/codex"
	"github.com/CommandemAI/commandem/internal/sources/gemini"
)

// codexActivity / geminiActivity are package-level so their per-path cwd
// caches persist across repeated Fetch/FetchFresh calls WITHIN ONE PROCESS
// -- the `commandem stream`/daemon loop that is this feature's main
// consumer. A one-shot CLI invocation (`commandem status`) starts cold and
// pays the first-scan cost once, same as every other in-process cache in
// this codebase (e.g. claude.recordCache).
var (
	codexActivity  = codex.NewCwdActivity()
	geminiActivity = gemini.NewCwdActivity()
)

// mergeAgentActivity stamps project.AgentActivity with the freshest codex or
// Gemini session write matching the project's working_dir, across every
// configured account Profile (not just the default root) -- see
// internal/agentaccount. See project.AgentActivity's doc comment for the
// full trigger/evidence/mechanism.
//
// One full directory walk per engine per tick (not one per project): the
// scanners build a cwd->time map ONCE, and every project does an O(1) map
// lookup against it. Non-fatal by construction -- a missing codex/gemini
// install, or a profile whose root can't be resolved, is just an empty
// contribution, never an error (matches mergeApprovalCounts/
// mergeBoardCounts' non-fatal contract).
func mergeAgentActivity(projects []project.Project) {
	cwdTimes := map[string]time.Time{}
	fold := func(m map[string]time.Time) {
		for cwd, t := range m {
			if cur, ok := cwdTimes[cwd]; !ok || t.After(cur) {
				cwdTimes[cwd] = t
			}
		}
	}

	for _, home := range codexRootsHomes() {
		if root, ok := codex.MatrixSessionsRoot(home); ok {
			fold(codexActivity.Scan(root))
		}
	}
	for _, home := range geminiRootsHomes() {
		if root, ok := gemini.MatrixRoot(home); ok {
			fold(geminiActivity.Scan(root))
		}
	}

	if len(cwdTimes) == 0 {
		return
	}
	for i := range projects {
		if t, ok := cwdTimes[filepath.Clean(projects[i].WorkingDir)]; ok {
			projects[i].AgentActivity = t
		}
	}
}

// codexRootsHomes returns every codex account Profile's Home (CODEX_HOME),
// default root included -- so a session logged under a named Profile (e.g.
// `commandem account --agent codex add work`) is scanned too, not just the
// unmanaged default ~/.codex. A resolution error (no codex configured at
// all) yields an empty slice -- non-fatal.
func codexRootsHomes() []string {
	profiles, err := agentaccount.StorageProfiles("codex")
	if err != nil {
		return nil
	}
	homes := make([]string, 0, len(profiles))
	for _, p := range profiles {
		homes = append(homes, p.Home)
	}
	return homes
}

// geminiRootsHomes mirrors codexRootsHomes for Gemini Profiles.
func geminiRootsHomes() []string {
	profiles, err := agentaccount.StorageProfiles("gemini")
	if err != nil {
		return nil
	}
	homes := make([]string, 0, len(profiles))
	for _, p := range profiles {
		homes = append(homes, p.Home)
	}
	return homes
}
