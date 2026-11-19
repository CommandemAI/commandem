package safegit_test

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"testing"
)

// TestNoRawGitOnRunTrees uses go/ast to find exec.Command / exec.CommandContext
// calls whose program is "git" (a literal, an identifier resolved to a string
// constant "git" in the same file, or a `.binary` field) in the packages that
// touch agent-written worktrees. New raw sites fail. The remaining ones are
// listed with a reason and an exact count, so a NEW raw call in an allowlisted
// file also fails.
//
// The claim is narrow on purpose: safegit protects the run-tree paths in the
// scope below. It is not "every git call in the program".
func TestNoRawGitOnRunTrees(t *testing.T) {
	root := filepath.Join("..", "..")
	scope := []string{
		"internal/agents", "internal/worktree", "internal/workbench", "internal/operationintegrate",
		"internal/readonlyrun", "internal/chatchecks", "internal/gatecontract",
		"internal/sources/git", "internal/missionstep", "internal/debrief", "internal/swarmmerge",
		"cmd/commandem/agentq.go", "cmd/commandem/autopilot.go", "cmd/commandem/runner.go",
		"cmd/commandem/orchestrate.go", "cmd/commandem/evaluator_runtime.go", "cmd/commandem/op_lanetip.go",
		"cmd/commandem/op_integrate.go", "cmd/commandem/op_dispatch.go", "cmd/commandem/verbs.go",
		"cmd/commandem/hooks.go",
	}
	const readsAsOwner = "reads a registered project or workbench as the owner; not routed through safegit (known remaining raw site)"
	allow := map[string]struct {
		n      int
		reason string
	}{
		"internal/worktree/worktree.go":       {2, "pgit IS the hardened runner (overrides, recorded pins, confinement); git() runs only in the owner's repo to create or remove a worktree"},
		"internal/sources/git/git.go":         {2, readsAsOwner},
		"cmd/commandem/hooks.go":              {4, readsAsOwner},
		"internal/workbench/env.go":           {1, "isIgnored runs read-only `git check-ignore` in the owner's primary checkout to decide which ignored files a slot may copy; it writes nothing and runs no hooks"},
		"internal/missionstep/land.go":        {1, readsAsOwner},
		"internal/debrief/gitcli.go":          {1, readsAsOwner},
		"internal/swarmmerge/guard_git.go":    {1, readsAsOwner},
		"internal/swarmmerge/branches_git.go": {1, readsAsOwner},
		"internal/swarmmerge/git_exec.go":     {1, readsAsOwner},
	}
	counts := map[string]int{}
	var found []string
	fset := token.NewFileSet()
	check := func(path string) {
		if !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return
		}
		rel, _ := filepath.Rel(root, path)
		rel = filepath.ToSlash(rel)
		f, err := parser.ParseFile(fset, path, nil, 0)
		if err != nil {
			t.Fatalf("parse %s: %v", rel, err)
		}
		gitConsts := map[string]bool{}
		for _, d := range f.Decls {
			if gd, ok := d.(*ast.GenDecl); ok {
				for _, sp := range gd.Specs {
					if vs, ok := sp.(*ast.ValueSpec); ok {
						for i, v := range vs.Values {
							if bl, ok := v.(*ast.BasicLit); ok && bl.Kind == token.STRING {
								if s, _ := strconv.Unquote(bl.Value); s == "git" && i < len(vs.Names) {
									gitConsts[vs.Names[i].Name] = true
								}
							}
						}
					}
				}
			}
		}
		isGit := func(e ast.Expr) bool {
			switch x := e.(type) {
			case *ast.BasicLit:
				s, _ := strconv.Unquote(x.Value)
				return x.Kind == token.STRING && s == "git"
			case *ast.Ident:
				return gitConsts[x.Name]
			case *ast.SelectorExpr:
				return x.Sel.Name == "binary" || x.Sel.Name == "gitBin"
			}
			return false
		}
		ast.Inspect(f, func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if !ok {
				return true
			}
			sel, ok := call.Fun.(*ast.SelectorExpr)
			if !ok {
				return true
			}
			if pkg, ok := sel.X.(*ast.Ident); !ok || pkg.Name != "exec" {
				return true
			}
			var prog ast.Expr
			switch sel.Sel.Name {
			case "Command":
				if len(call.Args) > 0 {
					prog = call.Args[0]
				}
			case "CommandContext":
				if len(call.Args) > 1 {
					prog = call.Args[1]
				}
			}
			if prog != nil && isGit(prog) {
				counts[rel]++
				found = append(found, rel+":"+strconv.Itoa(fset.Position(call.Pos()).Line))
			}
			return true
		})
	}
	for _, s := range scope {
		p := filepath.Join(root, s)
		st, err := os.Stat(p)
		if err != nil {
			t.Fatalf("scope entry %s: %v", s, err)
		}
		if !st.IsDir() {
			check(p)
			continue
		}
		_ = filepath.Walk(p, func(path string, info os.FileInfo, err error) error {
			if err == nil && !info.IsDir() {
				check(path)
			}
			return nil
		})
	}
	var bad []string
	sort.Strings(found)
	for _, f := range found {
		file := f[:strings.LastIndex(f, ":")]
		if a, ok := allow[file]; ok && counts[file] <= a.n {
			continue
		}
		bad = append(bad, f)
	}
	for file, a := range allow {
		if counts[file] > a.n {
			bad = append(bad, file+": "+strconv.Itoa(counts[file])+" raw git calls, allowlist says "+strconv.Itoa(a.n)+" ("+a.reason+")")
		}
	}
	if len(bad) > 0 {
		t.Fatalf("raw git on a run-tree package; use safegit.Command or add an allowlist entry with a reason and an exact count:\n%s", strings.Join(bad, "\n"))
	}
}
