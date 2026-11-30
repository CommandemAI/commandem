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
		cv := parseCommand(r.Command, filepath.ToSlash(rel))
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

type coverage struct {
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

// goFlagsWithValue are `go test` flags whose value is the next token.
var goFlagsWithValue = map[string]bool{
	"-run": true, "-count": true, "-timeout": true, "-tags": true, "-p": true,
	"-parallel": true, "-cpu": true, "-bench": true, "-v": false, "-skip": true,
	"-coverprofile": true, "-coverpkg": true, "-shuffle": true, "-C": true,
	"-ldflags": true, "-gcflags": true, "-mod": true, "-o": true, "-exec": true,
}

// parseCommand reads what a joined argv covers. relCwd is the command's
// directory relative to the worktree root. Shell chains (&&, ;) are read as
// several commands.
func parseCommand(command, relCwd string) coverage {
	var c coverage
	toks := strings.Fields(command)
	for i := 0; i < len(toks); i++ {
		tok := toks[i]
		if strings.Contains(tok, "/") {
			tok = path.Base(tok) // /usr/local/go/bin/go -> go
		}
		switch tok {
		case "pytest":
			c.py = true
		case "swift":
			if i+1 < len(toks) && toks[i+1] == "test" {
				c.swift = true
			}
		case "make":
			for _, t := range toks[i+1:] {
				if t == "&&" || t == ";" {
					break
				}
				switch t {
				case "test", "ci-local":
					c.allGo = true
				case "swift-test-batch":
					c.swift = true
				}
				if t == "ci-local" {
					c.swift, c.py = true, true
				}
			}
		case "go":
			if i+1 < len(toks) && toks[i+1] == "test" {
				i += 2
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
				i--
			}
		}
	}
	return c
}

// isRepoRel accepts a module-relative import path such as internal/foo once
// the module prefix is stripped; any other import path is not resolvable here.
func isRepoRel(a string) bool {
	return strings.HasPrefix(a, "internal/") || strings.HasPrefix(a, "cmd/")
}
