package donereceipt

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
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
	return dropLanded(out)
}

// OpenHandoffs returns, per worktree and branch, the newest handoff younger
// than OpenFor whose work is not yet on the trunk, whether or not its checks
// were complete: the READY heads still waiting to land (ops metrics T14).
func OpenHandoffs(now time.Time) []Row {
	ready, _ := SplitHandoffs(now)
	return ready
}

// OpenHandoffsUnfiltered returns the newest unexpired row per branch before
// any git landed check.
func OpenHandoffsUnfiltered(now time.Time) []Row {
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
		if r := latest[k]; now.Sub(r.At) < OpenFor {
			out = append(out, r)
		}
	}
	return out
}

// SplitHandoffs is OpenHandoffs plus the heads set aside because every commit
// they carry is patch-equivalent to a commit on trunk (cherry-pick or rebase
// landing). Those are superseded: not ancestors of main, but nothing is
// waiting to land. Ancestors and content-landed heads are dropped from both.
func SplitHandoffs(now time.Time) (ready, superseded []Row) {
	return splitLanded(OpenHandoffsUnfiltered(now))
}

// maxLandedChecks bounds the git calls one OpenGaps makes (it runs on Admiral
// polls); gaps past the bound are kept, never silently dropped.
const maxLandedChecks = 12

// dropLanded removes a gap whose work is already on the selected trunk: its head is an
// ancestor, or every commit it carries is patch-equivalent there (cherry-pick
// or rebase landing). Any git failure keeps the gap: fail visible, not silent.
func dropLanded(gaps []Row) []Row {
	var out []Row
	for i, r := range gaps {
		if i < maxLandedChecks {
			if landedOnBase(r) {
				continue
			}
			var gone bool
			if r, gone = reconcileContent(r); gone {
				continue
			}
		}
		out = append(out, r)
	}
	return out
}

// reconcileContent re-measures a carried gap against the current trunk. A
// stored Missing list was computed against the base of its day; when the work
// landed in a different shape (squash, conflict-resolved pick, a later commit
// touching the same hunks) neither ancestry nor patch-equivalence sees it. So
// compare content: files whose blob at the head equals the trunk's are landed.
// No files left means the gap is dropped; otherwise Missing narrows to the
// stored areas that the merge-base diff still contains. When that diff still
// names coverage areas and none of them are on the stored list, the list came
// from an older base (Lookout #127) and the gap is dropped. A diff with no Go,
// Swift, or Python file keeps the row: the check cannot reclassify it. The
// areas of files still differing are not written back: a passing receipt left
// those off the stored list on purpose. Any git failure keeps the row as is.
func reconcileContent(r Row) (Row, bool) {
	if r.Head == "" || r.Worktree == "" {
		return r, false
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	trunk := trunkCommit(ctx, r.Worktree)
	if trunk == "" {
		return r, false
	}
	base, err := safegit.Output(ctx, r.Worktree, "merge-base", trunk, r.Head)
	if err != nil || strings.TrimSpace(base) == "" {
		return r, false
	}
	own, err := safegit.Output(ctx, r.Worktree, "diff", "--name-only", strings.TrimSpace(base), r.Head)
	if err != nil {
		return r, false
	}
	var left []string
	for _, f := range strings.Split(strings.TrimSpace(own), "\n") {
		if f == "" {
			continue
		}
		e := safegit.Command(ctx, r.Worktree, "diff", "--quiet", trunk, r.Head, "--", f).Run()
		if e == nil {
			continue // identical on trunk
		}
		if ee, ok := e.(*exec.ExitError); !ok || ee.ExitCode() != 1 {
			return r, false
		}
		left = append(left, f)
	}
	if len(left) == 0 {
		return r, strings.TrimSpace(own) != ""
	}
	areas := map[string]bool{}
	for _, a := range Missing(Input{Changed: left}) {
		areas[a] = true
	}
	var kept []string
	for _, m := range r.Missing {
		if areas[m] {
			kept = append(kept, m)
		}
	}
	if len(kept) > 0 {
		r.Missing = kept
		return r, false
	}
	if len(areas) == 0 {
		return r, false
	}
	return r, true
}

func landedOnBase(r Row) bool {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	landed, _ := landState(ctx, r)
	return landed
}

// landState reports whether the head's work is on trunk and, when it is, whether
// only by patch-equivalence (superseded) rather than ancestry. Any git
// failure reports neither: fail visible, never silently landed.
func landState(ctx context.Context, r Row) (landed, superseded bool) {
	if r.Head == "" || r.Worktree == "" {
		return false, false
	}
	trunk := trunkCommit(ctx, r.Worktree)
	if trunk == "" {
		return false, false
	}
	err := safegit.Command(ctx, r.Worktree, "merge-base", "--is-ancestor", r.Head, trunk).Run()
	if err == nil {
		return true, false
	}
	if ee, ok := err.(*exec.ExitError); !ok || ee.ExitCode() != 1 {
		return false, false // unreadable: keep the gap
	}
	out, err := safegit.Command(ctx, r.Worktree, "cherry", trunk, r.Head).Output()
	if err != nil {
		return false, false
	}
	if strings.Contains("\n"+string(out), "\n+") {
		return false, false
	}
	return true, true
}

const (
	// maxHandoffChecks and handoffBudget bound the git work one metrics read
	// may do; rows past either stay ready (fail visible).
	maxHandoffChecks = 60
	handoffBudget    = 12 * time.Second
)

func splitLanded(rows []Row) (ready, superseded []Row) {
	ctx, cancel := context.WithTimeout(context.Background(), handoffBudget)
	defer cancel()
	for i, r := range rows {
		if i < maxHandoffChecks && ctx.Err() == nil {
			landed, sup := landState(ctx, r)
			if sup {
				superseded = append(superseded, r)
				continue
			}
			if landed {
				continue
			}
			if _, gone := reconcileContent(r); gone {
				continue
			}
		}
		ready = append(ready, r)
	}
	return ready, superseded
}

// trunkCommit pins the newest comparable trunk using local refs only. When
// the refs diverge, origin/main is the upstream history. A local main that
// contains origin/main may also include work this checkout already landed.
func trunkCommit(ctx context.Context, dir string) string {
	resolve := func(ref string) (string, bool) {
		out, err := safegit.Output(ctx, dir, "rev-parse", "--verify", "--quiet", ref+"^{commit}")
		if err == nil {
			return strings.TrimSpace(out), true
		}
		ee, ok := err.(*exec.ExitError)
		return "", ok && ee.ExitCode() == 1 // ref is absent
	}
	local, ok := resolve("refs/heads/" + BaseRef)
	if !ok {
		return ""
	}
	upstream, ok := resolve("refs/remotes/origin/" + BaseRef)
	if !ok {
		return ""
	}
	if upstream == "" || local == upstream {
		return local
	}
	if local == "" {
		return upstream
	}
	err := safegit.Command(ctx, dir, "merge-base", "--is-ancestor", upstream, local).Run()
	if err == nil {
		return local
	}
	if ee, ok := err.(*exec.ExitError); ok && ee.ExitCode() == 1 {
		return upstream
	}
	return ""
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
	trunk := trunkCommit(ctx, dir)
	if trunk == "" {
		return Result{}
	}
	base, ok := git("merge-base", trunk, "HEAD")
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
