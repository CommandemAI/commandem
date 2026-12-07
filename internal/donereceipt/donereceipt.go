// Package donereceipt checks a "done" claim against the slot-run test
// receipts of the worktree that made it. Pure and deterministic: no model
// output feeds it.
//
// Trigger: the owner's rule "do not report done without running the relevant
// tests locally" had no check behind it. Mechanism: `slot run` already logs
// every heavy command with its exit code; with the cwd and command now on that
// record, a handoff can ask whether a passing test run from its own worktree
// covers what the branch changed.
package donereceipt

import (
	"path"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/CommandemAI/commandem/internal/buildslot"
)

// Input is what a handoff is checked against.
type Input struct {
	Worktree string             // absolute worktree root
	Since    time.Time          // receipts must finish at or after this
	Changed  []string           // repo-relative changed paths
	Records  []buildslot.Record // slot-run log
}

const (
	areaSwift  = "swift"
	areaPython = "python"
)

// Missing returns the changed areas (Go package directories, "swift",
// "python") that no passing test receipt from the worktree covers, sorted.
func Missing(in Input) []string {
	need := map[string]bool{}
	for _, f := range in.Changed {
		switch path.Ext(f) {
		case ".go":
			need[path.Dir(f)] = true
		case ".swift":
			need[areaSwift] = true
		case ".py":
			need[areaPython] = true
		}
	}
	for _, r := range in.Records {
		if len(need) == 0 {
			break
		}
		if r.ExitCode != 0 || r.FinishedAt.Before(in.Since) || !within(in.Worktree, r.CWD) {
			continue
		}
		rel, err := filepath.Rel(in.Worktree, r.CWD)
		if err != nil {
			continue
		}
		var cv coverage
		if strings.HasPrefix(r.Label, "go-test-capped:") {
			if rel != "." {
				continue
			}
			cv = splitGoCoverage(r)
		} else {
			cv = recordCoverage(r, filepath.ToSlash(rel))
		}
		for area := range need {
			if cv.covers(area) {
				delete(need, area)
			}
		}
	}
	out := make([]string, 0, len(need))
	for a := range need {
		out = append(out, a)
	}
	sort.Strings(out)
	return out
}

// within reports whether dir is root or below it. Whole path elements only,
// so /w/claude-40 is not inside /w/claude-4.
func within(root, dir string) bool {
	if root == "" || dir == "" {
		return false
	}
	root, dir = resolve(root), resolve(dir)
	return dir == root || strings.HasPrefix(dir, root+string(filepath.Separator))
}

func resolve(p string) string {
	p = filepath.Clean(p)
	if r, err := filepath.EvalSymlinks(p); err == nil {
		return r
	}
	return p
}

// IsTestRecord reports whether the record describes a recognized test run
// from this worktree in the requested time range, regardless of its outcome.
func IsTestRecord(worktree string, since time.Time, record buildslot.Record) bool {
	if worktree == "" || record.FinishedAt.Before(since) || !within(worktree, record.CWD) {
		return false
	}
	return IsTestCommand(record)
}

type coverage struct {
	test  bool
	allGo bool
	swift bool
	py    bool
	pkgs  []pkgSpec
}

type pkgSpec struct {
	dir       string
	recursive bool
}

func (c coverage) covers(area string) bool {
	switch area {
	case areaSwift:
		return c.swift
	case areaPython:
		return c.py
	}
	if c.allGo {
		return true
	}
	for _, p := range c.pkgs {
		if area == p.dir || (p.recursive && (p.dir == "." || strings.HasPrefix(area, p.dir+"/"))) {
			return true
		}
	}
	return false
}

// makeTargets maps the Makefile targets that run tests to what they cover.
// Targets that only build (snapshots, install) or run another toolchain the
// receipt check does not track (android-test, web-client-test) are absent.
// swift-test-rerun-failed re-runs a subset, so it is absent too.
var makeTargets = map[string]coverage{
	"test":             {allGo: true},
	"test-race":        {allGo: true},
	"test-go-recorded": {allGo: true},
	"e2e":              {pkgs: []pkgSpec{{dir: "test/e2e"}}},
	"swift-test-batch": {swift: true},
	"swift-test-full":  {swift: true},
	"snapshot-test":    {swift: true},
	"menubar-test":     {swift: true},
	"ios-test":         {swift: true},
	"ci-local":         {allGo: true, swift: true, py: true},
}

