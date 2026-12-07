package donereceipt

import (
	"reflect"
	"strings"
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

func TestGoTestCappedStepReceiptCoversOnlyItsPassingPackages(t *testing.T) {
	const module = "github.com/CommandemAI/commandem/"
	row := rec("/w/claude-4", "env HOME=/private/tmp/test /opt/go/bin/go test -json -p 4 -timeout 30m -skip ^TestTerminal "+module+"internal/foo", 0, t0.Add(time.Minute))
	row.Label = "go-test-capped:parallel"
	row.Command += " " + module + "test/e2e"
	input := in(row)
	input.Changed = []string{"internal/foo/foo.go", "test/e2e/check_test.go", "internal/terminals/a.go"}
	if got := Missing(input); !reflect.DeepEqual(got, []string{"internal/terminals"}) {
		t.Fatalf("scoped split: Missing = %v, want only serial package", got)
	}
	// The last package survives the display-command cap and spaces in argv.
	long := row
	long.Argv = append([]string{"env", "HOME=/private/tmp/test with spaces"}, strings.Fields(row.Command)[2:]...)
	last := len(long.Argv) - 1
	long.Argv = append(long.Argv[:last], module+"internal/"+strings.Repeat("x", 300), long.Argv[last])
	long.Command = strings.Join(long.Argv, " ")[:300]
	input.Records = []buildslot.Record{long}
	if got := Missing(input); !reflect.DeepEqual(got, []string{"internal/terminals"}) {
		t.Fatalf("long scoped split: Missing = %v, want only serial package", got)
	}
	long.ExitCode = 1
	input.Records = []buildslot.Record{long}
	if got := Missing(input); len(got) != 3 {
		t.Fatalf("failed scoped split counted: Missing = %v", got)
	}

	for _, command := range []string{
		"echo go test ./...",
		"go test -json -p 4 -timeout 30m -skip ^TestTerminal ./...",
		"go test -json -p 4 -timeout 30m -skip ^TestTerminal " + module + "internal/foo -args " + module + "test/e2e",
	} {
		row.Command = command
		input.Records = []buildslot.Record{row}
		if got := Missing(input); len(got) != 3 {
			t.Errorf("unverified command %q counted: Missing = %v", command, got)
		}
	}
}

// Ordinary labels must not take the split-suite shortcut: these controls
// exercise the same path as an ordinary slot-run handoff.
func TestOrdinaryReceiptCommandIdentity(t *testing.T) {
	for _, tc := range []struct {
		name, command string
		argv          []string
		wantTest      bool
		wantMissing   []string
	}{
		{"echo", "echo go test ./...", nil, false, []string{"cmd/commandem", "internal/foo"}},
		{"real scoped Go", "go test ./internal/foo", nil, true, []string{"cmd/commandem"}},
		{"real full Go", "go test ./...", nil, true, nil},
		{"env", "env -u GOWORK HOME=/tmp/tests go test ./...", nil, true, nil},
		{"nice", "nice -n 10 go test ./...", nil, true, nil},
		{"script interpreter", "bash scripts/git-hooks/go-test-capped.sh --serial-split", nil, true, nil},
		{"echo wrapper", "echo scripts/git-hooks/go-test-capped.sh --serial-split", nil, false, []string{"cmd/commandem", "internal/foo"}},
		{"argv wins", "go test ./...", []string{"echo", "go", "test", "./..."}, false, []string{"cmd/commandem", "internal/foo"}},
		{"argv env spaces", "display only", []string{"env", "HOME=/tmp/test home", "go", "test", "./..."}, true, nil},
		{"env echo", "env HOME=/tmp/tests echo go test ./...", nil, false, []string{"cmd/commandem", "internal/foo"}},
		{"shell code", "sh -c go test ./...", nil, false, []string{"cmd/commandem", "internal/foo"}},
		{"quoted echo", "echo 'ok && go test ./...'", nil, false, []string{"cmd/commandem", "internal/foo"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := rec("/w/claude-4", tc.command, 0, t0.Add(time.Minute))
			r.Label, r.Argv = "ordinary-check", tc.argv
			if got := Missing(in(r)); strings.Join(got, ",") != strings.Join(tc.wantMissing, ",") {
				t.Errorf("Missing = %v, want %v", got, tc.wantMissing)
			}
			if got := IsTestRecord("/w/claude-4", t0, r); got != tc.wantTest {
				t.Errorf("IsTestRecord = %v, want %v", got, tc.wantTest)
			}
		})
	}
}
