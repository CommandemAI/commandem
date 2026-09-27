// Package interactionevents records content-free lifecycle evidence for the
// interactive product paths that are not already covered by run receipts.
package interactionevents

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/CommandemAI/commandem/internal/store"
	"github.com/CommandemAI/commandem/internal/support"
)

const (
	SchemaVersion   = 1
	DefaultMaxLines = 20000
)

var Families = []string{"approval", "app", "chat", "mobile", "notification", "planning", "suggestion", "voice"}

var familySet = func() map[string]bool {
	out := make(map[string]bool, len(Families))
	for _, family := range Families {
		out[family] = true
	}
	return out
}()

// Event deliberately has no free-form text or attribute map. Identifiers join
// to protected canonical sources; interaction content stays in those sources.
type Event struct {
	SchemaVersion   int        `json:"schema_version"`
	ID              string     `json:"event_id"`
	Family          string     `json:"family"`
	Stage           string     `json:"stage"`
	Outcome         string     `json:"outcome,omitempty"`
	FailureClass    string     `json:"failure_class,omitempty"`
	Reason          string     `json:"reason,omitempty"`
	ObservedAt      time.Time  `json:"observed_at"`
	ElapsedMS       int64      `json:"elapsed_ms,omitempty"`
	Attempt         int        `json:"attempt,omitempty"`
	ParentID        string     `json:"parent_event_id,omitempty"`
	RunID           string     `json:"run_id,omitempty"`
	ProjectID       string     `json:"project_id,omitempty"`
	SessionID       string     `json:"session_id,omitempty"`
	TurnID          string     `json:"turn_id,omitempty"`
	TransitionID    string     `json:"transition_id,omitempty"`
	ApprovalID      string     `json:"approval_id,omitempty"`
	DeviceID        string     `json:"device_id,omitempty"`
	NotificationID  string     `json:"notification_id,omitempty"`
	MissionRef      string     `json:"mission_ref,omitempty"`
	Provider        string     `json:"provider,omitempty"`
	AccountID       string     `json:"account_id,omitempty"`
	AccountIDKind   string     `json:"account_id_kind,omitempty"`
	Model           string     `json:"model,omitempty"`
	RequestedModel  string     `json:"requested_model,omitempty"`
	RequestedEffort string     `json:"requested_effort,omitempty"`
	Surface         string     `json:"surface,omitempty"`
	Source          string     `json:"source,omitempty"`
	Scope           string     `json:"scope,omitempty"`
	ActionClass     string     `json:"action_class,omitempty"`
	DroppedCount    int        `json:"dropped_count,omitempty"`
	Producer        string     `json:"producer"`
	SizeBucket      string     `json:"size_bucket,omitempty"`
	OutputBucket    string     `json:"output_bucket,omitempty"`
	ResetsAt        *time.Time `json:"resets_at,omitempty"`
	Turns           int        `json:"turns,omitempty"`
	PreloadCount    int        `json:"preload_count,omitempty"`
	ReplayCount     int        `json:"replay_count,omitempty"`
	KeptCount       int        `json:"kept_count,omitempty"`
	Redaction       string     `json:"redaction"`
}

func NewID() string {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return fmt.Sprintf("evt-%d", time.Now().UnixNano())
	}
	return hex.EncodeToString(b[:])
}

func (e Event) Key() string { return fmt.Sprintf("%s\x00%s\x00%d", e.ID, e.Stage, e.Attempt) }

func (e *Event) normalize(now time.Time) {
	if e.SchemaVersion == 0 {
		e.SchemaVersion = SchemaVersion
	}
	if e.ID == "" {
		e.ID = NewID()
	}
	if e.ObservedAt.IsZero() {
		e.ObservedAt = now.UTC()
	}
	if e.Redaction == "" {
		e.Redaction = "content-free"
	}
}

