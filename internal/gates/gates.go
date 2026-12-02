// Package gates answers "what is the newest real gate result for this
// project, per source". Trigger (2026-12-01): the Checks tab read only the
// stored `commandem check` report, which can sit 70 days old while the real
// gates (pre-push suite, nightly suite, slot-run tests) run daily. Each source
// is read from where it already records; a source that records nothing
// durable reports nothing, never a guess. Reads are bounded (newest files,
// file tails, a capped run log).
package gates

import (
	"bufio"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/CommandemAI/commandem/internal/buildslot"
	"github.com/CommandemAI/commandem/internal/checks"
)

// Source names (wire vocabulary for the `gates` key; additive).
const (
	SourceCheck   = "check"
	SourceNightly = "nightly"
	SourcePrePush = "pre-push"
	SourceSlotRun = "slot-run"
)

// States.
const (
	StatePassing = "passing"
	StateFailing = "failing"
	StateStale   = "stale"
)

// StaleAfter is the age past which a result is stale and never counts as
// passing (or failing: an old failure is not current news either).
const StaleAfter = 7 * 24 * time.Hour

// Gate is the newest result of one source.
type Gate struct {
	Source    string    `json:"source"`
	StartedAt time.Time `json:"started_at"`
	State     string    `json:"state"`
	// Outcome is what the source itself recorded ("passing"/"failing"),
	// kept when State is "stale" so the age is not mistaken for the result.
	Outcome  string `json:"outcome"`
	Passed   *int   `json:"passed,omitempty"`
	Failed   *int   `json:"failed,omitempty"`
	HowKnown string `json:"how_known"`
}

// Inputs says where each source records. Empty fields skip that source.
type Inputs struct {
	Project string
	// Report is the stored `check` report, nil when none.
	Report *checks.Report
	// NightlyDir holds nightly-suite logs.
	NightlyDir string
	// HookDir is <git common dir>/commandem-hook/tested (pre-push records).
	HookDir string
	// Roots are the project's checkout and worktree dirs (slot-run CWDs).
	Roots []string
	// Slot is the run log, newest last (buildslot.ReadRecords).
	Slot []buildslot.Record
}

// Newest returns the newest gate per source, newest first.
func Newest(in Inputs, now time.Time) []Gate {
	var out []Gate
	if g, ok := fromCheck(in.Report); ok {
		out = append(out, g)
	}
	if g, ok := fromNightly(in.NightlyDir, in.Project); ok {
		out = append(out, g)
	}
	if g, ok := fromPrePush(in.HookDir); ok {
		out = append(out, g)
	}
	if g, ok := fromSlot(in.Slot, in.Roots); ok {
		out = append(out, g)
	}
	for i := range out {
		out[i].Outcome = out[i].State
		if now.Sub(out[i].StartedAt) > StaleAfter {
			out[i].State = StateStale
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].StartedAt.After(out[j].StartedAt) })
	return out
}

func ptr(n int) *int { return &n }

func fromCheck(r *checks.Report) (Gate, bool) {
	if r == nil || r.StartedAt.IsZero() {
		return Gate{}, false
	}
	p, f := 0, 0
	for _, res := range r.Results {
		if res.OK {
			p++
		} else {
			f++
		}
	}
	st := StateFailing
	if r.AllOK() {
		st = StatePassing
	}
	return Gate{Source: SourceCheck, StartedAt: r.StartedAt, State: st, Passed: ptr(p), Failed: ptr(f),
		HowKnown: "stored report of `commandem check` (build, vet, gofmt)"}, true
}

// NightlyMarker is the result line scripts/nightly-suite.sh appends to its log.
const NightlyMarker = "nightly-suite: result="

