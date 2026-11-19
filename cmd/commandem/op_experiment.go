package main

// Explicit study execution is a command-side prerequisite check. This code
// reads only canonical manifest metadata and the core's bounded prereg facts.
// It neither dispatches nor proves a runtime route or financial cap.
import (
	"fmt"
	"io"
	"math"
	"path/filepath"
	"slices"
	"strings"

	"github.com/CommandemAI/commandem/internal/experiment"
	"github.com/CommandemAI/commandem/internal/operation"
	"github.com/CommandemAI/commandem/internal/registry"
	"github.com/CommandemAI/commandem/internal/roadmap"
)

type opExperimentSource struct {
	registered bool
	root       string
	rows       []experiment.LifecycleRow
}

func opLoadExperimentSource(project string) (opExperimentSource, error) {
	projects, err := registry.Load()
	if err != nil {
		return opExperimentSource{}, fmt.Errorf("op study: load registry: %w", err)
	}
	for _, p := range projects {
		if p.Name != project {
			continue
		}
		manifest := registry.ManifestPath(p.WorkingDir)
		source := opExperimentSource{registered: true, root: filepath.Dir(manifest)}
		source.rows, err = experiment.ReadLifecycle(manifest, project)
		if err != nil {
			return source, fmt.Errorf("op study metadata for %s: %w", project, err)
		}
		return source, nil
	}
	return opExperimentSource{}, nil
}

// opStudyIntents resolves only explicit execution_phase values matched to the
// exact durable Mission ID. Absent/prepare stays ordinary preparation. The
// returned total is usable only when every linked execution has a known cap.
func opStudyIntents(source opExperimentSource, project, missionID string) ([]operation.StudyIntent, *float64, []operation.PlanWarning, error) {
	var intents []operation.StudyIntent
	var warnings []operation.PlanWarning
	total, allCapsKnown := 0.0, true
	capSumInvalid := false
	missionRef := project + "@" + missionID
	for _, row := range source.rows {
		d := row.Declaration
		if d.MissionID != missionID || d.ExecutionPhase == "" || d.ExecutionPhase == "prepare" {
			continue
		}
		if err := experiment.CheckStudyPrerequisites(source.root, d, d.ExecutionPhase); err != nil {
			return nil, nil, nil, fmt.Errorf("op study %s::%s (%s): %w", project, d.Name, d.ExecutionPhase, err)
		}
		intents = append(intents, operation.StudyIntent{Ref: project + "::" + d.Name, Phase: d.ExecutionPhase})
		// ReadLifecycle sanitizes invalid cap metadata to nullable row.CapUSD
		// and retains its invalid_cap finding. Cap metadata only sizes this
		// estimate; it must not add an admission gate to complete prerequisites.
		if row.CapUSD == nil {
			allCapsKnown = false
		} else {
			total += *row.CapUSD
			if math.IsNaN(total) || math.IsInf(total, 0) {
				capSumInvalid = true
				allCapsKnown = false
			}
		}
		// Findings remain visible even when prerequisites qualify. In
		// particular, an unknown route with both prerequisites is not free
		// and does not become a resolved/bound runtime route.
		for _, finding := range row.Findings {
			warnings = append(warnings, operation.PlanWarning{
				MissionRef: missionRef, Kind: "experiment_" + finding.Code,
				Detail: fmt.Sprintf("%s::%s: %s", project, d.Name, finding.Message),
			})
		}
	}
	slices.SortFunc(intents, func(a, b operation.StudyIntent) int {
		if c := strings.Compare(a.Ref, b.Ref); c != 0 {
			return c
		}
		return strings.Compare(a.Phase, b.Phase)
	})
	if len(intents) == 0 {
		return nil, nil, warnings, nil
	}
	if capSumInvalid {
		warnings = append(warnings, operation.PlanWarning{
			MissionRef: missionRef, Kind: "experiment_cap_sum_invalid",
			Detail: "The recorded study caps do not have a finite planning sum; the lane keeps its existing average-cost estimate.",
		})
	}
	if !allCapsKnown {
		warnings = append(warnings, operation.PlanWarning{
			MissionRef: missionRef, Kind: "experiment_cap_unknown",
			Detail: "The explicit study cap total is unknown or cannot be represented; this lane keeps the existing average-cost planning estimate. No study cost total or enforced spend cap is established.",
		})
		return intents, nil, warnings, nil
	}
	warnings = append(warnings, operation.PlanWarning{
		MissionRef: missionRef, Kind: "experiment_cap_sizing",
		Detail: "This lane's planning estimate uses the recorded study cap(s); this is not measured spend or runtime cap enforcement.",
	})
	return intents, &total, warnings, nil
}

