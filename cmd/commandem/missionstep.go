package main

import (
	"github.com/CommandemAI/commandem/internal/agents"
	"github.com/CommandemAI/commandem/internal/missionstep"
	"github.com/CommandemAI/commandem/internal/operation"
	"github.com/CommandemAI/commandem/internal/registry"
	"github.com/CommandemAI/commandem/internal/roadmap"
	"github.com/CommandemAI/commandem/internal/sessiongraph"
	"github.com/CommandemAI/commandem/internal/workbench"
)

// missionStepBranch resolves the branch Land evidence should be read from:
// whatever this working dir actually has checked out, via the same
// `rev-parse --abbrev-ref HEAD` internal/workbench.TrunkBranch already
// uses for "the branch Land targets". Guessing "main" would silently find
// no Land evidence at all on a repo whose default branch is "master" (or
// anything else) -- this machine's own `git init` (no explicit -b) defaults
// to "master", so that is not a hypothetical. An error (not a git repo,
// detached HEAD, ...) falls back to missionstep.LandEvidenceSet's own
// DefaultBranch by returning "".
func missionStepBranch(workingDir string) string {
	branch, err := workbench.TrunkBranch(workingDir)
	if err != nil || branch == "" || branch == "HEAD" {
		return ""
	}
	return branch
}

// loadMissionStepEvidence gathers the fleet-wide evidence missionstep.
// DeriveAll needs, ONCE per command invocation: every AgentRun/Receipt/
// session anchor/op lane currently on disk. internal/missionstep cannot
// live inside internal/roadmap (it transitively imports internal/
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
	}
	return ev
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

// missionCardStep is the board-card analog of missionViewStep.
type missionCardStep struct {
	roadmap.MissionCard
	Step *missionstep.Result `json:"step,omitempty"`
}

// attachCardSteps groups cards by owning project (Project name + WorkingDir,
// since a shared-roadmap merge can show the same Project name for
// differently-sourced cards) and calls missionstep.DeriveAll ONCE per
// group -- never once per card -- so a fleet-wide board render still does
// exactly one `git log` per PROJECT, not per Mission. A card with no
// WorkingDir (should not happen for a registered project, but defensive)
// is skipped rather than guessed at.
func attachCardSteps(cards []roadmap.MissionCard, ev missionstep.Evidence) []missionCardStep {
	type key struct{ project, dir string }
	groups := map[key][]int{}
	for i, c := range cards {
		groups[key{c.Project, c.WorkingDir}] = append(groups[key{c.Project, c.WorkingDir}], i)
	}
	out := make([]missionCardStep, len(cards))
	for i, c := range cards {
		out[i] = missionCardStep{MissionCard: c}
	}
	for k, idxs := range groups {
		if k.dir == "" {
			continue
		}
		proj := registry.ProjectConfig{Name: k.project, WorkingDir: k.dir}
		missions := make([]registry.Mission, 0, len(idxs))
		for _, i := range idxs {
			missions = append(missions, registry.Mission{Id: cards[i].ID, Status: cards[i].Status})
		}
		steps := missionstep.DeriveAll(proj, missions, ev, missionStepBranch(proj.WorkingDir))
		for _, i := range idxs {
			if cards[i].ID == "" {
				continue
			}
			if r, ok := steps[cards[i].ID]; ok {
				rc := r
				out[i].Step = &rc
			}
		}
	}
	return out
}
