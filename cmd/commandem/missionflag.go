package main

// missionflag.go: validates an explicit --mission flag against the dispatch
// target project (Mission m-fed79cd3's CLI entry point). Neither AgentRun
// nor Receipt carried a roadmap Mission link before this; `enqueue --mission`
// and `autopilot --mission` first attached one; orchestrate and conduct reuse
// the same existence and project-scope validation.

import (
	"fmt"
	"strings"

	"github.com/CommandemAI/commandem/internal/registry"
	"github.com/CommandemAI/commandem/internal/roadmap"
)

// resolveMissionRefFlag validates raw (an explicit --mission flag value)
// against the named target project's CURRENT roadmap and returns the
// canonical durable "<project>@m-xxxxxxxx" form, or "" when raw is empty
// (--mission is optional everywhere it's wired).
//
// It requires the FULL <project>@m-xxxxxxxx reference (the legacy
// <project>#<n> positional alias is also accepted, like every other Mission
// reference surface, and is canonicalized to the durable form). A bare
// "m-xxxxxxxx" shorthand with the project implied by the dispatch target is
// NOT accepted: no existing helper resolves that form (roadmap.ParseRef
// always requires the project prefix before "@"/"#"), and the task that
// added this flag is explicit that a shorthand is only worth inventing if an
// existing helper already does it. Inventing new, unreviewed reference
// parsing here was judged the wrong tradeoff against simply requiring the
// full, unambiguous reference.
//
// A reference naming a DIFFERENT project, or one that does not resolve to a
// REAL Mission in the target project's current roadmap (a typo'd id, a
// Mission that was since removed), is refused with a clear error -- never
// silently dropped or accepted unverified. This reuses roadmap.ParseRef +
// roadmap.CanonicalizeRef, the same validation `commandem week --commit` and
// `commandem roadmap` already apply at their own input boundaries.
func resolveMissionRefFlag(raw, projectName, workingDir string) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", nil
	}
	ref, ok := roadmap.ParseRef(raw)
	if !ok {
		return "", fmt.Errorf("--mission %q: use <project>@m-xxxxxxxx (or the legacy <project>#<n> alias)", raw)
	}
	if ref.Project != projectName {
		return "", fmt.Errorf("--mission %q names project %q, not the target project %q", raw, ref.Project, projectName)
	}
	manifest, err := registry.LoadManifest(workingDir)
	if err != nil {
		return "", fmt.Errorf("--mission: load %s's roadmap: %w", projectName, err)
	}
	canonical, ok := roadmap.CanonicalizeRef(projectName, ref.String(), manifest.Missions)
	if !ok {
		return "", fmt.Errorf("--mission %q does not resolve to a current Mission in %s", raw, projectName)
	}
	return canonical.String(), nil
}

// resolveDispatchMissionRefFlag applies the single-project Mission contract to
// a selected fan-out pool before health filtering or any decomposition spend.
// Without a Mission flag, cross-project dispatch is unchanged.
func resolveDispatchMissionRefFlag(raw string, projects []registry.ProjectConfig) (string, error) {
	if strings.TrimSpace(raw) == "" {
		return "", nil
	}
	if len(projects) != 1 {
		return "", fmt.Errorf("--mission requires exactly one selected project; narrow --projects/--group/--tag before attaching a Mission")
	}
	return resolveMissionRefFlag(raw, projects[0].Name, projects[0].WorkingDir)
}
