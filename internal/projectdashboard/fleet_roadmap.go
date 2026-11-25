package projectdashboard

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/CommandemAI/commandem/internal/agents"
	"github.com/CommandemAI/commandem/internal/missionstep"
	"github.com/CommandemAI/commandem/internal/registry"
	"github.com/CommandemAI/commandem/internal/roadmap"
)

func fleetMissionRef(project, raw string) *string {
	raw, _, _ = strings.Cut(raw, "/")
	raw = strings.TrimSpace(raw)
	if strings.HasPrefix(raw, "m-") {
		raw = project + "@" + raw
	}
	if parsed, ok := roadmap.ParseRef(raw); ok && parsed.ID != "" {
		return text(parsed.String())
	}
	return nil
}

type fleetRoadmap struct {
	manifest *registry.ProjectConfig
	partial  bool
}

func fleetRoadmaps(names []string, configs map[string]registry.ProjectConfig) []fleetRoadmap {
	results := make([]fleetRoadmap, len(names))
	jobs := make(chan int, len(names))
	for i := range names {
		jobs <- i
	}
	close(jobs)
	var wg sync.WaitGroup
	for range min(8, len(names)) {
		wg.Go(func() {
			for i := range jobs {
				cfg := configs[names[i]]
				info, err := os.Lstat(registry.ManifestPath(cfg.WorkingDir))
				if errors.Is(err, os.ErrNotExist) {
					continue
				}
				if err != nil || !info.Mode().IsRegular() || info.Size() > sourceByteLimit {
					results[i].partial = true
					continue
				}
				manifest, err := registry.LoadManifestForFleet(cfg.WorkingDir)
				results[i].partial = err != nil || manifest.RoadmapErr != nil
				if err == nil {
					results[i].manifest = &manifest
				}
			}
		})
	}
	wg.Wait()
	return results
}

func (v *FleetView) addRoadmap(cfg registry.ProjectConfig, missions []registry.Mission, campaigns []registry.Campaign,
	land missionstep.LandCacheEntry, runs []agents.AgentRun, receipts []agents.Receipt, now time.Time) {
	campaignRows := map[string][]registry.Mission{}
	owners := map[string][]FleetLane{}
	for _, lane := range v.Lanes {
		if lane.Project == cfg.Name && lane.MissionRef != nil && lane.Status != "dead" && lane.Status != "stale" &&
			lane.Status != "done" && lane.Status != "stopped" {
			owners[*lane.MissionRef] = append(owners[*lane.MissionRef], lane)
		}
	}
	for _, m := range missions {
		campaignRows[m.Campaign] = append(campaignRows[m.Campaign], m)
		ref := cfg.Name + "@" + m.Id
		var last time.Time
		for _, c := range m.Comments {
			at := fleetTime(c.At)
			v.addUpdate(FleetUpdate{at, "mission_comment", cfg.Name, ref, c.Text})
			if at.After(last) {
				last = at
			}
		}
		if m.Status != "now" {
			continue
		}
		row := FleetMission{FleetProgress: FleetProgress{m.Id, displayTaskPreview(m.Title), cfg.Name, 0, 0}}
		for _, t := range m.Tasks {
			if t.TaskState() == registry.TaskStateSkip {
				continue
			}
			row.Total++
			if t.TaskState() == registry.TaskStateDone {
				row.Done++
			}
		}
		if owner := owners[ref]; len(owner) == 1 {
			row.OwningLane = text(owner[0].ID)
			if at := owner[0].LastUpdate; at != nil && at.After(last) {
				last = *at
			}
		}
		if at := fleetTime(land.LandAt[m.Id]); at.After(last) {
			last = at
		}
		row.LastUpdate = timePtr(last)
		v.Missions = append(v.Missions, row)
	}
	for _, c := range campaigns {
		if status := strings.ToLower(c.Status); status == "done" || status == "closed" || status == "archived" {
			continue
		}
		members := campaignRows[c.Title]
		row := FleetCampaign{FleetProgress: FleetProgress{c.Id, displayTaskPreview(c.Title), cfg.Name, 0, len(members)}, Due: text(c.Due)}
		for _, m := range members {
			if m.Status == "done" {
				row.Done++
			}
		}
		if len(members) == 0 || row.Done == len(members) {
			continue
		}
		facts := fleetCampaignDeadlineFacts(cfg, members, land, runs, receipts)
		row.DeadlineState = planDeadlineState(c.Due, facts, now, now.Location())
		if row.DeadlineState != "noDeadline" {
			risk := row.DeadlineState == "atRisk"
			row.AtRisk = &risk
		}
		v.Campaigns = append(v.Campaigns, row)
	}
}

