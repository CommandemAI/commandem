package projectdashboard

import (
	"context"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/CommandemAI/commandem/internal/agents"
	"github.com/CommandemAI/commandem/internal/announce"
	"github.com/CommandemAI/commandem/internal/approvals"
	"github.com/CommandemAI/commandem/internal/chatlanes"
	"github.com/CommandemAI/commandem/internal/contract"
	"github.com/CommandemAI/commandem/internal/missionstep"
	"github.com/CommandemAI/commandem/internal/registry"
	"github.com/CommandemAI/commandem/internal/runhistory"
	"github.com/CommandemAI/commandem/internal/squadron"
	"github.com/CommandemAI/commandem/internal/workbenchlane"
)

const fleetUpdateCap = 60

type FleetDashboard struct {
	SchemaVersion int       `json:"schema_version"`
	ObservedAt    time.Time `json:"observed_at"`
	BridgeView    FleetView `json:"bridge_view"`
}

type FleetView struct {
	Lanes          []FleetLane       `json:"lanes"`
	Squadrons      []FleetSquadron   `json:"squadrons"`
	Campaigns      []FleetCampaign   `json:"campaigns"`
	Missions       []FleetMission    `json:"missions"`
	Updates        []FleetUpdate     `json:"updates"`
	UpdatesHasMore bool              `json:"updates_has_more"`
	Busy           int               `json:"busy"`
	WaitingOnYou   int               `json:"waiting_on_you"`
	Sources        map[string]Source `json:"sources"`
}

type FleetLane struct {
	ID          string     `json:"id"`
	Kind        string     `json:"kind"`
	Name        string     `json:"name"`
	Project     string     `json:"project"`
	Agent       *string    `json:"agent"`
	Model       *string    `json:"model"`
	Status      string     `json:"status"`
	CurrentTask *string    `json:"current_task"`
	MissionRef  *string    `json:"mission_ref"`
	LastResult  *string    `json:"last_result"`
	LastUpdate  *time.Time `json:"last_update"`
	AgeSeconds  *int       `json:"age_seconds"`
	ChatAddress *string    `json:"chat_address"`
	Workbench   *string    `json:"workbench"`
}

type FleetSquadron struct {
	ID         string             `json:"id"`
	Title      string             `json:"title"`
	Project    string             `json:"project"`
	MissionRef *string            `json:"mission_ref"`
	Summary    squadron.Summary   `json:"summary"`
	Overlaps   []squadron.Overlap `json:"overlaps"`
}

type FleetProgress struct {
	ID      string `json:"id"`
	Title   string `json:"title"`
	Project string `json:"project"`
	Done    int    `json:"done"`
	Total   int    `json:"total"`
}

type FleetCampaign struct {
	FleetProgress
	Due           *string `json:"due"`
	DeadlineState string  `json:"deadline_state"`
	AtRisk        *bool   `json:"at_risk"`
}

type FleetMission struct {
	FleetProgress
	OwningLane *string    `json:"owning_lane"`
	LastUpdate *time.Time `json:"last_update"`
}

type FleetUpdate struct {
	At      time.Time `json:"at"`
	Kind    string    `json:"kind"`
	Project string    `json:"project"`
	Ref     string    `json:"ref"`
	Summary string    `json:"summary"`
}

