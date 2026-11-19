package main

// Run-level usage from finished-run receipts, for the Usage pane's Mission
// and Run tables. Receipts are the only place a run is tied to a roadmap
// Mission, so this is the honest source for "tokens per task/job" -- and its
// limits are stated in the payload rather than papered over:
//
//   - tokens are the provider's reported input + output for the run's turns
//     (no cache split), so they are NOT comparable with the transcript
//     archive's four-bucket total;
//   - a receipt with no tokens or no cost recorded is UNKNOWN, never zero
//     (the receipt fields are omitempty, so zero on disk means "not
//     reported");
//   - only runs Commandem itself dispatched leave a receipt, and the log
//     keeps the newest 500.

import (
	"github.com/CommandemAI/commandem/internal/codexprice"
	"sort"
	"strings"
	"time"

	"github.com/CommandemAI/commandem/internal/agents"
	"github.com/CommandemAI/commandem/internal/registry"
	"github.com/CommandemAI/commandem/internal/roadmap"
	"github.com/CommandemAI/commandem/internal/secrets"
	"github.com/CommandemAI/commandem/internal/wiretime"
)

// receiptLogCap mirrors agents.AppendReceipt's retention.
const receiptLogCap = 500

// receiptRunsListed bounds by_run (newest first); by_mission and by_project
// always cover every run in the window. receiptTaskRunes bounds a task label.
const (
	receiptRunsListed = 200
	receiptTaskRunes  = 160
)

// receiptTaskLabel is a run's task text, redacted like every other
// transcript-derived label and clipped to one short line.
func receiptTaskLabel(s string) string {
	s, _ = secrets.Redact(s)
	s = strings.Join(strings.Fields(s), " ")
	if r := []rune(s); len(r) > receiptTaskRunes {
		s = string(r[:receiptTaskRunes-1]) + "…"
	}
	return s
}

type tokenReceiptRun struct {
	RunID      string     `json:"run_id,omitempty"`
	Project    string     `json:"project"`
	Task       string     `json:"task"`
	Agent      string     `json:"agent,omitempty"`
	Model      string     `json:"model,omitempty"`
	Account    string     `json:"account,omitempty"`
	MissionRef string     `json:"mission_ref,omitempty"`
	Reason     string     `json:"reason,omitempty"`
	InTokens   *int64     `json:"in_tokens"`
	OutTokens  *int64     `json:"out_tokens"`
	Tokens     *int64     `json:"tokens"`   // null = the run reported none
	CostUSD    *float64   `json:"cost_usd"` // null = the run reported none
	Turns      *int       `json:"turns"`
	DurationS  *int       `json:"duration_s"`
	FinishedAt *time.Time `json:"finished_at,omitempty"`
	// Codex on a subscription reports tokens but no dollars; the list-price
	// estimate is additive (est_cost_usd/est_basis/est_state) and never
	// replaces cost_usd.
	codexprice.Result
}

type tokenReceiptMission struct {
	// MissionRef is empty for runs not tied to any Mission ("Not tied to a
	// Mission"); a run is never matched to a Mission by guesswork.
	MissionRef string `json:"mission_ref"`
	Title      string `json:"title,omitempty"` // empty = the Mission could not be resolved
	Project    string `json:"project,omitempty"`
	Runs       int    `json:"runs"`
	// Tokens/CostUSD sum only the runs that reported them; null when none did.
	Tokens            *int64     `json:"tokens"`
	RunsWithoutTokens int        `json:"runs_without_tokens"`
	CostUSD           *float64   `json:"cost_usd"`
	RunsWithoutCost   int        `json:"runs_without_cost"`
	Turns             *int       `json:"turns"`
	DurationS         *int       `json:"duration_s"`
	LastFinished      *time.Time `json:"last_finished,omitempty"`
	LatestTask        string     `json:"latest_task,omitempty"`
	LatestRunID       string     `json:"latest_run_id,omitempty"`
}

type tokenReceiptProject struct {
	Project           string   `json:"project"`
	Runs              int      `json:"runs"`
	Tokens            *int64   `json:"tokens"`
	RunsWithoutTokens int      `json:"runs_without_tokens"`
	CostUSD           *float64 `json:"cost_usd"`
	Turns             *int     `json:"turns"`
	DurationS         *int     `json:"duration_s"`
}

type tokenReceiptsReport struct {
	Schema   int    `json:"schema"`
	Period   string `json:"period,omitempty"`
	Evidence string `json:"evidence"` // reported | partial | unknown
	// Truncated is true when the receipt log is at its retention cap and its
	// oldest entry is newer than the window start: older runs may be missing.
	Truncated  bool                  `json:"truncated"`
	Retained   int                   `json:"retained"`
	InWindow   int                   `json:"in_window"`
	RunsListed int                   `json:"runs_listed"` // by_run holds the newest of in_window
	ByMission  []tokenReceiptMission `json:"by_mission"`
	ByProject  []tokenReceiptProject `json:"by_project"`
	ByRun      []tokenReceiptRun     `json:"by_run"`
	TokensNote string                `json:"tokens_note"`
	Notes      []string              `json:"notes"`
}