func (e Event) Validate() error {
	if e.SchemaVersion != SchemaVersion {
		return fmt.Errorf("unsupported schema_version %d", e.SchemaVersion)
	}
	if e.ID == "" || e.Family == "" || e.Stage == "" || e.Producer == "" {
		return errors.New("event_id, family, stage, and producer are required")
	}
	if !familySet[e.Family] {
		return fmt.Errorf("unknown family %q", e.Family)
	}
	if e.ObservedAt.IsZero() {
		return errors.New("observed_at is required")
	}
	if e.ElapsedMS < 0 || e.Attempt < 0 || e.Turns < 0 || e.PreloadCount < 0 || e.ReplayCount < 0 || e.KeptCount < 0 || e.DroppedCount < 0 {
		return errors.New("numeric lifecycle fields cannot be negative")
	}
	if e.Redaction != "content-free" {
		return errors.New("redaction must be content-free")
	}
	for name, value := range map[string]string{
		"event_id": e.ID, "stage": e.Stage, "outcome": e.Outcome, "failure_class": e.FailureClass, "reason": e.Reason,
		"parent_event_id": e.ParentID, "run_id": e.RunID, "project_id": e.ProjectID, "session_id": e.SessionID,
		"turn_id": e.TurnID, "transition_id": e.TransitionID, "approval_id": e.ApprovalID,
		"device_id": e.DeviceID, "notification_id": e.NotificationID, "mission_ref": e.MissionRef,
		"provider": e.Provider, "account_id": e.AccountID, "account_id_kind": e.AccountIDKind, "model": e.Model, "requested_model": e.RequestedModel, "requested_effort": e.RequestedEffort,
		"surface": e.Surface, "source": e.Source, "scope": e.Scope, "action_class": e.ActionClass,
		"producer": e.Producer, "size_bucket": e.SizeBucket, "output_bucket": e.OutputBucket,
	} {
		if len(value) > 256 {
			return fmt.Errorf("%s exceeds 256 bytes", name)
		}
		if strings.ContainsAny(value, " \t\r\n") {
			return fmt.Errorf("%s must be a content-free token", name)
		}
	}
	return nil
}

type Journal struct {
	Path     string
	MaxLines int
	Now      func() time.Time
}

func DefaultJournal() Journal {
	return Journal{Path: support.Path("interaction_go.jsonl"), MaxLines: DefaultMaxLines, Now: time.Now}
}

// Append is best effort at call sites. Incognito returns persisted=false and
// never creates a file. Duplicate suppression happens in the read projection so
// a telemetry write never scans or blocks the interaction hot path.
func (j Journal) Append(event Event, incognito bool) (persisted bool, err error) {
	if incognito {
		return false, nil
	}
	now := time.Now
	if j.Now != nil {
		now = j.Now
	}
	event.normalize(now())
	if err := event.Validate(); err != nil {
		return false, err
	}
	path := j.Path
	if path == "" {
		return false, errors.New("interaction journal path unavailable")
	}
	limit := j.MaxLines
	if limit == 0 {
		limit = DefaultMaxLines
	}
	b, err := json.Marshal(event)
	if err != nil {
		return false, err
	}
	if err := store.AppendLineCapped(path, b, 0o600, limit); err != nil {
		return false, err
	}
	_ = os.Chmod(path, 0o600)
	return true, nil
}

type ReadStats struct {
	Rows       int `json:"rows"`
	Unique     int `json:"unique"`
	Duplicates int `json:"duplicates"`
	Invalid    int `json:"invalid"`
}

func Read(path string) ([]Event, ReadStats) {
	var stats ReadStats
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, stats
	}
	seen := map[string]bool{}
	out := []Event{}
	for _, line := range store.SplitLines(data) {
		stats.Rows++
		var event Event
		if json.Unmarshal(line, &event) != nil || event.Validate() != nil {
			stats.Invalid++
			continue
		}
		if seen[event.Key()] {
			stats.Duplicates++
			continue
		}
		seen[event.Key()] = true
		out = append(out, event)
	}
	stats.Unique = len(out)
	sort.SliceStable(out, func(i, j int) bool { return out[i].ObservedAt.Before(out[j].ObservedAt) })
	return out, stats
}

type FamilyCoverage struct {
	Family     string     `json:"family"`
	Status     string     `json:"status"`
	Events     int        `json:"events"`
	Lifecycles int        `json:"lifecycles"`
	Stages     []string   `json:"stages"`
	Producers  []string   `json:"producers"`
	Latest     *time.Time `json:"latest,omitempty"`
}

type ApprovalMetrics struct {
	Requests                  int            `json:"requests"`
	Presented                 int            `json:"presented"`
	Decisions                 int            `json:"decisions"`
	Timeouts                  int            `json:"timeouts"`
	TimeoutRate               float64        `json:"timeout_rate"`
	DecisionLatencyP50MS      int64          `json:"decision_latency_p50_ms"`
	DecisionLatencyP95MS      int64          `json:"decision_latency_p95_ms"`
	ActionClassRecurrences    int            `json:"action_class_recurrences"`
	ActionClassRecurrenceRate float64        `json:"action_class_recurrence_rate"`
	DroppedEvents             int            `json:"dropped_events"`
	DecisionSources           map[string]int `json:"decision_sources"`
	GrantReuseByScope         map[string]int `json:"grant_reuse_by_scope"`
}

