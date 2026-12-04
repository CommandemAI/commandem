package main

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"sort"
	"strconv"
	"strings"
	"testing"
)

// A verb whose handler discards its positional arguments (second parameter
// named `_`) must refuse a stray positional, or `commandem queue zzznope` style
// typos are silently ignored. This reads the sources, so a new discarding verb
// that is not added to strayPositionalVerbs fails here with its name.
func TestDiscardedArgHandlersRefuseStrayPositionals(t *testing.T) {
	fset := token.NewFileSet()
	entries, err := os.ReadDir(".")
	if err != nil {
		t.Fatal(err)
	}
	discards := map[string]bool{} // handler name -> discards its positionals
	var tree *ast.File
	for _, e := range entries {
		n := e.Name()
		if !strings.HasSuffix(n, ".go") || strings.HasSuffix(n, "_test.go") {
			continue
		}
		f, err := parser.ParseFile(fset, n, nil, 0)
		if err != nil {
			t.Fatalf("parse %s: %v", n, err)
		}
		if n == "cobracmd.go" {
			tree = f
		}
		for _, d := range f.Decls {
			fd, ok := d.(*ast.FuncDecl)
			if !ok || fd.Recv != nil || fd.Type.Params == nil || len(fd.Type.Params.List) != 2 {
				continue
			}
			first, second := fd.Type.Params.List[0], fd.Type.Params.List[1]
			if sel, ok := first.Type.(*ast.StarExpr); !ok || !strings.HasSuffix(exprString(sel.X), "cobra.Command") {
				continue
			}
			if len(second.Names) == 1 && second.Names[0].Name == "_" {
				discards[fd.Name.Name] = true
			}
		}
	}
	if tree == nil {
		t.Fatal("cobracmd.go not found")
	}
	// verb (first word of Use) -> handler name, from every leafCobra(...) call.
	verbHandler := map[string]string{}
	ast.Inspect(tree, func(n ast.Node) bool {
		call, ok := n.(*ast.CallExpr)
		if !ok {
			return true
		}
		if id, ok := call.Fun.(*ast.Ident); !ok || id.Name != "leafCobra" || len(call.Args) < 4 {
			return true
		}
		lit, ok := call.Args[0].(*ast.BasicLit)
		if !ok {
			return true
		}
		use, err := strconv.Unquote(lit.Value)
		if err != nil || strings.TrimSpace(use) == "" {
			return true
		}
		if h, ok := call.Args[len(call.Args)-1].(*ast.Ident); ok {
			verbHandler[strings.Fields(use)[0]] = h.Name
		}
		return true
	})

	root := newRootCmd()
	have := map[string]bool{}
	for _, c := range root.Commands() {
		if c.Args != nil {
			have[c.Name()] = true
		}
	}
	var missing []string
	for verb, h := range verbHandler {
		if discards[h] && !have[verb] {
			missing = append(missing, verb)
		}
	}
	sort.Strings(missing)
	if len(missing) > 0 {
		t.Errorf("these verbs discard their positional arguments but accept a stray one; add them to strayPositionalVerbs: %v", missing)
	}
	for verb, allow := range strayPositionalVerbs {
		h := verbHandler[verb]
		if allow == nil && !discards[h] {
			t.Errorf("strayPositionalVerbs lists %s, whose handler %q reads its positional arguments; give it a predicate or remove it", verb, h)
		}
	}
}

func exprString(e ast.Expr) string {
	switch x := e.(type) {
	case *ast.SelectorExpr:
		return exprString(x.X) + "." + x.Sel.Name
	case *ast.Ident:
		return x.Name
	}
	return ""
}
