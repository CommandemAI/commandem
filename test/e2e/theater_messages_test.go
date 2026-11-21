package e2e

import (
	"encoding/json"
	"strings"
	"testing"
)

// This file covers theater-synergy #3 ("messages to a whole theater",
// theater-synergies-20261029/DESIGN.md section 3): a --theater selector
// threaded through the shared selectExecProjectsList seam (exec, announce,
// orchestrate's cross-project mode, recipe run's fleet-broadcast mode), plus
// tell's own new per-project-post fan-out. writeWorkspaceTheaterRepo (from
// workspace_theater_test.go, same package) is reused so every synergy lane
// registers real projects with a real commandem.toml [[campaign]] the same
// way.

// TestExecTheaterDryRunTargets: `exec --theater <name>` resolves exactly the
// theater's members and never runs the command in an out-of-theater project.
func TestExecTheaterDryRunTargets(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	writeWorkspaceTheaterRepo(t, c, "exec-th-ios", "clients")
	writeWorkspaceTheaterRepo(t, c, "exec-th-android", "clients")
	writeWorkspaceTheaterRepo(t, c, "exec-th-internal", "internal-only")

	out, stderr, code := c.run("exec", "--theater", "clients", "--dry-run", "echo hi")
	if code != 0 {
		t.Fatalf("exec --theater dry-run exit %d: %s %s", code, out, stderr)
	}
	if !strings.Contains(out, "exec-th-ios") || !strings.Contains(out, "exec-th-android") {
		t.Fatalf("dry-run should list both theater members:\n%s", out)
	}
	if strings.Contains(out, "exec-th-internal") {
		t.Fatalf("dry-run should exclude the out-of-theater project:\n%s", out)
	}
}

// TestExecTheaterComposesWithTag: --theater intersects with --tag (the
// design doc's explicit "compose, don't exclude" recommendation), so a
// theater member lacking the tag is excluded alongside an out-of-theater
// project carrying the tag.
func TestExecTheaterComposesWithTag(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	writeWorkspaceTheaterRepo(t, c, "exec-th-compose-a", "clients")
	writeWorkspaceTheaterRepo(t, c, "exec-th-compose-b", "clients")
	writeWorkspaceTheaterRepo(t, c, "exec-th-compose-other", "internal-only")

	if _, _, code := c.run("tag", "add", "exec-th-compose-a", "flaky"); code != 0 {
		t.Fatalf("tag add exec-th-compose-a flaky: exit %d", code)
	}
	if _, _, code := c.run("tag", "add", "exec-th-compose-other", "flaky"); code != 0 {
		t.Fatalf("tag add exec-th-compose-other flaky: exit %d", code)
	}

	out, stderr, code := c.run("exec", "--theater", "clients", "--tag", "flaky", "--dry-run", "echo hi")
	if code != 0 {
		t.Fatalf("exec --theater+--tag dry-run exit %d: %s %s", code, out, stderr)
	}
	if !strings.Contains(out, "exec-th-compose-a") {
		t.Fatalf("intersection should keep the theater member that also carries the tag:\n%s", out)
	}
	if strings.Contains(out, "exec-th-compose-b") {
		t.Fatalf("intersection should drop a theater member lacking the tag:\n%s", out)
	}
	if strings.Contains(out, "exec-th-compose-other") {
		t.Fatalf("intersection should drop a tagged project outside the theater:\n%s", out)
	}
}

const unknownTheater = "unknown-fixture"

// TestExecTheaterUnknownRefused: an unknown theater is refused up front,
// naming the theaters that actually exist -- a typo must not silently
// broadcast to zero (or worse, every) project.
func TestExecTheaterUnknownRefused(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	writeWorkspaceTheaterRepo(t, c, "exec-th-known", "clients")

	_, stderr, code := c.run("exec", "--theater", unknownTheater, "--dry-run", "echo hi")
	if code == 0 {
		t.Fatalf("exec --theater with an unknown theater should be refused")
	}
	if !strings.Contains(stderr, unknownTheater) || !strings.Contains(stderr, "clients") {
		t.Fatalf("error should name the bad value and the real theater, got %q", stderr)
	}
}

