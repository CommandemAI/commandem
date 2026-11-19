package agents

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// Inspect references, not only calls: `raw := p.GrantsAllow; raw(...)` must not
// hide an unfiltered policy matcher behind a local function-value alias.
func restrictedBRawMatcherReferences(filename string, source []byte, central bool) ([]string, int, int, error) {
	set := token.NewFileSet()
	file, err := parser.ParseFile(set, filename, source, 0)
	if err != nil {
		return nil, 0, 0, err
	}
	aliases := map[string]bool{}
	var issues []string
	for _, spec := range file.Imports {
		path, err := strconv.Unquote(spec.Path.Value)
		if err != nil {
			return nil, 0, 0, err
		}
		if path != "github.com/CommandemAI/commandem/internal/policy" {
			continue
		}
		alias := "policy"
		if spec.Name != nil {
			alias = spec.Name.Name
		}
		if alias == "." {
			issues = append(issues, set.Position(spec.Pos()).String()+": dot-imported policy hides matcher provenance")
			continue
		}
		if alias != "_" {
			aliases[alias] = true
		}
	}
	wrapperCalls, filteredCalls := 0, 0
	for _, decl := range file.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if !ok {
			continue
		}
		ast.Inspect(fn, func(node ast.Node) bool {
			if call, ok := node.(*ast.CallExpr); ok {
				if id, ok := call.Fun.(*ast.Ident); ok && id.Name == "sharedGrantsAllow" {
					wrapperCalls++
				}
				if sel, ok := call.Fun.(*ast.SelectorExpr); ok {
					if id, ok := sel.X.(*ast.Ident); ok && aliases[id.Name] && sel.Sel.Name == "GrantsAllowFiltered" && central && fn.Name.Name == "sharedGrantsAllow" {
						filteredCalls++
						if len(call.Args) == 0 {
							issues = append(issues, set.Position(call.Pos()).String()+": missing eligibility predicate")
						} else if id, ok := call.Args[len(call.Args)-1].(*ast.Ident); ok && id.Name == "nil" {
							issues = append(issues, set.Position(call.Pos()).String()+": filter removed from central matcher")
						}
					}
				}
			}
			sel, ok := node.(*ast.SelectorExpr)
			if !ok {
				return true
			}
			id, ok := sel.X.(*ast.Ident)
			if !ok || !aliases[id.Name] || sel.Sel.Name != "GrantsAllow" && sel.Sel.Name != "GrantsAllowFiltered" {
				return true
			}
			if !(central && fn.Name.Name == "sharedGrantsAllow" && sel.Sel.Name == "GrantsAllowFiltered") {
				issues = append(issues, set.Position(sel.Pos()).String()+": direct policy matcher reference bypasses the shared filtered boundary")
			}
			return true
		})
	}
	// Include package-level function aliases as well as references in functions.
	for _, decl := range file.Decls {
		if _, ok := decl.(*ast.FuncDecl); ok {
			continue
		}
		ast.Inspect(decl, func(node ast.Node) bool {
			sel, ok := node.(*ast.SelectorExpr)
			if !ok {
				return true
			}
			id, ok := sel.X.(*ast.Ident)
			if ok && aliases[id.Name] && (sel.Sel.Name == "GrantsAllow" || sel.Sel.Name == "GrantsAllowFiltered") {
				issues = append(issues, set.Position(sel.Pos()).String()+": package-level raw matcher alias bypasses the shared boundary")
			}
			return true
		})
	}
	return issues, wrapperCalls, filteredCalls, nil
}

func TestExecutorsUseFilteredSharedGrantBoundary(t *testing.T) {
	required := map[string]bool{"chatperm.go": false, "codexapproval.go": false, "acpengine.go": false, "antigravityapproval.go": false, "localtools.go": false, "museengine.go": false}
	entries, err := os.ReadDir(".")
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		name := entry.Name()
		if entry.IsDir() || !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
			continue
		}
		source, err := os.ReadFile(filepath.Clean(name))
		if err != nil {
			t.Fatal(err)
		}
		issues, wrappers, filtered, err := restrictedBRawMatcherReferences(name, source, name == "sharedpermissions.go")
		if err != nil {
			t.Fatal(err)
		}
		for _, issue := range issues {
			t.Error("RAW_POLICY_MATCHER_BYPASS: " + issue)
		}
		if _, known := required[name]; known {
			required[name] = true
			if wrappers == 0 {
				t.Errorf("EXECUTOR_MISSING_FILTERED_BOUNDARY: %s", name)
			}
		}
		if name == "sharedpermissions.go" && filtered != 1 {
			t.Errorf("CENTRAL_FILTERED_MATCHER_COUNT: got=%d want=1", filtered)
		}
	}
	for name, seen := range required {
		if !seen {
			t.Errorf("INVENTORY_REQUIRED_EXECUTOR_MISSING: %s", name)
		}
	}
}

func TestRawMatcherAliasInventoryDiscriminates(t *testing.T) {
	for _, tc := range []struct {
		name, source string
		central, bad bool
	}{
		{"direct_alias_import", `package agents; import p "github.com/CommandemAI/commandem/internal/policy"; func executor(){_,_=p.GrantsAllow("p","c",nil,false)}`, false, true},
		{"local_function_alias", `package agents; import grant "github.com/CommandemAI/commandem/internal/policy"; func executor(){raw:=grant.GrantsAllow;_,_=raw("p","c",nil,false)}`, false, true},
		{"package_function_alias", `package agents; import p "github.com/CommandemAI/commandem/internal/policy"; var raw=p.GrantsAllow`, false, true},
		{"direct_filtered_bypass", `package agents; import p "github.com/CommandemAI/commandem/internal/policy"; func executor(){_,_=p.GrantsAllowFiltered("p","c",nil,false,nil)}`, false, true},
		{"dot_import", `package agents; import . "github.com/CommandemAI/commandem/internal/policy"; func executor(){_,_=GrantsAllow("p","c",nil,false)}`, false, true},
		{"central_filter_removed", `package agents; import p "github.com/CommandemAI/commandem/internal/policy"; func sharedGrantsAllow(){_,_=p.GrantsAllowFiltered("p","c",nil,false,nil)}`, true, true},
		{"normal_wrapper_call", `package agents; func executor(){_,_=sharedGrantsAllow("p","c",nil)}`, false, false},
		{"central_filter_present", `package agents; import p "github.com/CommandemAI/commandem/internal/policy"; func sharedGrantsAllow(){_,_=p.GrantsAllowFiltered("p","c",nil,false,eligible)}`, true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			issues, _, _, err := restrictedBRawMatcherReferences("synthetic.go", []byte(tc.source), tc.central)
			if err != nil {
				t.Fatal(err)
			}
			if (len(issues) > 0) != tc.bad {
				t.Errorf("INVENTORY_CONTROL_NOT_DISCRIMINATING: issues=%v want_bad=%v", issues, tc.bad)
			}
		})
	}
}
