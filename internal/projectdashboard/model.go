// Package projectdashboard projects stored evidence without claiming liveness,
// account capacity, or dispatch authority. Existing command shapes are unchanged.
package projectdashboard

import (
	"encoding/json"
	"fmt"
	"sort"
	"time"
	"unicode/utf8"

	"github.com/CommandemAI/commandem/internal/activity"
	"github.com/CommandemAI/commandem/internal/agents"
	"github.com/CommandemAI/commandem/internal/chatlanes"
	"github.com/CommandemAI/commandem/internal/project"
	"github.com/CommandemAI/commandem/internal/registry"
)

type Source struct {
	Status string     `json:"status"`
	AsOf   *time.Time `json:"as_of"`
	Reason string     `json:"reason"`
}
type Section[T any] struct {
	Source
	Rows    []T  `json:"rows"`
	HasMore bool `json:"has_more"`
}
type Identity struct {
	Name       string `json:"name"`
	WorkingDir string `json:"working_dir"`
}
type Action struct {
	Available bool   `json:"available"`
	Reason    string `json:"reason"`
}
type Actions struct {
	Open  Action `json:"open"`
	Steer Action `json:"steer"`
	Stop  Action `json:"stop"`
}
type LastCompleted struct {
	RunID      string    `json:"run_id"`
	Task       string    `json:"task"`
	Reason     string    `json:"reason"`
	FinishedAt time.Time `json:"finished_at"`
}
type TrackerRow struct {
	Kind          string         `json:"kind"`
	ID            string         `json:"id"`
	Agent         *string        `json:"agent"`
	Model         *string        `json:"model"`
	Account       *string        `json:"account"`
	State         string         `json:"state"`
	LiveVerified  bool           `json:"live_verified"`
	CurrentTask   *string        `json:"current_task"`
	RecordedTask  *string        `json:"recorded_task"`
	RunID         *string        `json:"run_id"`
	SessionID     *string        `json:"session_id"`
	LastCompleted *LastCompleted `json:"last_completed"`
	Actions       Actions        `json:"actions"`
}
type Mission struct {
	ID     string `json:"id"`
	Title  string `json:"title"`
	Status string `json:"status"`
	Done   int    `json:"done"`
	Total  int    `json:"total"`
}
type Slots struct {
	Status string `json:"status"`
	Reason string `json:"reason"`
	Used   *int   `json:"used"`
	Limit  *int   `json:"limit"`
}
type ProjectFacts struct {
	Git            *project.GitStatus   `json:"git"`
	Monitor        *project.MonitorInfo `json:"monitor"`
	LastAction     string               `json:"last_action"`
	LastActionTime *time.Time           `json:"last_action_time"`
	WorkbenchCount int                  `json:"workbench_count"`
}
type Health struct {
	Source
	Project *ProjectFacts `json:"project"`
}
type Dashboard struct {
	SchemaVersion int                     `json:"schema_version"`
	Project       Identity                `json:"project"`
	ObservedAt    time.Time               `json:"observed_at"`
	Tracker       Section[TrackerRow]     `json:"tracker"`
	AccountSlots  Slots                   `json:"account_slots"`
	Missions      Section[Mission]        `json:"missions"`
	News          Section[activity.Event] `json:"news"`
	NeedsYou      Section[struct{}]       `json:"needs_you"`
	Health        Health                  `json:"health"`
	Usage         Section[struct{}]       `json:"usage"`
	Limits        []string                `json:"limits"`
	// Each input keeps its own missing/invalid/as-of state; tracker rows alone
	// cannot imply that both independently stored sources were available.
	Sources map[string]Source `json:"sources"`
}
type Inputs struct {
	Identity       Identity
	Now            time.Time
	Lanes          chatlanes.Snapshot
	LaneSource     Source
	Runs           []agents.AgentRun
	RunSource      Source
	Receipts       []agents.Receipt
	ReceiptSource  Source
	Missions       []registry.Mission
	MissionSource  Source
	Snapshot       *project.Project
	SnapshotSource Source
	News           []activity.Event
	NewsSource     Source
}

func text(s string) *string {
	if s == "" {
		return nil
	}
	x := s
	return &x
}

// TaskPreviewByteLimit bounds descriptive text only. Join/routing identities
// remain exact, and the original source stores are never modified.
const TaskPreviewByteLimit = 256

// displayTaskPreview returns a UTF-8-safe stored-text prefix with an explicit
// original byte count. It does not infer a title, current phase, or completion.
// The marker is part of the display value and must remain visible in clients.
func displayTaskPreview(s string) string {
	if len(s) <= TaskPreviewByteLimit {
		return s
	}
	cut := TaskPreviewByteLimit
	for cut > 0 && !utf8.ValidString(s[:cut]) {
		cut--
	}
	return fmt.Sprintf("%s … [preview; %d UTF-8 bytes total]", s[:cut], len(s))
}

