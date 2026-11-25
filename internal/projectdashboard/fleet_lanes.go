package projectdashboard

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/CommandemAI/commandem/internal/agents"
	"github.com/CommandemAI/commandem/internal/chatlanes"
	"github.com/CommandemAI/commandem/internal/registry"
	"github.com/CommandemAI/commandem/internal/squadron"
	"github.com/CommandemAI/commandem/internal/workbenchlane"
)

func fleetSquadrons(root string) ([]squadron.Squadron, Source) {
	if root == "" {
		return nil, unavailable("Squadron storage path unavailable.")
	}
	entries, err := os.ReadDir(root)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, unavailable("Squadron directory could not be read.")
	}
	source := Source{Status: "available", Reason: "Saved squadron records. No repairs or handle backfill."}
	var groups []squadron.Squadron
	for _, entry := range entries {
		id, ok := strings.CutSuffix(entry.Name(), ".json")
		if !ok || !squadron.IsID(id) {
			continue
		}
		var group squadron.Squadron
		if src := readJSON(filepath.Join(root, entry.Name()), &group); !available(src) || group.ID != id || group.SchemaVersion > squadron.CurrentSchemaVersion {
			source.Status = "partial"
			source.Reason = "Some saved squadron records are unreadable or unsupported."
			continue
		}
		if !group.Closed() {
			groups = append(groups, group)
		}
	}
	return groups, source
}

type fleetProcess struct {
	parent int
	birth  string
}

func fleetProcessTable(ctx context.Context) map[int]fleetProcess {
	ctx, cancel := context.WithTimeout(ctx, 75*time.Millisecond)
	defer cancel()
	data, err := exec.CommandContext(ctx, "ps", "-axo", "pid=,ppid=,lstart=").Output()
	if err != nil || len(data) > sourceByteLimit {
		return nil
	}
	table := map[int]fleetProcess{}
	for _, line := range strings.Split(string(data), "\n") {
		f := strings.Fields(line)
		if len(f) != 7 {
			continue
		}
		pid, e := strconv.Atoi(f[0])
		parent, p := strconv.Atoi(f[1])
		if e == nil && p == nil {
			table[pid] = fleetProcess{parent, strings.Join(f[2:], " ")}
		}
	}
	return table
}

func (p fleetProcess) matches(birth string) bool {
	return p.birth != "" && birth != "" && p.birth == strings.Join(strings.Fields(birth), " ")
}

func fleetChatOwned(l chatlanes.Entry, table map[int]fleetProcess) bool {
	if l.PID == nil || l.OwnerPID == nil {
		return false
	}
	p := table[int(*l.PID)]
	return p.parent == int(*l.OwnerPID) && p.matches(fleetValue(l.Lstart)) &&
		table[int(*l.OwnerPID)].matches(fleetValue(l.OwnerLstart))
}

