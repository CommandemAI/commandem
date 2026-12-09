// Package refusals keeps a content-free, append-only count of refusals the
// guardrails issue (git shim, hook-bypass rule, build-slot) and of
// coordinator bounces.
//
// Trigger (Mission m-e1c2f028): these refusals were visible only as chat text,
// so nobody could count how often a rule fires or which one. Mechanism: no
// structured record existed. Change: one JSONL file under the support dir,
// written by every refusal path, read by `commandem refusals`.
//
// Privacy rule (earlier redaction decision): a row carries the executable
// BASENAME and a rule id, never argv, paths, or message text. Logging is
// best-effort: a failure here must never change a refusal's outcome, so
// callers ignore the returned error.
package refusals

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/CommandemAI/commandem/internal/store"
	"github.com/CommandemAI/commandem/internal/support"
)

// SchemaVersion is stamped on every row. State files evolve additively.
const SchemaVersion = 1

// Sources of a refusal row.
const (
	SourceGitShim    = "git_shim"
	SourceHookBypass = "hook_bypass"
	SourceBuildSlot  = "build_slot"
	// SourcePush is a `commandem push` request the verb or its executor refused.
	SourcePush = "push"
	// SourceBounce is a coordinator bounce of a READY branch (announce --kind
	// bounce). Rule is the reason class, Lane the receiving lane.
	SourceBounce = "bounce"
)

// Row is one refusal. Fields are additive-only.
type Row struct {
	SchemaVersion int    `json:"schema_version"`
	TS            string `json:"ts"`
	Source        string `json:"source"`
	Rule          string `json:"rule"`
	Exe           string `json:"exe,omitempty"`
	Project       string `json:"project,omitempty"`
	Lane          string `json:"lane,omitempty"`
	// Branch is set on bounce rows only (a git ref name, never argv).
	Branch string `json:"branch,omitempty"`
}

// Path is the log file. Empty when the support dir cannot be resolved.
func Path() string { return support.Path("refusals.jsonl") }

func validSource(s string) bool {
	return s == SourceGitShim || s == SourceHookBypass || s == SourceBuildSlot || s == SourceBounce || s == SourcePush
}

// token keeps a value to a short identifier alphabet so a stray argument or
// message can never ride into the file.
func token(s string, max int) string {
	var b strings.Builder
	for _, r := range s {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '.', r == '_', r == '-':
			b.WriteRune(r)
		default:
			return b.String()[:min(b.Len(), max)]
		}
	}
	out := b.String()
	if len(out) > max {
		out = out[:max]
	}
	return out
}

// branchToken keeps a git ref name: the identifier alphabet plus "/".
func branchToken(s string) string {
	if len(s) > 120 {
		s = s[:120]
	}
	for _, r := range s {
		if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || strings.ContainsRune("._-/", r)) {
			return ""
		}
	}
	return s
}

// exeBase reduces a command string to its first word's basename.
func exeBase(s string) string {
	f := strings.Fields(s)
	if len(f) == 0 {
		return ""
	}
	return token(filepath.Base(f[0]), 64)
}

// Record appends one row. The returned error is informational only.
func Record(source, rule, exe string) error { return record(source, rule, exe, "", "") }

// RecordBounce appends one bounce row: the branch, the reason class and the
// receiving lane. Best-effort like Record.
func RecordBounce(branch, reasonClass, lane string) error {
	return record(SourceBounce, reasonClass, "", branch, lane)
}

func record(source, rule, exe, branch, lane string) error {
	if !validSource(source) {
		return errors.New("refusals: unknown source")
	}
	p := Path()
	if p == "" {
		return errors.New("refusals: no support dir")
	}
	if lane == "" {
		lane = os.Getenv("COMMANDEM_SQUADRON_MEMBER")
	}
	project := os.Getenv("COMMANDEM_PROJECT")
	if project == "" {
		if wd, err := os.Getwd(); err == nil {
			project = filepath.Base(wd)
		}
	}
	r := Row{
		SchemaVersion: SchemaVersion,
		TS:            time.Now().UTC().Format(time.RFC3339),
		Source:        source,
		Rule:          token(rule, 64),
		Exe:           exeBase(exe),
		Project:       token(project, 64),
		Lane:          token(strings.TrimPrefix(lane, "@"), 64),
		Branch:        branchToken(branch),
	}
	b, err := json.Marshal(r)
	if err != nil {
		return err
	}
	return store.AppendLine(p, b, 0o600)
}

// Read returns the rows at or after since (zero = all). Corrupt lines are
// skipped; rows from a newer schema are kept (fields are additive).
func Read(since time.Time) []Row {
	b, err := os.ReadFile(Path())
	if err != nil {
		return nil
	}
	var out []Row
	for _, line := range strings.Split(string(b), "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		var r Row
		if json.Unmarshal([]byte(line), &r) != nil || r.Source == "" {
			continue
		}
		if !since.IsZero() {
			if t, err := time.Parse(time.RFC3339, r.TS); err != nil || t.Before(since) {
				continue
			}
		}
		out = append(out, r)
	}
	return out
}

// Summary counts rows.
type Summary struct {
	Total    int            `json:"total"`
	BySource map[string]int `json:"by_source"`
	ByRule   map[string]int `json:"by_rule"`
}

// Summarize counts rows by source and by "source/rule".
func Summarize(rows []Row) Summary {
	s := Summary{BySource: map[string]int{}, ByRule: map[string]int{}}
	for _, r := range rows {
		s.Total++
		s.BySource[r.Source]++
		s.ByRule[r.Source+"/"+r.Rule]++
	}
	return s
}

// SortedKeys returns a map's keys in order, for stable output.
func SortedKeys(m map[string]int) []string {
	k := make([]string, 0, len(m))
	for key := range m {
		k = append(k, key)
	}
	sort.Strings(k)
	return k
}
