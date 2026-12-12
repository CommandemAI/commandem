// Package decisions keeps the owner's decisions: one local, append-only JSONL
// file in the support directory (decisions.jsonl, 0600, schema 1). Each row is
// a question the owner answered (an option chip, an owner step, an inbox item,
// an approval card, a correction), the options shown, what was chosen and
// whether the agent's recommendation was overridden.
//
// This package is capture only (the decision learning design note (internal), build step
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
	// MaxFieldRunes caps every short free-text field (project, ids, kind).
	MaxFieldRunes = 200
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
	// Origin is stamped by the writer, never taken from the caller: tty,
	// app_unattested (the macOS app, which cannot prove itself), web:<device>
	// or unverified.
	Origin string `json:"origin"`
}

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

// Suppressed reports why nothing may be recorded ("" when recording is allowed).
// It fails closed: only an empty or "standard" privacy mode records; any other
// value (incognito, strict, or one this build does not know) suppresses. The
// server's own environment can only add suppression, never lift a row's.
func Suppressed(privacy string) string {
	if why := privacyWhy(privacy); why != "" {
		return why
	}
	if why := privacyWhy(os.Getenv("COMMANDEM_PRIVACY_MODE")); why != "" {
		return why
	}
	if os.Getenv("COMMANDEM_CHAT_INCOGNITO") == "1" || os.Getenv("COMMANDEM_INCOGNITO") == "1" {
		return "incognito"
	}
	if os.Getenv("COMMANDEM_PLUGIN") == "1" {
		return "plugin"
	}
	return ""
}

func privacyWhy(v string) string {
	v = strings.ToLower(strings.TrimSpace(v))
	if v == "" || v == "standard" {
		return ""
	}
	if v == "incognito" || v == "strict" {
		return v
	}
	return "unknown_privacy"
}

// agentEnv are the markers of a non-owner context: an unattended run, or any
// variable a chat tab exports to its agent (its shell commands inherit them).
// Mirrors announceOwnerEnv in cmd/commandem.
var agentEnv = []string{
	"COMMANDEM_AGENT_RUN", "POLARIS_AGENT_RUN",
	"COMMANDEM_CHAT_AGENT", "COMMANDEM_CHAT_ADDRESS", "COMMANDEM_CHAT_PROJECT",
	"COMMANDEM_CHAT_PREFERENCE_KEY", "COMMANDEM_CHAT_ROLE",
}

// InAgentContext reports whether this process runs inside an agent run or a
// chat tab's agent: such a process is not the owner and records nothing.
func InAgentContext() bool {
	for _, k := range agentEnv {
		if strings.TrimSpace(os.Getenv(k)) != "" && os.Getenv(k) != "0" {
			return true
		}
	}
	return false
}

type refusedError struct{ msg string }

func (e refusedError) Error() string { return e.msg }

