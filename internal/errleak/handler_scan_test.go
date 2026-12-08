package errleak

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Structural guard: a handler that has an http.ResponseWriter in scope must
// not turn an error into response text with err.Error(). Go errors name file
// paths, home directories and tokens; a remote caller gets a fixed message
// from safeerr.Report, or safeerr.Clean for text that is already for people.
//
// The scan is syntactic and conservative: inside any function that takes an
// http.ResponseWriter, every zero-argument .Error() call must sit inside an
// argument of safeerr.Clean/Report or of a local log call. A deliberate
// exception goes in handlerScanAllowed with the reason.

// handlerScanAllowed maps "relative/path.go:funcName" to why it is safe.
var handlerScanAllowed = map[string]string{
	// Known debt, not a clearance: the public registry writes store and
	// validation error text into 4xx bodies at about 25 sites. Its store
	// errors are meant for submitters, but nothing proves they never carry a
	// path. Listed so the guard is green today and any NEW site elsewhere
	// fails; remove this entry when the handler moves to safeerr.
	"internal/recipehub/server.go:Handler": "registry validation text, tracked debt",
}

func repoRoot(t *testing.T) string {
	t.Helper()
	dir, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			t.Fatal("go.mod not found above the test directory")
		}
		dir = parent
	}
}

func hasResponseWriter(ft *ast.FuncType) bool {
	if ft == nil || ft.Params == nil {
		return false
	}
	for _, f := range ft.Params.List {
		if sel, ok := f.Type.(*ast.SelectorExpr); ok && sel.Sel.Name == "ResponseWriter" {
			if id, ok := sel.X.(*ast.Ident); ok && id.Name == "http" {
				return true
			}
		}
	}
	return false
}

// safeCallee reports whether a call's arguments are allowed to carry
// .Error(): the sanitizers and the local log.
func safeCallee(call *ast.CallExpr) bool {
	sel, ok := call.Fun.(*ast.SelectorExpr)
	if !ok {
		return false
	}
	pkg, ok := sel.X.(*ast.Ident)
	if !ok {
		return false
	}
	return pkg.Name == "safeerr" || pkg.Name == "log"
}

func scanSource(t *testing.T, path, rel string, src any) []string {
	t.Helper()
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, path, src, 0)
	if err != nil {
		t.Fatalf("parse %s: %v", rel, err)
	}
	var out []string
	for _, decl := range file.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if !ok || fn.Body == nil {
			continue
		}
		name := fn.Name.Name
		// Walk with an explicit stack so a .Error() under a safe call is skipped.
		var walk func(n ast.Node, inHandler bool)
		walk = func(n ast.Node, inHandler bool) {
			ast.Inspect(n, func(c ast.Node) bool {
				switch x := c.(type) {
				case *ast.FuncLit:
					if x == n {
						return true
					}
					walk(x.Body, inHandler || hasResponseWriter(x.Type))
					return false
				case *ast.BinaryExpr:
					// err.Error() == "x" is a comparison, not output.
					if x.Op == token.EQL || x.Op == token.NEQ {
						return false
					}
				case *ast.CallExpr:
					if safeCallee(x) {
						return false
					}
					if sel, ok := x.Fun.(*ast.SelectorExpr); ok && sel.Sel.Name == "Error" && len(x.Args) == 0 && inHandler {
						if _, ok := handlerScanAllowed[rel+":"+name]; !ok {
							out = append(out, rel+":"+itoa(fset.Position(x.Pos()).Line)+" in "+name)
						}
					}
				}
				return true
			})
		}
		walk(fn.Body, hasResponseWriter(fn.Type))
	}
	return out
}

func itoa(n int) string {
	s := ""
	for n > 0 {
		s = string(rune('0'+n%10)) + s
		n /= 10
	}
	if s == "" {
		return "0"
	}
	return s
}

func TestNoRawErrorTextInResponseHandlers(t *testing.T) {
	root := repoRoot(t)
	var found []string
	for _, top := range []string{"cmd", "internal"} {
		_ = filepath.Walk(filepath.Join(root, top), func(p string, info os.FileInfo, err error) error {
			if err != nil || info.IsDir() || !strings.HasSuffix(p, ".go") || strings.HasSuffix(p, "_test.go") {
				return nil
			}
			rel, _ := filepath.Rel(root, p)
			rel = filepath.ToSlash(rel)
			if strings.Contains(rel, "/gen/") || strings.Contains(rel, "test/") || strings.Contains(rel, "harnesstest") || strings.Contains(rel, "teamtest") || strings.Contains(rel, "playfake") {
				return nil
			}
			found = append(found, scanSource(t, p, rel, nil)...)
			return nil
		})
	}
	if len(found) > 0 {
		t.Fatalf("raw err.Error() inside a response handler (use safeerr.Report or safeerr.Clean):\n  %s", strings.Join(found, "\n  "))
	}
}

// The scanner must be able to fail: a planted violation is found, and the
// sanitized and logged forms are not.
func TestHandlerScanDiscriminates(t *testing.T) {
	bad := `package p
import ("net/http"; "fmt")
func h(w http.ResponseWriter, r *http.Request) {
	err := fmt.Errorf("open /Users/x/.key")
	http.Error(w, err.Error(), 500)
}`
	good := `package p
import ("net/http"; "fmt")
func h(w http.ResponseWriter, r *http.Request) {
	err := fmt.Errorf("open /Users/x/.key")
	http.Error(w, safeerr.Clean(err.Error(), "bad"), 500)
	log.Warnf("x: %s", err.Error())
}
func notHandler() string { return fmt.Errorf("a").Error() }`
	if got := scanSource(t, "bad.go", "bad.go", bad); len(got) != 1 {
		t.Fatalf("planted violation not found exactly once: %v", got)
	}
	if got := scanSource(t, "good.go", "good.go", good); len(got) != 0 {
		t.Fatalf("clean source flagged: %v", got)
	}
}
