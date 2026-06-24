// Package links runs each project's links_check_command hook (e.g.
// `npm run links:check`) on demand or on a schedule, captures the result,
// and tracks broken-link state over time. The cron + registry + reporting
// live here in polaris; each repo only exposes the hook. Mirrors the
// monitor package's shape: an engine (Run/RunAll) + a resilient state file
// (links.json), feeding the attention bucket + the single notification
// stream.
package links

import (
	"bytes"
	"context"
	"errors"
	"os/exec"
	"sort"
	"strings"
	"time"

	"golang.org/x/sync/errgroup"

	"github.com/example-org/private-repo/internal/strutil"
)

// runTimeout bounds one hook. A real site link-check (crawl + HTTP HEADs)
// can take minutes, so this is generous; it exists only so a wedged hook
// can't pin the routine forever.
const runTimeout = 5 * time.Minute

// outputCap bounds the captured hook output stored/streamed (a broken-link
// list can be long; the full output stays in the project's own CI logs).
const outputCap = 16 * 1024

// Result is one project's link-check outcome. OK (exit 0) vs not is the
// signal that drives attention; Output is the broken-link detail; Error is
// reserved for a spawn/timeout failure (the hook never ran), distinct from
// "ran and found broken links".
type Result struct {
	Project     string        `json:"project"`
	OK          bool          `json:"ok"`
	BrokenCount int           `json:"broken_count"` // best-effort: non-empty output lines when not OK
	Output      string        `json:"output,omitempty"`
	Error       string        `json:"error,omitempty"`
	Duration    time.Duration `json:"duration_ns"`
	CheckedAt   time.Time     `json:"checked_at"`
}

// ProjectLinks pairs a project with its links_check_command hook.
type ProjectLinks struct {
	Name       string
	WorkingDir string
	Command    string
}

// Run executes one project's hook in its working_dir via `/bin/sh -c`
// (so `npm run links:check`, a script path, etc. all work). Contract:
// exit 0 = OK, non-zero = broken links (stdout/stderr is the list). A
// spawn failure or timeout becomes Error (the hook didn't actually run),
// NOT a false "broken links".
func Run(ctx context.Context, pl ProjectLinks) Result {
	r := Result{Project: pl.Name, CheckedAt: time.Now().UTC()}

	runCtx, cancel := context.WithTimeout(ctx, runTimeout)
	defer cancel()
	cmd := exec.CommandContext(runCtx, "/bin/sh", "-c", pl.Command)
	cmd.Dir = pl.WorkingDir
	var out bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &out

	start := time.Now()
	err := cmd.Run()
	r.Duration = time.Since(start)
	r.Output = capString(strings.TrimSpace(out.String()), outputCap)

	if err == nil {
		r.OK = true
		return r
	}
	var ee *exec.ExitError
	if errors.As(err, &ee) {
		// Ran and exited non-zero: broken links found.
		r.BrokenCount = countLines(r.Output)
		return r
	}
	// Couldn't run it (not found, timeout, ...) -- an error, not a finding.
	r.Error = err.Error()
	return r
}

// RunAll runs each project's hook in parallel (cap 4 -- link checks are far
// heavier than an HTTP ping). Results are sorted by project name.
func RunAll(ctx context.Context, projects []ProjectLinks) []Result {
	if len(projects) == 0 {
		return nil
	}
	results := make([]Result, len(projects))
	g, gctx := errgroup.WithContext(ctx)
	g.SetLimit(4)
	for i, pl := range projects {
		i, pl := i, pl
		g.Go(func() error {
			results[i] = Run(gctx, pl)
			return nil
		})
	}
	_ = g.Wait()
	sort.Slice(results, func(a, b int) bool { return results[a].Project < results[b].Project })
	return results
}

func capString(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return strutil.TruncRunes(s, n) + "\n…(truncated)"
}

func countLines(s string) int {
	if strings.TrimSpace(s) == "" {
		return 0
	}
	n := 0
	for _, line := range strings.Split(s, "\n") {
		if strings.TrimSpace(line) != "" {
			n++
		}
	}
	return n
}
