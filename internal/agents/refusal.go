package agents

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/CommandemAI/commandem/internal/store"
	"github.com/CommandemAI/commandem/internal/support"
)

// Refusal diagnostics.
//
// When claude declines a turn ("...appears to violate our Usage Policy", or a
// result whose stop_reason is "refusal") the message we get back is
// deliberately generic: naming the exact trigger would be a manual for
// rewording around it. That is defensible on their side and useless on ours --
// the user is left with a wall and no way to narrow it.
//
// So we record OUR half. Every byte that reaches claude passes through this
// proxy, which means a refusal can at least name what WE sent: the resume id
// (a retry that reattaches to the same transcript refuses identically), the
// continuation seed we may have prepended (an oversize-continue carry can
// transport flagged content into an otherwise fresh session), the user's own
// turn, and the model/mode. With that on disk the failure is bisectable in two
// or three sends instead of guessed at.
//
// Deliberately local-only and small: a capped directory of JSON files under
// the support dir. Nothing is uploaded, and the record holds the same text the
// user already typed.

// refusalSchemaVersion is the on-disk record version. Additive fields do not
// bump it; a renamed/removed field does.
const refusalSchemaVersion = 1

// maxRefusalRecords caps the retained files. A refusal is rare, but the
// directory must not grow without bound; the newest are the useful ones.
const maxRefusalRecords = 20

// RefusalRecord is one declined turn, as commandem sent it.
type RefusalRecord struct {
	SchemaVersion int    `json:"schema_version"`
	Ts            string `json:"ts"`
	Project       string `json:"project,omitempty"`
	WorkingDir    string `json:"working_dir,omitempty"`

	// Reason is claude's own message when it gave one, else a derived label.
	// StopReason carries the raw wire value when the refusal arrived as a
	// result rather than an error.
	Reason     string `json:"reason"`
	StopReason string `json:"stop_reason,omitempty"`

	// ResumeID is what we asked claude to resume. A non-empty value is the
	// first thing to suspect on a REPEATING refusal: the same transcript is
	// being replayed every attempt.
	ResumeID string `json:"resume_id,omitempty"`
	Session  string `json:"session_id,omitempty"`
	Model    string `json:"model,omitempty"`
	Mode     string `json:"mode,omitempty"`

	// SeedInjected records whether a continuation/compaction seed was
	// prepended to the refused turn, and what it said. This is the other
	// prime suspect, and the one a user cannot see from the transcript --
	// the seed is invisible to the app's rendering by design.
	SeedInjected bool   `json:"seed_injected"`
	SeedChars    int    `json:"seed_chars,omitempty"`
	SeedText     string `json:"seed_text,omitempty"`

	// UserTurn is the message as the user typed it (seed excluded, so the
	// two are separable).
	UserTurn  string `json:"user_turn,omitempty"`
	TurnChars int    `json:"turn_chars,omitempty"`
}

// refusalRecorder remembers what the last outgoing turn actually contained so
// a refusal arriving later can name it. The input classifier writes; the
// output pump reads. Safe for the two goroutines that share it.
type refusalRecorder struct {
	mu sync.Mutex

	// static, set once at construction
	project, workingDir string
	resumeID, model     string
	mode                string

	// per-turn, overwritten each send
	lastTurn string
	lastSeed string

	session string // learned from claude's hello/result
}

func newRefusalRecorder(opts ChatOpts) *refusalRecorder {
	mode := opts.Mode
	if mode == "" {
		mode = "default"
	}
	return &refusalRecorder{
		project:    opts.Project,
		workingDir: opts.WorkingDir,
		resumeID:   opts.ResumeID,
		model:      opts.Model,
		mode:       mode,
	}
}

// recordTurn captures one outgoing turn. seed is the text prepended by the
// re-seed holder ("" when none), kept separate from the user's own text so a
// bisect can tell which half carried the trigger.
func (r *refusalRecorder) recordTurn(turn, seed string) {
	if r == nil {
		return
	}
	r.mu.Lock()
	r.lastTurn = turn
	r.lastSeed = seed
	r.mu.Unlock()
}

// noteSession records the live session id once claude reports it, so the
// record names the session that actually refused (not only the one we asked
// to resume).
func (r *refusalRecorder) noteSession(id string) {
	if r == nil || id == "" {
		return
	}
	r.mu.Lock()
	r.session = id
	r.mu.Unlock()
}