// TestAnnounceTheaterDryRunTargets: `announce --theater <name>` stages
// nothing in dry-run and lists exactly the theater's members.
func TestAnnounceTheaterDryRunTargets(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	writeWorkspaceTheaterRepo(t, c, "ann-th-ios", "clients")
	writeWorkspaceTheaterRepo(t, c, "ann-th-android", "clients")
	writeWorkspaceTheaterRepo(t, c, "ann-th-internal", "internal-only")

	out, stderr, code := c.run("announce", "--theater", "clients", "--dry-run", "pausing pushes")
	if code != 0 {
		t.Fatalf("announce --theater dry-run exit %d: %s %s", code, out, stderr)
	}
	if !strings.Contains(out, "ann-th-ios") || !strings.Contains(out, "ann-th-android") {
		t.Fatalf("dry-run should list both theater members:\n%s", out)
	}
	if strings.Contains(out, "ann-th-internal") {
		t.Fatalf("dry-run should exclude the out-of-theater project:\n%s", out)
	}
}

// TestAnnounceTheaterUnknownRefused mirrors exec's refusal for announce.
func TestAnnounceTheaterUnknownRefused(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	writeWorkspaceTheaterRepo(t, c, "ann-th-known", "clients")

	_, stderr, code := c.run("announce", "--theater", unknownTheater, "--dry-run", "hi")
	if code == 0 {
		t.Fatalf("announce --theater with an unknown theater should be refused")
	}
	if !strings.Contains(stderr, unknownTheater) || !strings.Contains(stderr, "clients") {
		t.Fatalf("error should name the bad value and the real theater, got %q", stderr)
	}
}

// TestOrchestrateTheaterDryRunTargets: `orchestrate --goal ... --theater
// <name>` is a valid standalone cross-project selector (the "--goal needs a
// target" guard must accept --theater alone) and its dry-run plan names
// exactly the theater's members.
func TestOrchestrateTheaterDryRunTargets(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	writeWorkspaceTheaterRepo(t, c, "orch-th-ios", "clients")
	writeWorkspaceTheaterRepo(t, c, "orch-th-android", "clients")
	writeWorkspaceTheaterRepo(t, c, "orch-th-internal", "internal-only")

	out, stderr, code := c.run("orchestrate", "--goal", "do a thing", "--theater", "clients", "--force")
	if code != 0 {
		t.Fatalf("orchestrate --theater dry-run exit %d: %s %s", code, out, stderr)
	}
	if !strings.Contains(out, "orch-th-ios") || !strings.Contains(out, "orch-th-android") {
		t.Fatalf("dry-run plan should list both theater members:\n%s", out)
	}
	if strings.Contains(out, "orch-th-internal") {
		t.Fatalf("dry-run plan should exclude the out-of-theater project:\n%s", out)
	}
	if !strings.Contains(out, "theater: clients") {
		t.Fatalf("dry-run plan should disclose the theater it resolved:\n%s", out)
	}
	if !strings.Contains(out, "dry run") {
		t.Fatalf("orchestrate without --execute must stay a dry run:\n%s", out)
	}
}

// TestOrchestrateTheaterJSONDryRun pins the additive "theater" JSON field.
func TestOrchestrateTheaterJSONDryRun(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	writeWorkspaceTheaterRepo(t, c, "orch-th-json", "clients")

	out, stderr, code := c.run("orchestrate", "--goal", "do a thing", "--theater", "clients", "--force", "--json")
	if code != 0 {
		t.Fatalf("orchestrate --theater --json exit %d: %s %s", code, out, stderr)
	}
	var plan struct {
		Theater  string   `json:"theater"`
		Projects []string `json:"projects"`
		DryRun   bool     `json:"dry_run"`
	}
	if err := json.Unmarshal([]byte(out), &plan); err != nil {
		t.Fatalf("decode plan: %v\n%s", err, out)
	}
	if plan.Theater != "clients" || !plan.DryRun || len(plan.Projects) != 1 || plan.Projects[0] != "orch-th-json" {
		t.Fatalf("unexpected plan: %+v", plan)
	}
}

