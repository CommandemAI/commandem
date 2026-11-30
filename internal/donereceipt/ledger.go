package donereceipt

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/CommandemAI/commandem/internal/buildslot"
	"github.com/CommandemAI/commandem/internal/safegit"
	"github.com/CommandemAI/commandem/internal/store"
	"github.com/CommandemAI/commandem/internal/support"
)

// Row is one checked handoff (done-receipts.jsonl, v 1, additive). It holds
// names and times only: no message text, no command output.
type Row struct {
	V        int       `json:"v"`
	At       time.Time `json:"at"`
	Project  string    `json:"project"`
	Branch   string    `json:"branch"`
	Head     string    `json:"head"`
	Worktree string    `json:"worktree"`
	Missing  []string  `json:"missing,omitempty"`
}

const (
	ledgerCap = 2000
	// OpenFor is how long an unanswered gap stays on the Lookout.
	OpenFor = 24 * time.Hour
	// BaseRef is the trunk a branch is measured from.
	BaseRef = "main"
)

func ledgerPath() string { return filepath.Join(support.Dir(), "done-receipts.jsonl") }

func appendRow(r Row) error {
	r.V = 1
	b, err := json.Marshal(r)
	if err != nil {
		return err
	}
	return store.AppendLineCapped(ledgerPath(), b, 0o644, ledgerCap)
}

// OpenGaps returns, per worktree and branch, the newest row when it still has
// missing coverage and is younger than OpenFor. A later clean handoff for the
// same branch therefore clears the earlier gap.
func OpenGaps(now time.Time) []Row {
	f, err := os.Open(ledgerPath())
	if err != nil {
		return nil
	}
	defer f.Close()
	latest := map[string]Row{}
	var order []string
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 64<<10), 1<<20)
	for sc.Scan() {
		var r Row
		if json.Unmarshal(sc.Bytes(), &r) != nil || r.V < 1 {
			continue
		}
		k := r.Worktree + "\x00" + r.Branch
		if _, seen := latest[k]; !seen {
			order = append(order, k)
		}
		latest[k] = r
	}
	var out []Row
	for _, k := range order {
		r := latest[k]
		if len(r.Missing) > 0 && now.Sub(r.At) < OpenFor {
			out = append(out, r)
		}
	}
	return out
}

// Result is the outcome of checking one handoff.
type Result struct {
	Checked bool // false: not a branch with changes, or git unreadable
	Branch  string
	Head    string
	Missing []string
}

// Note is the disclosure appended to a handoff when coverage is missing.
func (r Result) Note() string {
	if len(r.Missing) == 0 {
		return ""
	}
	return fmt.Sprintf("[receipt check] No passing slot-run test receipt covers: %s (branch %s at %s). Run them with `commandem slot run --label X -- go test <pkg>`, or state what was skipped.",
		strings.Join(r.Missing, ", "), r.Branch, r.Head)
}

// Check looks at the worktree containing dir, records the outcome in the
// ledger, and returns it. Best effort by design: any git or ledger failure
// yields an unchecked result, never an error that could block a handoff.
func Check(ctx context.Context, dir, project string, now time.Time) Result {
	git := func(args ...string) (string, bool) {
		out, err := safegit.Output(ctx, dir, args...)
		return strings.TrimSpace(out), err == nil
	}
	root, ok := git("rev-parse", "--show-toplevel")
	if !ok || root == "" {
		return Result{}
	}
	branch, ok := git("rev-parse", "--abbrev-ref", "HEAD")
	if !ok || branch == "" || branch == "HEAD" || branch == BaseRef {
		return Result{}
	}
	head, _ := git("rev-parse", "--short", "HEAD")
	base, ok := git("merge-base", BaseRef, "HEAD")
	if !ok || base == "" {
		return Result{}
	}
	diff, ok := git("diff", "--name-only", base)
	if !ok || diff == "" {
		return Result{}
	}
	since := time.Time{}
	if s, ok := git("show", "-s", "--format=%ct", base); ok {
		if sec, err := strconv.ParseInt(s, 10, 64); err == nil {
			since = time.Unix(sec, 0)
		}
	}
	missing := Missing(Input{
		Worktree: root, Since: since, Changed: strings.Split(diff, "\n"),
		Records: buildslot.ReadRecords(since),
	})
	_ = appendRow(Row{At: now.UTC(), Project: project, Branch: branch, Head: head, Worktree: root, Missing: missing})
	return Result{Checked: true, Branch: branch, Head: head, Missing: missing}
}
