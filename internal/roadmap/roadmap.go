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
	"errors"
	"fmt"
	"os"
	"sort"
	"strings"
	"time"

	"github.com/CommandemAI/commandem/internal/gatecontract"
	"github.com/CommandemAI/commandem/internal/registry"
	"github.com/CommandemAI/commandem/internal/workbench"
)

// Options controls aggregate roadmap visibility. Explicit project reads via
// Progress are unchanged. ProjectNames contains canonical registry names;
// nil means all projects, while a nonnil empty set selects none.
type Options struct {
	IncludeWorkbenches bool
	ProjectNames       map[string]bool
}

// SelectProjects applies the caller's project scope before excluding
// workbenches, so hidden counts describe only that scope. The count is of
// excluded registered lane projects, not Missions or readable manifests.
// Pure: preserve config order, never read a manifest or mutate the input.
func SelectProjects(configs []registry.ProjectConfig, opts Options) (kept []registry.ProjectConfig, hidden int) {
	for _, c := range configs {
		if opts.ProjectNames != nil && !opts.ProjectNames[c.Name] {
			continue
		}
		if !opts.IncludeWorkbenches && workbench.IsLaneProject(c.Tags, c.WorkingDir) {
			hidden++
			continue
		}
		kept = append(kept, c)
	}
	return kept, hidden
}

// Progress summarizes one project's roadmap from its in-repo manifest: the
// first "now" mission title, and done/total mission counts. total==0 means the
// project has no roadmap. Pure over registry.LoadManifest.
func Progress(workingDir string) (nowMission string, done, total int) {
	nowMission, done, total, _ = ProgressChecked(workingDir)
	return
}

// ProgressChecked distinguishes observed absence from an unreadable roadmap.
func ProgressChecked(workingDir string) (nowMission string, done, total int, readErr error) {
	cfg, err := registry.LoadManifest(workingDir)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return "", 0, 0, nil
		}
		return "", 0, 0, err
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
	return nowMission, done, total, nil
}

// RollupRow is one project's roadmap state in the cross-project rollup.
type RollupRow struct {
	Project string `json:"project"`
	Now     string `json:"now,omitempty"`
	// NowRef is the canonical ref for the Now mission -- the durable
	// "Project@m-xxxxxxxx" form (mirrors missionCardRef's convention, so the
	// rollup and the kanban board never disagree on how a ref looks) when
	// the manifest has stamped a stable id, else the legacy ordinal
	// "Project#N" fallback. Empty whenever Now is empty. A consumer (the
	// NextAction home widget) uses it to anchor a drafted chat turn to this
	// Mission via userTurn.RoadmapRef instead of sending an orphaned title
	// string. Additive/omitempty: an older client ignores it.
	NowRef string `json:"now_ref,omitempty"`
	Done   int    `json:"missions_done"`
	Total  int    `json:"missions_total"`
}

// nowMissionRef returns the first "now" mission's canonical ref for a
// project ("" when the project has no "now" mission). A second,
// intentionally separate pass over the manifest from Progress -- Progress's
// signature is depended on by cmd/commandem/digest.go and
// internal/handoff.go and this keeps that contract untouched rather than
// widening it for one additional caller.
func nowMissionRef(project, workingDir string) string {
	cfg, err := registry.LoadManifest(workingDir)
	if err != nil {
		return ""
	}
	for i, mission := range cfg.Missions {
		if mission.Status != "now" {
			continue
		}
		if mission.Id != "" {
			return project + "@" + mission.Id
		}
		return fmt.Sprintf("%s#%d", project, i+1)
	}
	return ""
}

// Rollup gathers default-visible registered projects' roadmap state, sorted active-first
// (has a "now" mission), then least-complete first (most work remaining = most in
// flight), then name. Workbench lanes are hidden unless explicitly included
// via RollupWithOptions. Returns rows plus aggregate done/total/active counts.
func Rollup() (rows []RollupRow, done, total, active int) {
	rows, done, total, active, _ = RollupWithOptions(Options{})
	return rows, done, total, active
}

