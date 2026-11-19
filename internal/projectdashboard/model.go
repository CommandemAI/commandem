// Package projectdashboard projects stored evidence without claiming liveness,
// account capacity, or dispatch authority. Existing command shapes are unchanged.
package projectdashboard

import (
	"encoding/json"
	"fmt"
	"regexp"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/CommandemAI/commandem/internal/activity"
	"github.com/CommandemAI/commandem/internal/agents"
	"github.com/CommandemAI/commandem/internal/chatchecks"
	"github.com/CommandemAI/commandem/internal/chatlanes"
	"github.com/CommandemAI/commandem/internal/contract"
	"github.com/CommandemAI/commandem/internal/project"
	"github.com/CommandemAI/commandem/internal/registry"
	"github.com/CommandemAI/commandem/internal/secrets"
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

// NeedsItem is one thing waiting on the owner, from stored evidence only.
// Kinds mirror the Inbox vocabulary (approval, plan, run, blocked, killed).
type NeedsItem struct {
	Kind    string     `json:"kind"`
	Title   string     `json:"title"`
	Detail  string     `json:"detail,omitempty"`
	Ref     string     `json:"ref"`
	Created *time.Time `json:"created,omitempty"`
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
	Kind         string  `json:"kind"`
	ID           string  `json:"id"`
	Agent        *string `json:"agent"`
	Model        *string `json:"model"`
	Account      *string `json:"account"`
	State        string  `json:"state"`
	LiveVerified bool    `json:"live_verified"`
	// The recorded live app owner owns this exact proxy generation. State is
	// its turn-boundary observation, separate from a verified run worker.
	AppOwnedState bool           `json:"app_owned_state,omitempty"`
	LastTurnEnd   *string        `json:"last_turn_end,omitempty"`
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

// MissionCounts covers the complete manifest, independently of the six-row
// Now/Next preview. Source availability is part of the observation.
type MissionCounts struct {
	Source
	Done  int `json:"done"`
	Now   int `json:"now"`
	Next  int `json:"next"`
	Later int `json:"later"`
}
type Dashboard struct {
	ChatChecks    *chatchecks.Summary     `json:"chat_checks,omitempty"`
	SchemaVersion int                     `json:"schema_version"`
	Project       Identity                `json:"project"`
	ObservedAt    time.Time               `json:"observed_at"`
	Tracker       Section[TrackerRow]     `json:"tracker"`
	AccountSlots  Slots                   `json:"account_slots"`
	MissionCounts MissionCounts           `json:"mission_counts"`
	Missions      Section[Mission]        `json:"missions"`
	News          Section[activity.Event] `json:"news"`
	NeedsYou      Section[NeedsItem]      `json:"needs_you"`
	Health        Health                  `json:"health"`
	Usage         Section[struct{}]       `json:"usage"`
	Limits        []string                `json:"limits"`
	// Each input keeps its own missing/invalid/as-of state; tracker rows alone
	// cannot imply that both independently stored sources were available.
	Sources map[string]Source `json:"sources"`
}
type Inputs struct {
	ChatChecks     *chatchecks.Summary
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
	// Approvals are the project's pending interactive tool approvals as read
	// without pruning (approvals.ListReadOnly). Needs-you joins them with runs.
	Approvals      []contract.ApprovalEntry
	ApprovalSource Source
	// WorkerGone, when set, says an in-flight run's worker process is gone
	// (read-only liveness; nothing is written). Nil means no inference.
	WorkerGone func(agents.AgentRun) bool `json:"-"`
	// WorkerUnverified, when set, reports how many in-flight runs could not be
	// liveness-checked before the overall deadline; a nonzero count makes
	// Needs-you partial rather than clear.
	WorkerUnverified func() int `json:"-"`
	// WorkerAlive, when set, says an in-flight run's worker process is VERIFIED
	// alive: the pid exists and its start time matches the one the run recorded
	// (a recycled pid or a legacy run with no recorded start is not alive here).
	// It is the only source of a tracker row's live_verified=true. Nil, a
	// run with no pid, or a check that could not finish means false, never a guess.
	WorkerAlive func(agents.AgentRun) bool `json:"-"`
	// LaneOwned verifies the owner/proxy birth identities and their ancestry. A stored
	// busy/idle string alone never earns app-owned state or delivery authority.
	LaneOwned func(chatlanes.Entry) bool `json:"-"`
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

var (
	preambleHead = regexp.MustCompile(`^\s*(ENVIRONMENT|PREAMBLE|RULES)\s*[(:]`)
	taskMarker   = regexp.MustCompile(`(?m)^(TASK|GOAL|OBJECTIVE|YOUR TASK)(\b[^\n:]{0,48}:|\s*\([^\n]{0,400}\):)`)
)

// taskBody skips a leading agent-prompt preamble (an "ENVIRONMENT ..." rules
// block) so the title is the real task. The marker is a line that starts with
// TASK/GOAL/OBJECTIVE (optionally with an id, e.g. "TASK WIN-1:") after the
// preamble header; with no such line the stored text is returned unchanged.
func taskBody(s string) string {
	if !preambleHead.MatchString(s) {
		return s
	}
	first := strings.IndexByte(s, '\n')
	if first < 0 {
		return s
	}
	// The generated preamble is short; searching only a bounded window keeps an
	// enormous stored task from costing a full multi-megabyte scan.
	win := s[first+1:]
	if len(win) > taskWindowBytes {
		win = win[:taskWindowBytes]
	}
	loc := taskMarker.FindStringIndex(win)
	if loc == nil {
		return s
	}
	return s[first+1+loc[0]:]
}

// taskWindowBytes bounds what is scanned, redacted and previewed for one task.
// Only 256 bytes are ever shown; 64 KiB leaves room for the marker search and
// for a secret that straddles the visible cut.
const taskWindowBytes = 64 << 10

// redactTask masks secrets across the WHOLE stored text (it is already bounded
// by the 8 MiB source read), never just a prefix: a key placed after an early
// cut would otherwise survive. A private-key header with no END marker is cut
// at the header, since the masker only recognizes complete blocks.
func redactTask(s string) string {
	if len(s) > taskWindowBytes {
		cut := taskWindowBytes
		for cut > 0 && !utf8.RuneStart(s[cut]) {
			cut--
		}
		s = s[:cut]
	}
	s = secrets.Apply(s)
	const begin, end = "-----BEGIN ", "-----END "
	// Linear: a BEGIN is complete only if some END follows it, i.e. the LAST END
	// in the window is after it. A BEGIN whose END lies outside the window (or
	// never appears) is cut at its header.
	lastEnd := strings.LastIndex(s, end)
	for from := 0; ; {
		i := strings.Index(s[from:], begin)
		if i < 0 {
			return s
		}
		i += from
		if lastEnd > i {
			from = i + len(begin)
			continue
		}
		return s[:i] + "[redacted: unterminated private key block]"
	}
}

// displayTaskPreview returns a UTF-8-safe, redacted stored-text prefix with an
// explicit original byte count. A leading ENVIRONMENT-style preamble is
// skipped so the visible task is the real one; the count still names the whole
// stored text. It does not infer a title, current phase, or completion.
// The marker is part of the display value and must remain visible in clients.
func displayTaskPreview(s string) string {
	body := redactTask(taskBody(s))
	if len(body) <= TaskPreviewByteLimit {
		return body
	}
	cut := TaskPreviewByteLimit
	for cut > 0 && !utf8.ValidString(body[:cut]) {
		cut--
	}
	return fmt.Sprintf("%s … [preview; %d UTF-8 bytes total]", body[:cut], len(s))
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
	d := Dashboard{ChatChecks: in.ChatChecks, SchemaVersion: 1, Project: in.Identity, ObservedAt: in.Now.UTC(), AccountSlots: Slots{Status: "unavailable", Reason: "Account-bound lane capacity is not delivered."}, Limits: []string{"Only explicitly marked process observations verify runtime identity; delivery and account capacity remain unverified."}, Sources: map[string]Source{"lanes": in.LaneSource, "runs": in.RunSource, "receipts": in.ReceiptSource, "snapshot": in.SnapshotSource}}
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
			if in.LaneOwned != nil && in.LaneOwned(l) {
				row.AppOwnedState = true
				row.LastTurnEnd = l.LastTurnEnd
			}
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
	trackerSource := Source{Status: "available", Reason: "Stored observations; owner-bound lane state and verified workers are explicitly marked per row. Delivery is not verified."}
	if !available(in.LaneSource) && !available(in.RunSource) {
		trackerSource = unavailable("Neither lane nor run observations are available.")
	} else if !available(in.LaneSource) || !available(in.RunSource) {
		trackerSource.Reason += " One source is unavailable; see sources."
	}
	d.Tracker = section(trackerSource, rows, 8)
	d.MissionCounts = MissionCounts{Source: in.MissionSource}
	if available(in.MissionSource) {
		for _, m := range in.Missions {
			switch m.Status {
			case "done":
				d.MissionCounts.Done++
			case "now":
				d.MissionCounts.Now++
			case "next":
				d.MissionCounts.Next++
			case "later":
				d.MissionCounts.Later++
			}
		}
	}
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
	d.NeedsYou = needsYou(in)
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
		row.LiveVerified = in.WorkerAlive != nil && in.WorkerAlive(r)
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

// needsYouWindow matches `commandem inbox`'s default 48h look-back for
// finished/failed runs.
const needsYouWindow = 48 * time.Hour

func needsYou(in Inputs) Section[NeedsItem] {
	const cover = " PR reviews, reminders and sync conflicts are in Inbox."
	var down []string
	partialApprovals := in.ApprovalSource.Status == "partial"
	if !available(in.ApprovalSource) && !partialApprovals {
		down = append(down, "approvals")
	}
	if !available(in.RunSource) {
		down = append(down, "runs")
	}
	// A missing receipts file is a healthy empty (nothing was ever blocked);
	// an unreadable one could hide a blocked run.
	if !available(in.ReceiptSource) && in.ReceiptSource.Status != "missing" {
		down = append(down, "receipts")
	}
	if len(down) > 0 {
		return section[NeedsItem](unavailable("Could not read saved "+strings.Join(down, " and ")+"; this is not an all-clear. Open Inbox to check."), nil, 3)
	}
	blocked := map[string]agents.Receipt{}
	for _, r := range in.Receipts {
		if r.Project == in.Identity.Name && r.Reason == "blocked" && r.RunID != "" {
			blocked[r.RunID] = r
		}
	}
	cutoff := in.Now.Add(-needsYouWindow)
	var items []NeedsItem
	for _, e := range in.Approvals {
		if e.Project != in.Identity.Name {
			continue
		}
		title := e.Tool
		if p := strings.TrimSpace(e.Preview); p != "" {
			title += ": " + displayTaskPreview(p)
		}
		items = append(items, NeedsItem{Kind: "approval", Title: title, Ref: e.ID, Created: timePtr(e.CreatedAt)})
	}
	var kills []agents.AgentRun
	for _, r := range in.Runs {
		if r.Project != in.Identity.Name {
			continue
		}
		recent := r.EndedAt.IsZero() || !r.EndedAt.Before(cutoff)
		gone := in.WorkerGone != nil && r.Phase != agents.WaitingQuota && in.WorkerGone(r)
		switch {
		case r.Phase == agents.AwaitingApproval:
			items = append(items, NeedsItem{Kind: "plan", Title: displayTaskPreview(r.Task), Detail: "plan awaiting your approval", Ref: r.RunID, Created: timePtr(r.EnqueuedAt)})
		case gone:
			// inbox's LoadStore reconciles a dead worker to Failed; show that verdict without writing it.
			items = append(items, NeedsItem{Kind: "run", Title: displayTaskPreview(r.Task), Detail: "failed: its worker is gone (crashed or was stopped)", Ref: r.RunID, Created: timePtr(r.StartedAt)})
		case r.Phase == agents.Failed && recent:
			items = append(items, NeedsItem{Kind: "run", Title: displayTaskPreview(r.Task), Detail: "failed: " + displayTaskPreview(r.Err), Ref: r.RunID, Created: timePtr(r.EndedAt)})
		case r.Phase == agents.Killed && recent:
			kills = append(kills, r)
		case r.Phase == agents.Done && recent && blocked[r.RunID].RunID != "":
			detail := "the agent judged the goal impossible"
			if n := strings.TrimSpace(blocked[r.RunID].BlockedNote); n != "" {
				detail += ": " + displayTaskPreview(n)
			}
			items = append(items, NeedsItem{Kind: "blocked", Title: displayTaskPreview(r.Task), Detail: detail, Ref: r.RunID, Created: timePtr(r.EndedAt)})
		case r.Phase == agents.Done && r.WorktreeBranch != "" && recent:
			items = append(items, NeedsItem{Kind: "run", Title: displayTaskPreview(r.Task), Detail: "branch " + r.WorktreeBranch + " is ready to merge", Ref: r.RunID, Created: timePtr(r.EndedAt)})
		}
	}
	if len(kills) > 0 {
		// Same as inbox: every kill here is owner-initiated, so they fold to ONE row.
		newest := kills[0]
		for _, k := range kills[1:] {
			if k.EndedAt.After(newest.EndedAt) {
				newest = k
			}
		}
		it := NeedsItem{Kind: "killed", Ref: newest.RunID, Created: timePtr(newest.EndedAt)}
		if len(kills) == 1 {
			it.Title, it.Detail = displayTaskPreview(newest.Task), "stopped by you"
		} else {
			it.Title = fmt.Sprintf("%d runs you stopped", len(kills))
			it.Detail = "newest: " + displayTaskPreview(newest.Task)
		}
		items = append(items, it)
	}
	rank := func(k string) int {
		switch k {
		case "approval":
			return 0
		case "plan":
			return 1
		case "blocked":
			return 2
		case "killed":
			return 4
		}
		return 3
	}
	sort.SliceStable(items, func(i, j int) bool {
		if rank(items[i].Kind) != rank(items[j].Kind) {
			return rank(items[i].Kind) < rank(items[j].Kind)
		}
		a, b := items[i].Created, items[j].Created
		return a != nil && b != nil && a.After(*b)
	})
	var why []string
	if partialApprovals {
		why = append(why, "approvals could not be fully read ("+in.ApprovalSource.Reason+")")
	}
	if in.WorkerUnverified != nil {
		if n := in.WorkerUnverified(); n > 0 {
			why = append(why, fmt.Sprintf("%d running run(s) could not be checked in time", n))
		}
	}
	src := Source{Status: "available", AsOf: in.RunSource.AsOf}
	switch {
	case len(why) > 0:
		src.Status = "partial"
		joined := strings.Join(why, "; ")
		if len(items) == 0 {
			src.Reason = "Nothing found, but " + joined + "; this is not an all-clear. Open Inbox to check."
		} else {
			src.Reason = "Approvals, plans and runs, but " + joined + "." + cover
		}
	case len(items) == 0:
		src.Reason = "Nothing is waiting on you from approvals, plans or runs." + cover
	default:
		src.Reason = "Approvals, plans and runs." + cover
	}
	return section(src, items, 3)
}
func timePtr(t time.Time) *time.Time {
	if t.IsZero() {
		return nil
	}
	return &t
}
