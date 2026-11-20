package main

import (
	"sync"

	"golang.org/x/sync/errgroup"

	"github.com/CommandemAI/commandem/internal/agents"
	"github.com/CommandemAI/commandem/internal/missionstep"
	"github.com/CommandemAI/commandem/internal/operation"
	"github.com/CommandemAI/commandem/internal/registry"
	"github.com/CommandemAI/commandem/internal/roadmap"
	"github.com/CommandemAI/commandem/internal/sessiongraph"
	"github.com/CommandemAI/commandem/internal/sources"
	"github.com/CommandemAI/commandem/internal/workbench"
)

// loadMissionStepEvidence gathers the fleet-wide evidence missionstep.
// DeriveAllCached needs, ONCE per command invocation: every AgentRun/
// Receipt/session anchor/op lane currently on disk. internal/missionstep
// cannot live inside internal/roadmap (it transitively imports internal/
// sessiongraph and internal/operation, both of which already import
// internal/roadmap -- adding that import INTO internal/roadmap would
// cycle), so this composition lives here at the cmd layer, the same
// "heavier package, mirror/compose rather than relocate" call
// internal/contract's roadmap.go already documents.
//
// Every store read here is best-effort: a missing or corrupt store
// degrades to an empty list (a project's Missions still render, just with
// less evidence) rather than failing the whole roadmap read, matching the
// quarantine-corrupt-continue-empty doctrine every other state-file reader
// follows (CLAUDE.md "Contract resilience").
func loadMissionStepEvidence() missionstep.Evidence {
	var ev missionstep.Evidence
	if store, err := agents.LoadStore(); err == nil && store != nil {
		ev.Runs = store.ListRuns()
	}
	if receipts, err := agents.RecentReceipts(0); err == nil {
		ev.Receipts = receipts
	}
	if anchors, err := sessiongraph.LoadAnchors(); err == nil {
		ev.Anchors = anchors
	}
	if ops, err := operation.Open().List(); err == nil {
		ev.LaneByMission = missionstep.LaneIndex(ops)
		// Resolve verdicts against their own operation stage, once for the
		// invocation. Lane IDs are reused by different operations and stages.
		ev.VerdictByMission = missionstep.VerdictIndex(ops)
	}
	return ev
}

// workbenchLaneWorkingDirs returns the set of registered working dirs that
// are agent workbench lanes (`commandem workbench new`) -- the SAME
// predicate `internal/snapshot` already uses to hide lanes from `status`/
// `stream`/`projects`/`/api/status` by default (Mission 800). The board's
// own missionstep fan-out (attachCardSteps) is a SECOND place that needs
// this exclusion, found the hard way: a 2026-10-21 coordinator measurement
// of `roadmap --board --json` showed 68 of 116 projects carrying Missions
// were workbench lanes -- full worktree clones that inherit their base
// repo's ENTIRE commit history, so each one's Land-evidence git log cost
// as much as the primary checkout's. roadmap.BoardData() itself (the
// existing registry/manifest walk this fan-out rides) never filtered
// these out; this is the first per-project SUBPROCESS cost layered on top
// of it, so it is the first place that exclusion actually matters for
// latency, not just display noise. A failed registry.Load() degrades to
// an empty set (nothing excluded) rather than erroring the whole board.
func workbenchLaneWorkingDirs() map[string]bool {
	configs, err := registry.Load()
	if err != nil {
		return nil
	}
	out := make(map[string]bool, len(configs))
	for _, c := range configs {
		if workbench.IsLaneProject(c.Tags, c.WorkingDir) {
			out[c.WorkingDir] = true
		}
	}
	return out
}

// missionViewStep wraps roadmap.MissionView with the additive `step`
// field (Mission m-fed79cd3 Slice 3): a derived, never-stored indicator
// of how far a Mission's REAL work has gotten, independent of its stored
// Status. Step is a pointer so an un-derivable Mission (no durable Id)
// omits the key entirely rather than emitting a half-filled object.
type missionViewStep struct {
	roadmap.MissionView
	Step *missionstep.Result `json:"step,omitempty"`
}

