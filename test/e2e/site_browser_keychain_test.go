package e2e

import (
	"errors"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"sort"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/webshot"
)

// Only opt-in site QA uses this launcher. A controlled fresh-profile contrast
// delivered HTTP when requesting the OSCrypt test provider while the default
// launch stalled, and on macOS a temp HOME without the flag raises a blocking
// "A keychain cannot be found" dialog on every Chrome launch. This does not
// change production browser code: production still reads COMMANDEM_CHROME.
//
// The override is installed ONCE, process-wide, by TestMain before any test
// runs (installSiteBrowserChrome) and is never restored by a test. An earlier
// version set it with t.Setenv inside each browser root, which had two holes:
// a parallel root cannot call t.Setenv at all (TestSitePolishBrowser therefore
// never installed it), and a parallel root resumes only after every serial
// root has finished and restored the shared variable, so it launched plain
// Chrome. Any t.Setenv("COMMANDEM_CHROME", ...) a serial test does now saves
// and restores the wrapper itself, so no root depends on another's order.
var (
	siteBrowserLauncher   string
	siteBrowserInstallErr error
	siteBrowserInstalled  bool
)

// siteBrowserMockKeychainWrapper writes a private launcher in dir that execs
// chrome with every original argument plus --use-mock-keychain. On any OS but
// Darwin it returns chrome unchanged (the dialog is macOS-only).
func siteBrowserMockKeychainWrapper(goos, chrome, dir string) (string, error) {
	if goos != "darwin" {
		return chrome, nil
	}
	chrome, err := filepath.Abs(chrome)
	if err != nil {
		return "", err
	}
	if err := os.Chmod(dir, 0o700); err != nil {
		return "", err
	}
	wrapper := filepath.Join(dir, "chrome")
	// POSIX single quotes protect the resolved executable; "$@" preserves every
	// original argument, including empty values. exec preserves child exit status.
	quoted := "'" + strings.ReplaceAll(chrome, "'", "'\"'\"'") + "'"
	body := "#!/bin/sh\nexec " + quoted + " \"$@\" --use-mock-keychain\n"
	if err := os.WriteFile(wrapper, []byte(body), 0o700); err != nil {
		return "", err
	}
	return wrapper, nil
}

// installSiteBrowserChrome runs from TestMain before m.Run, only when the
// browser checks are opted in. It returns a cleanup for the temp dir.
func installSiteBrowserChrome() func() {
	if os.Getenv("COMMANDEM_SITE_DOCS_BROWSER") != "1" {
		return func() {}
	}
	siteBrowserInstalled = true
	chrome, ok := webshot.ChromePath()
	if !ok {
		siteBrowserInstallErr = errors.New("opt-in browser check requires installed Chrome")
		return func() {}
	}
	dir, err := os.MkdirTemp("", "commandem-e2e-chrome")
	if err != nil {
		siteBrowserInstallErr = err
		return func() {}
	}
	cleanup := func() { _ = os.RemoveAll(dir) }
	launcher, err := siteBrowserMockKeychainWrapper(runtime.GOOS, chrome, dir)
	if err == nil {
		err = os.Setenv("COMMANDEM_CHROME", launcher)
	}
	if err != nil {
		siteBrowserInstallErr = err
		return cleanup
	}
	siteBrowserLauncher = launcher
	return cleanup
}

// siteBrowserChrome returns the launcher every opt-in browser root must use,
// and fails the test if the production lookup would not resolve to it right
// now. It sets no environment, so a parallel root may call it.
func siteBrowserChrome(t *testing.T) string {
	t.Helper()
	if !siteBrowserInstalled {
		t.Fatal("site browser launcher not installed: TestMain must call installSiteBrowserChrome under COMMANDEM_SITE_DOCS_BROWSER=1")
	}
	if siteBrowserInstallErr != nil {
		t.Fatal(siteBrowserInstallErr)
	}
	if got, ok := webshot.ChromePath(); !ok || got != siteBrowserLauncher {
		t.Fatalf("Chrome lookup resolves to %q, not the mock-keychain launcher %q: something replaced COMMANDEM_CHROME", got, siteBrowserLauncher)
	}
	return siteBrowserLauncher
}

