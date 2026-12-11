// Package decisions keeps the owner's decisions: one local, append-only JSONL
// file in the support directory (decisions.jsonl, 0600, schema 1). Each row is
// a question the owner answered (an option chip, an owner step, an inbox item,
// an approval card, a correction), the options shown, what was chosen and
// whether the agent's recommendation was overridden.
//
// This package is capture only (docs/design-decision-learning.md, build step
// 1 to 3). It never feeds attention or safety policy: internal/rules and
// internal/policy must not import it (TestPolicyPackagesDoNotImportDecisions).
// Shells never write the file; they call `commandem decision record` or the
// authenticated POST /api/decisions, both of which end in Record.
//
// Free text is secret-redacted and capped before the write. Incognito and
// strict chats, and plugins, record nothing.
package decisions

import (
	"bufio"
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"regexp"
	"strings"
	"time"

	"github.com/CommandemAI/commandem/internal/secrets"
	"github.com/CommandemAI/commandem/internal/store"
	"github.com/CommandemAI/commandem/internal/support"
)

const (
	// Schema is the row schema. Fields only ever get added.
	Schema = 1
	// FileName lives in the support directory.
	FileName = "decisions.jsonl"

	MaxQuestionRunes = 2048
	MaxOptionRunes   = 200
	MaxEditedRunes   = 2048
	MaxOptions       = 50
)

// Closed sets; contract/vocab.json decision_sources, decision_shells and
// decision_scopes mirror them (a test compares).
var (
	Sources = []string{"chat_option", "chat_option_multi", "owner_step", "inbox", "approval_card", "correction"}
	Shells  = []string{"macos", "ios", "android", "web", "cli"}
	Scopes  = []string{"once", "project", "all_projects"}
)

// Decision is one row. Recommended is nil when no option was recommended.
type Decision struct {
	V                      int      `json:"schema_version"`
	ID                     string   `json:"id"`
	TS                     string   `json:"ts"`
	Source                 string   `json:"source"`
	Shell                  string   `json:"shell"`
	Project                string   `json:"project,omitempty"`
	MissionID              string   `json:"mission_id,omitempty"`
	SessionID              string   `json:"session_id,omitempty"`
	Anchor                 string   `json:"anchor,omitempty"`
	Question               string   `json:"question,omitempty"`
	Options                []string `json:"options,omitempty"`
	Recommended            *int     `json:"recommended"`
	Chosen                 []int    `json:"chosen"`
	EditedText             string   `json:"edited_text,omitempty"`
	OverrodeRecommendation bool     `json:"overrode_recommendation"`
	Kind                   string   `json:"kind,omitempty"`
	KindVersion            int      `json:"kind_version,omitempty"`
	Scope                  string   `json:"scope,omitempty"`
	Confidence             string   `json:"confidence,omitempty"`
	LatencyMS              int64    `json:"latency_ms,omitempty"`
	// Privacy is the caller's chat privacy mode. It decides whether the row is
	// written at all and is never stored.
	Privacy string `json:"privacy,omitempty"`
}

var emailRe = regexp.MustCompile(`[A-Za-z0-9._%+-]+@[A-Za-z0-9.-]+\.[A-Za-z]{2,}`)

// Path is the log file ("" if the support directory cannot be resolved).
func Path() string { return support.Path(FileName) }

func in(set []string, v string) bool {
	for _, s := range set {
		if s == v {
			return true
		}
	}
	return false
}

// Suppressed reports why nothing may be recorded ("" when recording is allowed):
// an incognito or strict chat, or a plugin run.
func Suppressed(privacy string) string {
	switch strings.ToLower(strings.TrimSpace(privacy)) {
	case "incognito", "strict":
		return strings.ToLower(strings.TrimSpace(privacy))
	}
	switch strings.ToLower(strings.TrimSpace(os.Getenv("COMMANDEM_PRIVACY_MODE"))) {
	case "incognito", "strict":
		return strings.ToLower(strings.TrimSpace(os.Getenv("COMMANDEM_PRIVACY_MODE")))
	}
	if os.Getenv("COMMANDEM_CHAT_INCOGNITO") == "1" || os.Getenv("COMMANDEM_INCOGNITO") == "1" {
		return "incognito"
	}
	if os.Getenv("COMMANDEM_PLUGIN") == "1" {
		return "plugin"
	}
	return ""
}

// IsInvalid reports whether err is a refusal of the row itself (as opposed to
// a failure to write).
func IsInvalid(err error) bool {
	var v invalidError
	return errors.As(err, &v)
}

type invalidError struct{ msg string }

func (e invalidError) Error() string { return e.msg }

func validate(d Decision) error {
	if err := check(d); err != nil {
		return invalidError{err.Error()}
	}
	return nil
}

func check(d Decision) error {
	if !in(Sources, d.Source) {
		return fmt.Errorf("source must be one of %s", strings.Join(Sources, ", "))
	}
	if !in(Shells, d.Shell) {
		return fmt.Errorf("shell must be one of %s", strings.Join(Shells, ", "))
	}
	if d.Scope != "" && !in(Scopes, d.Scope) {
		return fmt.Errorf("scope must be one of %s", strings.Join(Scopes, ", "))
	}
	if len(d.Options) > MaxOptions {
		return fmt.Errorf("at most %d options", MaxOptions)
	}
	if d.Recommended != nil && (*d.Recommended < 0 || *d.Recommended >= len(d.Options)) {
		return errors.New("recommended is outside the options")
	}
	for _, c := range d.Chosen {
		if c < 0 || c >= len(d.Options) {
			return errors.New("chosen is outside the options")
		}
	}
	if len(d.Chosen) == 0 && strings.TrimSpace(d.EditedText) == "" {
		return errors.New("a decision needs a chosen option or edited_text")
	}
	return nil
}