// RollupWithOptions scopes projects and excludes workbench lanes BEFORE
// reading their manifests. Its final count describes excluded lane projects
// in that scope; opt-in returns zero hidden projects.
func RollupWithOptions(opts Options) (rows []RollupRow, done, total, active, hidden int) {
	rows, done, total, active, hidden, _ = RollupChecked(opts)
	return
}

func RollupChecked(opts Options) (rows []RollupRow, done, total, active, hidden int, sourceErrors map[string]string) {
	sourceErrors = map[string]string{}
	configs, err := registry.Load()
	if err != nil {
		sourceErrors["registry"] = "project registry could not be read; inspect it locally"
		return nil, 0, 0, 0, 0, sourceErrors
	}
	configs, hidden = SelectProjects(configs, opts)
	for _, c := range configs {
		now, d, t, readErr := ProgressChecked(c.WorkingDir)
		if readErr != nil {
			sourceErrors[c.Name] = readErr.Error()
		}
		if t == 0 {
			continue // no roadmap in this project
		}
		ref := ""
		if now != "" {
			ref = nowMissionRef(c.Name, c.WorkingDir)
		}
		rows = append(rows, RollupRow{Project: c.Name, Now: now, NowRef: ref, Done: d, Total: t})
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
	return rows, done, total, active, hidden, sourceErrors
}

// TheaterRollupRow is one theater's roadmap progress across every member
// project -- the cross-project answer to "how is theater X doing", backing
// `commandem roadmap --json`'s `theater_progress` and `commandem week
// --json`'s `theater_progress` (theater synergy #2,
// orchestration/evidence/theater-synergies-20261029/DESIGN.md section 2).
// A project whose own Campaigns span more than one theater contributes its
// FULL Mission rollup to every theater row it belongs to -- disclosed, not
// deduped or split proportionally, since partial theater membership is
// real information a consumer must not have silently hidden from it (the
// same "disclosed, not deduped" choice registry.TheaterOfProject already
// makes for the per-project membership set this groups by).
type TheaterRollupRow struct {
	Theater        string   `json:"theater"`
	Projects       []string `json:"projects"`
	MissionsDone   int      `json:"missions_done"`
	MissionsTotal  int      `json:"missions_total"`
	CampaignsDone  int      `json:"campaigns_done"`
	CampaignsTotal int      `json:"campaigns_total"`
	// Scope labels (additive). The counts above have DIFFERENT denominators
	// and differ from the Plan drill-down, which lists only Missions whose own
	// Campaign declares the theater. These say which is which so two views
	// of one theater cannot read as contradictory.
	MissionScope  string `json:"mission_scope,omitempty"`
	CampaignScope string `json:"campaign_scope,omitempty"`
	ProjectScope  string `json:"project_scope,omitempty"`
}

// Theater row scope labels; see TheaterRollupRow.
const (
	TheaterMissionScope  = "every Mission of each member project, including Missions outside this theater's Campaigns; a project in more than one theater counts toward each, so rows do not sum to a fleet total"
	TheaterCampaignScope = "only Campaigns that declare this theater"
	TheaterProjectsAll   = "all registered projects except hidden workbench lanes"
	TheaterProjectsWS    = "active workspace members only, hidden workbench lanes excluded"
)

// TheaterRollup is TheaterRollupWithOptions with default visibility
// (workbench lanes hidden, every registered project in scope) -- the
// unscoped form `week.go`'s collectors and the existing Rollup()/BoardData()
// precedent both use.
func TheaterRollup() ([]TheaterRollupRow, error) {
	return TheaterRollupWithOptions(Options{})
}

// TheaterRollupWithOptions groups RollupWithOptions' per-project Mission
// counts, plus each project's own Campaigns, by theater
// (registry.TheaterOfProject). Mission counts come from the SAME rollup
// row `commandem roadmap`'s plain rollup already shows (a project's whole
// roadmap, not re-scoped to only the Missions whose own Campaign happens to
// carry this theater) -- deliberately coarse, matching the design's
// "groups Rollup()'s existing per-project rows" directive, so a theater row
// never disagrees with the per-project row a consumer can already see
// beside it. Campaign counts ARE scoped to the theater (a Campaign belongs
// to exactly the theater(s) its own `theater` field names), counting a
// Campaign as done when its Status is "done" and open otherwise. A project
// scoped out by opts.ProjectNames, or hidden as a workbench lane, never
// contributes to any theater row. Theaters are sorted; each row's Projects
// are sorted. No theaters anywhere returns (nil, nil), never an error.
func TheaterRollupWithOptions(opts Options) ([]TheaterRollupRow, error) {
	configs, err := registry.Load()
	if err != nil {
		return nil, err
	}
	configs, _ = SelectProjects(configs, opts)

	rows, _, _, _, _ := RollupWithOptions(opts)
	rowByProject := make(map[string]RollupRow, len(rows))
	for _, r := range rows {
		rowByProject[r.Project] = r
	}

	byTheater := make(map[string]*TheaterRollupRow)
	for _, c := range configs {
		theaters := registry.TheaterOfProject(c)
		if len(theaters) == 0 {
			continue
		}
		row, hasRow := rowByProject[c.Name]
		campaigns := registry.ProjectCampaigns(c)
		for _, t := range theaters {
			// Group case-insensitively (a theater named "Web" in one
			// project's Campaign and "web" in another's names the same
			// theater -- the same convention registry.KnownTheaters
			// already uses). The first-seen casing is kept as the
			// display name.
			key := strings.ToLower(t)
			tr, ok := byTheater[key]
			if !ok {
				tr = &TheaterRollupRow{Theater: t}
				byTheater[key] = tr
			}
			tr.Projects = append(tr.Projects, c.Name)
			if hasRow {
				tr.MissionsDone += row.Done
				tr.MissionsTotal += row.Total
			}
			for _, camp := range campaigns {
				if !strings.EqualFold(strings.TrimSpace(camp.Theater), t) {
					continue
				}
				tr.CampaignsTotal++
				if camp.Status == "done" {
					tr.CampaignsDone++
				}
			}
		}
	}
	if len(byTheater) == 0 {
		return nil, nil
	}

	projectScope := TheaterProjectsAll
	if len(opts.ProjectNames) > 0 {
		projectScope = TheaterProjectsWS
	}
	out := make([]TheaterRollupRow, 0, len(byTheater))
	for _, tr := range byTheater {
		tr.MissionScope, tr.CampaignScope, tr.ProjectScope = TheaterMissionScope, TheaterCampaignScope, projectScope
		sort.Strings(tr.Projects)
		out = append(out, *tr)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Theater < out[j].Theater })
	return out, nil
}