func TestSiteBrowserMockKeychainLauncher(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the launcher is a POSIX shell script")
	}
	// The wrapper is built for Darwin explicitly so the argv contract is also
	// exercised on Linux; the real Chrome launch and dialog stay macOS-only.
	for _, status := range []int{0, 23} {
		t.Run(fmt.Sprintf("exit-%d", status), func(t *testing.T) {
			dir := t.TempDir()
			child := filepath.Join(dir, "child ' $() ; .sh")
			// This executable records actual argv bytes through the real wrapper.
			body := fmt.Sprintf("#!/bin/sh\nprintf '%%s\\0' \"$@\"\nexit %d\n", status)
			if err := os.WriteFile(child, []byte(body), 0o700); err != nil {
				t.Fatal(err)
			}
			wrapDir := t.TempDir()
			wrapper, err := siteBrowserMockKeychainWrapper("darwin", child, wrapDir)
			if err != nil || wrapper == child {
				t.Fatalf("wrapper not written: %q, %v", wrapper, err)
			}
			for _, name := range []string{wrapper, wrapDir} {
				info, err := os.Stat(name)
				if err != nil || info.Mode().Perm() != 0o700 {
					t.Fatalf("launcher path must be private 0700: %v", err)
				}
			}
			sentinel := filepath.Join(dir, "must-not-exist")
			args := []string{"--headless=new", "space value", "single'quote", `"double"`,
				"$(touch " + sentinel + ")", "`touch " + sentinel + "`", "semi; value", "*", "$HOME", "", "line\nbreak", "--profile=a=b"}
			out, err := exec.Command(wrapper, args...).Output()
			if status == 0 {
				if err != nil {
					t.Fatalf("healthy child: %v", err)
				}
			} else {
				var exit *exec.ExitError
				if !errors.As(err, &exit) || exit.ExitCode() != status {
					t.Fatalf("child exit status not propagated: %v", err)
				}
			}
			if len(out) == 0 || out[len(out)-1] != 0 {
				t.Fatal("actual argv receiver did not finish its NUL-delimited receipt")
			}
			got := strings.Split(string(out[:len(out)-1]), "\x00")
			want := append(append([]string{}, args...), "--use-mock-keychain")
			if !reflect.DeepEqual(got, want) {
				t.Fatalf("literal argv changed: got %q, want %q", got, want)
			}
			if _, err := os.Stat(sentinel); !errors.Is(err, os.ErrNotExist) {
				t.Fatal("literal metacharacters executed or sentinel inspection failed")
			}
		})
	}
	t.Run("non-darwin-passthrough", func(t *testing.T) {
		got, err := siteBrowserMockKeychainWrapper("linux", "/x/chrome", t.TempDir())
		if err != nil || got != "/x/chrome" {
			t.Fatalf("non-Darwin must launch Chrome unchanged: %q, %v", got, err)
		}
	})
}

// The process-wide override must survive a serial root that sets and restores
// COMMANDEM_CHROME, and must reach parallel roots that resume afterwards.
// This simulates TestMain's install with a recording fake Chrome so it runs
// on every POSIX host without a browser.
func TestSiteBrowserOverrideReachesParallelRoots(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the launcher is a POSIX shell script")
	}
	dir := t.TempDir()
	child := filepath.Join(dir, "fake-chrome")
	if err := os.WriteFile(child, []byte("#!/bin/sh\nprintf '%s\\0' \"$@\"\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	wrapper, err := siteBrowserMockKeychainWrapper("darwin", child, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	prev, had := os.LookupEnv("COMMANDEM_CHROME")
	if err := os.Setenv("COMMANDEM_CHROME", wrapper); err != nil {
		t.Fatal(err)
	}
	defer func() {
		if had {
			_ = os.Setenv("COMMANDEM_CHROME", prev)
		} else {
			_ = os.Unsetenv("COMMANDEM_CHROME")
		}
	}()
	t.Run("roots", func(t *testing.T) {
		t.Run("serial-root-restores", func(t *testing.T) {
			t.Setenv("COMMANDEM_CHROME", child)
		})
		for i := 0; i < 4; i++ {
			t.Run(fmt.Sprintf("parallel-root-%d", i), func(t *testing.T) {
				t.Parallel()
				launch, ok := webshot.ChromePath()
				if !ok || launch != wrapper {
					t.Fatalf("parallel root resolves %q, want the launcher %q", launch, wrapper)
				}
				out, err := exec.Command(launch, "--headless=new").Output()
				if err != nil || !strings.HasSuffix(string(out), "--use-mock-keychain\x00") {
					t.Fatalf("parallel launch missing --use-mock-keychain: %q, %v", out, err)
				}
			})
		}
	})
}

// siteBrowserUnguardedRoots returns every Test function in files that launches
// Chrome (directly, through a package helper, or in a closure) without first
// calling siteBrowserChrome. Launch sinks are webverify.Verify,
// webshot.Capture, and exec.Command/CommandContext on a chrome-named variable.
func siteBrowserUnguardedRoots(fset *token.FileSet, files []*ast.File) (unguarded, launching []string) {
	funcs := map[string]*ast.FuncDecl{}
	for _, f := range files {
		for _, d := range f.Decls {
			if fn, ok := d.(*ast.FuncDecl); ok && fn.Recv == nil && fn.Body != nil {
				funcs[fn.Name.Name] = fn
			}
		}
	}
	isSink := func(call *ast.CallExpr) bool {
		sel, ok := call.Fun.(*ast.SelectorExpr)
		if !ok {
			return false
		}
		pkg, ok := sel.X.(*ast.Ident)
		if !ok {
			return false
		}
		switch pkg.Name + "." + sel.Sel.Name {
		case "webverify.Verify", "webshot.Capture":
			return true
		case "exec.Command", "exec.CommandContext":
			for _, a := range call.Args {
				if id, ok := a.(*ast.Ident); ok && strings.Contains(strings.ToLower(id.Name), "chrome") {
					return true
				}
			}
		}
		return false
	}
	// launches[name] is true when the function reaches a sink.
	launches := map[string]bool{}
	for changed := true; changed; {
		changed = false
		for name, fn := range funcs {
			if launches[name] || name == "siteBrowserChrome" {
				continue
			}
			ast.Inspect(fn.Body, func(n ast.Node) bool {
				call, ok := n.(*ast.CallExpr)
				if !ok {
					return true
				}
				if id, ok := call.Fun.(*ast.Ident); (ok && launches[id.Name]) || isSink(call) {
					launches[name], changed = true, true
				}
				return !launches[name]
			})
		}
	}
	for name, fn := range funcs {
		if !strings.HasPrefix(name, "Test") || !launches[name] {
			continue
		}
		launching = append(launching, name)
		guard, first := token.NoPos, token.NoPos
		ast.Inspect(fn.Body, func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if !ok {
				return true
			}
			if id, ok := call.Fun.(*ast.Ident); ok && id.Name == "siteBrowserChrome" && (guard == token.NoPos || call.Pos() < guard) {
				guard = call.Pos()
			}
			if id, ok := call.Fun.(*ast.Ident); (ok && launches[id.Name]) || isSink(call) {
				if first == token.NoPos || call.Pos() < first {
					first = call.Pos()
				}
			}
			return true
		})
		if guard == token.NoPos || guard > first {
			unguarded = append(unguarded, fmt.Sprintf("%s (%s)", name, fset.Position(first)))
		}
	}
	sort.Strings(unguarded)
	sort.Strings(launching)
	return unguarded, launching
}