// splitGoCoverage accepts explicit packages from the split suite. A filtered
// step can corroborate a package-level claim but never proves a full suite.
func splitGoCoverage(r buildslot.Record) coverage {
	var c coverage
	args := r.Argv
	if len(args) == 0 {
		// Older slot binaries leave only a joined, possibly truncated command.
		if len(r.Command) >= 300 {
			return c
		}
		args = strings.Fields(r.Command)
	}
	if len(args) > 0 && path.Base(args[0]) == "env" {
		args = args[1:]
		for len(args) >= 2 && args[0] == "-u" {
			args = args[2:]
		}
		for len(args) > 0 && (strings.HasPrefix(args[0], "HOME=") || strings.HasPrefix(args[0], "COMMANDEM_HOME=")) {
			args = args[1:]
		}
	}
	if len(args) < 8 || path.Base(args[0]) != "go" || args[1] != "test" ||
		args[2] != "-json" || args[3] != "-p" || args[5] != "-timeout" || args[6] != "30m" {
		return c
	}
	args = args[7:]
	switch r.Label {
	case "go-test-capped:parallel", "go-test-capped:serial-tests":
		flag := "-skip"
		if r.Label == "go-test-capped:serial-tests" {
			flag = "-run"
		}
		if len(args) < 3 || args[0] != flag {
			return c
		}
		args = args[2:]
	case "go-test-capped:serial-packages":
	default:
		return c
	}

	const module = "github.com/CommandemAI/commandem"
	for _, arg := range args {
		if arg == module {
			c.pkgs = append(c.pkgs, pkgSpec{dir: "."})
			continue
		}
		dir, ok := strings.CutPrefix(arg, module+"/")
		if !ok || dir == "." || dir != path.Clean(dir) || strings.Contains(dir, "...") ||
			strings.HasPrefix(dir, "../") || dir == ".." || strings.HasPrefix(dir, "/") {
			return coverage{}
		}
		c.pkgs = append(c.pkgs, pkgSpec{dir: dir})
	}
	return c
}

// goFlagsWithValue are `go test` flags whose value is the next token.
var goFlagsWithValue = map[string]bool{
	"-run": true, "-count": true, "-timeout": true, "-tags": true, "-p": true,
	"-parallel": true, "-cpu": true, "-bench": true, "-v": false, "-skip": true,
	"-coverprofile": true, "-coverpkg": true, "-shuffle": true, "-C": true,
	"-ldflags": true, "-gcflags": true, "-mod": true, "-o": true, "-exec": true,
}

// IsTestCommand classifies the invoked command, never a test name appearing
// inside another program's arguments. Shared with the displayed gate reader.
func IsTestCommand(record buildslot.Record) bool {
	return recordCoverage(record, ".").test
}

func recordCoverage(record buildslot.Record, relCwd string) coverage {
	if len(record.Argv) > 0 {
		return parseArgs(record.Argv, relCwd)
	}
	// Command is a bounded display string, not lossless shell syntax.
	// Ambiguous or truncated legacy records cannot establish test evidence.
	if len(record.Command) >= 300 || strings.ContainsAny(record.Command, "'\"\x60\n\r;&|<>") {
		return coverage{}
	}
	return parseCommand(record.Command, relCwd)
}

// parseCommand handles legacy joined argv. It does not interpret shell code.
func parseCommand(command, relCwd string) coverage {
	return parseArgs(strings.Fields(command), relCwd)
}

