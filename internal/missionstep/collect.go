package missionstep

import (
	"time"

	"github.com/CommandemAI/commandem/internal/agents"
	"github.com/CommandemAI/commandem/internal/operation"
	"github.com/CommandemAI/commandem/internal/registry"
	"github.com/CommandemAI/commandem/internal/sessiongraph"
)

// LaneIndex builds the map[MissionRef][]operation.Lane every Input needs,
// from every lane in every currently-stored operation. Build this ONCE per
// invocation (operation.Open().List()), never once per project or Mission
// -- operations are fleet-wide, not scoped to one project, so there is
// nothing to repeat per project.
func LaneIndex(ops []*operation.Operation) map[string][]operation.Lane {
	idx := map[string][]operation.Lane{}
	for _, op := range ops {
		if op == nil {
			continue
		}
		for _, stage := range op.Stages {
			for _, lane := range stage.Lanes {
				if lane.MissionRef == "" {
					continue
				}
				idx[lane.MissionRef] = append(idx[lane.MissionRef], lane)
			}
		}
	}
	return idx
}

// LaneVerdictEvidence preserves the lane binding and provenance of one
// recorded integration verdict. A LaneID is local to an operation, so a
// verdict must never be resolved against a fleet-wide LaneID map.
type LaneVerdictEvidence struct {
	OperationID     string
	OperationSchema int
	StageIndex      int
	Lane            operation.Lane
	Verdict         operation.LaneVerdict
	Ambiguous       bool // more than one verdict names this lane in its stage
	// At is when the stage's integration recorded its verdicts (StackedAt).
	// Zero when the record carries no time.
	At time.Time
}

// VerdictIndex joins each stage's verdicts to that SAME stage's lanes in
// one pass per loaded operation. Like LaneIndex, build this once from the
// already-loaded store, then share it across projects and Missions. Orphan
// verdicts and ambiguous duplicate lane IDs cannot name a Mission safely.
func VerdictIndex(ops []*operation.Operation) map[string][]LaneVerdictEvidence {
	idx := map[string][]LaneVerdictEvidence{}
	for _, op := range ops {
		if op == nil {
			continue
		}
		for _, stage := range op.Stages {
			if stage.Integration == nil {
				continue
			}
			lanes := make(map[string]operation.Lane, len(stage.Lanes))
			counts := make(map[string]int, len(stage.Lanes))
			for _, lane := range stage.Lanes {
				lanes[lane.ID] = lane
				counts[lane.ID]++
			}
			verdictCounts := make(map[string]int, len(stage.Integration.LaneVerdicts))
			for _, verdict := range stage.Integration.LaneVerdicts {
				verdictCounts[verdict.LaneID]++
			}
			seen := make(map[string]bool, len(verdictCounts))
			for _, verdict := range stage.Integration.LaneVerdicts {
				lane, ok := lanes[verdict.LaneID]
				if !ok || verdict.LaneID == "" || counts[verdict.LaneID] != 1 || lane.MissionRef == "" || seen[verdict.LaneID] {
					continue
				}
				seen[verdict.LaneID] = true
				item := LaneVerdictEvidence{
					OperationID: op.ID, OperationSchema: op.SchemaVersion, StageIndex: stage.Index,
					Lane: lane, Verdict: verdict, Ambiguous: verdictCounts[verdict.LaneID] != 1,
				}
				if stage.Integration.StackedAt != nil {
					item.At = *stage.Integration.StackedAt
				}
				idx[lane.MissionRef] = append(idx[lane.MissionRef], item)
			}
		}
	}
	return idx
}

// RunsForProject/ReceiptsForProject/AnchorsForProject filter already-loaded,
// fleet-wide evidence down to one project. The caller loads each store
// ONCE per invocation (agents.LoadStore().ListRuns(), agents.
// RecentReceipts(0), sessiongraph.LoadAnchors()) and reuses the same lists
// across every project being rendered -- never once per Mission, which
// would reintroduce the per-Mission-subprocess mistake in memory instead
// of on disk.
func RunsForProject(runs []*agents.AgentRun, project string) []agents.AgentRun {
	out := make([]agents.AgentRun, 0)
	for _, r := range runs {
		if r != nil && r.Project == project {
			out = append(out, *r)
		}
	}
	return out
}