func capRunes(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n])
}

// scrub caps then redacts free text: secrets and emails masked, the home
// directory collapsed to ~.
func scrub(s string, n int) string {
	s = capRunes(s, n)
	s, _ = secrets.Redact(s)
	if home, err := os.UserHomeDir(); err == nil && len(home) > 1 {
		s = strings.ReplaceAll(s, home, "~")
	}
	return emailRe.ReplaceAllString(s, "[redacted:email]")
}

func newID() string {
	var b [4]byte
	_, _ = rand.Read(b[:])
	return "d-" + hex.EncodeToString(b[:])
}

// Record appends d to the support directory's log. wrote is false (and err nil)
// when privacy suppressed the row.
func Record(d Decision) (Decision, bool, error) {
	return RecordTo(Path(), d, time.Now())
}

// RecordTo is Record against an explicit path and clock.
func RecordTo(path string, d Decision, now time.Time) (Decision, bool, error) {
	if path == "" {
		return d, false, errors.New("cannot resolve the support directory")
	}
	if err := validate(d); err != nil {
		return d, false, err
	}
	if Suppressed(d.Privacy) != "" {
		return d, false, nil
	}
	d.Privacy = ""
	d.V = Schema
	d.ID = newID()
	d.TS = now.UTC().Format(time.RFC3339)
	d.Question = scrub(d.Question, MaxQuestionRunes)
	d.EditedText = scrub(d.EditedText, MaxEditedRunes)
	opts := make([]string, len(d.Options))
	for i, o := range d.Options {
		opts[i] = scrub(o, MaxOptionRunes)
	}
	d.Options = opts
	if d.Chosen == nil {
		d.Chosen = []int{}
	}
	d.OverrodeRecommendation = false
	if d.Recommended != nil && len(d.Chosen) > 0 {
		d.OverrodeRecommendation = !containsInt(d.Chosen, *d.Recommended)
	}
	b, err := json.Marshal(d)
	if err != nil {
		return d, false, err
	}
	if err := store.AppendLine(path, b, 0o600); err != nil {
		return d, false, err
	}
	return d, true, nil
}

func containsInt(xs []int, v int) bool {
	for _, x := range xs {
		if x == v {
			return true
		}
	}
	return false
}

// parse classifies one raw line: a readable row of a schema this build knows,
// or not (corrupt, or stamped newer).
func parse(line []byte) (Decision, bool) {
	var d Decision
	if json.Unmarshal(line, &d) != nil || d.ID == "" || d.V < 1 || d.V > Schema {
		return d, false
	}
	return d, true
}

func scan(path string, fn func(raw []byte)) error {
	f, err := os.Open(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)
	for sc.Scan() {
		if line := bytes.TrimSpace(sc.Bytes()); len(line) > 0 {
			fn(append([]byte(nil), line...))
		}
	}
	return sc.Err()
}

// Load returns every readable row and how many lines it skipped (corrupt or
// stamped with a newer schema). A missing file is an empty log.
func Load(path string) ([]Decision, int, error) {
	var out []Decision
	skipped := 0
	err := scan(path, func(raw []byte) {
		if d, ok := parse(raw); ok {
			out = append(out, d)
		} else {
			skipped++
		}
	})
	return out, skipped, err
}

// ForgetSpec selects rows to delete. Exactly one of ID, Since or All is needed.
type ForgetSpec struct {
	ID    string
	Since time.Time
	All   bool
}

// Forget deletes the selected rows and returns how many it removed. Lines it
// cannot read (corrupt or a newer schema) are kept, except under All, which
// empties the file. A file with a corrupt line is first copied to
// <path>.corrupt, so a rewrite never loses the original.
func Forget(path string, spec ForgetSpec) (int, error) {
	if path == "" {
		return 0, errors.New("cannot resolve the support directory")
	}
	if spec.ID == "" && spec.Since.IsZero() && !spec.All {
		return 0, errors.New("name what to forget: --id, --since or --all")
	}
	var keep [][]byte
	removed, corrupt := 0, false
	if err := scan(path, func(raw []byte) {
		d, ok := parse(raw)
		if !ok {
			var probe struct {
				V int `json:"schema_version"`
			}
			if json.Unmarshal(raw, &probe) != nil {
				corrupt = true
			}
			if !spec.All {
				keep = append(keep, raw)
			}
			return
		}
		match := spec.All || (spec.ID != "" && d.ID == spec.ID)
		if !spec.Since.IsZero() {
			if ts, err := time.Parse(time.RFC3339, d.TS); err == nil && !ts.Before(spec.Since) {
				match = true
			}
		}
		if match {
			removed++
			return
		}
		keep = append(keep, raw)
	}); err != nil {
		return 0, err
	}
	if removed == 0 && !spec.All {
		if spec.ID != "" {
			return 0, fmt.Errorf("no decision %s", spec.ID)
		}
		return 0, nil
	}
	if corrupt {
		orig, err := os.ReadFile(path)
		if err != nil {
			return 0, err
		}
		if err := store.WriteAtomic(path+".corrupt", orig, 0o600); err != nil {
			return 0, err
		}
	}
	out := bytes.Join(keep, []byte("\n"))
	if len(keep) > 0 {
		out = append(out, '\n')
	}
	if err := store.WriteAtomic(path, out, 0o600); err != nil {
		return 0, err
	}
	return removed, nil
}