// testArgs unwraps only known execution prefixes. Unknown programs (including
// echo) stop classification; their arguments are not executable positions.
func testArgs(args []string) []string {
	for len(args) > 0 {
		if isAssignment(args[0]) {
			args = args[1:]
			continue
		}
		switch path.Base(args[0]) {
		case "env":
			args = args[1:]
			for len(args) > 0 {
				switch {
				case args[0] == "-u" || args[0] == "--unset":
					if len(args) < 2 {
						return nil
					}
					args = args[2:]
				case args[0] == "-i" || args[0] == "--ignore-environment":
					args = args[1:]
				case strings.HasPrefix(args[0], "--unset="), isAssignment(args[0]):
					args = args[1:]
				case args[0] == "--":
					return testArgs(args[1:])
				default:
					return testArgs(args)
				}
			}
		case "nice":
			args = args[1:]
			if len(args) > 0 && args[0] == "-n" {
				if len(args) < 3 {
					return nil
				}
				args = args[2:]
			}
		case "bash", "sh", "zsh":
			// A script file is a known wrapper; -c is arbitrary shell code.
			if len(args) < 2 {
				return nil
			}
			switch path.Base(args[1]) {
			case "go-test-capped.sh", "swiftpm.sh":
				return args[1:]
			default:
				return nil
			}
		default:
			return args
		}
	}
	return nil
}

func isAssignment(s string) bool {
	key, _, ok := strings.Cut(s, "=")
	if !ok || key == "" {
		return false
	}
	for i, ch := range key {
		if ch != '_' && !(ch >= 'a' && ch <= 'z') && !(ch >= 'A' && ch <= 'Z') &&
			!(i > 0 && ch >= '0' && ch <= '9') {
			return false
		}
	}
	return true
}

func parseArgs(args []string, relCwd string) coverage {
	var c coverage
	toks := testArgs(args)
	if len(toks) > 0 {
		tok := toks[0]
		if strings.Contains(tok, "/") {
			tok = path.Base(tok) // /usr/local/go/bin/go -> go
		}
		switch tok {
		case "pytest":
			c.py, c.test = true, true
		case "swift":
			if len(toks) > 1 && toks[1] == "test" {
				c.swift, c.test = true, true
			}
		case "make":
			for _, t := range toks[1:] {
				if t == "&&" || t == ";" {
					break
				}
				if m, ok := makeTargets[t]; ok {
					c.test = true
					c.allGo = c.allGo || m.allGo
					c.swift = c.swift || m.swift
					c.py = c.py || m.py
				}
			}
		case "go":
			if len(toks) > 1 && toks[1] == "test" {
				c.test = true
				c.addGoArgs(toks, 2, relCwd)
			}
		case "swiftpm.sh":
			// The repo wrapper: only its `test` subcommand runs tests.
			if len(toks) > 1 && toks[1] == "test" {
				c.swift, c.test = true, true
			}
		case "go-test-capped.sh":
			c.test = true
			// scripts/git-hooks/go-test-capped.sh takes `go test` arguments;
			// --serial-split (the make test form) runs the whole suite.
			if len(toks) > 1 && toks[1] == "--serial-split" {
				c.allGo = true
			} else {
				c.addGoArgs(toks, 1, relCwd)
			}
		}
	}
	return c
}

// addGoArgs reads `go test` style arguments starting at toks[i] and returns
// the index of the first token it did not consume.
func (c *coverage) addGoArgs(toks []string, i int, relCwd string) int {
	var args []string
	for ; i < len(toks); i++ {
		t := toks[i]
		if t == "&&" || t == ";" || t == "||" || t == "|" || t == "-args" {
			break
		}
		if strings.HasPrefix(t, "-") {
			if !strings.Contains(t, "=") && goFlagsWithValue[t] {
				i++
			}
			continue
		}
		args = append(args, t)
	}
	if len(args) == 0 {
		args = []string{"."}
	}
	for _, a := range args {
		a = strings.TrimPrefix(a, "github.com/CommandemAI/commandem/")
		if a != "." && a != "..." && !strings.HasPrefix(a, "./") && !strings.HasPrefix(a, "../") && !isRepoRel(a) {
			continue
		}
		rec := strings.HasSuffix(a, "...")
		a = strings.TrimSuffix(strings.TrimSuffix(a, "..."), "/")
		if a == "" {
			a = "."
		}
		dir := path.Clean(path.Join(relCwd, a))
		if dir == "." && rec {
			c.allGo = true
		}
		c.pkgs = append(c.pkgs, pkgSpec{dir: dir, recursive: rec})
	}
	return i
}

// isRepoRel accepts a module-relative import path such as internal/foo once
// the module prefix is stripped; any other import path is not resolvable here.
func isRepoRel(a string) bool {
	return strings.HasPrefix(a, "internal/") || strings.HasPrefix(a, "cmd/")
}