// Every browser root in this package must obtain the mock-keychain launcher
// before its first Chrome launch; siteBrowserChrome then proves at run time
// that the production lookup resolves to it.
func TestSiteBrowserRootsUseMockKeychain(t *testing.T) {
	fset := token.NewFileSet()
	pkgs, err := parser.ParseDir(fset, ".", func(fi os.FileInfo) bool {
		return strings.HasSuffix(fi.Name(), "_test.go")
	}, 0)
	if err != nil {
		t.Fatal(err)
	}
	var files []*ast.File
	for _, p := range pkgs {
		for _, f := range p.Files {
			files = append(files, f)
		}
	}
	unguarded, launching := siteBrowserUnguardedRoots(fset, files)
	// Non-vacuity: the known opt-in roots must be recognized as launching.
	for _, want := range []string{"TestSiteDocsBrowser", "TestSiteDocs637LocalStarterSearch", "TestSiteLaunchBrowser", "TestSitePolishBrowser", "TestSiteReferenceOfflineBrowser"} {
		if !siteBrowserContains(launching, want) {
			t.Errorf("scanner did not recognize %s as a browser root; launching=%v", want, launching)
		}
	}
	if len(unguarded) > 0 {
		t.Fatalf("browser roots launch Chrome without siteBrowserChrome (no --use-mock-keychain on macOS): %v", unguarded)
	}

	// Negative controls: the scanner must flag a missing or late guard,
	// including a launch reached only through a helper inside a parallel root.
	const control = `package e2e
func helper() { webverify.Verify(nil, "", webverify.Options{}) }
func TestMissing(t *testing.T) { t.Parallel(); t.Run("x", func(t *testing.T) { helper() }) }
func TestLate(t *testing.T) { chrome := ""; exec.Command(chrome); siteBrowserChrome(t) }
func TestGuarded(t *testing.T) { siteBrowserChrome(t); webshot.Capture(nil, "", "", webshot.Options{}) }
`
	cf, err := parser.ParseFile(fset, "control.go", control, 0)
	if err != nil {
		t.Fatal(err)
	}
	bad, seen := siteBrowserUnguardedRoots(fset, []*ast.File{cf})
	if len(seen) != 3 || len(bad) != 2 || !strings.HasPrefix(bad[0], "TestLate ") || !strings.HasPrefix(bad[1], "TestMissing ") {
		t.Fatalf("scanner negative control failed: unguarded=%v launching=%v", bad, seen)
	}
}

func siteBrowserContains(list []string, s string) bool {
	for _, v := range list {
		if v == s {
			return true
		}
	}
	return false
}