// MissionCard is one mission of one project as a kanban card. The 1-based Index lets a
// drag write back straight through `commandem roadmap <project> --set N`.
type MissionCard struct {
	Project      string   `json:"project"`
	WorkingDir   string   `json:"working_dir"`
	ID           string   `json:"id,omitempty"`
	Index        int      `json:"index"`
	Title        string   `json:"title"`
	Status       string   `json:"status"`
	Note         string   `json:"note,omitempty"`
	Issue        int      `json:"issue,omitempty"`
	TasksDone    int      `json:"tasks_done,omitempty"`
	TasksTotal   int      `json:"tasks_total,omitempty"`
	Due          string   `json:"due,omitempty"`
	Priority     *int     `json:"priority,omitempty"`
	Estimate     string   `json:"estimate,omitempty"`
	PlannedStart string   `json:"planned_start,omitempty"`
	PlannedEnd   string   `json:"planned_end,omitempty"`
	DependsOn    []string `json:"depends_on,omitempty"`
	// DependencyIssues names invalid/missing refs, excluded targets that were
	// not inspected, and cycles within the visible board. It is computed from
	// the already-loaded board, never persisted as duplicate roadmap state.
	DependencyIssues []string `json:"dependency_issues,omitempty"`
	GateID           string   `json:"gate_id,omitempty"`
	GateReadiness    string   `json:"gate_readiness,omitempty"`
	// The NEWEST comment on the mission's thread, additive (mission 289): the
	// home surface features recent mission comments, which otherwise live only
	// in the roadmap detail. Text only here -- the full thread stays behind
	// `roadmap <p> --json`.
	LastComment   string `json:"last_comment,omitempty"`
	LastCommentAt string `json:"last_comment_at,omitempty"`
	// LocalCommentCount is the content-free native-thread projection used by
	// Home. It is annotated at the CLI boundary from the collaboration store,
	// not read from or persisted into a project roadmap.
	LocalCommentCount int `json:"local_comment_count,omitempty"`
	// Pinned is owner view state from the support-dir pin store (pins.go),
	// annotated once per BoardData call -- never written to commandem.toml,
	// never present on an older client's expectations until true.
	Pinned bool `json:"pinned,omitempty"`
	// Theater is the cross-project Campaign group (owner decision 5,
	// the operation runner design note (internal); shipped `op plan --theater`, commit
	// 020821481, task t-34453b15, Mission m-1d558e10) this card's own
	// Campaign declares, resolved by BoardDataWithOptions the same way
	// cmd/commandem/opsource.go's opMissionInTheater does -- a lookup by
	// Campaign TITLE within the mission's own project, never a cross-
	// project join. Empty when the mission has no Campaign, or its Campaign
	// declares no theater (the default; an existing manifest is unaffected).
	// Additive/omitempty: an older client simply never sees the key.
	Theater string `json:"theater,omitempty"`
	// Campaign is the title of the Campaign this Mission supports
	// (registry.Mission.Campaign), and CampaignDue that Campaign's own due
	// date, resolved within the Mission's own project. A Mission's effective
	// deadline is its own Due, else CampaignDue (Mission m-3dcd3ddc); Due
	// itself never inherits. Additive/omitempty.
	Campaign    string `json:"campaign,omitempty"`
	CampaignDue string `json:"campaign_due,omitempty"`
}