type receiptAcc struct {
	tokens, turns, dur       int64
	cost                     float64
	anyTok, anyCost, anyTurn bool
	anyDur                   bool
}

func (a *receiptAcc) add(r tokenReceiptRun) (noTok, noCost bool) {
	if r.Tokens != nil {
		a.tokens += *r.Tokens
		a.anyTok = true
	} else {
		noTok = true
	}
	if r.CostUSD != nil {
		a.cost += *r.CostUSD
		a.anyCost = true
	} else {
		noCost = true
	}
	if r.Turns != nil {
		a.turns += int64(*r.Turns)
		a.anyTurn = true
	}
	if r.DurationS != nil {
		a.dur += int64(*r.DurationS)
		a.anyDur = true
	}
	return
}

func (a *receiptAcc) tokensPtr() *int64 {
	if !a.anyTok {
		return nil
	}
	v := a.tokens
	return &v
}
func (a *receiptAcc) costPtr() *float64 {
	if !a.anyCost {
		return nil
	}
	v := a.cost
	return &v
}
func (a *receiptAcc) turnsPtr() *int {
	if !a.anyTurn {
		return nil
	}
	v := int(a.turns)
	return &v
}
func (a *receiptAcc) durPtr() *int {
	if !a.anyDur {
		return nil
	}
	v := int(a.dur)
	return &v
}

// receiptRunFrom converts one receipt; zero on disk means "not reported".
func receiptRunFrom(r agents.Receipt) tokenReceiptRun {
	out := tokenReceiptRun{
		RunID: r.RunID, Project: r.Project, Task: receiptTaskLabel(r.Task), Agent: r.Agent, Model: r.Model,
		Account: r.Account, MissionRef: r.MissionRef, Reason: r.Reason,
		FinishedAt: wiretime.Ptr(r.FinishedAt),
	}
	if r.InTokens > 0 {
		v := r.InTokens
		out.InTokens = &v
	}
	if r.OutTokens > 0 {
		v := r.OutTokens
		out.OutTokens = &v
	}
	if r.InTokens > 0 || r.OutTokens > 0 {
		v := r.InTokens + r.OutTokens
		out.Tokens = &v
	}
	if r.CostUSD > 0 {
		v := r.CostUSD
		out.CostUSD = &v
	}
	if r.Turns > 0 {
		v := r.Turns
		out.Turns = &v
	}
	if r.DurationS > 0 {
		v := r.DurationS
		out.DurationS = &v
	}
	if out.CostUSD == nil {
		out.Result = codexprice.Estimate(r.Agent, r.Model, r.ActualModel, r.InTokens, r.InCachedTokens, r.OutTokens)
	}
	return out
}

