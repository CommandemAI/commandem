// Package interactionevents records content-free lifecycle evidence for the
// interactive product paths that are not already covered by run receipts.
package interactionevents

import (
	"bytes"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/CommandemAI/commandem/internal/secrets"
	"github.com/CommandemAI/commandem/internal/store"
	"github.com/CommandemAI/commandem/internal/support"
)

const (
	SchemaVersion   = 1
	DefaultMaxLines = 20000
	// DefaultMaxReadBytes is also the writer's byte retention bound: a journal
	// holding DefaultMaxLines rows of the measured ~514 B (10.3 MB) must be
	// fully readable. The writer trims to this so the reader never silently
	// hides rows the writer was allowed to keep.
	DefaultMaxReadBytes    = 16 << 20
	DefaultExportMaxEvents = 5000
	DefaultRetention       = 30 * 24 * time.Hour
)

var Families = []string{"approval", "app", "chat", "matrix", "mobile", "notification", "planning", "suggestion", "voice"}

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
	SchemaVersion   int       `json:"schema_version"`
	ID              string    `json:"event_id"`
	Family          string    `json:"family"`
	Stage           string    `json:"stage"`
	Outcome         string    `json:"outcome,omitempty"`
	FailureClass    string    `json:"failure_class,omitempty"`
	Reason          string    `json:"reason,omitempty"`
	ObservedAt      time.Time `json:"observed_at"`
	ElapsedMS       int64     `json:"elapsed_ms,omitempty"`
	Attempt         int       `json:"attempt,omitempty"`
	ParentID        string    `json:"parent_event_id,omitempty"`
	RunID           string    `json:"run_id,omitempty"`
	ProjectID       string    `json:"project_id,omitempty"`
	SessionID       string    `json:"session_id,omitempty"`
	TurnID          string    `json:"turn_id,omitempty"`
	TransitionID    string    `json:"transition_id,omitempty"`
	ApprovalID      string    `json:"approval_id,omitempty"`
	DeviceID        string    `json:"device_id,omitempty"`
	NotificationID  string    `json:"notification_id,omitempty"`
	MissionRef      string    `json:"mission_ref,omitempty"`
	SuggestionID    string    `json:"suggestion_id,omitempty"`
	ImpressionID    string    `json:"impression_id,omitempty"`
	EvidenceID      string    `json:"evidence_id,omitempty"`
	NoteID          string    `json:"note_id,omitempty"`
	Provider        string    `json:"provider,omitempty"`
	AccountID       string    `json:"account_id,omitempty"`
	AccountIDKind   string    `json:"account_id_kind,omitempty"`
	Model           string    `json:"model,omitempty"`
	RequestedModel  string    `json:"requested_model,omitempty"`
	RequestedEffort string    `json:"requested_effort,omitempty"`
	Surface         string    `json:"surface,omitempty"`
	Source          string    `json:"source,omitempty"`
	Scope           string    `json:"scope,omitempty"`
	ActionClass     string    `json:"action_class,omitempty"`
	// CommandHead is a safe summary of a command approval: binary plus at most
	// one subcommand, never arguments (see CommandHead in commandhead.go).
	CommandHead string `json:"command_head,omitempty"`
	PrivacyMode string `json:"privacy_mode,omitempty"`
	// Interruption is the delivery level of a notification event: "alert"
	// (banner) or "passive" (Notification Center only). Additive; lets the
	// notification metrics separate interrupting from quiet deliveries.
	Interruption   string     `json:"interruption,omitempty"`
	SuggestionKind string     `json:"suggestion_family,omitempty"`
	GenerationPath string     `json:"generation_path,omitempty"`
	CacheState     string     `json:"cache_state,omitempty"`
	Scorer         string     `json:"scorer,omitempty"`
	ScorerVersion  string     `json:"scorer_version,omitempty"`
	EditBucket     string     `json:"edit_distance_bucket,omitempty"`
	Rating         string     `json:"rating,omitempty"`
	AppVersion     string     `json:"app_version,omitempty"`
	AppBuild       string     `json:"app_build,omitempty"`
	AppRevision    string     `json:"app_revision,omitempty"`
	DroppedCount   int        `json:"dropped_count,omitempty"`
	Producer       string     `json:"producer"`
	SizeBucket     string     `json:"size_bucket,omitempty"`
	OutputBucket   string     `json:"output_bucket,omitempty"`
	ResetsAt       *time.Time `json:"resets_at,omitempty"`
	Turns          int        `json:"turns,omitempty"`
	PreloadCount   int        `json:"preload_count,omitempty"`
	ReplayCount    int        `json:"replay_count,omitempty"`
	KeptCount      int        `json:"kept_count,omitempty"`
	Rank           int        `json:"rank,omitempty"`
	CandidateCount int        `json:"candidate_count,omitempty"`
	InputTokens    int64      `json:"input_tokens,omitempty"`
	OutputTokens   int64      `json:"output_tokens,omitempty"`
	CostMicros     int64      `json:"cost_micros,omitempty"`
	TokensKnown    bool       `json:"tokens_known,omitempty"`
	CostKnown      bool       `json:"cost_known,omitempty"`
	Redaction      string     `json:"redaction"`
}

