package e2e

import (
	"os"
	"os/exec"
	"strings"
	"testing"
)

// `commandem commit <pat> -m MSG` fills the Mission: trailer the commit-msg
// and pre-push hooks require ("Pushes need a Mission: trailer").
func TestCommitFillsMissionTrailer(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	dir := c.gitRepo("trl")
	writeF(t, dir+"/a.txt", "a\n")
	if out, err := exec.Command("git", "-C", dir, "add", "a.txt").CombinedOutput(); err != nil {
		t.Fatalf("git add: %v\n%s", err, out)
	}

	// No resolvable Mission: refuse, quote the rule, print the exact fix.
	_, stderr, code := c.run("commit", "trl", "-m", "fix(trl): add a")
	if code == 0 {
		t.Fatalf("expected refusal with no Mission; stderr=%s", stderr)
	}
	for _, want := range []string{"Pushes need a Mission: trailer", "--mission m-<id>"} {
		if !strings.Contains(stderr, want) {
			t.Errorf("refusal missing %q:\n%s", want, stderr)
		}
	}
	if out, _ := exec.Command("git", "-C", dir, "log", "--format=%s").Output(); strings.Contains(string(out), "add a") {
		t.Fatalf("refused commit still landed:\n%s", out)
	}

	// Explicit --mission: dry-run shows the trailer, then commit writes it.
	stdout, stderr, code := c.run("commit", "trl", "-m", "fix(trl): add a", "--mission", "Trl@m-abc123", "--dry-run")
	if code != 0 || !strings.Contains(stdout, "Mission: m-abc123") {
		t.Fatalf("dry-run code=%d stdout=%q stderr=%q", code, stdout, stderr)
	}
	if _, stderr, code = c.run("commit", "trl", "-m", "fix(trl): add a", "--mission", "m-abc123"); code != 0 {
		t.Fatalf("commit code=%d stderr=%s", code, stderr)
	}
	body, _ := exec.Command("git", "-C", dir, "log", "-1", "--format=%B").Output()
	if !strings.Contains(string(body), "\n\nMission: m-abc123") {
		t.Errorf("trailer missing from commit body:\n%s", body)
	}
}

func stageMissionFile(t *testing.T, dir, id string) {
	t.Helper()
	if err := os.MkdirAll(dir+"/.commandem/roadmap/missions", 0o755); err != nil {
		t.Fatal(err)
	}
	writeF(t, dir+"/.commandem/roadmap/missions/"+id+".toml", "id = \""+id+"\"\n")
	if out, err := exec.Command("git", "-C", dir, "add", ".commandem/roadmap/missions/"+id+".toml").CombinedOutput(); err != nil {
		t.Fatalf("git add: %v\n%s", err, out)
	}
}

func headCount(t *testing.T, dir string) string {
	out, _ := exec.Command("git", "-C", dir, "rev-list", "--all", "--count").CombinedOutput()
	return string(out)
}

// With no --mission, no staged Mission file and no squadron the commit is
// refused with the rule and the fix.
func TestCommitMissionRefusesWithNothingResolvable(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	dir := c.gitRepo("ref")
	writeF(t, dir+"/a.txt", "a\n")
	exec.Command("git", "-C", dir, "add", "a.txt").Run()
	before := headCount(t, dir)
	_, stderr, code := c.runEnv([]string{"COMMANDEM_SQUADRON="}, "commit", "ref", "-m", "x")
	if code != 1 {
		t.Fatalf("exit=%d want 1; stderr=%s", code, stderr)
	}
	for _, want := range []string{"Pushes need a Mission: trailer", "--mission m-"} {
		if !strings.Contains(stderr, want) {
			t.Errorf("stderr missing %q:\n%s", want, stderr)
		}
	}
	if after := headCount(t, dir); after != before {
		t.Fatalf("a commit was created: %s -> %s", before, after)
	}
}

// --mission m-feed01 plus a staged Mission file yields one trailer for each.
func TestCommitMissionTrailerPerStagedMission(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	dir := c.gitRepo("two")
	stageMissionFile(t, dir, "m-abc123")
	_, stderr, code := c.runEnv([]string{"COMMANDEM_SQUADRON="}, "commit", "two", "-m", "x", "--mission", "m-feed01")
	if code != 0 {
		t.Fatalf("exit=%d stderr=%s", code, stderr)
	}
	body, _ := exec.Command("git", "-C", dir, "log", "-1", "--format=%B").Output()
	for _, want := range []string{"Mission: m-feed01", "Mission: m-abc123"} {
		if strings.Count(string(body), want) != 1 {
			t.Errorf("want one %q in:\n%s", want, body)
		}
	}
}

// --dry-run prints the message with its trailers and commits nothing.
func TestCommitMissionDryRunCreatesNoCommit(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	dir := c.gitRepo("dry")
	stageMissionFile(t, dir, "m-abc123")
	before := headCount(t, dir)
	stdout, stderr, code := c.runEnv([]string{"COMMANDEM_SQUADRON="}, "commit", "dry", "-m", "x", "--mission", "m-feed01", "--dry-run")
	if code != 0 {
		t.Fatalf("exit=%d stderr=%s", code, stderr)
	}
	for _, want := range []string{"Mission: m-feed01", "Mission: m-abc123"} {
		if !strings.Contains(stdout, want) {
			t.Errorf("dry-run stdout missing %q:\n%s", want, stdout)
		}
	}
	if after := headCount(t, dir); after != before {
		t.Fatalf("dry-run created a commit: %s -> %s", before, after)
	}
}