// fromNightly reads the newest log that carries a result line for project.
// Logs from before the marker existed have no recorded outcome and are
// skipped, not guessed.
func fromNightly(dir, project string) (Gate, bool) {
	for _, f := range newestFiles(dir, 20) {
		tail := readTail(f.path, 8<<10)
		for _, line := range strings.Split(tail, "\n") {
			if !strings.HasPrefix(line, NightlyMarker) {
				continue
			}
			kv := map[string]string{}
			for _, tok := range strings.Fields(strings.TrimPrefix(line, "nightly-suite: ")) {
				if k, v, ok := strings.Cut(tok, "="); ok {
					kv[k] = v
				}
			}
			if kv["project"] != project {
				continue
			}
			at, err := time.Parse(time.RFC3339, kv["at"])
			if err != nil {
				at = f.mod
			}
			st := StateFailing
			if kv["result"] == "pass" {
				st = StatePassing
			}
			return Gate{Source: SourceNightly, StartedAt: at, State: st,
				HowKnown: "nightly full suite log result line (make test, then check)"}, true
		}
	}
	return Gate{}, false
}

// fromPrePush reads tested-tree records. The hook records PASSES only (a
// failed push suite leaves no record), so this source can report passing,
// never failing: how_known says so.
func fromPrePush(dir string) (Gate, bool) {
	if dir == "" {
		return Gate{}, false
	}
	var best time.Time
	for _, f := range newestFiles(dir, 50) {
		if !strings.HasPrefix(filepath.Base(f.path), "go.") {
			continue
		}
		at := f.mod
		for _, line := range strings.Split(readTail(f.path, 2<<10), "\n") {
			if v, ok := strings.CutPrefix(line, "date="); ok {
				if t, err := time.Parse(time.RFC3339, strings.TrimSpace(v)); err == nil {
					at = t
				}
			}
		}
		if at.After(best) {
			best = at
		}
	}
	if best.IsZero() {
		return Gate{}, false
	}
	return Gate{Source: SourcePrePush, StartedAt: best, State: StatePassing,
		HowKnown: "pre-push full Go suite pass record by tree (passes only; failures are not recorded)"}, true
}

func isTestCommand(cmd string) bool {
	for _, m := range []string{"go test", "swift test", "make test", "swiftpm.sh test", "go-test-capped"} {
		if strings.Contains(cmd, m) {
			return true
		}
	}
	return false
}

func under(cwd string, roots []string) bool {
	for _, r := range roots {
		if r != "" && (cwd == r || strings.HasPrefix(cwd, strings.TrimSuffix(r, "/")+"/")) {
			return true
		}
	}
	return false
}

func fromSlot(recs []buildslot.Record, roots []string) (Gate, bool) {
	var best *buildslot.Record
	for i := range recs {
		r := &recs[i]
		if r.FinishedAt.IsZero() || !isTestCommand(r.Command) || !under(r.CWD, roots) {
			continue
		}
		if best == nil || r.StartedAt.After(best.StartedAt) {
			best = r
		}
	}
	if best == nil {
		return Gate{}, false
	}
	st := StateFailing
	if best.ExitCode == 0 {
		st = StatePassing
	}
	return Gate{Source: SourceSlotRun, StartedAt: best.StartedAt, State: st,
		HowKnown: "slot run receipt, label " + best.Label + ", exit " + itoa(best.ExitCode)}, true
}

func itoa(n int) string {
	b, _ := json.Marshal(n)
	return string(b)
}

type fileInfo struct {
	path string
	mod  time.Time
}

// newestFiles lists up to n regular files in dir, newest first.
func newestFiles(dir string, n int) []fileInfo {
	if dir == "" {
		return nil
	}
	ents, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	var fs []fileInfo
	for _, e := range ents {
		info, err := e.Info()
		if err != nil || !info.Mode().IsRegular() {
			continue
		}
		fs = append(fs, fileInfo{filepath.Join(dir, e.Name()), info.ModTime()})
	}
	sort.Slice(fs, func(i, j int) bool { return fs[i].mod.After(fs[j].mod) })
	if len(fs) > n {
		fs = fs[:n]
	}
	return fs
}

// readTail returns at most max trailing bytes of a file.
func readTail(path string, max int64) string {
	f, err := os.Open(path)
	if err != nil {
		return ""
	}
	defer f.Close()
	if st, err := f.Stat(); err == nil && st.Size() > max {
		_, _ = f.Seek(-max, io.SeekEnd)
	}
	b, _ := io.ReadAll(bufio.NewReader(io.LimitReader(f, max)))
	return string(b)
}