func NewID() string {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return fmt.Sprintf("evt-%d", time.Now().UnixNano())
	}
	return hex.EncodeToString(b[:])
}

func (e Event) Key() string {
	return fmt.Sprintf("%s\x00%s\x00%s\x00%d", e.ID, e.SuggestionID, e.Stage, e.Attempt)
}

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
	if e.ElapsedMS < 0 || e.Attempt < 0 || e.Turns < 0 || e.PreloadCount < 0 || e.ReplayCount < 0 || e.KeptCount < 0 || e.DroppedCount < 0 || e.Rank < 0 || e.CandidateCount < 0 || e.InputTokens < 0 || e.OutputTokens < 0 || e.CostMicros < 0 {
		return errors.New("numeric lifecycle fields cannot be negative")
	}
	if e.Redaction != "content-free" {
		return errors.New("redaction must be content-free")
	}
	if e.Family == "notification" {
		if err := validateNotificationEvent(e); err != nil {
			return err
		}
	}
	if e.Family == "voice" {
		if err := validateVoiceEvent(e); err != nil {
			return err
		}
	}
	if e.Family == "app" {
		if err := validateAppEvent(e); err != nil {
			return err
		}
	}
	if e.Family == "matrix" {
		if err := validateMatrixEvent(e); err != nil {
			return err
		}
	}
	if !validCommandHead(e.CommandHead) {
		return errors.New("command_head must be a safe binary and optional subcommand")
	}
	for name, value := range map[string]string{
		"event_id": e.ID, "stage": e.Stage, "outcome": e.Outcome, "failure_class": e.FailureClass, "reason": e.Reason,
		"parent_event_id": e.ParentID, "run_id": e.RunID, "project_id": e.ProjectID, "session_id": e.SessionID,
		"turn_id": e.TurnID, "transition_id": e.TransitionID, "approval_id": e.ApprovalID,
		"device_id": e.DeviceID, "notification_id": e.NotificationID, "mission_ref": e.MissionRef,
		"suggestion_id": e.SuggestionID, "impression_id": e.ImpressionID, "evidence_id": e.EvidenceID, "note_id": e.NoteID,
		"provider": e.Provider, "account_id": e.AccountID, "account_id_kind": e.AccountIDKind, "model": e.Model, "requested_model": e.RequestedModel, "requested_effort": e.RequestedEffort,
		"surface": e.Surface, "source": e.Source, "scope": e.Scope, "action_class": e.ActionClass, "privacy_mode": e.PrivacyMode,
		"suggestion_family": e.SuggestionKind, "generation_path": e.GenerationPath, "cache_state": e.CacheState,
		"scorer": e.Scorer, "scorer_version": e.ScorerVersion, "edit_distance_bucket": e.EditBucket, "rating": e.Rating,
		"app_version": e.AppVersion, "app_build": e.AppBuild, "app_revision": e.AppRevision,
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
	MaxAge   time.Duration
	Now      func() time.Time
}

func DefaultJournal() Journal {
	return Journal{Path: support.Path("interaction_go.jsonl"), MaxLines: DefaultMaxLines, Now: time.Now}
}

// NotificationJournalFile holds notification-family evidence in its own
// bounded file. Notification rows are rare (tens a day) next to approval rows
// (about a thousand an hour), and a shared journal's row cap evicted them
// within a day, so a 30-day notification metric silently covered hours.
const NotificationJournalFile = "interaction_notifications.jsonl"