// buildTokenReceipts reads the receipt log (read-only) and folds it by
// Mission, project and run for runs finished at or after since (and, when
// scope names a project, only that project's).
func buildTokenReceipts(since time.Time, period, scope string) tokenReceiptsReport {
	rep := tokenReceiptsReport{
		Schema: 1, Period: period, Evidence: "reported",
		ByMission: []tokenReceiptMission{}, ByProject: []tokenReceiptProject{}, ByRun: []tokenReceiptRun{},
		TokensNote: "Run tokens are the provider-reported input + output across the run's turns, with no cache split. They are not comparable with the transcript archive total, and a run that reported none is unknown, not zero.",
		Notes: []string{
			"Only runs Commandem dispatched leave a receipt; interactive chats and runs started elsewhere do not appear here.",
			"The receipt log keeps the newest 500 runs.",
		},
	}
	all, err := agents.RecentReceiptsStrict(0)
	if err != nil {
		rep.Evidence = "partial"
		rep.Notes = append(rep.Notes, "The receipt log could not be read to the end: "+err.Error())
	}
	rep.Retained = len(all)
	var oldest time.Time
	for _, r := range all {
		if !r.FinishedAt.IsZero() && (oldest.IsZero() || r.FinishedAt.Before(oldest)) {
			oldest = r.FinishedAt
		}
	}
	rep.Truncated = len(all) >= receiptLogCap && (since.IsZero() || oldest.After(since))

	runs := make([]tokenReceiptRun, 0, len(all))
	for _, r := range all {
		if !since.IsZero() && r.FinishedAt.Before(since) {
			continue
		}
		if scope != "" && r.Project != scope {
			continue
		}
		runs = append(runs, receiptRunFrom(r))
	}
	sort.SliceStable(runs, func(i, j int) bool {
		a, b := runs[i].FinishedAt, runs[j].FinishedAt
		if a == nil || b == nil {
			return b == nil && a != nil
		}
		return a.After(*b)
	})
	rep.InWindow = len(runs)
	rep.ByRun = runs
	if len(rep.ByRun) > receiptRunsListed {
		rep.ByRun = rep.ByRun[:receiptRunsListed]
	}
	rep.RunsListed = len(rep.ByRun)

	type mAcc struct {
		row tokenReceiptMission
		acc receiptAcc
	}
	missions := map[string]*mAcc{}
	projects := map[string]*struct {
		row tokenReceiptProject
		acc receiptAcc
	}{}
	for _, r := range runs {
		m := missions[r.MissionRef]
		if m == nil {
			m = &mAcc{row: tokenReceiptMission{MissionRef: r.MissionRef}}
			if ref, ok := roadmap.ParseRef(r.MissionRef); ok {
				m.row.Project = ref.Project
			}
			missions[r.MissionRef] = m
		}
		noTok, noCost := m.acc.add(r)
		m.row.Runs++
		if noTok {
			m.row.RunsWithoutTokens++
		}
		if noCost {
			m.row.RunsWithoutCost++
		}
		// runs is newest-first, so the first run seen is the latest.
		if m.row.LatestRunID == "" && m.row.LatestTask == "" {
			m.row.LatestTask, m.row.LatestRunID, m.row.LastFinished = r.Task, r.RunID, r.FinishedAt
		}
		p := projects[r.Project]
		if p == nil {
			p = &struct {
				row tokenReceiptProject
				acc receiptAcc
			}{row: tokenReceiptProject{Project: r.Project}}
			projects[r.Project] = p
		}
		pNoTok, _ := p.acc.add(r)
		p.row.Runs++
		if pNoTok {
			p.row.RunsWithoutTokens++
		}
	}

	titles := missionTitleResolver()
	for _, m := range missions {
		m.row.Tokens, m.row.CostUSD, m.row.Turns, m.row.DurationS = m.acc.tokensPtr(), m.acc.costPtr(), m.acc.turnsPtr(), m.acc.durPtr()
		if m.row.MissionRef != "" {
			m.row.Title = titles(m.row.MissionRef)
		}
		rep.ByMission = append(rep.ByMission, m.row)
	}
	sort.Slice(rep.ByMission, func(i, j int) bool {
		a, b := rep.ByMission[i], rep.ByMission[j]
		at, bt := int64(-1), int64(-1)
		if a.Tokens != nil {
			at = *a.Tokens
		}
		if b.Tokens != nil {
			bt = *b.Tokens
		}
		if at != bt {
			return at > bt
		}
		if a.Runs != b.Runs {
			return a.Runs > b.Runs
		}
		return a.MissionRef < b.MissionRef
	})
	for _, p := range projects {
		p.row.Tokens, p.row.CostUSD, p.row.Turns, p.row.DurationS = p.acc.tokensPtr(), p.acc.costPtr(), p.acc.turnsPtr(), p.acc.durPtr()
		rep.ByProject = append(rep.ByProject, p.row)
	}
	sort.Slice(rep.ByProject, func(i, j int) bool {
		if rep.ByProject[i].Runs != rep.ByProject[j].Runs {
			return rep.ByProject[i].Runs > rep.ByProject[j].Runs
		}
		return rep.ByProject[i].Project < rep.ByProject[j].Project
	})
	if rep.Truncated {
		rep.Notes = append(rep.Notes, "The receipt log is at its retention cap and starts after the window start, so older runs in this period may be missing.")
	}
	return rep
}

// missionTitleResolver returns a memoizing ref -> Mission title lookup that
// reads each project's live manifest once (the same read Debrief uses). An
// unresolvable Mission yields "" so the caller shows the bare reference.
func missionTitleResolver() func(ref string) string {
	cfgs, _ := registry.Load()
	byName := func(name string) *registry.ProjectConfig {
		for i := range cfgs {
			if cfgs[i].Name == name {
				return &cfgs[i]
			}
		}
		return nil
	}
	type loaded struct {
		missions []registry.Mission
		found    bool
	}
	cache := map[string]loaded{}
	return func(raw string) string {
		ref, ok := roadmap.ParseRef(raw)
		if !ok {
			return ""
		}
		l, seen := cache[ref.Project]
		if !seen {
			ms, found := loadDebriefMissions(byName, ref.Project, registry.RoadmapSourceFor)
			l = loaded{ms, found}
			cache[ref.Project] = l
		}
		if !l.found {
			return ""
		}
		if i, ok := ref.Resolve(l.missions); ok {
			return l.missions[i].Title
		}
		return ""
	}
}
