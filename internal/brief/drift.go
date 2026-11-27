package brief

import (
	"os"
	"path/filepath"
)

// DriftState is one project's managed-block freshness against the directives
// `commandem brief` would write now. The words cross the --json boundary
// (health result "state"), so they are fixed.
type DriftState string

const (
	DriftCurrent  DriftState = "current"  // every guidance file holds the current block
	DriftStale    DriftState = "stale"    // a block exists but differs from what brief would write
	DriftDeferred DriftState = "deferred" // a write is due but the shared writer refuses it now
	DriftMissing  DriftState = "missing"  // a guidance file or its managed block is absent
)

// Drift is the classification plus the cause a reader needs without
// correlating logs: Reason is the writer's fixed refusal code for deferred
// ("dirty_tracked_guidance", "marker_conflict", ...) and empty otherwise.
// Files names the targets that need a write.
type Drift struct {
	State  DriftState
	Reason string
	Files  []string
}

// ClassifyDrift reuses brief's own comparator and writer preflight instead of
// restating them: GuidanceFreshness decides whether a target would change and
// PlanGuidance decides whether the writer would refuse now (a dirty tracked
// guidance file defers every write in the project). directiveComposed and
// fullComposed are the two compositions brief already builds. Read-only.
func ClassifyDrift(workingDir, directiveComposed, fullComposed string) Drift {
	var d Drift
	missing, stale := false, false
	for _, name := range Targets(workingDir, false) {
		b, err := os.ReadFile(filepath.Join(workingDir, name))
		existing := ""
		if err == nil {
			existing = string(b)
		} else if !os.IsNotExist(err) {
			continue // unreadable: unknown, not drift
		}
		action, _ := GuidanceFreshness(existing, directiveComposed, fullComposed)
		switch action {
		case ActionSkip:
			d.State, d.Reason = DriftDeferred, "marker_conflict"
			d.Files = append(d.Files, name)
		case ActionCreate, ActionAppend:
			missing = true
			d.Files = append(d.Files, name)
		case ActionUpdate:
			stale = true
			d.Files = append(d.Files, name)
		}
	}
	if d.State == DriftDeferred {
		return d
	}
	if !missing && !stale {
		d.State = DriftCurrent
		return d
	}
	if _, err := PlanGuidance(workingDir, directiveComposed, false, false); err != nil {
		d.State, d.Reason = DriftDeferred, GuidanceWriteReason(err)
		if d.Reason == "" {
			d.Reason = "unreadable"
		}
		return d
	}
	if missing {
		d.State = DriftMissing
	} else {
		d.State = DriftStale
	}
	return d
}