func NotificationJournal() Journal {
	return Journal{Path: support.Path(NotificationJournalFile), MaxLines: DefaultMaxLines, Now: time.Now}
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
	maxAge := j.MaxAge
	if maxAge == 0 {
		maxAge = DefaultRetention
	}
	b, err := json.Marshal(event)
	if err != nil {
		return false, err
	}
	if err := appendRetained(path, b, 0o600, limit, maxAge, now()); err != nil {
		return false, err
	}
	_ = os.Chmod(path, 0o600)
	return true, nil
}

// minRowBytes is a conservative lower bound on one serialized event row (a
// minimal valid event marshals to well over this; a test pins it). A journal
// no larger than maxLines*minRowBytes cannot hold more than maxLines rows, so
// the row count needs no scan.
const minRowBytes = 120

// trimSlackPercent lets the journal grow this far past its caps before one
// trim rewrites it down to the cap, so the rewrite cost is amortized over many
// appends instead of paid on every one at the cap.
const trimSlackPercent = 15

type journalSize struct {
	size  int64
	lines int
}

// journalSizes remembers, per path, the size and row count this process last
// left the file at. It is only a hint: it is trusted only when the file's size
// still matches, otherwise the next append counts rows once.
var journalSizes = struct {
	sync.Mutex
	m map[string]journalSize
}{m: map[string]journalSize{}}

// appendRetained keeps the producer journal bounded by both count and age.
// Invalid rows are retained until the count cap evicts them so a later reader
// can report corruption rather than silently repairing evidence.
//
// An append does not re-read the file unless a cap may be exceeded: the row
// count is tracked (validated against the file size), the oldest row's age is
// checked with a small head read, and a trim rewrites the file only once it is
// over its cap by trimSlackPercent, then down to the cap.
func appendRetained(path string, line []byte, perm os.FileMode, maxLines int, maxAge time.Duration, now time.Time) error {
	return store.WithLock(path, func() error {
		var size0 int64
		if info, err := os.Stat(path); err == nil {
			size0 = info.Size()
		}
		if err := store.AppendLine(path, line, perm); err != nil {
			return err
		}
		size1 := size0 + int64(len(line)) + 1
		if info, err := os.Stat(path); err == nil {
			size1 = info.Size()
		}
		byteCap := int64(DefaultMaxReadBytes)

		journalSizes.Lock()
		hint, hinted := journalSizes.m[path]
		journalSizes.Unlock()

		lines, linesKnown := 0, false
		switch {
		case hinted && hint.size == size0:
			lines, linesKnown = hint.lines+1, true
		case maxLines > 0 && size1 > int64(maxLines)*minRowBytes:
			if data, err := os.ReadFile(path); err == nil {
				lines, linesKnown = len(store.SplitLines(data)), true
			}
		}
		slack := maxLines * trimSlackPercent / 100
		needTrim := (linesKnown && maxLines > 0 && lines > maxLines+slack) ||
			size1 > byteCap+byteCap*trimSlackPercent/100 ||
			(maxAge > 0 && oldestRowExpired(path, now.Add(-maxAge)))
		if !needTrim {
			if linesKnown {
				journalSizes.Lock()
				journalSizes.m[path] = journalSize{size: size1, lines: lines}
				journalSizes.Unlock()
			}
			return nil
		}

		data, err := os.ReadFile(path)
		if err != nil {
			return nil // the append landed; pruning is best effort
		}
		all := store.SplitLines(data)
		keep := make([][]byte, 0, len(all))
		cutoff := now.Add(-maxAge)
		for _, raw := range all {
			var stamp struct {
				ObservedAt time.Time `json:"observed_at"`
			}
			if maxAge > 0 && json.Unmarshal(raw, &stamp) == nil && !stamp.ObservedAt.IsZero() && stamp.ObservedAt.Before(cutoff) {
				continue
			}
			keep = append(keep, raw)
		}
		if maxLines > 0 && len(keep) > maxLines {
			keep = keep[len(keep)-maxLines:]
		}
		// Drop the oldest rows until the file fits the reader's byte limit.
		var total int64
		for _, raw := range keep {
			total += int64(len(raw)) + 1
		}
		for len(keep) > 1 && total > byteCap {
			total -= int64(len(keep[0])) + 1
			keep = keep[1:]
		}
		if len(keep) == len(all) {
			journalSizes.Lock()
			journalSizes.m[path] = journalSize{size: size1, lines: len(all)}
			journalSizes.Unlock()
			return nil
		}
		out := make([]byte, 0, total)
		for _, raw := range keep {
			out = append(out, raw...)
			out = append(out, '\n')
		}
		if err := store.WriteAtomic(path, out, perm); err != nil {
			return err
		}
		journalSizes.Lock()
		journalSizes.m[path] = journalSize{size: int64(len(out)), lines: len(keep)}
		journalSizes.Unlock()
		return nil
	})
}