// CampaignCard is the searchable cross-project identity of one campaign.
// It is additive to the board wire contract: older clients keep reading cards,
// while newer clients can jump directly to a project's C<n> detail.
type CampaignCard struct {
	Project           string `json:"project"`
	WorkingDir        string `json:"working_dir"`
	ID                string `json:"id,omitempty"`
	Index             int    `json:"index"`
	Title             string `json:"title"`
	Status            string `json:"status"`
	Why               string `json:"why,omitempty"`
	Due               string `json:"due,omitempty"`
	MissionsDone      int    `json:"missions_done,omitempty"`
	MissionsTotal     int    `json:"missions_total,omitempty"`
	LocalCommentCount int    `json:"local_comment_count,omitempty"`
	// Pinned mirrors MissionCard.Pinned; see that field's comment.
	Pinned bool `json:"pinned,omitempty"`
	// Theater mirrors the Campaign's own registry.Campaign.Theater field
	// verbatim (see MissionCard.Theater for the shipped reference). Empty =
	// not grouped into any theater.
	Theater string `json:"theater,omitempty"`
}

// BoardData returns missions and campaigns across default-visible registered
// projects. Workbench lanes are hidden; BoardDataWithOptions opts them in.
// The board renders missions as kanban cards; campaigns ride beside them as
// searchable jump targets. Existing card JSON shapes remain unchanged.
func BoardData() ([]MissionCard, []CampaignCard) {
	cards, campaigns, _ := BoardDataWithOptions(Options{})
	return cards, campaigns
}

// BoardDataWithOptions selects projects before loading manifests or gate
// catalogs, then returns their missions/campaigns and hidden lane-project
// count in one registry pass. Dependency issues describe the selected board.
func BoardDataWithOptions(opts Options) ([]MissionCard, []CampaignCard, int) {
	cards, campaigns, hidden, _ := BoardDataChecked(opts)
	return cards, campaigns, hidden
}