type Report struct {
	SchemaVersion int                  `json:"schema_version"`
	GeneratedAt   time.Time            `json:"generated_at"`
	Privacy       string               `json:"privacy"`
	Coverage      []FamilyCoverage     `json:"coverage"`
	Sources       map[string]ReadStats `json:"sources"`
	Rows          int                  `json:"rows"`
	UniqueEvents  int                  `json:"unique_events"`
	DuplicateRows int                  `json:"duplicate_rows"`
	InvalidRows   int                  `json:"invalid_rows"`
	Approvals     *ApprovalMetrics     `json:"approvals,omitempty"`
}

func BuildReport(paths []string, now time.Time, familyFilter string) Report {
	report := Report{SchemaVersion: SchemaVersion, GeneratedAt: now.UTC(), Privacy: "local content-free; incognito excluded", Sources: map[string]ReadStats{}}
	byFamily := map[string][]Event{}
	for _, path := range paths {
		events, stats := Read(path)
		report.Sources[filepath.Base(path)] = stats
		report.Rows += stats.Rows
		report.UniqueEvents += stats.Unique
		report.DuplicateRows += stats.Duplicates
		report.InvalidRows += stats.Invalid
		for _, event := range events {
			byFamily[event.Family] = append(byFamily[event.Family], event)
		}
	}
	for _, family := range Families {
		if familyFilter != "" && family != familyFilter {
			continue
		}
		events := byFamily[family]
		c := FamilyCoverage{Family: family, Status: "no_data"}
		stages, producers, ids := map[string]bool{}, map[string]bool{}, map[string]bool{}
		for _, e := range events {
			stages[e.Stage] = true
			producers[e.Producer] = true
			ids[e.ID] = true
			t := e.ObservedAt
			if c.Latest == nil || t.After(*c.Latest) {
				c.Latest = &t
			}
		}
		c.Events = len(events)
		c.Lifecycles = len(ids)
		if len(events) > 0 {
			c.Status = "observed"
		}
		for v := range stages {
			c.Stages = append(c.Stages, v)
		}
		sort.Strings(c.Stages)
		for v := range producers {
			c.Producers = append(c.Producers, v)
		}
		sort.Strings(c.Producers)
		report.Coverage = append(report.Coverage, c)
	}
	if familyFilter == "" || familyFilter == "approval" {
		report.Approvals = buildApprovalMetrics(byFamily["approval"])
	}
	return report
}

func buildApprovalMetrics(events []Event) *ApprovalMetrics {
	if len(events) == 0 {
		return nil
	}
	metrics := &ApprovalMetrics{DecisionSources: map[string]int{}, GrantReuseByScope: map[string]int{}}
	requested, presented, decided := map[string]bool{}, map[string]bool{}, map[string]bool{}
	actionRequests := map[string]int{}
	var latencies []int64
	for _, event := range events {
		id := event.ApprovalID
		if id == "" {
			id = event.ID
		}
		switch event.Stage {
		case "requested":
			if !requested[id] {
				requested[id] = true
				metrics.Requests++
				key := event.ProjectID + "\x00" + event.Provider + "\x00" + event.ActionClass
				actionRequests[key]++
			}
		case "presented":
			if !presented[id] {
				presented[id] = true
				metrics.Presented++
			}
		case "resolved", "expired":
			if !decided[id] {
				decided[id] = true
				metrics.Decisions++
				latencies = append(latencies, event.ElapsedMS)
				metrics.DecisionSources[event.Source]++
				if event.Stage == "expired" || event.Outcome == "timeout" {
					metrics.Timeouts++
				}
			}
		case "grant_reused":
			metrics.GrantReuseByScope[event.Scope]++
		case "capture_error":
			metrics.DroppedEvents += event.DroppedCount
		}
	}
	for _, count := range actionRequests {
		if count > 1 {
			metrics.ActionClassRecurrences += count - 1
		}
	}
	if metrics.Decisions > 0 {
		metrics.TimeoutRate = float64(metrics.Timeouts) / float64(metrics.Decisions)
	}
	if metrics.Requests > 0 {
		metrics.ActionClassRecurrenceRate = float64(metrics.ActionClassRecurrences) / float64(metrics.Requests)
	}
	sort.Slice(latencies, func(i, j int) bool { return latencies[i] < latencies[j] })
	metrics.DecisionLatencyP50MS = percentile(latencies, 50)
	metrics.DecisionLatencyP95MS = percentile(latencies, 95)
	return metrics
}

func percentile(values []int64, percent int) int64 {
	if len(values) == 0 {
		return 0
	}
	index := (percent*len(values) + 99) / 100
	if index < 1 {
		index = 1
	}
	return values[index-1]
}