// oldestRowExpired reads only the first row (at most 64 KiB) and reports
// whether it is older than cutoff. Rows are appended in time order, so an
// unexpired head means nothing needs age pruning. An unreadable or unparseable
// head reports false; the next count-triggered trim still prunes by age.
func oldestRowExpired(path string, cutoff time.Time) bool {
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	defer f.Close()
	buf := make([]byte, 64<<10)
	n, _ := io.ReadFull(f, buf)
	head := buf[:n]
	if i := bytes.IndexByte(head, '\n'); i >= 0 {
		head = head[:i]
	}
	var stamp struct {
		ObservedAt time.Time `json:"observed_at"`
	}
	return json.Unmarshal(head, &stamp) == nil && !stamp.ObservedAt.IsZero() && stamp.ObservedAt.Before(cutoff)
}

type ReadStats struct {
	Missing        bool  `json:"missing,omitempty"`
	Unavailable    bool  `json:"unavailable,omitempty"`
	Rows           int   `json:"rows"`
	Unique         int   `json:"unique"`
	Duplicates     int   `json:"duplicates"`
	Invalid        int   `json:"invalid"`
	Expired        int   `json:"expired"`
	TruncatedRows  int   `json:"truncated_rows"`
	TruncatedBytes int64 `json:"truncated_bytes"`
}

func Read(path string) ([]Event, ReadStats) {
	return ReadBounded(path, ReadOptions{})
}

type ReadOptions struct {
	Now       time.Time
	MaxAge    time.Duration
	MaxBytes  int64
	MaxEvents int
}

func DefaultReadOptions(now time.Time) ReadOptions {
	return ReadOptions{Now: now, MaxAge: DefaultRetention, MaxBytes: DefaultMaxReadBytes, MaxEvents: DefaultMaxLines}
}

// ReadBounded tolerates corrupt/torn JSONL rows and bounds both bytes read and
// events retained. When a byte tail starts mid-row, that fragment is omitted
// and counted instead of being misreported as producer corruption.
func ReadBounded(path string, opts ReadOptions) ([]Event, ReadStats) {
	var stats ReadStats
	data, skipped, err := readTail(path, opts.MaxBytes)
	if err != nil {
		stats.Missing = os.IsNotExist(err)
		stats.Unavailable = !stats.Missing
		return nil, stats
	}
	stats.TruncatedBytes = skipped
	seen := map[string]bool{}
	out := []Event{}
	for _, line := range store.SplitLines(data) {
		stats.Rows++
		var event Event
		if json.Unmarshal(line, &event) != nil || event.Validate() != nil {
			stats.Invalid++
			continue
		}
		if opts.MaxAge > 0 && !opts.Now.IsZero() && event.ObservedAt.Before(opts.Now.Add(-opts.MaxAge)) {
			stats.Expired++
			continue
		}
		if seen[event.Key()] {
			stats.Duplicates++
			continue
		}
		seen[event.Key()] = true
		out = append(out, event)
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].ObservedAt.Before(out[j].ObservedAt) })
	if opts.MaxEvents > 0 && len(out) > opts.MaxEvents {
		stats.TruncatedRows = len(out) - opts.MaxEvents
		out = out[len(out)-opts.MaxEvents:]
	}
	stats.Unique = len(out)
	return out, stats
}

