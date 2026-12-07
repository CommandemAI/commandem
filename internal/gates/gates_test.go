package gates

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/buildslot"
	"github.com/CommandemAI/commandem/internal/checks"
)

var now = time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)

func write(t *testing.T, path, body string, mod time.Time) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(path, mod, mod); err != nil {
		t.Fatal(err)
	}
}

func okReport(at time.Time) *checks.Report {
	return &checks.Report{StartedAt: at, Results: []checks.Result{{Name: "build", OK: true}, {Name: "vet", OK: true}, {Name: "gofmt", OK: true}}}
}

func bySource(gs []Gate, s string) *Gate {
	for i := range gs {
		if gs[i].Source == s {
			return &gs[i]
		}
	}
	return nil
}

func TestNewestAcrossSourcesNightlyFresh(t *testing.T) {
	d := t.TempDir()
	nightly := filepath.Join(d, "nightly")
	hook := filepath.Join(d, "hook")
	at := now.Add(-3 * time.Hour)
	write(t, filepath.Join(nightly, "sha.AAA"), "Nightly suite at x\nnightly-suite: result=pass project=Commandem at="+at.Format(time.RFC3339)+"\n", at)
	write(t, filepath.Join(hook, "go.tree1"), "tree=tree1\nsuite=go\ndate="+now.Add(-30*time.Hour).Format(time.RFC3339)+"\n", now.Add(-30*time.Hour))
	slot := []buildslot.Record{
		{Label: "x", Command: "go test ./internal/gates", CWD: "/wt/commandem-claude-7/sub", StartedAt: now.Add(-50 * time.Hour), FinishedAt: now.Add(-49 * time.Hour)},
		{Label: "build", Command: "go build ./...", CWD: "/wt/commandem-claude-7", StartedAt: now.Add(-1 * time.Hour), FinishedAt: now},
		{Label: "elsewhere", Command: "go test ./...", CWD: "/other", StartedAt: now.Add(-1 * time.Hour), FinishedAt: now},
	}
	gs := Newest(Inputs{Project: "Commandem", Report: okReport(now.Add(-70 * 24 * time.Hour)), NightlyDir: nightly, HookDir: hook,
		Roots: []string{"/wt/commandem-claude-7"}, Slot: slot}, now)
	if len(gs) != 4 {
		t.Fatalf("want 4 gates, got %+v", gs)
	}
	if gs[0].Source != SourceNightly || gs[0].State != StatePassing {
		t.Fatalf("newest should be fresh nightly pass: %+v", gs[0])
	}
	if g := bySource(gs, SourceCheck); g.State != StateStale || g.Outcome != StatePassing || *g.Passed != 3 {
		t.Fatalf("70d old check must be stale, not passing: %+v", g)
	}
	if g := bySource(gs, SourcePrePush); g.State != StatePassing || g.HowKnown == "" {
		t.Fatalf("pre-push: %+v", g)
	}
	if g := bySource(gs, SourceSlotRun); g.StartedAt != now.Add(-50*time.Hour) {
		t.Fatalf("slot-run must pick the test command under the roots: %+v", g)
	}
}

func TestStaleNeverPassingAndBoundary(t *testing.T) {
	gs := Newest(Inputs{Report: okReport(now.Add(-7*24*time.Hour - time.Minute))}, now)
	if gs[0].State != StateStale {
		t.Fatalf("older than 7d must be stale: %+v", gs[0])
	}
	gs = Newest(Inputs{Report: okReport(now.Add(-7*24*time.Hour + time.Minute))}, now)
	if gs[0].State != StatePassing {
		t.Fatalf("inside 7d stays passing: %+v", gs[0])
	}
}

