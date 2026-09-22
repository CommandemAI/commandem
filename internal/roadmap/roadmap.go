// Package roadmap holds the cross-project roadmap DOMAIN logic -- the rollup
// ("what's in flight everywhere") and the kanban board -- shared by several
// callers so they never diverge: the `commandem roadmap` verb (no pattern =
// rollup, --board = board), the `commandem digest` weekly summary, the web
// /api/roadmap endpoint (app + phone), and the MCP commandem_roadmap tool.
//
// It was extracted from cmd/commandem/roadmap.go once these had 2-3 cross-file
// consumers each (the "extract on a second consumer" trigger), mirroring the
// internal/health extraction: domain logic lives here; the verb file keeps only
// flags + text rendering. Pure functions over the registry; no cmd/CLI deps.
//
// The struct JSON tags are a FROZEN wire contract (the app + phone parse
// /api/roadmap and commandem_roadmap output) -- additive-only, never rename.
package roadmap

import (
	"sort"

	"github.com/CommandemAI/commandem/internal/registry"
)

// Progress summarizes one project's roadmap from its in-repo manifest: the
// first "now" phase title, and done/total phase counts. total==0 means the
// project has no roadmap. Pure over registry.LoadManifest.
func Progress(workingDir string) (nowPhase string, done, total int) {
	cfg, err := registry.LoadManifest(workingDir)
	if err != nil {
		return "", 0, 0
	}
	total = len(cfg.Phases)
	for _, ph := range cfg.Phases {
		switch ph.Status {
		case "done":
			done++
		case "now":
			if nowPhase == "" {
				nowPhase = ph.Title
			}
		}
	}
	return nowPhase, done, total
}

// RollupRow is one project's roadmap state in the cross-project rollup.
type RollupRow struct {
	Project string `json:"project"`
	Now     string `json:"now,omitempty"`
	Done    int    `json:"missions_done"`
	Total   int    `json:"missions_total"`
}

// Rollup gathers every registered project's roadmap state, sorted active-first
// (has a "now" phase), then least-complete first (most work remaining = most in
// flight), then name. Returns the rows plus aggregate done/total/active counts.
func Rollup() (rows []RollupRow, done, total, active int) {
	configs, err := registry.Load()
	if err != nil {
		return nil, 0, 0, 0
	}
	for _, c := range configs {
		now, d, t := Progress(c.WorkingDir)
		if t == 0 {
			continue // no roadmap in this project
		}
		rows = append(rows, RollupRow{Project: c.Name, Now: now, Done: d, Total: t})
		done += d
		total += t
		if now != "" {
			active++
		}
	}
	sort.Slice(rows, func(i, j int) bool {
		ai, aj := rows[i].Now != "", rows[j].Now != ""
		if ai != aj {
			return ai
		}
		fi := float64(rows[i].Done) / float64(rows[i].Total)
		fj := float64(rows[j].Done) / float64(rows[j].Total)
		if fi != fj {
			return fi < fj
		}
		return rows[i].Project < rows[j].Project
	})
	return rows, done, total, active
}

// Card is one phase of one project as a kanban card. The 1-based Index lets a
// drag write back straight through `commandem roadmap <project> --set N`.
type Card struct {
	Project    string `json:"project"`
	WorkingDir string `json:"working_dir"`
	Index      int    `json:"index"`
	Title      string `json:"title"`
	Status     string `json:"status"`
	Note       string `json:"note,omitempty"`
	Issue      int    `json:"issue,omitempty"`
	TasksDone  int    `json:"tasks_done,omitempty"`
	TasksTotal int    `json:"tasks_total,omitempty"`
	Due        string `json:"due,omitempty"`
	// The NEWEST comment on the phase's thread, additive (phase 289): the
	// home surface features recent phase comments, which otherwise live only
	// in the roadmap detail. Text only here -- the full thread stays behind
	// `roadmap <p> --json`.
	LastComment   string `json:"last_comment,omitempty"`
	LastCommentAt string `json:"last_comment_at,omitempty"`
}

// MilestoneCard is the searchable cross-project identity of one milestone.
// It is additive to the board wire contract: older clients keep reading cards,
// while newer clients can jump directly to a project's M<n> detail.
type MilestoneCard struct {
	Project     string `json:"project"`
	WorkingDir  string `json:"working_dir"`
	Index       int    `json:"index"`
	Title       string `json:"title"`
	Status      string `json:"status"`
	Why         string `json:"why,omitempty"`
	Due         string `json:"due,omitempty"`
	PhasesDone  int    `json:"missions_done,omitempty"`
	PhasesTotal int    `json:"missions_total,omitempty"`
}

// BoardData returns the phases and milestones across every registered project
// in one registry pass. The board renders phases as kanban cards; milestones
// ride beside them as searchable jump targets.
func BoardData() ([]Card, []MilestoneCard) {
	configs, err := registry.Load()
	if err != nil {
		return nil, nil
	}
	var cards []Card
	var milestones []MilestoneCard
	for _, c := range configs {
		cfg, err := registry.LoadManifest(c.WorkingDir)
		if err != nil {
			continue
		}
		for i, m := range cfg.Milestones {
			done, total := 0, 0
			for _, ph := range cfg.Phases {
				if ph.Milestone != m.Title {
					continue
				}
				total++
				if ph.Status == "done" {
					done++
				}
			}
			milestones = append(milestones, MilestoneCard{
				Project: c.Name, WorkingDir: c.WorkingDir,
				Index: i + 1, Title: m.Title, Status: m.Status, Why: m.Why, Due: m.Due,
				PhasesDone: done, PhasesTotal: total,
			})
		}
		for i, ph := range cfg.Phases {
			done := 0
			for _, t := range ph.Tasks {
				if t.Done {
					done++
				}
			}
			card := Card{
				Project: c.Name, WorkingDir: c.WorkingDir,
				Index: i + 1, Title: ph.Title, Status: ph.Status, Note: ph.Note, Issue: ph.Issue,
				TasksDone: done, TasksTotal: len(ph.Tasks), Due: ph.Due,
			}
			if n := len(ph.Comments); n > 0 {
				card.LastComment = ph.Comments[n-1].Text
				card.LastCommentAt = ph.Comments[n-1].At
			}
			cards = append(cards, card)
		}
	}
	return cards, milestones
}

// Board preserves the original phase-only API used by the web and MCP
// surfaces. The CLI's --board JSON envelope calls BoardData directly.
func Board() []Card {
	cards, _ := BoardData()
	return cards
}