// TestOrchestrateTheaterUnknownRefused mirrors exec's refusal for
// orchestrate's cross-project mode.
func TestOrchestrateTheaterUnknownRefused(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	writeWorkspaceTheaterRepo(t, c, "orch-th-known", "clients")

	_, stderr, code := c.run("orchestrate", "--goal", "x", "--theater", unknownTheater)
	if code == 0 {
		t.Fatalf("orchestrate --theater with an unknown theater should be refused")
	}
	if !strings.Contains(stderr, unknownTheater) || !strings.Contains(stderr, "clients") {
		t.Fatalf("error should name the bad value and the real theater, got %q", stderr)
	}
}

// TestRecipeRunTheaterDryRunTargets: `recipe run <name> --theater <name>`
// renders + plans per project, through the same guarded fan-out as
// `--all`/`--group`/`--tag` (mirrors the existing `recipe run review-diff
// --all --force` e2e coverage in e2e_test.go).
func TestRecipeRunTheaterDryRunTargets(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	writeWorkspaceTheaterRepo(t, c, "recipe-th-ios", "clients")
	writeWorkspaceTheaterRepo(t, c, "recipe-th-android", "clients")
	writeWorkspaceTheaterRepo(t, c, "recipe-th-internal", "internal-only")

	out, stderr, code := c.run("recipe", "run", "review-diff", "--theater", "clients", "--force")
	if code != 0 {
		t.Fatalf("recipe run --theater (dry-run) exit %d:\n%s%s", code, out, stderr)
	}
	if !strings.Contains(out, "recipe: review-diff") {
		t.Fatalf("recipe broadcast dry-run should name the recipe:\n%s", out)
	}
	if !strings.Contains(out, "recipe-th-ios") || !strings.Contains(out, "recipe-th-android") {
		t.Fatalf("recipe broadcast dry-run should list both theater members:\n%s", out)
	}
	if strings.Contains(out, "recipe-th-internal") {
		t.Fatalf("recipe broadcast dry-run should exclude the out-of-theater project:\n%s", out)
	}
}

// TestRecipeRunTheaterUnknownRefused mirrors exec's refusal for recipe run.
func TestRecipeRunTheaterUnknownRefused(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	writeWorkspaceTheaterRepo(t, c, "recipe-th-known", "clients")

	_, stderr, code := c.run("recipe", "run", "review-diff", "--theater", unknownTheater, "--force")
	if code == 0 {
		t.Fatalf("recipe run --theater with an unknown theater should be refused")
	}
	if !strings.Contains(stderr, unknownTheater) || !strings.Contains(stderr, "clients") {
		t.Fatalf("error should name the bad value and the real theater, got %q", stderr)
	}
}

// TestTellTheaterFansOutIndividualPosts: `tell --theater <name> "<msg>"`
// posts the SAME message as N individual per-project board posts (never a
// new board.Message.To value, never `tell all`), each readable via the
// ordinary `board <project>` read path, and leaves an out-of-theater
// project's board untouched.
func TestTellTheaterFansOutIndividualPosts(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	writeWorkspaceTheaterRepo(t, c, "tell-th-ios", "clients")
	writeWorkspaceTheaterRepo(t, c, "tell-th-android", "clients")
	writeWorkspaceTheaterRepo(t, c, "tell-th-internal", "internal-only")

	out, stderr, code := c.run("tell", "--theater", "clients", "freeze deploys for the release", "--from", "you")
	if code != 0 {
		t.Fatalf("tell --theater exit %d: %s %s", code, out, stderr)
	}
	if !strings.Contains(out, "tell-th-ios") || !strings.Contains(out, "tell-th-android") {
		t.Fatalf("tell --theater output should name both posted-to members:\n%s", out)
	}

	for _, member := range []string{"tell-th-ios", "tell-th-android"} {
		boardOut, _, code := c.run("board", member)
		if code != 0 {
			t.Fatalf("board %s exit %d", member, code)
		}
		if !strings.Contains(boardOut, "freeze deploys for the release") {
			t.Fatalf("board %s should show the theater post:\n%s", member, boardOut)
		}
	}

	internalBoard, _, code := c.run("board", "tell-th-internal")
	if code != 0 {
		t.Fatalf("board tell-th-internal exit %d", code)
	}
	if strings.Contains(internalBoard, "freeze deploys for the release") {
		t.Fatalf("an out-of-theater project's board must not receive the theater post:\n%s", internalBoard)
	}

	// board --json (unscoped, fleet-wide) never used the literal "all"
	// recipient for a theater post -- confirm each delivered message's `to`
	// is a real member name, not board.ToAll.
	allOut, _, code := c.run("board", "--json", "-n", "0")
	if code != 0 {
		t.Fatalf("board --json exit %d", code)
	}
	var env struct {
		Messages []struct {
			To   string `json:"to"`
			Body string `json:"body"`
		} `json:"messages"`
	}
	if err := json.Unmarshal([]byte(allOut), &env); err != nil {
		t.Fatalf("decode board --json: %v\n%s", err, allOut)
	}
	seen := map[string]bool{}
	for _, m := range env.Messages {
		if m.Body == "freeze deploys for the release" {
			seen[m.To] = true
			if m.To == "all" {
				t.Fatalf("a theater post must never use the literal \"all\" recipient")
			}
		}
	}
	if !seen["tell-th-ios"] || !seen["tell-th-android"] {
		t.Fatalf("expected one message each addressed to tell-th-ios and tell-th-android, got %+v", env.Messages)
	}
}

