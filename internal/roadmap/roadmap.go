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
	"fmt"
	"sort"
	"time"

	"github.com/CommandemAI/commandem/internal/gatecontract"
	"github.com/CommandemAI/commandem/internal/registry"
)

// Progress summarizes one project's roadmap from its in-repo manifest: the
// first "now" mission title, and done/total mission counts. total==0 means the
// project has no roadmap. Pure over registry.LoadManifest.
func Progress(workingDir string) (nowMission string, done, total int) {
	cfg, err := registry.LoadManifest(workingDir)
	if err != nil {
		return "", 0, 0
	}
	total = len(cfg.Missions)
	for _, mission := range cfg.Missions {
		switch mission.Status {
		case "done":
			done++
		case "now":
			if nowMission == "" {
				nowMission = mission.Title
			}
		}
	}
	return nowMission, done, total
}

// RollupRow is one project's roadmap state in the cross-project rollup.
type RollupRow struct {
	Project string `json:"project"`
	Now     string `json:"now,omitempty"`
	Done    int    `json:"missions_done"`
	Total   int    `json:"missions_total"`
}

// Rollup gathers every registered project's roadmap state, sorted active-first
// (has a "now" mission), then least-complete first (most work remaining = most in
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

// MissionCard is one mission of one project as a kanban card. The 1-based Index lets a
// drag write back straight through `commandem roadmap <project> --set N`.
type MissionCard struct {
	Project       string `json:"project"`
	WorkingDir    string `json:"working_dir"`
	ID            string `json:"id,omitempty"`
	Index         int    `json:"index"`
	Title         string `json:"title"`
	Status        string `json:"status"`
	Note          string `json:"note,omitempty"`
	Issue         int    `json:"issue,omitempty"`
	TasksDone     int    `json:"tasks_done,omitempty"`
	TasksTotal    int    `json:"tasks_total,omitempty"`
	Due           string `json:"due,omitempty"`
	GateID        string `json:"gate_id,omitempty"`
	GateReadiness string `json:"gate_readiness,omitempty"`
	// The NEWEST comment on the mission's thread, additive (mission 289): the
	// home surface features recent mission comments, which otherwise live only
	// in the roadmap detail. Text only here -- the full thread stays behind
	// `roadmap <p> --json`.
	LastComment   string `json:"last_comment,omitempty"`
	LastCommentAt string `json:"last_comment_at,omitempty"`
}

// CampaignCard is the searchable cross-project identity of one campaign.
// It is additive to the board wire contract: older clients keep reading cards,
// while newer clients can jump directly to a project's C<n> detail.
type CampaignCard struct {
	Project       string `json:"project"`
	WorkingDir    string `json:"working_dir"`
	Index         int    `json:"index"`
	Title         string `json:"title"`
	Status        string `json:"status"`
	Why           string `json:"why,omitempty"`
	Due           string `json:"due,omitempty"`
	MissionsDone  int    `json:"missions_done,omitempty"`
	MissionsTotal int    `json:"missions_total,omitempty"`
}

// BoardData returns the missions and campaigns across every registered project
// in one registry pass. The board renders missions as kanban cards; campaigns
// ride beside them as searchable jump targets.
func BoardData() ([]MissionCard, []CampaignCard) {
	configs, err := registry.Load()
	if err != nil {
		return nil, nil
	}
	var cards []MissionCard
	var campaigns []CampaignCard
	for _, c := range configs {
		cfg, err := registry.LoadManifest(c.WorkingDir)
		if err != nil {
			continue
		}
		for i, m := range cfg.Campaigns {
			done, total := 0, 0
			for _, mission := range cfg.Missions {
				if mission.Campaign != m.Title {
					continue
				}
				total++
				if mission.Status == "done" {
					done++
				}
			}
			campaigns = append(campaigns, CampaignCard{
				Project: c.Name, WorkingDir: c.WorkingDir,
				Index: i + 1, Title: m.Title, Status: m.Status, Why: m.Why, Due: m.Due,
				MissionsDone: done, MissionsTotal: total,
			})
		}
		projectGates := gateCatalog(c.WorkingDir, c.Name)
		for i, mission := range cfg.Missions {
			done := 0
			for _, t := range mission.Tasks {
				if t.Done {
					done++
				}
			}
			card := MissionCard{
				Project: c.Name, WorkingDir: c.WorkingDir,
				ID: mission.Id, Index: i + 1, Title: mission.Title, Status: mission.Status, Note: mission.Note, Issue: mission.Issue,
				TasksDone: done, TasksTotal: len(mission.Tasks), Due: mission.Due,
			}
			missionRef := c.Name + "#" + fmt.Sprint(i+1)
			if mission.Id != "" {
				missionRef = c.Name + "@" + mission.Id
			}
			if gate, ok := attachedGate(projectGates, missionRef, mission.Id); ok {
				card.GateID = gate.id
				card.GateReadiness = gate.readiness
			} else {
				card.GateReadiness = string(gatecontract.ReadinessMissing)
			}
			if n := len(mission.Comments); n > 0 {
				card.LastComment = mission.Comments[n-1].Text
				card.LastCommentAt = mission.Comments[n-1].At
			}
			cards = append(cards, card)
		}
	}
	return cards, campaigns
}

type missionGate struct {
	id, missionRef, readiness string
}

func gateCatalog(workingDir, project string) []missionGate {
	paths, err := gatecontract.ContractPaths(workingDir)
	if err != nil {
		return nil
	}
	rows := make([]missionGate, 0, len(paths))
	for _, path := range paths {
		contract, err := gatecontract.Load(path)
		if err != nil {
			continue
		}
		readiness := contract.Readiness(time.Now(), 24*time.Hour)
		if contract.Project != project || len(gatecontract.ValidateContract(contract)) != 0 {
			readiness = gatecontract.ReadinessFailed
		}
		rows = append(rows, missionGate{id: contract.ID, missionRef: contract.MissionRef, readiness: string(readiness)})
	}
	return rows
}

func attachedGate(gates []missionGate, missionRef, missionID string) (missionGate, bool) {
	for _, gate := range gates {
		if gate.missionRef == missionRef {
			return gate, true
		}
	}
	if missionID != "" {
		for _, gate := range gates {
			if gate.id == missionID {
				return gate, true
			}
		}
	}
	for _, gate := range gates {
		if gate.id == "default" && gate.missionRef == "" {
			return gate, true
		}
	}
	return missionGate{}, false
}

// Board preserves the original mission-only API used by the web and MCP
// surfaces. The CLI's --board JSON envelope calls BoardData directly.
func Board() []MissionCard {
	cards, _ := BoardData()
	return cards
}
