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