// opPrepareExperimentCandidates refuses the whole requested plan on one failed
// explicit intent. Dropping that candidate would make its dependencies look
// out-of-batch to the existing pure planner and can wrongly admit its child.
func opPrepareExperimentCandidates(candidates []operation.Candidate) ([]operation.Candidate, []operation.PlanWarning, error) {
	out := append([]operation.Candidate(nil), candidates...)
	cache := map[string]opExperimentSource{}
	var warnings []operation.PlanWarning
	for i := range out {
		c := &out[i]
		ref, ok := roadmap.ParseRef(c.MissionRef)
		if !ok || ref.ID == "" || ref.Project != c.Project {
			return nil, nil, fmt.Errorf("op study: candidate needs exact project/durable MissionRef: %s", c.MissionRef)
		}
		source, found := cache[c.Project]
		if !found {
			var err error
			source, err = opLoadExperimentSource(c.Project)
			if err != nil {
				return nil, nil, err
			}
			if !source.registered {
				if len(c.StudyIntents) != 0 {
					return nil, nil, fmt.Errorf("op study: bound candidate project %s is no longer registered", c.Project)
				}
				continue // preserve already-resolved unbound ordinary work
			}
			cache[c.Project] = source
		}
		intents, cap, notes, err := opStudyIntents(source, c.Project, ref.ID)
		if err != nil {
			return nil, nil, err
		}
		c.StudyIntents = intents
		if cap != nil {
			c.EstCostUSD = *cap
		}
		warnings = append(warnings, notes...)
	}
	return out, warnings, nil
}

// opCheckExperimentIntents rechecks current canonical prerequisites and exact
// identity/phase, not a historical approval hash or actual billing binding.
// stageIndex=-1 checks every pending lane before scheduling; dispatch passes
// its one current stage index and rechecks on every resume/stage admission.
func opCheckExperimentIntents(op *operation.Operation, stageIndex int) ([]operation.PlanWarning, error) {
	if stageIndex < -1 || stageIndex >= len(op.Stages) {
		return nil, fmt.Errorf("op study: invalid stage %d", stageIndex)
	}
	cache := map[string]opExperimentSource{}
	var advisories []operation.PlanWarning
	for gi, stage := range op.Stages {
		if stageIndex >= 0 && gi != stageIndex {
			continue
		}
		for _, lane := range stage.Lanes {
			if lane.State != operation.LanePlanned {
				continue
			}
			source, found := cache[lane.Project]
			if !found {
				var err error
				source, err = opLoadExperimentSource(lane.Project)
				if err != nil {
					if len(lane.StudyIntents) != 0 {
						return nil, err
					}
					// Preserve previously untracked work. Unreadable metadata
					// does not establish a study intent, and this optional
					// fresh check is not a universal research sandbox.
					advisories = append(advisories, operation.PlanWarning{
						MissionRef: lane.MissionRef, Kind: "study_metadata_unavailable",
						Detail: fmt.Sprintf("lane %s in %s remains unbound ordinary work; current explicit study intent could not be checked", lane.ID, lane.Project),
					})
					continue
				}
				cache[lane.Project] = source
			}
			if !source.registered {
				if len(lane.StudyIntents) != 0 {
					return nil, fmt.Errorf("op lane %s: bound study project is no longer registered; replan", lane.ID)
				}
				continue
			}
			if lane.MissionRef == "" {
				// adjust's anonymous task cannot identify which declared
				// execution it means. Require a fresh Mission-bound plan
				// when readable metadata declares explicit execution.
				for _, row := range source.rows {
					if row.ExecutionPhase != "" && row.ExecutionPhase != "prepare" {
						return nil, fmt.Errorf("op lane %s: project %s has explicit study execution intent; anonymous added lanes require replanning with an exact MissionRef", lane.ID, lane.Project)
					}
				}
				if len(lane.StudyIntents) != 0 {
					return nil, fmt.Errorf("op lane %s: study intent without a MissionRef requires replanning", lane.ID)
				}
				continue
			}
			ref, ok := roadmap.ParseRef(lane.MissionRef)
			if !ok || ref.ID == "" || ref.Project != lane.Project {
				if len(lane.StudyIntents) == 0 {
					continue
				}
				return nil, fmt.Errorf("op lane %s: invalid durable MissionRef; replan", lane.ID)
			}
			current, _, _, err := opStudyIntents(source, lane.Project, ref.ID)
			if err != nil {
				return nil, err
			}
			if !slices.Equal(current, lane.StudyIntents) {
				return nil, fmt.Errorf("op lane %s: explicit study identity/phase changed or is missing from the reviewed lane; replan", lane.ID)
			}
		}
	}
	return advisories, nil
}

func opPrintExperimentAdvisories(w io.Writer, advisories []operation.PlanWarning) {
	for _, advisory := range advisories {
		fmt.Fprintf(w, "commandem: [%s] %s\n", advisory.Kind, advisory.Detail)
	}
}

func opMergeExperimentAdvisories(existing, more []operation.PlanWarning) []operation.PlanWarning {
	out := append([]operation.PlanWarning(nil), existing...)
	for _, advisory := range more {
		if !slices.ContainsFunc(out, func(old operation.PlanWarning) bool {
			return old.MissionRef == advisory.MissionRef && old.Kind == advisory.Kind && old.Detail == advisory.Detail
		}) {
			out = append(out, advisory)
		}
	}
	return out
}