func (v *FleetView) collectLanes(configs []registry.ProjectConfig, names map[string]registry.ProjectConfig,
	normalize func(string) string, groups []squadron.Squadron, chats []chatlanes.Entry,
	runs []agents.AgentRun, processes map[int]fleetProcess, now time.Time) {
	addressIndex := map[string]int{}
	benchIndex := map[string]int{}
	runIDs := map[string]agents.AgentRun{}
	for _, r := range runs {
		runIDs[r.RunID] = r
	}
	for i := range groups {
		group := &groups[i]
		if _, ok := names[group.Project]; !ok {
			continue
		}
		project := normalize(group.Project)
		deps := squadron.Deps{}
		if processes != nil {
			deps.PIDAlive = func(pid int, birth string) bool { return processes[pid].matches(birth) }
			deps.SessionAlive = func(member squadron.Member) (int, bool) {
				for _, l := range chats {
					if normalize(fleetValue(l.Project)) != project || !fleetChatOwned(l, processes) {
						continue
					}
					if (member.ChatAddress != "" && member.ChatAddress == fleetValue(l.Address)) ||
						(member.SessionID != "" && member.SessionID == fleetValue(l.SessionID) && member.Agent == fleetValue(l.Agent)) {
						return int(*l.PID), true
					}
				}
				return 0, false
			}
		}
		view := squadron.Derive(group, now, deps)
		v.Squadrons = append(v.Squadrons, FleetSquadron{group.ID, displayTaskPreview(group.Title), project, text(group.MissionRef), view.Summary, view.Overlaps})
		for _, m := range view.Members {
			if !m.Live() {
				continue
			}
			status := string(m.Status)
			if m.Staleness == squadron.StalenessStale || m.Staleness == squadron.StalenessDead {
				status = string(m.Staleness)
			}
			if status == "" {
				status = "not_reported"
			}
			ref := fleetMissionRef(project, m.TaskRef)
			if ref == nil {
				ref = fleetMissionRef(project, group.MissionRef)
			}
			lane := FleetLane{ID: group.ID + "/" + m.ID, Kind: "squadron_member", Name: m.ID, Project: project,
				Agent: text(m.Agent), Model: text(m.Model), Status: status, CurrentTask: text(displayTaskPreview(m.Task)), MissionRef: ref,
				ChatAddress: text(m.ChatAddress), Workbench: text(m.WorkbenchDir)}
			lane.setTime(m.HeartbeatAt, now)
			if r, ok := runIDs[m.RunID]; ok && normalize(r.Project) == project {
				lane.addRun(r, now)
			}
			if lane.LastResult == nil && m.Status == squadron.StatusDone {
				lane.LastResult = text("reported_done")
			}
			v.addUpdate(FleetUpdate{m.HeartbeatAt, "lane_beat", project, lane.ID, m.Task})
			v.Lanes = append(v.Lanes, lane)
			if m.ChatAddress != "" {
				addressIndex[project+"\x00"+m.ChatAddress] = len(v.Lanes)
			}
			if m.WorkbenchDir != "" {
				benchIndex[project+"\x00"+filepath.Clean(m.WorkbenchDir)] = len(v.Lanes)
			}
		}
	}
	for _, l := range chats {
		name := fleetValue(l.Project)
		if _, ok := names[name]; !ok {
			continue
		}
		address := fleetValue(l.Address)
		if address == "" {
			continue
		}
		alive := fleetChatOwned(l, processes)
		if processes != nil && !alive {
			continue
		}
		project := normalize(name)
		status := "not_reported"
		if alive {
			switch l.State {
			case "busy":
				status = "running"
			case "awaiting-approval":
				status = "waiting_owner"
			case "idle":
				status = "idle"
			}
		}
		key := project + "\x00" + address
		index := addressIndex[key]
		if index == 0 {
			label := address
			if len(l.Names) > 0 {
				label = "@" + l.Names[0]
			}
			v.Lanes = append(v.Lanes, FleetLane{ID: address, Kind: "chat_lane", Name: label, Project: project, Status: status,
				Agent: l.Agent, ChatAddress: l.Address})
			index = len(v.Lanes)
			addressIndex[key] = index
		} else if status == "waiting_owner" {
			v.Lanes[index-1].Status = status
		}
		lane := &v.Lanes[index-1]
		lane.setTime(fleetTime(fleetValue(l.LastTurnEnd)), now)
		if session, agent := fleetValue(l.SessionID), fleetValue(l.Agent); session != "" && agent != "" {
			var match *agents.AgentRun
			for i := range runs {
				r := &runs[i]
				if r.Project != name || r.SessionID != session || r.Agent != agent {
					continue
				}
				if match != nil {
					match = nil
					break
				}
				match = r
			}
			if match != nil {
				lane.addRun(*match, now)
			}
		}
	}
	v.Sources["workbenches"] = Source{Status: "available", Reason: "Registered workbench slots. Registration alone does not establish liveness."}
	for _, cfg := range configs {
		if !workbenchlane.IsLaneProject(cfg.Tags, cfg.WorkingDir) {
			continue
		}
		project := normalize(cfg.Name)
		if benchIndex[project+"\x00"+filepath.Clean(cfg.WorkingDir)] != 0 {
			continue
		}
		v.Lanes = append(v.Lanes, FleetLane{ID: cfg.Name, Kind: "workbench", Project: project,
			Name: strings.TrimPrefix(cfg.Name, project+"-"), Status: "not_reported", Workbench: text(cfg.WorkingDir)})
	}
}

func (l *FleetLane) setTime(at, timeNow time.Time) {
	if at.IsZero() || (l.LastUpdate != nil && !at.After(*l.LastUpdate)) {
		return
	}
	l.LastUpdate = timePtr(at.UTC())
	if !at.After(timeNow) {
		age := int(timeNow.Sub(at) / time.Second)
		l.AgeSeconds = &age
	}
}
func (l *FleetLane) addRun(r agents.AgentRun, now time.Time) {
	if l.Agent == nil {
		l.Agent = text(r.Agent)
	}
	if l.Model == nil {
		l.Model = text(r.Model)
	}
	if !r.EndedAt.IsZero() {
		l.LastResult = text(string(r.Phase))
		l.setTime(r.EndedAt, now)
	} else if l.CurrentTask == nil {
		l.CurrentTask = text(displayTaskPreview(r.Task))
	}
}