func readTail(path string, maxBytes int64) ([]byte, int64, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, 0, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return nil, 0, err
	}
	start := int64(0)
	if maxBytes > 0 && info.Size() > maxBytes {
		start = info.Size() - maxBytes
		if _, err := f.Seek(start, io.SeekStart); err != nil {
			return nil, 0, err
		}
	}
	data, err := io.ReadAll(f)
	if err != nil {
		return nil, 0, err
	}
	if start > 0 {
		if cut := strings.IndexByte(string(data), '\n'); cut >= 0 {
			start += int64(cut + 1)
			data = data[cut+1:]
		} else {
			start += int64(len(data))
			data = nil
		}
	}
	return data, start, nil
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
	// Distinct retained approvals with a recorded Full-autonomy allow terminal.
	// This is neither an executed-command count nor lifecycle adjudication.
	FullAutonomyAutoApproved  int            `json:"full_autonomy_auto_approved"`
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
	SchemaVersion  int                  `json:"schema_version"`
	GeneratedAt    time.Time            `json:"generated_at"`
	Privacy        string               `json:"privacy"`
	Coverage       []FamilyCoverage     `json:"coverage"`
	Sources        map[string]ReadStats `json:"sources"`
	Rows           int                  `json:"rows"`
	UniqueEvents   int                  `json:"unique_events"`
	DuplicateRows  int                  `json:"duplicate_rows"`
	InvalidRows    int                  `json:"invalid_rows"`
	ExpiredRows    int                  `json:"expired_rows"`
	TruncatedRows  int                  `json:"truncated_rows"`
	TruncatedBytes int64                `json:"truncated_bytes"`
	Limits         ReadLimits           `json:"limits"`
	Approvals      *ApprovalMetrics     `json:"approvals,omitempty"`
	Notifications  *NotificationMetrics `json:"notifications,omitempty"`
	Suggestions    *SuggestionMetrics   `json:"suggestions,omitempty"`
	Voice          *VoiceMetrics        `json:"voice,omitempty"`
	App            *AppMetrics          `json:"app,omitempty"`
	Matrix         *MatrixMetrics       `json:"matrix,omitempty"`
}

type ReadLimits struct {
	RetentionDays     int   `json:"retention_days"`
	MaxRowsPerSource  int   `json:"max_rows_per_source"`
	MaxBytesPerSource int64 `json:"max_bytes_per_source"`
}

type Corpus struct {
	Events         []Event
	Sources        map[string]ReadStats
	Rows           int
	Duplicates     int
	Invalid        int
	Expired        int
	TruncatedRows  int
	TruncatedBytes int64
}

func Load(paths []string, opts ReadOptions) Corpus {
	corpus := Corpus{Sources: map[string]ReadStats{}}
	seen := map[string]bool{}
	for _, path := range paths {
		events, stats := ReadBounded(path, opts)
		name := filepath.Base(path)
		for _, event := range events {
			if seen[event.Key()] {
				stats.Duplicates++
				stats.Unique--
				continue
			}
			seen[event.Key()] = true
			corpus.Events = append(corpus.Events, event)
		}
		corpus.Sources[name] = stats
		corpus.Rows += stats.Rows
		corpus.Duplicates += stats.Duplicates
		corpus.Invalid += stats.Invalid
		corpus.Expired += stats.Expired
		corpus.TruncatedRows += stats.TruncatedRows
		corpus.TruncatedBytes += stats.TruncatedBytes
	}
	sort.SliceStable(corpus.Events, func(i, j int) bool { return corpus.Events[i].ObservedAt.Before(corpus.Events[j].ObservedAt) })
	return corpus
}

func BuildReport(paths []string, now time.Time, familyFilter string) Report {
	return BuildReportFromCorpus(Load(paths, DefaultReadOptions(now)), now, familyFilter)
}