func CollectFleet(ctx context.Context, configs []registry.ProjectConfig, paths Paths, now time.Time) FleetDashboard {
	result := FleetDashboard{SchemaVersion: 1, ObservedAt: now.UTC(), BridgeView: FleetView{
		Lanes: []FleetLane{}, Squadrons: []FleetSquadron{}, Campaigns: []FleetCampaign{}, Missions: []FleetMission{},
		Updates: []FleetUpdate{}, Sources: map[string]Source{},
	}}
	v := &result.BridgeView
	byName := map[string]registry.ProjectConfig{}
	var bases []string
	for _, cfg := range configs {
		byName[cfg.Name] = cfg
		if !workbenchlane.IsLaneProject(cfg.Tags, cfg.WorkingDir) {
			bases = append(bases, cfg.Name)
		}
	}
	sort.Strings(bases)
	normalize := func(name string) string {
		cfg, ok := byName[name]
		if !ok || !workbenchlane.IsLaneProject(cfg.Tags, cfg.WorkingDir) {
			return name
		}
		if base := workbenchlane.BaseOf(name, []string{workbenchlane.Tag}, bases); base != "" {
			return base
		}
		return name
	}
	var stored struct {
		SchemaVersion int               `json:"schema_version"`
		Runs          []agents.AgentRun `json:"runs"`
	}
	runSource := readJSON(paths.Runs, &stored)
	if stored.SchemaVersion > 2 || len(stored.Runs) > 8192 {
		stored.Runs = nil
		runSource = unavailable("Saved run schema or count exceeds the reader's bounds.")
	}
	if !available(runSource) {
		stored.Runs = nil
	}
	v.Sources["runs"] = runSource
	receipts, report := runhistory.Read[agents.Receipt](runhistory.ReceiptPaths(paths.Receipts), runhistory.Bounds{MaxRecords: 4096})
	v.Sources["receipts"] = Source{Status: "available", Reason: "Bounded retained receipts."}
	if note := report.Note(); note != "" {
		v.Sources["receipts"] = Source{Status: "partial", Reason: note}
	}
	approvalRows, stats, err := approvals.ListReadOnlyStats(paths.approvalsDir())
	approvalSource := Source{Status: "available", Reason: "Pending approvals with a live owner."}
	if err != nil {
		approvalSource = unavailable("Pending approvals could not be read.")
	} else if stats.Incomplete() {
		approvalSource = Source{Status: "partial", Reason: "Some pending approvals could not be observed."}
	}
	v.Sources["approvals"] = approvalSource
	lanes, _ := chatlanes.Read(paths.Lanes)
	if paths.Lanes == InspectionPaths().Lanes {
		bindings, err := announce.ListNames()
		if err != nil {
			v.Sources["chat_names"] = unavailable("Saved chat names could not be read.")
		}
		namesByTab := map[[2]string]string{}
		for _, binding := range bindings {
			if binding.AliasFor != "" {
				continue
			}
			key := [2]string{binding.Project, binding.PreferenceKey}
			if prior := namesByTab[key]; prior == "" || binding.Name < prior {
				namesByTab[key] = binding.Name
			}
		}
		for i := range lanes.Lanes {
			l := &lanes.Lanes[i]
			if name := namesByTab[[2]string{fleetValue(l.Project), announce.CanonicalLaneKey(fleetValue(l.PreferenceKey))}]; name != "" {
				l.Names = []string{name}
			}
		}
	}
	v.Sources["chat_lanes"] = Source{Status: lanes.SourceStatus, Reason: "Stored chat observations; state requires exact owner and proxy births."}
	squadRoot := ""
	if paths.Snapshot != "" {
		squadRoot = filepath.Join(filepath.Dir(paths.Snapshot), "squadrons")
	}
	groups, groupSource := fleetSquadrons(squadRoot)
	v.Sources["squadrons"] = groupSource
	inventory := fleetProcessTable(ctx)
	if inventory == nil {
		v.Sources["processes"] = unavailable("Process inventory unavailable; chat activity could not be verified.")
	}
	v.collectLanes(configs, byName, normalize, groups, lanes.Lanes, stored.Runs, inventory, now)
	var cache struct {
		SchemaVersion int                                   `json:"schema_version"`
		Projects      map[string]missionstep.LandCacheEntry `json:"projects"`
	}
	landPath := ""
	if paths.Snapshot != "" {
		landPath = filepath.Join(filepath.Dir(paths.Snapshot), "mission_land_cache.json")
	}
	v.Sources["deadline_evidence"] = readJSON(landPath, &cache)
	if cache.SchemaVersion != missionstep.LandCacheSchemaVersion {
		cache.Projects = nil
	}
	landingResult := make(chan FleetView, 1)
	go func() { landingResult <- collectFleetLandings(ctx, bases, byName, cache.Projects) }()
	runsByProject := map[string][]agents.AgentRun{}
	for i := range stored.Runs {
		run := stored.Runs[i]
		runsByProject[run.Project] = append(runsByProject[run.Project], run)
	}
	receiptsByProject := map[string][]agents.Receipt{}
	for _, receipt := range receipts {
		receiptsByProject[receipt.Project] = append(receiptsByProject[receipt.Project], receipt)
	}
	approvalsByProject := map[string][]contract.ApprovalEntry{}
	for _, approval := range approvalRows {
		approvalsByProject[approval.Project] = append(approvalsByProject[approval.Project], approval)
	}
	v.Sources["roadmaps"] = Source{Status: "available", Reason: "Live registered base-project manifests."}
	for i, loaded := range fleetRoadmaps(bases, byName) {
		if loaded.partial {
			v.Sources["roadmaps"] = Source{Status: "partial", Reason: "Some registered roadmap records could not be decoded or read."}
		}
		if loaded.manifest == nil {
			continue
		}
		name := bases[i]
		manifest := loaded.manifest
		v.addRoadmap(byName[name], manifest.Missions, manifest.Campaigns, cache.Projects[name], runsByProject[name], receiptsByProject[name], now)
	}
	for _, cfg := range configs {
		// Use the same pending-item derivation as the project dashboard. Missing
		// runs are an empty history, but a malformed source remains unknown.
		source := runSource
		if source.Status == "missing" {
			source.Status = "available"
		}
		in := Inputs{Identity: Identity{Name: cfg.Name}, Now: now, Runs: runsByProject[cfg.Name], RunSource: source,
			Receipts: receiptsByProject[cfg.Name], ReceiptSource: Source{Status: "available"}, Approvals: approvalsByProject[cfg.Name], ApprovalSource: approvalSource}
		section := needsYou(in)
		for _, item := range section.Rows {
			if item.Created != nil {
				v.addUpdate(FleetUpdate{*item.Created, "needs_you", normalize(cfg.Name), item.Ref, item.Title})
			}
		}
	}
	landings := <-landingResult
	v.Sources["landings"] = landings.Sources["landings"]
	v.Updates = append(v.Updates, landings.Updates...)
	v.finish()
	return result
}

