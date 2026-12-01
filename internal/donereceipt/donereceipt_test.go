package donereceipt

import (
	"reflect"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/buildslot"
)

var t0 = time.Date(2026, 11, 30, 10, 0, 0, 0, time.UTC)

func rec(cwd, cmd string, exit int, at time.Time) buildslot.Record {
	return buildslot.Record{V: 1, Label: "x", CWD: cwd, Command: cmd, ExitCode: exit, FinishedAt: at}
}

func in(records ...buildslot.Record) Input {
	return Input{
		Worktree: "/w/claude-4",
		Since:    t0,
		Changed:  []string{"internal/foo/foo.go", "cmd/commandem/x.go", "docs/a.md"},
		Records:  records,
	}
}

// (a) no receipt at all: every changed Go package is named.
func TestNoReceiptNamesChangedPackages(t *testing.T) {
	got := Missing(in())
	want := []string{"cmd/commandem", "internal/foo"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("Missing = %v, want %v", got, want)
	}
}

// (b) passing receipts that cover the packages leave nothing missing.
func TestPassingReceiptCoversPackages(t *testing.T) {
	later := t0.Add(time.Minute)
	cases := map[string][]buildslot.Record{
		"two runs": {
			rec("/w/claude-4", "go test ./internal/foo", 0, later),
			rec("/w/claude-4/cmd/commandem", "go test .", 0, later),
		},
		"recursive": {rec("/w/claude-4", "go test -count=1 ./internal/... ./cmd/...", 0, later)},
		"abs go":    {rec("/w/claude-4", "/usr/local/go/bin/go test -p 1 ./internal/foo ./cmd/commandem", 0, later)},
		"all":       {rec("/w/claude-4", "go test ./...", 0, later)},
		"make test": {rec("/w/claude-4", "make test", 0, later)},
		"flag value skipped": {
			rec("/w/claude-4", "go test -run TestX -timeout 5m ./internal/foo ./cmd/commandem", 0, later),
		},
	}
	for name, rs := range cases {
		if got := Missing(in(rs...)); len(got) != 0 {
			t.Errorf("%s: Missing = %v, want none", name, got)
		}
	}
}

// (c) a failing run does not count, and neither does one that predates the
// branch or covers only some of the packages.
func TestFailingStaleOrPartialReceiptDoesNotCount(t *testing.T) {
	later := t0.Add(time.Minute)
	got := Missing(in(rec("/w/claude-4", "go test ./...", 1, later)))
	if len(got) != 2 {
		t.Errorf("failing run counted: Missing = %v", got)
	}
	got = Missing(in(rec("/w/claude-4", "go test ./...", 0, t0.Add(-time.Hour))))
	if len(got) != 2 {
		t.Errorf("stale run counted: Missing = %v", got)
	}
	got = Missing(in(rec("/w/claude-4", "go test ./internal/foo", 0, later)))
	if !reflect.DeepEqual(got, []string{"cmd/commandem"}) {
		t.Errorf("partial run: Missing = %v", got)
	}
	got = Missing(in(rec("/w/claude-4", "go build ./... && go vet ./...", 0, later)))
	if len(got) != 2 {
		t.Errorf("non-test command counted: Missing = %v", got)
	}
}

// (d) a receipt from another worktree (including a sibling whose name only
// shares a prefix) does not count.
func TestOtherWorktreeReceiptDoesNotCount(t *testing.T) {
	later := t0.Add(time.Minute)
	for _, cwd := range []string{"/w/claude-3", "/w/claude-40", "/w", ""} {
		if got := Missing(in(rec(cwd, "go test ./...", 0, later))); len(got) != 2 {
			t.Errorf("cwd %q counted: Missing = %v", cwd, got)
		}
	}
}

func TestSwiftAndPythonChangesNeedTheirOwnRuns(t *testing.T) {
	later := t0.Add(time.Minute)
	i := in(rec("/w/claude-4", "go test ./...", 0, later))
	i.Changed = []string{"menubar/A.swift", "tools/a.py"}
	if got := Missing(i); !reflect.DeepEqual(got, []string{"python", "swift"}) {
		t.Fatalf("Missing = %v", got)
	}
	i.Records = append(i.Records,
		rec("/w/claude-4", "swift test --filter A", 0, later),
		rec("/w/claude-4", "pytest tools", 0, later))
	if got := Missing(i); len(got) != 0 {
		t.Fatalf("Missing = %v", got)
	}
}

// The repo's test wrappers count as the test commands they run.
func TestRepoTestWrappersCover(t *testing.T) {
	later := t0.Add(time.Minute)
	swiftIn := func(cwd, cmd string) Input {
		i := in(rec(cwd, cmd, 0, later))
		i.Changed = []string{"menubar/A.swift"}
		return i
	}
	for name, c := range map[string][2]string{
		"relative":   {"/w/claude-4", "./menubar/swiftpm.sh test --filter X"},
		"bare":       {"/w/claude-4", "menubar/swiftpm.sh test --jobs 2 --filter X"},
		"in menubar": {"/w/claude-4/menubar", "./swiftpm.sh test --filter X"},
		"absolute":   {"/w/claude-4", "/w/claude-4/menubar/swiftpm.sh test"},
		"env prefix": {"/w/claude-4", "COMMANDEM_SWIFT_JOBS=4 ./menubar/swiftpm.sh test --filter X"},
		"make full":  {"/w/claude-4", "make swift-test-full"},
		"make batch": {"/w/claude-4", "make swift-test-batch"},
	} {
		if got := Missing(swiftIn(c[0], c[1])); len(got) != 0 {
			t.Errorf("%s: %q left %v missing", name, c[1], got)
		}
	}

	goIn := func(cmd string) Input { return in(rec("/w/claude-4", cmd, 0, later)) }
	if got := Missing(goIn("scripts/git-hooks/go-test-capped.sh ./internal/foo ./cmd/commandem")); len(got) != 0 {
		t.Errorf("go-test-capped pkgs: %v", got)
	}
	if got := Missing(goIn("scripts/git-hooks/go-test-capped.sh -count=1 ./internal/foo")); !reflect.DeepEqual(got, []string{"cmd/commandem"}) {
		t.Errorf("go-test-capped one pkg: %v", got)
	}
	for _, cmd := range []string{"make test", "scripts/git-hooks/go-test-capped.sh --serial-split", "/w/claude-4/scripts/git-hooks/go-test-capped.sh -race ./..."} {
		if got := Missing(goIn(cmd)); len(got) != 0 {
			t.Errorf("%q: %v", cmd, got)
		}
	}
}

// Wrapper invocations that do not run tests must not satisfy the check.
func TestNonTestWrapperInvocationsDoNotCover(t *testing.T) {
	later := t0.Add(time.Minute)
	for _, cmd := range []string{
		"./menubar/swiftpm.sh build -c debug",
		"./menubar/swiftpm.sh build --build-tests",
		"make snapshots",
		"make install-native",
		"scripts/git-hooks/swift-test-focused.sh",
	} {
		i := in(rec("/w/claude-4", cmd, 0, later))
		i.Changed = []string{"menubar/A.swift"}
		if got := Missing(i); !reflect.DeepEqual(got, []string{"swift"}) {
			t.Errorf("%q wrongly covered swift: %v", cmd, got)
		}
	}
	// A failed wrapper run never covers, same as a failed go test.
	i := in(rec("/w/claude-4", "./menubar/swiftpm.sh test", 1, later))
	i.Changed = []string{"menubar/A.swift"}
	if got := Missing(i); len(got) != 1 {
		t.Errorf("failed run covered: %v", got)
	}
}