// A cached landing is necessary before running the richer check-evidence
// derivation. Plan's step model only sets Land or Done when the land exists.
func fleetCampaignDeadlineFacts(cfg registry.ProjectConfig, members []registry.Mission, land missionstep.LandCacheEntry,
	runs []agents.AgentRun, receipts []agents.Receipt) deadlineFacts {
	for _, m := range members {
		if land.Land[m.Id] == "" {
			return deadlineFacts{}
		}
	}
	var landed, checked time.Time
	allLandedTimes, allCheckedTimes := true, true
	for _, m := range members {
		ref := cfg.Name + "@" + m.Id
		var exactRuns []agents.AgentRun
		var exactReceipts []agents.Receipt
		for i := range runs {
			if runs[i].MissionRef == ref {
				exactRuns = append(exactRuns, runs[i])
			}
		}
		for i := range receipts {
			if receipts[i].MissionRef == ref {
				exactReceipts = append(exactReceipts, receipts[i])
			}
		}
		step := missionstep.Derive(missionstep.Input{Project: cfg, Mission: m, Runs: exactRuns, Receipts: exactReceipts,
			Land:              missionstep.LandInfo{Landed: true, SHA: land.Land[m.Id], At: fleetTime(land.LandAt[m.Id])},
			EarliestTrailerAt: fleetTime(land.EarliestTrailerAt)})
		if step.TrustState != "verified" {
			return deadlineFacts{}
		}
		l, k := fleetTime(step.LandedAt), fleetTime(step.CheckedAt)
		allLandedTimes = allLandedTimes && !l.IsZero()
		allCheckedTimes = allCheckedTimes && !k.IsZero()
		if l.After(landed) {
			landed = l
		}
		if k.After(checked) {
			checked = k
		}
	}
	facts := deadlineFacts{finished: len(members) > 0}
	if allLandedTimes {
		facts.completedAt = landed
	}
	if allCheckedTimes && checked.After(facts.completedAt) {
		facts.completedAt = checked
	}
	return facts
}

// addLandings makes one short, bounded first-parent read per base repository.
// Cached Plan evidence supplies the recorded trunk when available. Primary
// symbolic HEAD is the fallback, never a workbench branch.
func collectFleetLandings(ctx context.Context, names []string, configs map[string]registry.ProjectConfig, cached map[string]missionstep.LandCacheEntry) FleetView {
	var v FleetView
	v.Sources = map[string]Source{}
	type result struct {
		events []FleetUpdate
		failed bool
	}
	results := make([]result, len(names))
	ctx, cancel := context.WithTimeout(ctx, 110*time.Millisecond)
	defer cancel()
	jobs := make(chan int, len(names))
	for i := range names {
		jobs <- i
	}
	close(jobs)
	var wg sync.WaitGroup
	for range min(8, len(names)) {
		wg.Go(func() {
			for i := range jobs {
				if ctx.Err() != nil {
					results[i].failed = true
					continue
				}
				name := names[i]
				ref := cached[name].Branch
				if ref == "" {
					ref = "HEAD"
				} else {
					ref = "refs/heads/" + ref
				}
				cmd := exec.CommandContext(ctx, "git", "-C", configs[name].WorkingDir, "log", "--first-parent", "--merges", "-n", "8", "--format=%H%x1f%cI%x1f%s", ref, "--")
				out, err := cmd.Output()
				if err != nil {
					results[i].failed = true
					continue
				}
				for _, line := range strings.Split(string(out), "\n") {
					f := strings.SplitN(line, "\x1f", 3)
					if len(f) == 3 {
						results[i].events = append(results[i].events, FleetUpdate{fleetTime(f[1]), "landing", name, f[0], f[2]})
					}
				}
			}
		})
	}
	wg.Wait()
	v.Sources["landings"] = Source{Status: "available", Reason: "Up to eight first-parent merge commits per base repository."}
	for _, r := range results {
		if r.failed {
			v.Sources["landings"] = Source{Status: "partial", Reason: "Some repository histories were unavailable within the fleet merge-read budget."}
		}
		for _, u := range r.events {
			v.addUpdate(u)
		}
	}
	return v
}

type deadlineFacts struct {
	finished    bool
	completedAt time.Time
}

func planDeadlineState(raw string, f deadlineFacts, now time.Time, zone *time.Location) string {
	parts := strings.Split(strings.TrimSpace(raw), "-")
	if len(parts) != 3 {
		return "noDeadline"
	}
	year, y := strconv.Atoi(parts[0])
	month, m := strconv.Atoi(parts[1])
	date, d := strconv.Atoi(parts[2])
	if y != nil || m != nil || d != nil || year < 1 || year > 9999 {
		return "noDeadline"
	}
	day := time.Date(year, time.Month(month), date, 0, 0, 0, 0, zone)
	if day.Year() != year || int(day.Month()) != month || day.Day() != date {
		return "noDeadline"
	}
	end := day.AddDate(0, 0, 1)
	key := 0
	if f.finished {
		key |= 8
	}
	if !f.completedAt.IsZero() && !f.completedAt.Before(end) {
		key |= 4
	}
	if !now.Before(end) {
		key |= 2
	}
	if !now.Before(end.AddDate(0, 0, -planRiskDays)) {
		key |= 1
	}
	return planDeadlineStates[key]
}