func unavailable(reason string) Source { return Source{Status: "unavailable", Reason: reason} }
func section[T any](source Source, rows []T, limit int) Section[T] {
	if rows == nil {
		rows = []T{}
	}
	more := len(rows) > limit
	if more {
		rows = rows[:limit]
	}
	v := Section[T]{Source: source, Rows: rows, HasMore: more}
	wire, err := json.Marshal(v)
	if err != nil || len(wire) > SummaryByteLimit {
		return Section[T]{Source: unavailable("Summary exceeds the 64 KiB encoded section budget; open the full source view."), Rows: []T{}, HasMore: true}
	}
	return v
}
func available(s Source) bool { return s.Status == "available" || s.Status == "stale" }
func disabledActions() Actions {
	return Actions{Open: Action{Reason: "Exact native route must be resolved by the client."}, Steer: Action{Reason: "Delivery authority not established."}, Stop: Action{Reason: "Exact live target not verified."}}
}

// Build joins only nonempty exact project/provider/session identities. Ambiguous
// sessions remain separate rows. No title, preview, provider default or timing
// heuristic can supply a task/account/model or bind a receipt.
func Build(in Inputs) Dashboard {
	d := Dashboard{SchemaVersion: 1, Project: in.Identity, ObservedAt: in.Now.UTC(), AccountSlots: Slots{Status: "unavailable", Reason: "Account-bound lane capacity is not delivered."}, Limits: []string{"Stored observations do not verify process liveness, delivery, or account capacity."}, Sources: map[string]Source{"lanes": in.LaneSource, "runs": in.RunSource, "receipts": in.ReceiptSource, "snapshot": in.SnapshotSource}}
	rows := []TrackerRow{}
	used := map[int]bool{}
	if available(in.LaneSource) {
		for _, l := range in.Lanes.Lanes {
			if l.Project == nil || *l.Project != in.Identity.Name {
				continue
			}
			id := ""
			if l.Address != nil {
				id = *l.Address
			}
			if id == "" {
				id = "unaddressed-lane"
			}
			row := TrackerRow{Kind: "lane", ID: id, Agent: l.Agent, State: l.State, SessionID: l.SessionID, Actions: disabledActions()}
			matches := []int{}
			if available(in.RunSource) && l.SessionID != nil && *l.SessionID != "" && l.Agent != nil && *l.Agent != "" {
				for k, r := range in.Runs {
					if r.Project == in.Identity.Name && r.SessionID == *l.SessionID && r.Agent == *l.Agent {
						matches = append(matches, k)
					}
				}
			}
			// A session bound to several ledger rows is equally ambiguous.
			laneMatches := 0
			if l.SessionID != nil {
				for _, other := range in.Lanes.Lanes {
					if other.Project != nil && *other.Project == in.Identity.Name && other.Agent != nil && l.Agent != nil && *other.Agent == *l.Agent && other.SessionID != nil && *other.SessionID == *l.SessionID {
						laneMatches++
					}
				}
			}
			if len(matches) == 1 && laneMatches == 1 {
				r := in.Runs[matches[0]]
				attachRun(&row, r, in)
				used[matches[0]] = true
			}
			rows = append(rows, row)
		}
	}
	if available(in.RunSource) {
		runs := append([]agents.AgentRun(nil), in.Runs...)
		// Input order is stable; sorting is local, never mutates source records.
		sort.SliceStable(runs, func(i, j int) bool {
			if runs[i].EnqueuedAt.Equal(runs[j].EnqueuedAt) {
				return runs[i].RunID < runs[j].RunID
			}
			return runs[i].EnqueuedAt.After(runs[j].EnqueuedAt)
		})
		for _, r := range runs {
			if r.Project != in.Identity.Name || r.RunID == "" {
				continue
			}
			joined := false
			for k := range used {
				if in.Runs[k].RunID == r.RunID {
					joined = true
				}
			}
			if joined {
				continue
			}
			row := TrackerRow{Kind: "run", ID: r.RunID, Actions: disabledActions()}
			attachRun(&row, r, in)
			rows = append(rows, row)
		}
	}
	trackerSource := Source{Status: "available", Reason: "Stored lane/run observations; liveness and delivery are not verified."}
	if !available(in.LaneSource) && !available(in.RunSource) {
		trackerSource = unavailable("Neither lane nor run observations are available.")
	} else if !available(in.LaneSource) || !available(in.RunSource) {
		trackerSource.Reason += " One source is unavailable; see sources."
	}
	d.Tracker = section(trackerSource, rows, 8)
	missions := []Mission{}
	if available(in.MissionSource) {
		for _, m := range in.Missions {
			if m.Status != "now" && m.Status != "next" {
				continue
			}
			v := Mission{ID: m.Id, Title: m.Title, Status: m.Status}
			for _, t := range m.Tasks {
				if t.TaskState() == registry.TaskStateSkip {
					continue
				}
				v.Total++
				if t.Done {
					v.Done++
				}
			}
			missions = append(missions, v)
		}
	}
	sort.SliceStable(missions, func(i, j int) bool { return missions[i].Status == "now" && missions[j].Status != "now" })
	nowCount, nextCount := 0, 0
	bounded := []Mission{}
	for _, m := range missions {
		if m.Status == "now" {
			nowCount++
			if nowCount <= 3 {
				bounded = append(bounded, m)
			}
		} else {
			nextCount++
			if nextCount <= 3 {
				bounded = append(bounded, m)
			}
		}
	}
	d.Missions = section(in.MissionSource, bounded, 6)
	d.Missions.HasMore = d.Missions.HasMore || nowCount > 3 || nextCount > 3
	news := []activity.Event{}
	if available(in.NewsSource) {
		for _, e := range in.News {
			if e.Project == in.Identity.Name && e.Significance != activity.SignificanceMaintenance {
				news = append(news, e)
			}
		}
	}
	sort.SliceStable(news, func(i, j int) bool { return news[i].TS.After(news[j].TS) })
	d.News = section(in.NewsSource, news, 5)
	d.NeedsYou = section[struct{}](unavailable("No safely bounded canonical project Inbox reader; open Inbox for authoritative review."), nil, 3)
	d.Usage = section[struct{}](unavailable("No account-bound saved usage evidence; no provider probe was made."), nil, 5)
	d.Health = Health{Source: in.SnapshotSource}
	if available(in.SnapshotSource) && in.Snapshot != nil && in.Snapshot.Name == in.Identity.Name && in.Snapshot.WorkingDir == in.Identity.WorkingDir {
		p := in.Snapshot
		d.Health.Project = &ProjectFacts{Git: p.Git, Monitor: p.Monitor, LastAction: p.LastAction, LastActionTime: p.LastActionTime, WorkbenchCount: p.WorkbenchCount}
		d.Health.Reason = "Saved snapshot Git/monitor facts; engineering health was not audited by this read."
	} else if available(in.SnapshotSource) {
		d.Health.Source = unavailable("The saved snapshot does not contain this exact project identity.")
	}

	healthWire, healthErr := json.Marshal(d.Health)
	if healthErr != nil || len(healthWire) > SummaryByteLimit {
		d.Health = Health{Source: unavailable("Saved project facts exceed the 64 KiB encoded section budget; open project details.")}
	}
	return d
}
func attachRun(row *TrackerRow, r agents.AgentRun, in Inputs) {
	row.RunID = text(r.RunID)
	row.SessionID = text(r.SessionID)
	row.Agent = text(r.Agent)
	row.Model = text(r.Model)
	row.Account = text(r.Account)
	row.RecordedTask = text(displayTaskPreview(r.Task))
	if row.Kind == "run" {
		row.State = string(r.Phase)
	}
	if r.Phase == agents.Planning || r.Phase == agents.Executing {
		row.CurrentTask = text(displayTaskPreview(r.Task))
	}
	if !available(in.ReceiptSource) || r.RunID == "" {
		return
	}
	for _, receipt := range in.Receipts {
		if receipt.Project != r.Project || receipt.RunID != r.RunID || receipt.FinishedAt.IsZero() || !agents.ReceiptCompleted(receipt.Reason) {
			continue
		}
		if r.SessionID != "" && receipt.SessionID != "" && receipt.SessionID != r.SessionID {
			continue
		}
		if (r.Agent != "" && receipt.Agent != "" && r.Agent != receipt.Agent) || (r.Account != "" && receipt.Account != "" && r.Account != receipt.Account) {
			continue
		}

		if row.LastCompleted == nil || receipt.FinishedAt.After(row.LastCompleted.FinishedAt) {
			row.LastCompleted = &LastCompleted{RunID: r.RunID, Task: displayTaskPreview(receipt.Task), Reason: receipt.Reason, FinishedAt: receipt.FinishedAt}
		}
	}
}

// SummaryByteLimit bounds nested strings and lists, not only row counts.
const SummaryByteLimit = 64 << 10
const ResponseByteLimit = 512 << 10

// Encode admits the entire DTO before writing any stdout. Oversized identity
// or provenance never leaks a partial envelope into the native decoder.
func Encode(d Dashboard) ([]byte, error) {
	b, err := json.Marshal(d)
	if err != nil {
		return nil, err
	}
	if len(b)+1 > ResponseByteLimit {
		return nil, fmt.Errorf("dashboard exceeds the 512 KiB encoded response budget")
	}
	return append(b, '\n'), nil
}