func (v *FleetView) addUpdate(update FleetUpdate) {
	if update.At.IsZero() {
		return
	}
	update.At = update.At.UTC()
	v.Updates = append(v.Updates, update)
}

func (v *FleetView) finish() {
	sort.SliceStable(v.Lanes, func(i, j int) bool {
		a, b := v.Lanes[i], v.Lanes[j]
		if a.Project != b.Project {
			return a.Project < b.Project
		}
		return a.ID < b.ID
	})
	for _, lane := range v.Lanes {
		switch lane.Status {
		case "running":
			v.Busy++
		case "waiting_owner":
			v.WaitingOnYou++
		}
	}
	sort.SliceStable(v.Updates, func(i, j int) bool {
		a, b := v.Updates[i], v.Updates[j]
		if !a.At.Equal(b.At) {
			return a.At.After(b.At)
		}
		if a.Project != b.Project {
			return a.Project < b.Project
		}
		if a.Kind != b.Kind {
			return a.Kind < b.Kind
		}
		if a.Ref != b.Ref {
			return a.Ref < b.Ref
		}
		return a.Summary < b.Summary
	})
	if len(v.Updates) > fleetUpdateCap {
		v.UpdatesHasMore = true
		v.Updates = v.Updates[:fleetUpdateCap]
	}
	for i := range v.Updates {
		v.Updates[i].Summary = displayTaskPreview(v.Updates[i].Summary)
	}
}

func fleetTime(raw string) time.Time {
	t, _ := time.Parse(time.RFC3339Nano, strings.TrimSpace(raw))
	return t
}
func fleetValue(p *string) string {
	if p != nil {
		return *p
	}
	return ""
}