func ReceiptsForProject(receipts []agents.Receipt, project string) []agents.Receipt {
	out := make([]agents.Receipt, 0)
	for _, r := range receipts {
		if r.Project == project {
			out = append(out, r)
		}
	}
	return out
}

func AnchorsForProject(anchors []sessiongraph.Anchor, project string) []sessiongraph.Anchor {
	out := make([]sessiongraph.Anchor, 0)
	for _, a := range anchors {
		if a.Project == project {
			out = append(out, a)
		}
	}
	return out
}

// Evidence is the fleet-wide evidence a caller loads once per invocation
// (not once per project) before calling DeriveAll per project.
type Evidence struct {
	Runs             []*agents.AgentRun
	Receipts         []agents.Receipt
	Anchors          []sessiongraph.Anchor
	LaneByMission    map[string][]operation.Lane
	VerdictByMission map[string][]LaneVerdictEvidence
}

// DeriveAll computes Step for every Mission of ONE project in one pass:
// filters the project's runs/receipts/anchors from the already-loaded
// fleet-wide Evidence, resolves Land evidence with ONE `git log` call
// (LandEvidenceSet), then calls Derive once per Mission against the
// shared evidence. This is the shape every call site (`roadmap <project>
// --json`, `roadmap --board --json`, /api/roadmap) uses, rather than a
// per-Mission git/store read -- see the Performance measurement in this
// Mission's commit for the numbers that convicted batching.
//
// Land evidence is best-effort: a project whose working_dir is not a git
// repo (or is unreadable) renders with no Land evidence for any of its
// Missions rather than failing the whole roadmap -- the same
// offline-tolerant posture `commandem fleet`'s node pulls use.
func DeriveAll(project registry.ProjectConfig, missions []registry.Mission, ev Evidence, branch string) map[string]Result {
	scan, _ := scanLand(project.WorkingDir, branch)
	return deriveAllFromLand(project, missions, ev, scan.Land, scan.EarliestTrailerAt)
}

// DeriveAllCached is DeriveAll's cached counterpart (the fix for the
// 2026-10-21 `roadmap --board --json` latency regression -- see cache.go's
// doc comment): Land evidence is resolved through a shared LandCache
// (loaded once per invocation, passed to every project's call) instead of
// an unconditional git log. A project whose branch HEAD hasn't moved since
// the cache's last write skips the expensive git log entirely. Every
// production call site (the board fan-out, the single-project `roadmap
// <project> --json` path) uses this; DeriveAll stays uncached for tests
// and any caller that deliberately wants no cache-file interaction.
func DeriveAllCached(project registry.ProjectConfig, missions []registry.Mission, ev Evidence, cache *LandCache) map[string]Result {
	land, _, earliestTrailerAt := cache.Resolve(project.Name, project.WorkingDir)
	return deriveAllFromLand(project, missions, ev, land, earliestTrailerAt)
}

// deriveAllFromLand is the shared core both DeriveAll and DeriveAllCached
// reduce to once Land evidence is in hand (fresh or cached) -- filtering
// the project's own runs/receipts/anchors and calling Derive once per
// Mission.
func deriveAllFromLand(project registry.ProjectConfig, missions []registry.Mission, ev Evidence, land map[string]string, earliestTrailerAt time.Time) map[string]Result {
	runs := RunsForProject(ev.Runs, project.Name)
	receipts := ReceiptsForProject(ev.Receipts, project.Name)
	anchors := AnchorsForProject(ev.Anchors, project.Name)

	out := make(map[string]Result, len(missions))
	for _, m := range missions {
		if m.Id == "" {
			continue
		}
		li := LandInfo{}
		if sha, ok := land[m.Id]; ok {
			li.Landed, li.SHA = true, sha
		}
		out[m.Id] = Derive(Input{
			Project:           project,
			Mission:           m,
			Runs:              runs,
			Receipts:          receipts,
			Anchors:           anchors,
			LaneByMission:     ev.LaneByMission,
			VerdictByMission:  ev.VerdictByMission,
			Land:              li,
			EarliestTrailerAt: earliestTrailerAt,
		})
	}
	return out
}