func BoardDataChecked(opts Options) ([]MissionCard, []CampaignCard, int, map[string]string) {
	sourceErrors := map[string]string{}
	configs, err := registry.Load()
	if err != nil {
		sourceErrors["registry"] = "project registry could not be read; inspect it locally"
		return nil, nil, 0, sourceErrors
	}
	// Retain only the names of intentionally excluded lanes, not their
	// manifests. A dependency into that set was not inspected in this view
	// and must not be reported as an observed missing Mission.
	excluded := map[string]bool{}
	if !opts.IncludeWorkbenches {
		for _, c := range configs {
			if workbench.IsLaneProject(c.Tags, c.WorkingDir) {
				excluded[c.Name] = true
			}
		}
	}
	configs, hidden := SelectProjects(configs, opts)
	var cards []MissionCard
	var campaigns []CampaignCard
	scannedProjects := make(map[string]bool, len(configs))
	for _, c := range configs {
		cfg, err := registry.LoadManifest(c.WorkingDir)
		if err != nil {
			if !errors.Is(err, os.ErrNotExist) {
				sourceErrors[c.Name] = "commandem.toml could not be read or parsed; inspect the project manifest locally"
			}
			continue
		}
		if cfg.RoadmapErr != nil {
			sourceErrors[c.Name] = cfg.RoadmapErr.Error()
		}
		scannedProjects[c.Name] = true
		// byCampaignTitle resolves a mission's own Campaign (a title string,
		// registry.Mission.Campaign) to that Campaign's Theater -- the same
		// lookup cmd/commandem/opsource.go's opMissionInTheater performs for
		// `op plan --theater`, kept local here since internal/roadmap does
		// not import cmd/commandem. Scoped to THIS project only: a Campaign
		// title is unique within one project's own roadmap, never across
		// projects.
		byCampaignTitle := make(map[string]string, len(cfg.Campaigns))
		for _, m := range cfg.Campaigns {
			if m.Theater != "" {
				byCampaignTitle[m.Title] = m.Theater
			}
		}
		dueByCampaignTitle := make(map[string]string, len(cfg.Campaigns))
		for _, m := range cfg.Campaigns {
			if m.Due != "" {
				dueByCampaignTitle[m.Title] = m.Due
			}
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
				ID: m.Id, Index: i + 1, Title: m.Title, Status: m.Status, Why: m.Why, Due: m.Due,
				MissionsDone: done, MissionsTotal: total, Theater: m.Theater,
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
				Priority: mission.Priority, Estimate: mission.Estimate,
				PlannedStart: mission.PlannedStart, PlannedEnd: mission.PlannedEnd,
				DependsOn: append([]string(nil), mission.DependsOn...),
				Theater:   byCampaignTitle[mission.Campaign],
				Campaign:  mission.Campaign, CampaignDue: dueByCampaignTitle[mission.Campaign],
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
	out := annotateDependencyIssues(cards, func(project string) string {
		// Scope takes precedence over registry membership: an outside-scope
		// reference must not disclose whether its project is registered.
		if opts.ProjectNames != nil && !opts.ProjectNames[project] {
			return "dependency outside selected view (target not inspected): "
		}
		if excluded[project] {
			return "dependency project excluded from this view (target not inspected): "
		}
		if sourceErrors[project] != "" {
			return "dependency project unavailable (manifest read failed; target not inspected): "
		}
		return ""
	})

	// Pin annotation + opportunistic stale-pin GC (docs/design-roadmap-pin-
	// sort.md): BoardData is the one fleet-wide caller that sees every real
	// Mission/Campaign ref right now, so it both marks Pinned on each card
	// and prunes any pinned ref that no longer matches anything live.
	pinnedM := PinnedMissionRefs()
	pinnedC := PinnedCampaignRefs()
	liveM := make(map[string]bool, len(out))
	liveC := make(map[string]bool, len(campaigns))
	for i := range out {
		if out[i].ID == "" {
			continue
		}
		ref := out[i].Project + "@" + out[i].ID
		liveM[ref] = true
		out[i].Pinned = pinnedM[ref]
	}
	for i := range campaigns {
		if campaigns[i].ID == "" {
			continue
		}
		ref := campaigns[i].Project + "@" + campaigns[i].ID
		liveC[ref] = true
		campaigns[i].Pinned = pinnedC[ref]
	}
	PruneStalePins(liveM, liveC, scannedProjects)

	return out, campaigns, hidden, sourceErrors
}

// AnnotateDependencyIssues resolves dependency refs against one already-loaded
// fleet snapshot and marks invalid/missing targets plus cycles. It performs no
// I/O, so Plan does not re-open every project per Mission.
func AnnotateDependencyIssues(cards []MissionCard) []MissionCard {
	return annotateDependencyIssues(cards, nil)
}

// annotateDependencyIssues additionally distinguishes intentionally excluded
// projects from targets observed missing in the selected snapshot. Only
// visible edges participate in cycle detection; excluded targets are never
// inspected or assumed to exist. The public unscoped helper keeps its original
// behavior when no exclusion classifier is supplied.
func annotateDependencyIssues(cards []MissionCard, exclusion func(string) string) []MissionCard {
	out := append([]MissionCard(nil), cards...)
	byDurable := make(map[string]int, len(out))
	byLegacy := make(map[string]int, len(out))
	for i, card := range out {
		if card.ID != "" {
			byDurable[card.Project+"@"+card.ID] = i
		}
		byLegacy[fmt.Sprintf("%s#%d", card.Project, card.Index)] = i
	}
	graph := make([][]int, len(out))
	for i := range out {
		seen := make(map[int]bool)
		for _, raw := range out[i].DependsOn {
			ref, ok := ParseRef(raw)
			if !ok {
				out[i].DependencyIssues = append(out[i].DependencyIssues, "invalid dependency: "+raw)
				continue
			}
			key := ref.String()
			if exclusion != nil {
				if reason := exclusion(ref.Project); reason != "" {
					out[i].DependencyIssues = append(out[i].DependencyIssues, reason+key)
					continue
				}
			}
			target, found := byDurable[key]
			if ref.ID == "" {
				target, found = byLegacy[key]
			}
			if !found {
				out[i].DependencyIssues = append(out[i].DependencyIssues, "missing dependency: "+key)
				continue
			}
			if !seen[target] {
				seen[target] = true
				graph[i] = append(graph[i], target)
			}
		}
	}

	state := make([]uint8, len(out))
	stack := make([]int, 0, len(out))
	stackAt := make(map[int]int)
	var visit func(int)
	visit = func(node int) {
		state[node] = 1
		stackAt[node] = len(stack)
		stack = append(stack, node)
		for _, next := range graph[node] {
			switch state[next] {
			case 0:
				visit(next)
			case 1:
				start := stackAt[next]
				cycle := append([]int(nil), stack[start:]...)
				labels := make([]string, 0, len(cycle)+1)
				for _, member := range cycle {
					labels = append(labels, missionCardRef(out[member]))
				}
				labels = append(labels, missionCardRef(out[next]))
				issue := "dependency cycle: " + strings.Join(labels, " -> ")
				for _, member := range cycle {
					if !containsString(out[member].DependencyIssues, issue) {
						out[member].DependencyIssues = append(out[member].DependencyIssues, issue)
					}
				}
			}
		}
		stack = stack[:len(stack)-1]
		delete(stackAt, node)
		state[node] = 2
	}
	for i := range out {
		if state[i] == 0 {
			visit(i)
		}
	}
	return out
}

func missionCardRef(card MissionCard) string {
	if card.ID != "" {
		return card.Project + "@" + card.ID
	}
	return fmt.Sprintf("%s#%d", card.Project, card.Index)
}

func containsString(values []string, want string) bool {
	for _, value := range values {
		if value == want {
			return true
		}
	}
	return false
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

// SourceReadError gives aggregate readers one deterministic causal diagnostic.
func SourceReadError(sourceErrors map[string]string) error {
	if len(sourceErrors) == 0 {
		return nil
	}
	keys := make([]string, 0, len(sourceErrors))
	for key := range sourceErrors {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	parts := make([]string, 0, len(keys))
	for _, key := range keys {
		parts = append(parts, key+": "+sourceErrors[key])
	}
	return fmt.Errorf("roadmap sources unavailable: %s", strings.Join(parts, "; "))
}