// IsRefused reports whether err is a refusal to record from an agent context.
func IsRefused(err error) bool {
	var r refusedError
	return errors.As(err, &r)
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

var emailRe = regexp.MustCompile(`[A-Za-z0-9._%+-]+@[A-Za-z0-9.-]+\.[A-Za-z]{2,}`)

// scrub redacts the WHOLE text first (a secret the cap would cut in half no
// longer matches a detector), then caps, then drops an incomplete tail token if
// the cap cut anything. Redaction here ignores the display opt-out: the log is
// never written with a secret in it.
func scrub(s string, n int) string {
	s, _ = secrets.Redact(s)
	if home, err := os.UserHomeDir(); err == nil && len(home) > 1 {
		s = strings.ReplaceAll(s, home, "~")
	}
	s = emailRe.ReplaceAllString(s, "[redacted:email]")
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return secrets.ApplyTruncatedPrefix(string(r[:n]))
}

func newID() string {
	var b [4]byte
	_, _ = rand.Read(b[:])
	return "d-" + hex.EncodeToString(b[:])
}

// Origin values the writer stamps.
const (
	OriginTTY        = "tty"
	OriginApp        = "app_unattested"
	OriginWebPrefix  = "web:"
	OriginUnverified = "unverified"
)

func cleanOrigin(o string) string {
	switch {
	case o == OriginTTY || o == OriginApp:
		return o
	case strings.HasPrefix(o, OriginWebPrefix) && len(o) > len(OriginWebPrefix):
		return OriginWebPrefix + scrub(strings.TrimPrefix(o, OriginWebPrefix), 64)
	}
	return OriginUnverified
}

// Record appends d to the support directory's log. origin is the caller's
// verified provenance (see the Origin constants); anything else is stored as
// unverified. wrote is false (and err nil) when privacy suppressed the row; an
// agent context is refused with an error.
func Record(d Decision, origin string) (Decision, bool, error) {
	return RecordTo(Path(), d, origin, time.Now())
}

// RecordTo is Record against an explicit path and clock.
func RecordTo(path string, d Decision, origin string, now time.Time) (Decision, bool, error) {
	if InAgentContext() {
		return d, false, refusedError{"an agent run or chat agent cannot record owner decisions"}
	}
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
	d.Origin = cleanOrigin(origin)
	d.V = Schema
	d.ID = newID()
	d.TS = now.UTC().Format(time.RFC3339)
	d.Question = scrub(d.Question, MaxQuestionRunes)
	d.EditedText = scrub(d.EditedText, MaxEditedRunes)
	d.Project = scrub(d.Project, MaxFieldRunes)
	d.MissionID = scrub(d.MissionID, MaxFieldRunes)
	d.SessionID = scrub(d.SessionID, MaxFieldRunes)
	d.Anchor = scrub(d.Anchor, MaxFieldRunes)
	d.Kind = scrub(d.Kind, MaxFieldRunes)
	d.Confidence = scrub(d.Confidence, MaxFieldRunes)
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
	// The same lock Forget holds, so a rewrite never drops a concurrent append.
	var werr error
	if err := store.WithLock(path, func() error {
		werr = store.AppendLine(path, b, 0o600)
		return nil
	}); err != nil {
		return d, false, err
	}
	if werr != nil {
		return d, false, werr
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

// Forget deletes the selected rows and returns how many it removed. Under one
// lock (the one Record takes) it scans and rewrites. Unreadable lines (corrupt)
// move to <path>.corrupt, only those lines and never a copy of the log, so a
// forgotten row cannot survive there; --all also deletes <path>.corrupt. A file
// holding a row stamped with a newer schema is refused, because a rewrite could
// lose data this build cannot read.
func Forget(path string, spec ForgetSpec) (int, error) {
	if path == "" {
		return 0, errors.New("cannot resolve the support directory")
	}
	if spec.ID == "" && spec.Since.IsZero() && !spec.All {
		return 0, errors.New("name what to forget: --id, --since or --all")
	}
	removed := 0
	err := store.WithLock(path, func() error {
		var keep, bad [][]byte
		newer := false
		if err := scan(path, func(raw []byte) {
			d, ok := parse(raw)
			if ok {
				match := spec.All || (spec.ID != "" && d.ID == spec.ID)
				if !spec.Since.IsZero() {
					if ts, err := time.Parse(time.RFC3339, d.TS); err == nil && !ts.Before(spec.Since) {
						match = true
					}
				}
				if match {
					removed++
				} else {
					keep = append(keep, raw)
				}
				return
			}
			var probe struct {
				V int `json:"schema_version"`
			}
			if json.Unmarshal(raw, &probe) == nil && probe.V > Schema {
				newer = true
				return
			}
			bad = append(bad, raw)
		}); err != nil {
			return err
		}
		if newer {
			removed = 0
			return errors.New("the log holds rows from a newer Commandem; update before forgetting (nothing changed)")
		}
		if removed == 0 && !spec.All {
			if spec.ID != "" {
				return fmt.Errorf("no decision %s", spec.ID)
			}
			return nil
		}
		if len(bad) > 0 && !spec.All {
			if err := store.AppendLine(path+".corrupt", bytes.Join(bad, []byte("\n")), 0o600); err != nil {
				return err
			}
		}
		out := bytes.Join(keep, []byte("\n"))
		if len(keep) > 0 {
			out = append(out, '\n')
		}
		if err := store.WriteAtomic(path, out, 0o600); err != nil {
			return err
		}
		if spec.All {
			if err := os.Remove(path + ".corrupt"); err != nil && !errors.Is(err, os.ErrNotExist) {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return 0, err
	}
	return removed, nil
}
