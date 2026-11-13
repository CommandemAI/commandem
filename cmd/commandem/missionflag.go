package main

// missionflag.go: validates an explicit --mission flag against the dispatch
// target project (Mission m-fed79cd3's CLI entry point). Neither AgentRun
// nor Receipt carried a roadmap Mission link before this; `enqueue --mission`
// and `autopilot --mission` first attached one; orchestrate and conduct reuse
// the same existence and project-scope validation.

import (
	"fmt"
	"io"
	"os"
	"regexp"
	"strings"

	"github.com/spf13/cobra"

	"github.com/CommandemAI/commandem/internal/registry"
	"github.com/CommandemAI/commandem/internal/roadmap"
	"github.com/CommandemAI/commandem/internal/support"
	"github.com/CommandemAI/commandem/internal/workbench"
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

// missionChoice is what a launch said about its Mission: a flag (Ref and ID),
// an explicit none, or nothing (Basis empty, the run shows as "not linked").
type missionChoice struct{ Ref, ID, Basis string }

var bareMissionID = regexp.MustCompile(`^m-[0-9a-f]{8}$`)

// requireMission is the switch the owner flips once launch paths pass a choice.
// Default off: a launch with neither flag warns and proceeds.
func requireMission() bool {
	if os.Getenv("COMMANDEM_REQUIRE_MISSION") == "1" {
		return true
	}
	p, err := support.LoadPreferences()
	return err == nil && p.RequireMission
}

// resolveMissionChoice reads --mission / --no-mission off cmd. verb names the
// command in the warning.
func resolveMissionChoice(cmd *cobra.Command, cfg registry.ProjectConfig, verb string) (missionChoice, error) {
	return resolveMissionChoiceWarn(cmd, cfg, verb, true)
}

// resolveMissionChoiceWarn is resolveMissionChoice with the warning switchable:
// a dry-run preview creates no run, so it neither warns nor enforces
// require_mission (a preview must stay quiet and always work).
func resolveMissionChoiceWarn(cmd *cobra.Command, cfg registry.ProjectConfig, verb string, creatingRun bool) (missionChoice, error) {
	raw, _ := cmd.Flags().GetString("mission")
	none, _ := cmd.Flags().GetBool("no-mission")
	var warn io.Writer = os.Stderr
	require := requireMission()
	if !creatingRun {
		warn, require = io.Discard, false
	}
	return resolveMissionChoiceFrom(raw, none, cfg, verb, require, warn)
}

// resolveMissionChoiceFrom is the testable core. A workbench run may name its
// BASE project's Mission: <base>@m-id, or a bare id, is resolved against the
// lane's own manifest first and then the base's. The stored Ref is
// <target>@m-id when the target's manifest has it, else <base>@m-id; the join
// key for "runs under this Mission" is (base_project, mission_id), never
// mission_ref.
func resolveMissionChoiceFrom(raw string, none bool, cfg registry.ProjectConfig, verb string, require bool, warn io.Writer) (missionChoice, error) {
	raw = strings.TrimSpace(raw)
	switch {
	case raw != "" && none:
		return missionChoice{}, fmt.Errorf("--mission and --no-mission are exclusive: name a Mission or say there is none, not both")
	case none:
		return missionChoice{Basis: "none"}, nil
	case raw == "":
		msg := fmt.Sprintf("%s: no Mission given. Pass --mission <id> or --no-mission; this run will show as \"not linked\".", verb)
		if require {
			return missionChoice{}, fmt.Errorf("%s Refusing because require_mission is on.", strings.TrimSuffix(msg, " this run will show as \"not linked\"."))
		}
		fmt.Fprintln(warn, "commandem:", msg)
		return missionChoice{}, nil
	}
	if bareMissionID.MatchString(raw) {
		raw = cfg.Name + "@" + raw
	}
	ref, err := resolveMissionRefFlag(raw, cfg.Name, cfg.WorkingDir)
	if err != nil {
		// A lane may name its base project's Mission.
		if parsed, ok := roadmap.ParseRef(raw); ok {
			base := workbench.ResolveBase(cfg.Name)
			if base.Project != cfg.Name && parsed.Project != cfg.Name {
				if parsed.Project != base.Project {
					return missionChoice{}, fmt.Errorf("--mission %q names project %q, not the target %q or its base %q", raw, parsed.Project, cfg.Name, base.Project)
				}
				if bp, found := registeredProject(base.Project); found {
					if r2, e2 := resolveMissionRefFlag(raw, bp.Name, bp.WorkingDir); e2 == nil {
						ref, err = r2, nil
					}
				}
			} else if parsed.Project == cfg.Name && base.Project != cfg.Name {
				// A bare id the lane's copy lacks: try the base.
				if bp, found := registeredProject(base.Project); found {
					if r2, e2 := resolveMissionRefFlag(base.Project+"@"+parsed.ID, bp.Name, bp.WorkingDir); e2 == nil {
						ref, err = r2, nil
					}
				}
			}
		}
		if err != nil {
			return missionChoice{}, err
		}
	}
	id := ""
	if parsed, ok := roadmap.ParseRef(ref); ok {
		id = parsed.ID
	}
	return missionChoice{Ref: ref, ID: id, Basis: "flag"}, nil
}

func registeredProject(name string) (registry.ProjectConfig, bool) {
	all, err := registry.Load()
	if err != nil {
		return registry.ProjectConfig{}, false
	}
	for _, p := range all {
		if p.Name == name {
			return p, true
		}
	}
	return registry.ProjectConfig{}, false
}

// multiMissionBasis is the Mission link for a fan-out over several projects
// (orchestrate --goal, conduct): the choice is made once. A Mission can only be
// named for exactly one selected project (existing rule); with --no-mission the
// basis is none; with neither it warns once and the runs read "not linked".
func multiMissionBasis(ref string, none bool, verb string, creatingRun bool) (id, basis string, err error) {
	switch {
	case ref != "" && none:
		return "", "", fmt.Errorf("--mission and --no-mission are exclusive: name a Mission or say there is none, not both")
	case none:
		return "", "none", nil
	case ref != "":
		if p, ok := roadmap.ParseRef(ref); ok {
			id = p.ID
		}
		return id, "flag", nil
	}
	var warn io.Writer = os.Stderr
	require := requireMission()
	if !creatingRun {
		warn, require = io.Discard, false
	}
	c, e := resolveMissionChoiceFrom("", false, registry.ProjectConfig{}, verb, require, warn)
	return c.ID, c.Basis, e
}
