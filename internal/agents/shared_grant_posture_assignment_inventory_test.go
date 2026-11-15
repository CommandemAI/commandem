package agents

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"strings"
	"testing"
)

// A source regression trap, not proof that opts reached a running producer.
// Runtime constructor/producer controls provide that separate evidence.
func bR4ContainsPostureTarget(n ast.Node) bool {
	if n == nil {
		return false
	}
	found := false
	ast.Inspect(n, func(n ast.Node) bool {
		if s, ok := n.(*ast.SelectorExpr); ok && (s.Sel.Name == "approvalPosture" || s.Sel.Name == "approvalPostureBound") {
			found = true
		}
		return !found
	})
	return found
}

type bR4PostureWriteVisitor struct {
	fn                   string
	constructor, closure bool
	issues               *[]string
}

func (v bR4PostureWriteVisitor) Visit(n ast.Node) ast.Visitor {
	if n == nil {
		return nil
	}
	if _, ok := n.(*ast.FuncLit); ok {
		v.closure = true
		return v
	}
	allowed := !v.closure && v.constructor
	switch n := n.(type) {
	case *ast.AssignStmt:
		for _, lhs := range n.Lhs {
			if bR4ContainsPostureTarget(lhs) && !allowed {
				*v.issues = append(*v.issues, v.fn+": later posture assignment")
			}
		}
	case *ast.KeyValueExpr:
		if key, ok := n.Key.(*ast.Ident); ok && (key.Name == "approvalPosture" || key.Name == "approvalPostureBound") && !allowed {
			*v.issues = append(*v.issues, v.fn+": later posture literal")
		}
	case *ast.UnaryExpr:
		if n.Op == token.AND && bR4ContainsPostureTarget(n.X) {
			*v.issues = append(*v.issues, v.fn+": posture address escapes value copy")
		}
	}
	return v
}

func bR4PostureWrites(name string, source []byte) ([]string, error) {
	file, err := parser.ParseFile(token.NewFileSet(), name, source, 0)
	if err != nil {
		return nil, err
	}
	var issues []string
	for _, decl := range file.Decls {
		if fn, ok := decl.(*ast.FuncDecl); ok && fn.Body != nil {
			constructor := fn.Recv == nil && (fn.Name.Name == "newPermGate" || fn.Name.Name == "newAntigravityApprovalGate")
			ast.Walk(bR4PostureWriteVisitor{fn: fn.Name.Name, constructor: constructor, issues: &issues}, fn.Body)
		}
		if declaration, ok := decl.(*ast.GenDecl); ok {
			for _, spec := range declaration.Specs {
				if values, ok := spec.(*ast.ValueSpec); ok {
					for _, value := range values.Values {
						ast.Walk(bR4PostureWriteVisitor{fn: "package initialization", issues: &issues}, value)
					}
				}
			}
		}
	}
	return issues, nil
}

func TestSharedGrantPostureHasNoProductionSetter(t *testing.T) {
	entries, err := os.ReadDir(".")
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		name := entry.Name()
		if entry.IsDir() || !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
			continue
		}
		source, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		issues, err := bR4PostureWrites(name, source)
		if err != nil {
			t.Fatal(err)
		}
		for _, issue := range issues {
			t.Errorf("R4_POSTURE_MUTABLE: %s: %s", name, issue)
		}
	}
}

func TestSharedGrantPostureSetterTrapDiscriminates(t *testing.T) {
	for _, tc := range []struct {
		name, source string
		bad          bool
	}{
		{"constructor_value", `package agents;func newPermGate(){_ = permGate{approvalPosture:p,approvalPostureBound:true}}`, false},
		{"same_named_method", `package agents;func (g *permGate) newPermGate(){g.approvalPostureBound=true}`, true},
		{"later_setter", `package agents;func late(g *permGate){g.approvalPostureBound=true}`, true},
		{"nested_flag_write", `package agents;func late(g *permGate){g.approvalPosture.interactive=true}`, true},
		{"later_literal", `package agents;func late(){_ = permGate{approvalPostureBound:true}}`, true},
		{"constructor_delayed_closure", `package agents;func newPermGate(){go func(){g.approvalPostureBound=true}()}`, true},
		{"pointer_escape", `package agents;func late(g *permGate){p:=&g.approvalPosture;_ = p}`, true},
		{"plain_read", `package agents;func read(g *permGate){_ = g.approvalPostureBound}`, false},
		{"package_literal", `package agents;var gate = permGate{approvalPostureBound:true}`, true},
		{"package_address_escape", `package agents;var pointer = &gate.approvalPosture`, true},
		{"package_plain_read", `package agents;var bound = gate.approvalPostureBound`, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			issues, err := bR4PostureWrites("synthetic.go", []byte(tc.source))
			if err != nil {
				t.Fatal(err)
			}
			if (len(issues) > 0) != tc.bad {
				t.Errorf("R4_SETTER_TRAP_NOT_DISCRIMINATING: issues=%v bad=%v", issues, tc.bad)
			}
		})
	}
}