// seedWasInjected reports whether the last recorded turn carried a seed. The
// client uses it to decide whether "retry without the carried summary" is a
// real option or a lie.
func (r *refusalRecorder) seedWasInjected() bool {
	if r == nil {
		return false
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.lastSeed != ""
}

// resumeTarget is the session id this proxy was asked to resume ("" for a
// fresh session). A non-empty value is why a retry reproduces the refusal.
func (r *refusalRecorder) resumeTarget() string {
	if r == nil {
		return ""
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.resumeID
}

// isRefusalEvent reports whether a mapped event represents claude DECLINING
// the turn, as opposed to any other failure. Two shapes reach us: a result
// with stop_reason "refusal", and an error whose text is the generic
// Usage-Policy notice.
func isRefusalEvent(e ChatEvent) bool {
	if e.Event == "result" && e.Flagged {
		return true
	}
	return e.Event == "error" && IsUsagePolicyRefusal(e.Message)
}

// note writes a record for a refused turn and returns the file path. A write
// failure is non-fatal: diagnostics must never break the chat, so it returns
// "" and the caller still surfaces the refusal.
func (r *refusalRecorder) note(reason, stopReason string, now time.Time) string {
	if r == nil {
		return ""
	}
	r.mu.Lock()
	rec := RefusalRecord{
		SchemaVersion: refusalSchemaVersion,
		Ts:            now.UTC().Format(time.RFC3339),
		Project:       r.project,
		WorkingDir:    r.workingDir,
		Reason:        reason,
		StopReason:    stopReason,
		ResumeID:      r.resumeID,
		Session:       r.session,
		Model:         r.model,
		Mode:          r.mode,
		SeedInjected:  r.lastSeed != "",
		SeedChars:     len(r.lastSeed),
		SeedText:      r.lastSeed,
		UserTurn:      r.lastTurn,
		TurnChars:     len(r.lastTurn),
	}
	r.mu.Unlock()

	path, err := writeRefusalRecord(rec, now)
	if err != nil {
		return ""
	}
	return path
}

// RefusalDir is where refusal records are written.
func RefusalDir() string { return filepath.Join(support.Dir(), "refusals") }

func writeRefusalRecord(rec RefusalRecord, now time.Time) (string, error) {
	dir := RefusalDir()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	data, err := json.MarshalIndent(rec, "", "  ")
	if err != nil {
		return "", err
	}
	// Nanosecond suffix so two refusals in the same second don't collide.
	name := fmt.Sprintf("%s-%09d.json", now.UTC().Format("20060102T150405"), now.Nanosecond())
	path := filepath.Join(dir, name)
	// 0600: the record contains the user's own prompt text.
	if err := store.WriteAtomic(path, data, 0o600); err != nil {
		return "", err
	}
	pruneRefusalRecords(dir, maxRefusalRecords)
	return path, nil
}

// pruneRefusalRecords keeps only the newest keep files. Best-effort.
func pruneRefusalRecords(dir string, keep int) {
	ents, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	var names []string
	for _, e := range ents {
		if !e.IsDir() && strings.HasSuffix(e.Name(), ".json") {
			names = append(names, e.Name())
		}
	}
	if len(names) <= keep {
		return
	}
	sort.Strings(names) // timestamp-prefixed, so lexical == chronological
	for _, n := range names[:len(names)-keep] {
		_ = os.Remove(filepath.Join(dir, n))
	}
}

// usagePolicyMarkers are the phrases claude uses when its safety system
// declines a request outright. This is an EXTERNAL contract we do not control
// (the wording can change); a miss only costs us the diagnostic record, never
// correctness -- the error still surfaces to the user either way.
var usagePolicyMarkers = []string{
	"usage policy",
	"unable to respond to this request",
}

// IsUsagePolicyRefusal reports whether an error message is a safety refusal
// rather than an ordinary failure (a bad resume id, a crashed subprocess).
func IsUsagePolicyRefusal(msg string) bool {
	low := strings.ToLower(msg)
	for _, m := range usagePolicyMarkers {
		if strings.Contains(low, m) {
			return true
		}
	}
	return false
}

// LoadRefusalRecord reads one record back (the app's "Show what was sent").
func LoadRefusalRecord(path string) (RefusalRecord, error) {
	var rec RefusalRecord
	data, err := os.ReadFile(path)
	if err != nil {
		return rec, err
	}
	if err := json.Unmarshal(data, &rec); err != nil {
		return rec, fmt.Errorf("parse refusal record: %w", err)
	}
	return rec, nil
}

// RecentRefusals lists the newest records, newest first.
func RecentRefusals(limit int) []RefusalRecord {
	dir := RefusalDir()
	ents, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	var names []string
	for _, e := range ents {
		if !e.IsDir() && strings.HasSuffix(e.Name(), ".json") {
			names = append(names, e.Name())
		}
	}
	sort.Sort(sort.Reverse(sort.StringSlice(names)))
	var out []RefusalRecord
	for _, n := range names {
		if limit > 0 && len(out) >= limit {
			break
		}
		rec, err := LoadRefusalRecord(filepath.Join(dir, n))
		if err != nil {
			continue
		}
		out = append(out, rec)
	}
	return out
}
