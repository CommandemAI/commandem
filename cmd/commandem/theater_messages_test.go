package main

// Unit coverage for theater-synergy #3 ("messages to a whole theater",
// theater-synergies-20261029/DESIGN.md section 3): the theater parameter
// threaded through selectExecProjectsList (exec/announce/orchestrate/
// recipe's shared selector) and tell's new per-project fan-out. The e2e
// counterpart (test/e2e/theater_messages_test.go) drives the real binary
// end to end per verb; these tests isolate the selector/refusal logic
// directly, the way op_test.go/orchestrate_test.go already do for their own
// units.

import (
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/registry"
)

// theaterCmdWriteProject registers name with a real commandem.toml
// declaring one [[campaign]] whose theater is theater (empty = no
// campaign at all), mirroring internal/registry/theater_test.go's
// theaterWriteProject and op_test.go's opWriteProject so this package's
// theater-aware selectors exercise the real registry.LoadManifest path,
// not a mock.
func theaterCmdWriteProject(t *testing.T, name, theater string, tags []string) string {
	t.Helper()
	dir := t.TempDir()
	var b strings.Builder
	b.WriteString("name = \"" + name + "\"\nworking_dir = \"" + dir + "\"\n")
	if theater != "" {
		b.WriteString("\n[[campaign]]\ntitle = \"Campaign\"\ntheater = \"" + theater + "\"\n")
	}
	if err := os.WriteFile(filepath.Join(dir, registry.ManifestName), []byte(b.String()), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := registry.Register(registry.ProjectConfig{Name: name, WorkingDir: dir, Tags: tags}); err != nil {
		t.Fatal(err)
	}
	return dir
}

func projectNamesOf(cs []registry.ProjectConfig) []string {
	out := make([]string, len(cs))
	for i, c := range cs {
		out[i] = c.Name
	}
	sort.Strings(out)
	return out
}

func sliceEqual(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

const unknownTheater = "unknown-fixture"

// TestTheaterProjectSetResolvesAndRefuses pins theaterProjectSet's three
// contracts: empty theater is "no filter" (nil, nil); a known theater
// resolves its real members; an unknown theater is refused, naming the
// theaters that DO exist -- the same shape op plan --theater established.
func TestTheaterProjectSetResolvesAndRefuses(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)

	theaterCmdWriteProject(t, "tps-ios", "clients", nil)
	theaterCmdWriteProject(t, "tps-android", "clients", nil)
	theaterCmdWriteProject(t, "tps-internal", "internal-only", nil)

	if set, err := theaterProjectSet(""); err != nil || set != nil {
		t.Fatalf("theaterProjectSet(\"\") = %v, %v; want (nil, nil)", set, err)
	}

	set, err := theaterProjectSet("clients")
	if err != nil {
		t.Fatalf("theaterProjectSet(clients): %v", err)
	}
	if !set["tps-ios"] || !set["tps-android"] || set["tps-internal"] || len(set) != 2 {
		t.Fatalf("theaterProjectSet(clients) = %v, want exactly {tps-ios, tps-android}", set)
	}

	// Case/whitespace-insensitive, matching registry.ProjectsInTheater.
	if set, err := theaterProjectSet("  CLIENTS "); err != nil || len(set) != 2 {
		t.Fatalf("theaterProjectSet is not case/whitespace tolerant: %v, %v", set, err)
	}

	_, err = theaterProjectSet(unknownTheater)
	if err == nil {
		t.Fatal("theaterProjectSet should refuse an unknown theater")
	}
	if !strings.Contains(err.Error(), unknownTheater) || !strings.Contains(err.Error(), "clients") {
		t.Fatalf("error should name the bad value and a real theater, got %q", err)
	}
}

// TestTheaterProjectSetUnknownNoTheatersAtAll pins the distinct message for
// "no theater has ever been declared" vs "this one doesn't match".
func TestTheaterProjectSetUnknownNoTheatersAtAll(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	theaterCmdWriteProject(t, "tps-none", "", nil) // no campaign at all

	_, err := theaterProjectSet("anything")
	if err == nil {
		t.Fatal("want a refusal when no theater has ever been declared")
	}
	if !strings.Contains(err.Error(), "anything") || !strings.Contains(err.Error(), "no project's commandem.toml") {
		t.Fatalf("unexpected message: %q", err)
	}
}

// TestSelectExecProjectsListBareTheater: a standalone --theater selector
// (no --all/--tag/--group/explicit) resolves exactly the theater's members.
func TestSelectExecProjectsListBareTheater(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	theaterCmdWriteProject(t, "bare-ios", "clients", nil)
	theaterCmdWriteProject(t, "bare-android", "clients", nil)
	theaterCmdWriteProject(t, "bare-internal", "internal-only", nil)

	got, err := selectExecProjectsList(false, "", "", "clients", "", nil)
	if err != nil {
		t.Fatalf("selectExecProjectsList: %v", err)
	}
	if !sliceEqual(projectNamesOf(got), []string{"bare-android", "bare-ios"}) {
		t.Fatalf("got %v, want [bare-android bare-ios]", projectNamesOf(got))
	}
}

// TestSelectExecProjectsListTheaterComposesWithTag proves the design doc's
// explicit "intersect, don't exclude" recommendation: --theater + --tag
// together is an AND, not a refusal and not an OR.
func TestSelectExecProjectsListTheaterComposesWithTag(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	theaterCmdWriteProject(t, "compose-a", "clients", []string{"flaky"})
	theaterCmdWriteProject(t, "compose-b", "clients", nil)
	theaterCmdWriteProject(t, "compose-other", "internal-only", []string{"flaky"})

	got, err := selectExecProjectsList(false, "flaky", "", "clients", "", nil)
	if err != nil {
		t.Fatalf("selectExecProjectsList: %v", err)
	}
	if !sliceEqual(projectNamesOf(got), []string{"compose-a"}) {
		t.Fatalf("got %v, want exactly [compose-a] (theater AND tag)", projectNamesOf(got))
	}
}

// TestSelectExecProjectsListTheaterComposesWithAll: --theater + --all is
// equivalent to the bare-theater branch (every project in the theater,
// still subject to the active-workspace intersection every branch gets).
func TestSelectExecProjectsListTheaterComposesWithAll(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	theaterCmdWriteProject(t, "all-ios", "clients", nil)
	theaterCmdWriteProject(t, "all-internal", "internal-only", nil)

	got, err := selectExecProjectsList(true, "", "", "clients", "", nil)
	if err != nil {
		t.Fatalf("selectExecProjectsList: %v", err)
	}
	if !sliceEqual(projectNamesOf(got), []string{"all-ios"}) {
		t.Fatalf("got %v, want exactly [all-ios]", projectNamesOf(got))
	}
}

// TestSelectExecProjectsListTheaterComposesWithExplicit: --theater narrows
// an explicit --projects list to its theater-member subset.
func TestSelectExecProjectsListTheaterComposesWithExplicit(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	theaterCmdWriteProject(t, "expl-a", "clients", nil)
	theaterCmdWriteProject(t, "expl-b", "internal-only", nil)

	got, err := selectExecProjectsList(false, "", "", "clients", "", []string{"expl-a", "expl-b"})
	if err != nil {
		t.Fatalf("selectExecProjectsList: %v", err)
	}
	if !sliceEqual(projectNamesOf(got), []string{"expl-a"}) {
		t.Fatalf("got %v, want exactly [expl-a]", projectNamesOf(got))
	}
}

// TestSelectExecProjectsListUnknownTheaterPropagates: an unknown theater is
// refused through the shared selector regardless of which other selector
// accompanies it.
func TestSelectExecProjectsListUnknownTheaterPropagates(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	theaterCmdWriteProject(t, "unk-known", "clients", nil)

	if _, err := selectExecProjectsList(true, "", "", unknownTheater, "", nil); err == nil {
		t.Fatal("want a refusal for an unknown theater even with --all set")
	}
}

// TestOrchestrateAcrossTheaterAloneIsAValidTarget: the "--goal needs a
// target" usage guard must accept a bare --theater, not just
// --all/--group/--tag/--projects.
func TestOrchestrateAcrossTheaterAloneIsAValidTarget(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	theaterCmdWriteProject(t, "oa-theater-only", "clients", nil)

	// goal + theater, no other selector: must get PAST the usage-error
	// guard (exit 2) -- it will still stop at the dry-run print or the
	// no-eligible-projects guard depending on health, neither of which is
	// exit 2.
	code := orchestrateAcross(orchestrateAcrossOpts{goal: "do a thing", theater: "clients", jsonOut: true, force: true})
	if code == 2 {
		t.Fatalf("a bare --theater selector should not be treated as \"no target\" (exit 2)")
	}
}

// TestOrchestrateAcrossUnknownTheaterRefused: an unknown theater surfaces as
// an ordinary resolution error (exit 1), not the usage-error path.
func TestOrchestrateAcrossUnknownTheaterRefused(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	theaterCmdWriteProject(t, "oa-known", "clients", nil)

	code := orchestrateAcross(orchestrateAcrossOpts{goal: "do a thing", theater: unknownTheater, jsonOut: true, yes: true})
	if code != 1 {
		t.Fatalf("orchestrateAcross with an unknown theater: exit %d, want 1", code)
	}
}

// TestTellTheaterPostsToEachMemberOnly drives tellTheater directly: it
// posts the SAME body to every theater member as an ordinary per-project
// board.Message (never board.ToAll), and excludes the sender.
func TestTellTheaterPostsToEachMemberOnly(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	theaterCmdWriteProject(t, "tt-a", "clients", nil)
	theaterCmdWriteProject(t, "tt-b", "clients", nil)
	theaterCmdWriteProject(t, "tt-other", "internal-only", nil)

	if code, out := execVerb(t, "tell", "--theater", "clients", "release freeze", "--from", "tt-a"); code != 0 {
		t.Fatalf("tell --theater exit %d: %s", code, out)
	} else if !strings.Contains(out, "tt-b") || strings.Contains(out, "- tt-a") {
		t.Fatalf("unexpected posted-to output: %s", out)
	}

	if code, out := execVerb(t, "board", "tt-b"); code != 0 || !strings.Contains(out, "release freeze") {
		t.Fatalf("board tt-b should show the post: code=%d out=%s", code, out)
	}
	if code, out := execVerb(t, "board", "tt-other"); code != 0 || strings.Contains(out, "release freeze") {
		t.Fatalf("board tt-other (out of theater) must not show the post: code=%d out=%s", code, out)
	}
}

// TestTellTheaterUnknownRefused mirrors the selector-level refusal for the
// tell verb specifically, driven through the real cobra command.
func TestTellTheaterUnknownRefused(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	theaterCmdWriteProject(t, "tt-unk-known", "clients", nil)

	code, out := execVerb(t, "tell", "--theater", unknownTheater, "hi")
	if code == 0 {
		t.Fatalf("tell --theater with an unknown theater should be refused, got output: %s", out)
	}
	if !strings.Contains(out, unknownTheater) || !strings.Contains(out, "clients") {
		t.Fatalf("error should name the bad value and a real theater, got %q", out)
	}
}

// TestTellTheaterNoMessageRefused: --theater still requires a nonempty
// message positional, mirroring the single-recipient path's own guard.
func TestTellTheaterNoMessageRefused(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	theaterCmdWriteProject(t, "tt-nomsg", "clients", nil)

	if code, out := execVerb(t, "tell", "--theater", "clients"); code != 2 {
		t.Fatalf("tell --theater with no message: exit %d, want 2 (out: %s)", code, out)
	}
}
