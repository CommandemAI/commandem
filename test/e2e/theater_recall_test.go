// Theater synergy #4 ("Memory recall by theater",
// orchestration/evidence/theater-synergies-20261029/DESIGN.md section 4):
// `commandem recall --scope theater` / `theater:<name>` restricts
// cross-project memory recall to the set of projects sharing a theater
// (registry.Campaign.Theater) with the caller. This drives the REAL
// compiled binary -- `writeTheaterRecallRepo` mirrors the
// theater_progress_test.go / op_test.go precedent for registering a project
// with a theater-bearing [[campaign]] -- over three registered projects
// (two sharing theater "docs-site", one with no theater at all) and
// confirms the end-to-end `recall --scope theater` behavior: a sibling
// project's lesson surfaces, an out-of-theater project's does not, and a
// project in no theater degrades to fleet (disclosed).
package e2e

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// writeTheaterRecallRepo registers a project (git repo + commandem.toml +
// one `remember`ed lesson) whose manifest body is supplied verbatim.
// Returns the repo path EvalSymlinks-resolved: `commandem add` stores
// whatever path it's given, but a subprocess launched with cmd.Dir set
// (runInDir, no shell, no PWD env var) reports its cwd via the real getwd(2)
// syscall, which resolves any symlink in the path (e.g. macOS's /tmp ->
// /private/tmp or /var -> /private/var) -- unlike an interactive shell,
// which seeds PWD from the literal `cd` argument and lets Go's os.Getwd()
// return that unresolved form instead. Registering the UNRESOLVED path would
// make the subprocess's cwd-based caller-project inference
// (projectForCwdNameIn) silently fail to match, exactly the fixture-
// correctness fix recall_scope_test.go's own theaterFixtureHome/
// recallFixtureHome already apply to HOME for the same reason.
func writeTheaterRecallRepo(t *testing.T, c *cli, name, manifestBody, lesson string) string {
	t.Helper()
	repo := filepath.Join(c.home, "Code", name)
	if err := os.MkdirAll(repo, 0o755); err != nil {
		t.Fatal(err)
	}
	repo, err := filepath.EvalSymlinks(repo)
	if err != nil {
		t.Fatal(err)
	}
	writeF(t, filepath.Join(repo, "commandem.toml"), "name = \""+name+"\"\n\n"+manifestBody)
	writeF(t, filepath.Join(repo, "README.md"), "scratch theater-recall e2e repo\n")
	for _, a := range [][]string{
		{"init", "-q", "-b", "main"}, {"config", "user.email", "t@e.com"}, {"config", "user.name", "t"},
		{"add", "-A"}, {"commit", "-q", "-m", "init"},
	} {
		if out, err := exec.Command("git", append([]string{"-C", repo}, a...)...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", a, err, out)
		}
	}
	if _, stderr, code := c.run("add", repo); code != 0 {
		t.Fatalf("add %s: exit %d: %s", name, code, stderr)
	}
	if _, stderr, code := c.run("remember", name, lesson); code != 0 {
		t.Fatalf("remember for %s: exit %d: %s", name, code, stderr)
	}
	return repo
}