func BuildReportFromCorpus(corpus Corpus, now time.Time, familyFilter string) Report {
	report := Report{
		SchemaVersion: SchemaVersion, GeneratedAt: now.UTC(), Privacy: "local content-free; incognito excluded",
		Sources: corpus.Sources, Rows: corpus.Rows, UniqueEvents: len(corpus.Events), DuplicateRows: corpus.Duplicates,
		InvalidRows: corpus.Invalid, ExpiredRows: corpus.Expired, TruncatedRows: corpus.TruncatedRows,
		TruncatedBytes: corpus.TruncatedBytes, Limits: defaultReadLimits(),
	}
	byFamily := map[string][]Event{}
	for _, event := range corpus.Events {
		byFamily[event.Family] = append(byFamily[event.Family], event)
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
	if familyFilter == "" || familyFilter == "notification" {
		report.Notifications = buildNotificationMetrics(byFamily["notification"], now)
	}
	if familyFilter == "" || familyFilter == "suggestion" {
		report.Suggestions = buildSuggestionMetrics(byFamily["suggestion"])
	}
	if familyFilter == "" || familyFilter == "voice" {
		report.Voice = buildVoiceMetrics(byFamily["voice"])
	}
	if familyFilter == "" || familyFilter == "app" {
		report.App = buildAppMetrics(byFamily["app"])
	}
	if familyFilter == "" || familyFilter == "matrix" {
		report.Matrix = buildMatrixMetrics(byFamily["matrix"])
	}
	return report
}

func defaultReadLimits() ReadLimits {
	return ReadLimits{
		RetentionDays:     int(DefaultRetention / (24 * time.Hour)),
		MaxRowsPerSource:  DefaultMaxLines,
		MaxBytesPerSource: DefaultMaxReadBytes,
	}
}

type DiagnosticLimit struct {
	Code   string `json:"code"`
	Count  int64  `json:"count,omitempty"`
	Detail string `json:"detail"`
}

type DiagnosticBundle struct {
	SchemaVersion int               `json:"schema_version"`
	Kind          string            `json:"kind"`
	GeneratedAt   time.Time         `json:"generated_at"`
	Privacy       string            `json:"privacy"`
	IdentityKind  string            `json:"identity_kind"`
	Report        Report            `json:"report"`
	Events        []Event           `json:"events"`
	Limits        []DiagnosticLimit `json:"limits"`
	OmittedEvents int               `json:"omitted_events"`
}

// BuildDiagnosticBundle exports only validated fixed-field rows. Stable local
// identifiers are keyed per bundle, so joins survive inside the diagnostic
// without disclosing project/Profile/session names to its recipient.
func BuildDiagnosticBundle(paths []string, now time.Time, familyFilter string, maxEvents int) (DiagnosticBundle, error) {
	if maxEvents <= 0 || maxEvents > DefaultMaxLines {
		return DiagnosticBundle{}, fmt.Errorf("max events must be between 1 and %d", DefaultMaxLines)
	}
	corpus := Load(paths, DefaultReadOptions(now))
	filtered := make([]Event, 0, len(corpus.Events))
	for _, event := range corpus.Events {
		if familyFilter == "" || event.Family == familyFilter {
			filtered = append(filtered, event)
		}
	}
	omitted := 0
	if len(filtered) > maxEvents {
		omitted = len(filtered) - maxEvents
		filtered = filtered[len(filtered)-maxEvents:]
	}
	var salt [32]byte
	if _, err := rand.Read(salt[:]); err != nil {
		return DiagnosticBundle{}, fmt.Errorf("create export identity salt: %w", err)
	}
	redacted := make([]Event, 0, len(filtered))
	for _, event := range filtered {
		redacted = append(redacted, redactForExport(event, salt[:]))
	}
	redactedCorpus := corpus
	redactedCorpus.Events = redacted
	report := BuildReportFromCorpus(redactedCorpus, now, familyFilter)
	report.UniqueEvents = len(redacted)
	bundle := DiagnosticBundle{
		SchemaVersion: SchemaVersion, Kind: "commandem.interaction-diagnostic", GeneratedAt: now.UTC(),
		Privacy:      "content-free fields only; stable identities pseudonymized per export; incognito excluded",
		IdentityKind: "hmac-sha256-export-v1", Report: report, Events: redacted,
		OmittedEvents: omitted,
		Limits: []DiagnosticLimit{
			{Code: "retention", Count: int64(corpus.Expired), Detail: fmt.Sprintf("events older than %d days are excluded", int(DefaultRetention/(24*time.Hour)))},
			{Code: "source_volume", Count: int64(corpus.TruncatedRows), Detail: fmt.Sprintf("each source is limited to its newest %d events and %d bytes", DefaultMaxLines, DefaultMaxReadBytes)},
			{Code: "source_bytes", Count: corpus.TruncatedBytes, Detail: "older source bytes omitted before JSONL parsing"},
			{Code: "corruption", Count: int64(corpus.Invalid), Detail: "corrupt, torn, or schema-invalid rows excluded"},
			{Code: "duplicates", Count: int64(corpus.Duplicates), Detail: "duplicate event/stage/attempt rows excluded across producers"},
			{Code: "export_volume", Count: int64(omitted), Detail: fmt.Sprintf("export contains the newest %d matching events", maxEvents)},
		},
	}
	return bundle, nil
}

func redactForExport(event Event, salt []byte) Event {
	hash := func(kind, value string) string {
		if value == "" {
			return ""
		}
		mac := hmac.New(sha256.New, salt)
		_, _ = mac.Write([]byte(kind + "\x00" + value))
		return "xid-" + hex.EncodeToString(mac.Sum(nil)[:12])
	}
	safe := func(value string) string {
		if value == "" {
			return ""
		}
		if _, masks := secrets.Redact(value); masks > 0 {
			return "redacted"
		}
		return value
	}
	event.ID = hash("event", event.ID)
	event.ParentID = hash("event", event.ParentID)
	event.RunID = hash("run", event.RunID)
	event.ProjectID = hash("project", event.ProjectID)
	event.SessionID = hash("session", event.SessionID)
	event.TurnID = hash("turn", event.TurnID)
	event.TransitionID = hash("transition", event.TransitionID)
	event.ApprovalID = hash("approval", event.ApprovalID)
	event.DeviceID = hash("device", event.DeviceID)
	event.NotificationID = hash("notification", event.NotificationID)
	event.MissionRef = hash("mission", event.MissionRef)
	event.SuggestionID = hash("suggestion", event.SuggestionID)
	event.ImpressionID = hash("impression", event.ImpressionID)
	event.EvidenceID = hash("evidence", event.EvidenceID)
	event.NoteID = hash("note", event.NoteID)
	event.AccountID = hash("account", event.AccountID)
	if event.AccountID != "" {
		event.AccountIDKind = "hmac-sha256-export-v1"
	}
	event.Stage = safe(event.Stage)
	event.Outcome = safe(event.Outcome)
	event.FailureClass = safe(event.FailureClass)
	event.Reason = safe(event.Reason)
	event.Provider = safe(event.Provider)
	event.Model = safe(event.Model)
	event.RequestedModel = safe(event.RequestedModel)
	event.RequestedEffort = safe(event.RequestedEffort)
	event.Surface = safe(event.Surface)
	event.Source = safe(event.Source)
	event.Scope = safe(event.Scope)
	event.ActionClass = safe(event.ActionClass)
	event.PrivacyMode = safe(event.PrivacyMode)
	event.Interruption = safe(event.Interruption)
	event.SuggestionKind = safe(event.SuggestionKind)
	event.GenerationPath = safe(event.GenerationPath)
	event.CacheState = safe(event.CacheState)
	event.Scorer = safe(event.Scorer)
	event.ScorerVersion = safe(event.ScorerVersion)
	event.EditBucket = safe(event.EditBucket)
	event.Rating = safe(event.Rating)
	event.AppVersion = safe(event.AppVersion)
	event.AppBuild = safe(event.AppBuild)
	event.AppRevision = safe(event.AppRevision)
	event.Producer = safe(event.Producer)
	event.SizeBucket = safe(event.SizeBucket)
	event.OutputBucket = safe(event.OutputBucket)
	return event
}

func buildApprovalMetrics(events []Event) *ApprovalMetrics {
	if len(events) == 0 {
		return nil
	}
	metrics := &ApprovalMetrics{DecisionSources: map[string]int{}, GrantReuseByScope: map[string]int{}}
	requested, presented, decided := map[string]bool{}, map[string]bool{}, map[string]bool{}
	fullAutonomyAllowed := map[string]bool{}
	actionRequests := map[string]int{}
	var latencies []int64
	for _, event := range events {
		id := event.ApprovalID
		if id == "" {
			id = event.ID
		}
		// Count the exact recorded category independently of the generic
		// decision reducer, which retains its existing first-terminal rule.
		if event.Family == "approval" && event.Stage == "resolved" &&
			event.Outcome == "allow" && event.Source == "policy" &&
			event.Surface == "full_autonomy" && !fullAutonomyAllowed[id] {
			fullAutonomyAllowed[id] = true
			metrics.FullAutonomyAutoApproved++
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
