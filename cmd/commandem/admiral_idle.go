package main

import (
	"errors"
	"os"
	"time"

	"github.com/CommandemAI/commandem/internal/admiral"
	"github.com/CommandemAI/commandem/internal/announce"
	"github.com/CommandemAI/commandem/internal/buildslot"
	"github.com/CommandemAI/commandem/internal/chatlanes"
	"github.com/CommandemAI/commandem/internal/lanepark"
	"github.com/CommandemAI/commandem/internal/registry"
	"github.com/CommandemAI/commandem/internal/rules"
	"github.com/CommandemAI/commandem/internal/squadron"
	"github.com/CommandemAI/commandem/internal/workbenchlane"
)

// admiralIdleLaneMinutes is the idle threshold of the idle-lane trigger.
// The idle_lane_minutes preference sets it; COMMANDEM_IDLE_LANE_MINUTES
// overrides the preference when in range; the default is rules.AdmIdleLaneMinutes.
func admiralIdleLaneMinutes(pref int) int {
	return rules.ResolveIdleLaneMinutes(os.Getenv("COMMANDEM_IDLE_LANE_MINUTES"), pref)
}

// admiralIdleLanes lists idle live lanes from the chat ledger, named by the
// trusted name registry and normalized to their base project.
func admiralIdleLanes(
	lanes func() ([]chatlanes.Entry, error),
	boards func() ([]*squadron.Squadron, error),
	slotSessions func() map[string]bool,
) func() ([]rules.AdmIdleLane, error) {
	return func() ([]rules.AdmIdleLane, error) {
		entries, err := lanes()
		if err != nil {
			return nil, err
		}
		openBoards, _ := boards() // The squadron source reports read errors.
		configs, err := registry.Load()
		if err != nil {
			return nil, err
		}
		tagged := make([]workbenchlane.Tagged, 0, len(configs))
		workbenches := make(map[string]string)
		for _, c := range configs {
			tagged = append(tagged, workbenchlane.Tagged{Name: c.Name, Tags: c.Tags})
			if workbenchlane.IsLaneProject(c.Tags, c.WorkingDir) {
				workbenches[c.Name] = c.WorkingDir
			}
		}
		nameFor := func(l chatlanes.Entry) string {
			if l.PreferenceKey == nil {
				return ""
			}
			return announce.NameForPreferenceKey(*l.PreferenceKey)
		}
		active := admiral.IdleSlotJobOwners(buildslot.ReadActiveJobs(time.Now(), nil), entries, openBoards, workbenches, admiralProcessMatches)
		for session := range slotSessions() {
			active[session] = true
		}
		out := admiral.IdleLanes(entries, openBoards, active, admiralProcessMatches, nameFor,
			func(p string) string { return workbenchlane.NormalizeProject(p, tagged) })
		parks, perr := lanepark.Read(lanepark.Path())
		if perr != nil && !errors.Is(perr, lanepark.ErrCorrupt) {
			return nil, perr
		}
		lanepark.Stamp(out, parks, time.Now())
		return out, nil
	}
}

// admiralReadyWork reads every base project's roadmap for open pending tasks.
func admiralReadyWork() ([]rules.AdmReadyWork, error) {
	configs, err := registry.Load()
	if err != nil {
		return nil, err
	}
	now := time.Now()
	projects := make(map[string][]registry.Mission, len(configs))
	for _, c := range configs {
		if workbenchlane.IsLaneProject(c.Tags, c.WorkingDir) {
			continue
		}
		cfg, err := registry.LoadManifest(c.WorkingDir)
		if err != nil {
			continue // a project without a readable roadmap has no ready work
		}
		projects[c.Name] = cfg.Missions
	}
	claimed := claimedRoadmapTasks()
	var out []rules.AdmReadyWork
	for _, c := range configs {
		if w := rules.ReadyWorkExcluding(c.Name, projects, now, claimed); w.Count > 0 {
			out = append(out, w)
		}
	}
	return out, nil
}

// claimedRoadmapTasks is the set of roadmap task IDs a lane holds on an open
// squadron board. A held task is not free work for another idle lane.
func claimedRoadmapTasks() map[string]bool {
	boards, _, _ := squadron.Open().ListReadOnly() // read errors are reported by the squadron source
	return claimedRoadmapTasksFrom(boards)
}

// claimedRoadmapTasksFrom reads two claim shapes from open boards: a planned
// task a member holds (TaskID with ClaimedBy, not done or failed), and the
// task_ref of a live member that has not finished (a manual board records the
// claim only there, with no planned tasks).
func claimedRoadmapTasksFrom(boards []*squadron.Squadron) map[string]bool {
	claimed := map[string]bool{}
	for _, s := range boards {
		if s == nil || s.Closed() {
			continue
		}
		for _, t := range s.PlannedTasks {
			if t.TaskID != "" && t.ClaimedBy != "" && t.State != squadron.TaskDone && t.State != squadron.TaskFailed {
				claimed[t.TaskID] = true
			}
		}
		for _, m := range s.Members {
			if m.TaskRef != "" && m.Live() && m.Status != squadron.StatusDone && m.Status != squadron.StatusStopped {
				claimed[m.TaskRef] = true
			}
		}
	}
	return claimed
}
