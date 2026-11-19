package main

// Active now: which roadmap Missions have agent work in flight, joined from
// data commandem already persists (queue runs and receipts carry the Mission
// ref). Additive fields on `commandem plan --json`; the Plan view reads them
// from the refresh it already performs, so there is no new poll and no
// Swift-side join.

import (
	"sort"
	"time"

	"github.com/CommandemAI/commandem/internal/agents"
	"github.com/CommandemAI/commandem/internal/roadmap"
)

// failedCheckWindow bounds how long a failed verify gate keeps a Mission in
// Active now. An old failure is history, not work in flight.
const failedCheckWindow = 24 * time.Hour

// planActiveWork is one Mission with work in flight.
type planActiveWork struct {
	Project   string `json:"project"`
	MissionID string `json:"mission_id,omitempty"`
	Index     int    `json:"index"`
	Title     string `json:"title"`
	// State: awaiting_approval | running | queued | failed_check.
	State string `json:"state"`
	Agent string `json:"agent,omitempty"`
	RunID string `json:"run_id"`
	// SinceSeconds is time in this state, from the newest timestamp the run
	// records (ended, started, else enqueued). Approximate for approval
	// waits: the store keeps no phase-transition stamp.
	SinceSeconds int64 `json:"since_seconds"`
	// Action: approve | watch | debrief, each an existing route.
	Action string `json:"action"`
}

func missionCardRef(c roadmap.MissionCard) string {
	return roadmap.MissionRef{Project: c.Project, ID: c.ID, N: c.Index}.String()
}

// matchMissionCard resolves a run/receipt MissionRef to a card, by durable ID
// first and the legacy 1-based position otherwise. Unknown refs return false.
func matchMissionCard(raw string, cards []roadmap.MissionCard) (roadmap.MissionCard, bool) {
	ref, ok := roadmap.ParseRef(raw)
	if !ok {
		return roadmap.MissionCard{}, false
	}
	for _, c := range cards {
		if c.Project != ref.Project {
			continue
		}
		if ref.ID != "" && c.ID == ref.ID {
			return c, true
		}
		if ref.ID == "" && c.Index == ref.N {
			return c, true
		}
	}
	return roadmap.MissionCard{}, false
}

func runStamp(r *agents.AgentRun) time.Time {
	for _, t := range []time.Time{r.EndedAt, r.StartedAt, r.EnqueuedAt} {
		if !t.IsZero() {
			return t
		}
	}
	return time.Time{}
}

func activeRank(state string) int {
	switch state {
	case "awaiting_approval":
		return 0
	case "running":
		return 1
	case "queued":
		return 2
	}
	return 3
}

func buildActiveNow(runs []*agents.AgentRun, cards []roadmap.MissionCard, now time.Time) []planActiveWork {
	best := map[string]planActiveWork{}
	newest := map[string]time.Time{} // newest run stamp of ANY phase per Mission
	for _, r := range runs {
		if r == nil || r.MissionRef == "" {
			continue
		}
		card, ok := matchMissionCard(r.MissionRef, cards)
		if !ok {
			continue
		}
		key := missionCardRef(card)
		stamp := runStamp(r)
		if stamp.After(newest[key]) {
			newest[key] = stamp
		}
		var state, action string
		switch r.Phase {
		case agents.AwaitingApproval, agents.AwaitingContextReview:
			state, action = "awaiting_approval", "approve"
		case agents.Planning, agents.Executing, agents.Running:
			state, action = "running", "watch"
		case agents.Queued:
			state, action = "queued", "watch"
		case agents.Failed:
			if !r.VerifyFailed || now.Sub(stamp) > failedCheckWindow {
				continue
			}
			state, action = "failed_check", "debrief"
		default:
			continue
		}
		since := int64(0)
		if !stamp.IsZero() && now.After(stamp) {
			since = int64(now.Sub(stamp).Seconds())
		}
		row := planActiveWork{Project: card.Project, MissionID: card.ID, Index: card.Index, Title: card.Title,
			State: state, Agent: r.Agent, RunID: r.RunID, SinceSeconds: since, Action: action}
		if cur, have := best[key]; have {
			if activeRank(cur.State) < activeRank(state) || (activeRank(cur.State) == activeRank(state) && cur.SinceSeconds <= since) {
				continue
			}
		}
		best[key] = row
	}
	out := make([]planActiveWork, 0, len(best))
	for key, row := range best {
		// A failure superseded by a newer run of the same Mission is history.
		if row.State == "failed_check" {
			if n := newest[key]; now.Sub(n) < time.Duration(row.SinceSeconds)*time.Second {
				continue
			}
		}
		out = append(out, row)
	}
	sort.Slice(out, func(i, j int) bool {
		ri, rj := activeRank(out[i].State), activeRank(out[j].State)
		if ri != rj {
			return ri < rj
		}
		if out[i].Project != out[j].Project {
			return out[i].Project < out[j].Project
		}
		return out[i].Index < out[j].Index
	})
	return out
}

// buildMissionLastRun maps a Mission's canonical ref ("Project@m-id", or
// "Project#N" without an id) to the RFC3339 time of its most recent run or
// receipt. It backs the Activity sort and carries no run content.
func buildMissionLastRun(runs []*agents.AgentRun, receipts []agents.Receipt, cards []roadmap.MissionCard) map[string]string {
	latest := map[string]time.Time{}
	note := func(raw string, t time.Time) {
		if raw == "" || t.IsZero() {
			return
		}
		if card, ok := matchMissionCard(raw, cards); ok {
			if k := missionCardRef(card); t.After(latest[k]) {
				latest[k] = t
			}
		}
	}
	for _, r := range runs {
		if r != nil {
			note(r.MissionRef, runStamp(r))
		}
	}
	for _, rc := range receipts {
		note(rc.MissionRef, rc.FinishedAt)
	}
	out := make(map[string]string, len(latest))
	for k, t := range latest {
		out[k] = t.UTC().Format(time.RFC3339)
	}
	return out
}

// readPlanActivity loads runs and receipts once and derives both projections.
func readPlanActivity(cards []roadmap.MissionCard, now time.Time) ([]planActiveWork, map[string]string, error) {
	store, err := agents.LoadStore()
	if err != nil {
		return []planActiveWork{}, map[string]string{}, err
	}
	runs := store.ListRuns()
	receipts, _ := agents.RecentReceipts(2000)
	return buildActiveNow(runs, cards, now), buildMissionLastRun(runs, receipts, cards), nil
}
