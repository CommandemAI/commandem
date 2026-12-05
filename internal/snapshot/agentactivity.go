package snapshot

import (
	"path/filepath"
	"sync"
	"time"

	"github.com/CommandemAI/commandem/internal/agentaccount"
	"github.com/CommandemAI/commandem/internal/project"
	"github.com/CommandemAI/commandem/internal/sources/codex"
	"github.com/CommandemAI/commandem/internal/sources/gemini"
)

// codexActivity / geminiActivity are lazily loaded ONCE per process (not at
// package-init time -- see getCodexActivity/getGeminiActivity below) and
// kept for the process's lifetime, so a long-lived `commandem stream`/
// daemon amortizes the cold-scan cost across ticks the same way
// claude.recordCache does. The lazy load SEEDS from the persisted disk
// cache (codex_activity_cache.json / gemini_activity_cache.json via
// LoadCwdActivity), so a one-shot CLI invocation (`commandem status`)
// ALSO inherits whatever a prior process already learned, instead of
// re-scanning every rollout from a cold, empty cache every single time --
// closing the regression a purely in-memory cache would have been for a
// sub-10ms-cold-start CLI (see project.AgentActivity's doc comment for the
// full trigger/evidence/mechanism, and docs/... the measured cold/warm
// numbers in the paired roadmap Mission).
var (
	activityMu     sync.Mutex
	codexActivity  *codex.CwdActivity
	geminiActivity *gemini.CwdActivity
)

func getCodexActivity() *codex.CwdActivity {
	activityMu.Lock()
	defer activityMu.Unlock()
	if codexActivity == nil {
		codexActivity = codex.LoadCwdActivity()
	}
	return codexActivity
}

func getGeminiActivity(roots []string) *gemini.CwdActivity {
	activityMu.Lock()
	defer activityMu.Unlock()
	if geminiActivity == nil {
		geminiActivity = gemini.LoadCwdActivity(roots...)
	}
	return geminiActivity
}

// resetAgentActivityCachesForTest clears the lazily-loaded singletons so a
// test's t.Setenv("HOME", ...) is honored by the NEXT mergeAgentActivity
// call. Without this, the FIRST test in the package to call
// mergeAgentActivity would permanently seed codexActivity/geminiActivity
// from ITS temp HOME, and every later test in the same test binary run
// would silently reuse that stale instance instead of its own isolated
// HOME. Called from agentactivity_test.go only (same package).
func resetAgentActivityCachesForTest() {
	activityMu.Lock()
	defer activityMu.Unlock()
	codexActivity = nil
	geminiActivity = nil
}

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
//
// SaveIfDirty is called every tick but is a near-free no-op in steady
// state (requirement: "write the cache back only when it changed") -- it
// only touches disk when THIS process actually learned a new path/project
// since the last save.
func mergeAgentActivity(projects []project.Project) {
	cwdTimes := map[string]time.Time{}
	fold := func(m map[string]time.Time) {
		for cwd, t := range m {
			if cur, ok := cwdTimes[cwd]; !ok || t.After(cur) {
				cwdTimes[cwd] = t
			}
		}
	}

	var codexRoots []string
	for _, home := range codexRootsHomes() {
		if root, ok := codex.MatrixSessionsRoot(home); ok {
			codexRoots = append(codexRoots, root)
		}
	}
	ca := getCodexActivity()
	fold(ca.ScanRoots(codexRoots))
	_ = ca.SaveIfDirty() // best-effort: a failed save just costs a future re-read, never correctness

	var geminiRoots []string
	for _, home := range geminiRootsHomes() {
		if root, ok := gemini.MatrixRoot(home); ok {
			geminiRoots = append(geminiRoots, root)
		}
	}
	ga := getGeminiActivity(geminiRoots)
	for _, root := range geminiRoots {
		fold(ga.Scan(root))
	}
	_ = ga.SaveIfDirty()

	if len(cwdTimes) == 0 {
		return
	}
	for i := range projects {
		if t, ok := cwdTimes[filepath.Clean(projects[i].WorkingDir)]; ok {
			stamped := t
			projects[i].AgentActivity = &stamped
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