func TestNightlyFailAndUnmarkedAndOtherProject(t *testing.T) {
	d := t.TempDir()
	at := now.Add(-2 * time.Hour)
	write(t, filepath.Join(d, "new"), "nightly-suite: result=fail project=Commandem at="+at.Format(time.RFC3339)+"\n", at)
	// Older log without a marker: no recorded outcome, never guessed.
	write(t, filepath.Join(d, "old"), "Nightly suite at x\nok all\n", now.Add(-48*time.Hour))
	write(t, filepath.Join(d, "other"), "nightly-suite: result=pass project=Pathem at="+now.Format(time.RFC3339)+"\n", now)
	g := bySource(Newest(Inputs{Project: "Commandem", NightlyDir: d}, now), SourceNightly)
	if g == nil || g.State != StateFailing {
		t.Fatalf("want failing nightly, got %+v", g)
	}
	if bySource(Newest(Inputs{Project: "Nobody", NightlyDir: d}, now), SourceNightly) != nil {
		t.Fatal("a log for another project must not count")
	}
	onlyOld := t.TempDir()
	write(t, filepath.Join(onlyOld, "old"), "Nightly suite at x\n", now)
	if bySource(Newest(Inputs{Project: "Commandem", NightlyDir: onlyOld}, now), SourceNightly) != nil {
		t.Fatal("a log with no result line must report nothing")
	}
}

func TestSlotFailureAndEmpty(t *testing.T) {
	r := buildslot.Record{Label: "t", Command: "make test", CWD: "/r", ExitCode: 2, StartedAt: now.Add(-time.Hour), FinishedAt: now}
	g := bySource(Newest(Inputs{Roots: []string{"/r"}, Slot: []buildslot.Record{r}}, now), SourceSlotRun)
	if g == nil || g.State != StateFailing {
		t.Fatalf("%+v", g)
	}
	if len(Newest(Inputs{}, now)) != 0 {
		t.Fatal("no sources, no gates")
	}
}

func TestOrdinaryReceiptCommandIdentity(t *testing.T) {
	echo := buildslot.Record{Label: "ordinary-check", Command: "echo go test ./...", CWD: "/r",
		StartedAt: now.Add(-time.Minute), FinishedAt: now}
	if got := Newest(Inputs{Roots: []string{"/r"}, Slot: []buildslot.Record{echo}}, now); len(got) != 0 {
		t.Errorf("echo alone produced a gate: %+v", got)
	}
	real := echo
	real.Command, real.ExitCode = "go test ./internal/gates", 1
	real.StartedAt = now.Add(-time.Hour)
	g := bySource(Newest(Inputs{Roots: []string{"/r"}, Slot: []buildslot.Record{real, echo}}, now), SourceSlotRun)
	if g == nil || g.State != StateFailing || g.StartedAt != real.StartedAt {
		t.Errorf("newer echo replaced real failure: %+v", g)
	}
	real.ExitCode = 0
	g = bySource(Newest(Inputs{Roots: []string{"/r"}, Slot: []buildslot.Record{real}}, now), SourceSlotRun)
	if g == nil || g.State != StatePassing {
		t.Errorf("real passing Go control: %+v", g)
	}
}

func TestSlotKnownTestWrappers(t *testing.T) {
	for _, command := range []string{
		"/opt/go/bin/go test ./...",
		"env -u GOWORK HOME=/tmp/tests go test ./...",
		"nice -n 10 go test ./...",
		"make test",
		"./menubar/swiftpm.sh test",
		"COMMANDEM_SWIFT_JOBS=4 ./menubar/swiftpm.sh test",
		"bash scripts/git-hooks/go-test-capped.sh --serial-split",
		"scripts/git-hooks/go-test-capped.sh ./internal/gates",
	} {
		r := buildslot.Record{Label: "ordinary-check", Command: command, CWD: "/r", StartedAt: now, FinishedAt: now}
		if g := bySource(Newest(Inputs{Roots: []string{"/r"}, Slot: []buildslot.Record{r}}, now), SourceSlotRun); g == nil || g.State != StatePassing {
			t.Errorf("%q: %+v", command, g)
		}
	}
}