// attachMissionSteps zips a project's sorted MissionViews with their
// already-computed steps (keyed by Mission.Id).
func attachMissionSteps(views []roadmap.MissionView, steps map[string]missionstep.Result) []missionViewStep {
	out := make([]missionViewStep, len(views))
	for i, v := range views {
		out[i] = missionViewStep{MissionView: v}
		if v.Mission.Id == "" {
			continue
		}
		if r, ok := steps[v.Mission.Id]; ok {
			rc := r
			out[i].Step = &rc
		}
	}
	return out
}

// cardStepMission rebuilds the slice of a registry.Mission that
// missionstep.Derive reads from a board card: id, status and the newest
// comment's time. PredatesTracking compares only the LAST comment's
// timestamp to the project's earliest trailer, so the card's LastCommentAt
// is exactly the input the project verb sees. Before 2026-11-19 the board
// passed id and status only; with no comments the rule always answered
// legacy, and 120 Commandem Missions read legacy on the board but
// declared_done in `roadmap Commandem --json`.
func cardStepMission(c roadmap.MissionCard) registry.Mission {
	m := registry.Mission{Id: c.ID, Status: c.Status}
	if c.LastCommentAt != "" {
		m.Comments = []registry.MissionComment{{At: c.LastCommentAt}}
	}
	return m
}

// missionCardStep is the board-card analog of missionViewStep.
type missionCardStep struct {
	roadmap.MissionCard
	Step *missionstep.Result `json:"step,omitempty"`
}

// attachCardSteps groups cards by owning project (Project name + WorkingDir,
// since a shared-roadmap merge can show the same Project name for
// differently-sourced cards), excludes workbench lanes (see
// workbenchLaneWorkingDirs), and resolves missionstep.DeriveAllCached ONCE
// per remaining group -- never once per card.
//
// Groups run with BOUNDED PARALLELISM (sources.FanoutLimit, the same cap
// internal/snapshot's own per-project subprocess fan-out uses) instead of
// sequentially: this is a per-project SUBPROCESS cost (one cheap git
// rev-parse always, one git log on a cache miss), and ~100 of those run
// one at a time is exactly the latency the 2026-10-21 coordinator
// measurement convicted. A LandCache (loaded once, saved once after every
// group finishes) means a repeat call with no project's HEAD having moved
// does zero git log work at all, cache-cold projects aside.
func attachCardSteps(cards []roadmap.MissionCard, ev missionstep.Evidence) []missionCardStep {
	excluded := workbenchLaneWorkingDirs()
	type key struct{ project, dir string }
	groups := map[key][]int{}
	for i, c := range cards {
		if excluded[c.WorkingDir] {
			continue
		}
		groups[key{c.Project, c.WorkingDir}] = append(groups[key{c.Project, c.WorkingDir}], i)
	}
	out := make([]missionCardStep, len(cards))
	for i, c := range cards {
		out[i] = missionCardStep{MissionCard: c}
	}

	type job struct {
		proj     registry.ProjectConfig
		missions []registry.Mission
		idxs     []int
	}
	jobs := make([]job, 0, len(groups))
	for k, idxs := range groups {
		if k.dir == "" {
			continue
		}
		proj := registry.ProjectConfig{Name: k.project, WorkingDir: k.dir}
		missions := make([]registry.Mission, 0, len(idxs))
		for _, i := range idxs {
			missions = append(missions, cardStepMission(cards[i]))
		}
		jobs = append(jobs, job{proj: proj, missions: missions, idxs: idxs})
	}

	cache := missionstep.LoadLandCache()
	var mu sync.Mutex
	var g errgroup.Group
	g.SetLimit(sources.FanoutLimit)
	for _, j := range jobs {
		j := j
		g.Go(func() error {
			steps := missionstep.DeriveAllCached(j.proj, j.missions, ev, cache)
			mu.Lock()
			for _, i := range j.idxs {
				if cards[i].ID == "" {
					continue
				}
				if r, ok := steps[cards[i].ID]; ok {
					rc := r
					out[i].Step = &rc
				}
			}
			mu.Unlock()
			return nil
		})
	}
	_ = g.Wait() // every job above always returns nil; nothing to report
	_ = cache.Save()
	return out
}