// TestTellTheaterExcludesSender: the sender's own project, if it happens to
// be a theater member, is silently excluded (the same self-post guard the
// single-recipient `tell` path enforces), rather than refusing the whole
// broadcast.
func TestTellTheaterExcludesSender(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	writeWorkspaceTheaterRepo(t, c, "tell-th-self-a", "clients")
	writeWorkspaceTheaterRepo(t, c, "tell-th-self-b", "clients")

	out, stderr, code := c.run("tell", "--theater", "clients", "status update", "--from", "tell-th-self-a")
	if code != 0 {
		t.Fatalf("tell --theater --from member exit %d: %s %s", code, out, stderr)
	}
	// The sender is named only in the disclosed "(skipped ...)" line, never
	// listed among the posted-to bullets.
	if strings.Contains(out, "- tell-th-self-a") {
		t.Fatalf("the sender's own project must be excluded from the posted-to list:\n%s", out)
	}
	if !strings.Contains(out, "skipped tell-th-self-a") {
		t.Fatalf("the exclusion should be disclosed, not silent:\n%s", out)
	}
	if !strings.Contains(out, "- tell-th-self-b") {
		t.Fatalf("the OTHER member should still be posted to:\n%s", out)
	}

	// tell-th-self-a's own thread legitimately shows the message IT sent
	// (From == tell-th-self-a); what must never appear is a post ADDRESSED
	// to tell-th-self-a (the "from → to" render format).
	selfBoard, _, code := c.run("board", "tell-th-self-a")
	if code != 0 {
		t.Fatalf("board tell-th-self-a exit %d", code)
	}
	if strings.Contains(selfBoard, "→ tell-th-self-a") {
		t.Fatalf("sender's own project must not receive its own theater post:\n%s", selfBoard)
	}
	otherBoard, _, code := c.run("board", "tell-th-self-b")
	if code != 0 || !strings.Contains(otherBoard, "status update") {
		t.Fatalf("the other theater member should receive the post:\n%s", otherBoard)
	}
}

// TestTellTheaterUnknownRefused mirrors every other verb's refusal.
func TestTellTheaterUnknownRefused(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	writeWorkspaceTheaterRepo(t, c, "tell-th-known", "clients")

	_, stderr, code := c.run("tell", "--theater", unknownTheater, "hi")
	if code == 0 {
		t.Fatalf("tell --theater with an unknown theater should be refused")
	}
	if !strings.Contains(stderr, unknownTheater) || !strings.Contains(stderr, "clients") {
		t.Fatalf("error should name the bad value and the real theater, got %q", stderr)
	}
}

// TestTellTheaterReplyToIncompatible: --theater is a fan-out, so the
// single-message --reply-to/--acknowledge flags are refused alongside it
// rather than silently applying to only one of several posts.
func TestTellTheaterReplyToIncompatible(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	writeWorkspaceTheaterRepo(t, c, "tell-th-reply", "clients")

	_, stderr, code := c.run("tell", "--theater", "clients", "hi", "--reply-to", "some-id")
	if code != 2 {
		t.Fatalf("tell --theater --reply-to should be a usage error, got exit %d (stderr %s)", code, stderr)
	}
	if !strings.Contains(stderr, "reply-to") {
		t.Fatalf("error should name --reply-to as the incompatible flag: %q", stderr)
	}
}