// TestRecallScopeTheaterEndToEnd registers docs-web + docs-api (sharing
// theater "docs-site") and metrics-proxy (no theater), each with one
// lesson, then drives `commandem recall --scope theater --json` from
// INSIDE docs-web's own working directory (cwd-inferred caller, the same
// mechanism `tell` and plain `recall --scope project` already use).
func TestRecallScopeTheaterEndToEnd(t *testing.T) {
	t.Parallel()
	c := newCLI(t)

	docsWeb := writeTheaterRecallRepo(t, c, "theater-recall-docs-web",
		"[[campaign]]\ntitle = \"Site\"\ntheater = \"docs-site\"\n",
		"the docs site build caches rendered pages for 10 minutes behind a cdn")
	writeTheaterRecallRepo(t, c, "theater-recall-docs-api",
		"[[campaign]]\ntitle = \"API\"\ntheater = \"docs-site\"\n",
		"the docs site api serves the same cached pages the cdn edge expects")
	metricsDir := writeTheaterRecallRepo(t, c, "theater-recall-metrics",
		"", // no [[campaign]] at all -- belongs to no theater
		"the metrics proxy batches uploads and retries on failure")

	// From inside docs-web: theater scope should surface docs-api's sibling
	// lesson (same theater) and must never surface metrics' lesson (no
	// theater, so never a theater sibling of anything).
	out, stderr, code := c.runInDir(docsWeb, "recall", "cached pages", "--scope", "theater", "--json")
	if code != 0 {
		t.Fatalf("recall --scope theater from docs-web: exit %d: %s", code, stderr)
	}
	if !strings.Contains(out, "docs site build caches") {
		t.Errorf("recall --scope theater from docs-web should see its OWN lesson:\n%s", out)
	}
	if !strings.Contains(out, "docs site api serves") {
		t.Errorf("recall --scope theater from docs-web should see docs-api's lesson (shared theater docs-site):\n%s", out)
	}
	if strings.Contains(out, "metrics proxy batches") {
		t.Errorf("recall --scope theater from docs-web leaked metrics' lesson (no shared theater):\n%s", out)
	}
	var decoded struct {
		Scope struct {
			Scope    string   `json:"scope"`
			Theaters []string `json:"theaters"`
			Reason   string   `json:"reason"`
		} `json:"scope"`
	}
	if err := json.Unmarshal([]byte(out), &decoded); err != nil {
		t.Fatalf("decode recall --json: %v\n%s", err, out)
	}
	if decoded.Scope.Scope != "theater" {
		t.Errorf("scope.scope = %q, want theater", decoded.Scope.Scope)
	}
	if len(decoded.Scope.Theaters) != 1 || decoded.Scope.Theaters[0] != "docs-site" {
		t.Errorf("scope.theaters = %v, want [docs-site]", decoded.Scope.Theaters)
	}
	if decoded.Scope.Reason == "" {
		t.Error("scope.reason should be non-empty (self-describing output)")
	}

	// An explicit theater:<name> works independently of the caller's own
	// membership -- from metrics (no theater), name "docs-site" directly.
	out, stderr, code = c.runInDir(metricsDir, "recall", "cached pages", "--scope", "theater:docs-site", "--json")
	if code != 0 {
		t.Fatalf("recall --scope theater:docs-site from metrics: exit %d: %s", code, stderr)
	}
	if !strings.Contains(out, "docs site build caches") || !strings.Contains(out, "docs site api serves") {
		t.Errorf("recall --scope theater:docs-site should see both docs-site lessons regardless of caller:\n%s", out)
	}

	// From metrics (no theater of its own), a BARE "theater" degrades to
	// fleet -- disclosed, per the task's explicit requirement -- so it
	// still sees everything, including its own lesson.
	out, stderr, code = c.runInDir(metricsDir, "recall", "metrics proxy", "--scope", "theater", "--json")
	if code != 0 {
		t.Fatalf("recall --scope theater from metrics: exit %d: %s", code, stderr)
	}
	if err := json.Unmarshal([]byte(out), &decoded); err != nil {
		t.Fatalf("decode recall --json: %v\n%s", err, out)
	}
	if decoded.Scope.Scope != "fleet" {
		t.Errorf("scope.scope = %q, want fleet (degraded: metrics belongs to no theater)", decoded.Scope.Scope)
	}
	if !strings.Contains(decoded.Scope.Reason, "no theater") {
		t.Errorf("scope.reason should disclose the degrade: %q", decoded.Scope.Reason)
	}
	if !strings.Contains(out, "metrics proxy batches") {
		t.Errorf("a degraded-to-fleet recall should still see the caller's own lesson:\n%s", out)
	}

	// An explicit, unknown named theater is a loud, actionable error.
	_, stderr, code = c.runInDir(docsWeb, "recall", "cached pages", "--scope", "theater:no-such-theater")
	if code == 0 {
		t.Fatalf("recall --scope theater:no-such-theater should fail, not succeed silently")
	}
	if !strings.Contains(stderr, "no-such-theater") {
		t.Errorf("error should name the unknown theater: %s", stderr)
	}
}
