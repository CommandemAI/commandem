package webshot

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"
	"time"
)

func TestChromeArgs(t *testing.T) {
	args := chromeArgs("http://localhost:3000", "/tmp/out.png", "/tmp/udd", Options{Width: 800, Height: 600, Wait: 500 * time.Millisecond})
	joined := strings.Join(args, " ")
	for _, want := range []string{
		"--headless=new",
		"--window-size=800,600",
		"--screenshot=/tmp/out.png",
		"--user-data-dir=/tmp/udd",
		"--virtual-time-budget=500",
	} {
		if !strings.Contains(joined, want) {
			t.Errorf("args missing %q in: %s", want, joined)
		}
	}
	// The URL must be the LAST arg (Chrome treats a trailing positional as the
	// page to load).
	if args[len(args)-1] != "http://localhost:3000" {
		t.Errorf("url must be the last arg, got %q", args[len(args)-1])
	}
}

func TestChromeArgsDefaults(t *testing.T) {
	args := chromeArgs("about:blank", "/tmp/o.png", "/tmp/u", Options{})
	j := strings.Join(args, " ")
	if !strings.Contains(j, "--window-size=1280,900") {
		t.Errorf("default window size not applied: %s", j)
	}
	if !strings.Contains(j, "--virtual-time-budget=800") {
		t.Errorf("default wait not applied: %s", j)
	}
}

func TestChromeArgsEmptyURL(t *testing.T) {
	// An empty/unusual URL is still passed through verbatim as the trailing
	// positional -- chromeArgs does no validation of its own (Capture's
	// validateCaptureArgs is what rejects an empty url).
	args := chromeArgs("", "/tmp/o.png", "/tmp/u", Options{})
	if got := args[len(args)-1]; got != "" {
		t.Errorf("empty url not passed through verbatim, got %q", got)
	}
}

func TestChromeArgsUnusualURL(t *testing.T) {
	url := "http://localhost:3000/path?q=a b&x=1#frag"
	args := chromeArgs(url, "/tmp/o.png", "/tmp/u", Options{})
	if got := args[len(args)-1]; got != url {
		t.Errorf("unusual url mangled: got %q want %q", got, url)
	}
}

func TestChromeArgsOutPathEmpty(t *testing.T) {
	args := chromeArgs("about:blank", "", "/tmp/u", Options{})
	joined := strings.Join(args, " ")
	if !strings.Contains(joined, "--screenshot=") {
		t.Errorf("missing --screenshot flag entirely: %s", joined)
	}
	for _, a := range args {
		if a == "--screenshot=" {
			return
		}
	}
	t.Errorf("expected a bare --screenshot= arg for empty outPath, got: %v", args)
}

func TestChromeArgsOutPathWithSpaces(t *testing.T) {
	args := chromeArgs("about:blank", "/tmp/my dir/out file.png", "/tmp/u", Options{})
	want := "--screenshot=/tmp/my dir/out file.png"
	found := false
	for _, a := range args {
		if a == want {
			found = true
		}
	}
	if !found {
		t.Errorf("outPath with spaces not preserved as a single arg, got: %v", args)
	}
}

func TestChromeArgsNegativeOptions(t *testing.T) {
	// Negative Width/Height/Wait fall back to defaults the same way zero does
	// (the <= 0 guard in chromeArgs).
	args := chromeArgs("about:blank", "/tmp/o.png", "/tmp/u", Options{Width: -1, Height: -1, Wait: -1})
	j := strings.Join(args, " ")
	if !strings.Contains(j, "--window-size=1280,900") {
		t.Errorf("negative width/height did not fall back to defaults: %s", j)
	}
	if !strings.Contains(j, "--virtual-time-budget=800") {
		t.Errorf("negative wait did not fall back to default: %s", j)
	}
}

// COMMANDEM_CHROME override is honored when it points at a real file.
func TestChromePathOverride(t *testing.T) {
	f := t.TempDir() + "/fake-chrome"
	if err := writeExec(t, f); err != nil {
		t.Fatal(err)
	}
	t.Setenv("COMMANDEM_CHROME", f)
	got, ok := ChromePath()
	if !ok || got != f {
		t.Errorf("override not honored: got %q ok=%v", got, ok)
	}
}

func writeExec(t *testing.T, path string) error {
	t.Helper()
	return os.WriteFile(path, []byte("#!/bin/sh\n"), 0o755)
}

// lookPathStub builds a fake PATH-lookup function for findChrome tests: it
// resolves exactly the names in m and errors on anything else, so tests
// never touch the real exec.LookPath / the real PATH.
func lookPathStub(m map[string]string) func(string) (string, error) {
	return func(name string) (string, error) {
		if p, ok := m[name]; ok {
			return p, nil
		}
		return "", errors.New("not found: " + name)
	}
}

func TestFindChromeOverrideWins(t *testing.T) {
	dir := t.TempDir()
	override := dir + "/override-chrome"
	if err := writeExec(t, override); err != nil {
		t.Fatal(err)
	}
	appPath := dir + "/app-chrome"
	if err := writeExec(t, appPath); err != nil {
		t.Fatal(err)
	}
	lookPath := lookPathStub(map[string]string{"chrome": dir + "/path-chrome"})

	got, ok := findChrome(override, []string{appPath}, []string{"chrome"}, lookPath)
	if !ok || got != override {
		t.Errorf("override should win over appPaths/pathNames: got %q ok=%v", got, ok)
	}
}

func TestFindChromeOverrideMissingFallsThrough(t *testing.T) {
	dir := t.TempDir()
	appPath := dir + "/app-chrome"
	if err := writeExec(t, appPath); err != nil {
		t.Fatal(err)
	}
	lookPath := lookPathStub(nil)

	got, ok := findChrome(dir+"/does-not-exist", []string{appPath}, []string{"chrome"}, lookPath)
	if !ok || got != appPath {
		t.Errorf("a nonexistent override should fall through to appPaths: got %q ok=%v", got, ok)
	}
}

func TestFindChromeEmptyOverrideFallsThrough(t *testing.T) {
	dir := t.TempDir()
	appPath := dir + "/app-chrome"
	if err := writeExec(t, appPath); err != nil {
		t.Fatal(err)
	}
	lookPath := lookPathStub(nil)

	got, ok := findChrome("", []string{appPath}, []string{"chrome"}, lookPath)
	if !ok || got != appPath {
		t.Errorf("an empty override should skip straight to appPaths: got %q ok=%v", got, ok)
	}
}

func TestFindChromeAppPathsOrderedFirstMatchWins(t *testing.T) {
	dir := t.TempDir()
	second := dir + "/second"
	if err := writeExec(t, second); err != nil {
		t.Fatal(err)
	}
	// first is listed before second but doesn't exist; second should be
	// picked once the first candidate misses -- NOT because it's "first" in
	// absolute terms, but first among the paths that actually exist.
	missing := dir + "/missing-first"
	lookPath := lookPathStub(nil)

	got, ok := findChrome("", []string{missing, second}, []string{"chrome"}, lookPath)
	if !ok || got != second {
		t.Errorf("expected fallback to the second app path once the first is missing: got %q ok=%v", got, ok)
	}
}

func TestFindChromeFallsBackToPathNames(t *testing.T) {
	dir := t.TempDir()
	missing := dir + "/missing-app"
	wantPath := "/usr/local/bin/chromium"
	lookPath := lookPathStub(map[string]string{"chromium": wantPath})

	got, ok := findChrome("", []string{missing}, []string{"chromium"}, lookPath)
	if !ok || got != wantPath {
		t.Errorf("expected PATH-name fallback to resolve: got %q ok=%v want %q", got, ok, wantPath)
	}
}

func TestFindChromePathNamesTriedInOrder(t *testing.T) {
	dir := t.TempDir()
	missing := dir + "/missing-app"
	// Only the second name resolves; the first must be tried and missed
	// before falling to the second.
	lookPath := lookPathStub(map[string]string{"chromium": "/usr/bin/chromium"})

	got, ok := findChrome("", []string{missing}, []string{"google-chrome", "chromium"}, lookPath)
	if !ok || got != "/usr/bin/chromium" {
		t.Errorf("expected second path-name to resolve after the first missed: got %q ok=%v", got, ok)
	}
}

func TestFindChromeNotFound(t *testing.T) {
	dir := t.TempDir()
	missing := dir + "/missing-app"
	lookPath := lookPathStub(nil)

	got, ok := findChrome("", []string{missing}, []string{"google-chrome", "chromium"}, lookPath)
	if ok || got != "" {
		t.Errorf("expected not-found when nothing matches: got %q ok=%v", got, ok)
	}
}

func TestIsExecRegularFile(t *testing.T) {
	f := t.TempDir() + "/plain-file"
	if err := os.WriteFile(f, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if !isExec(f) {
		t.Errorf("isExec(%q) = false, want true for an existing regular file", f)
	}
}

func TestIsExecDirectory(t *testing.T) {
	d := t.TempDir()
	if isExec(d) {
		t.Errorf("isExec(%q) = true, want false for a directory", d)
	}
}

func TestIsExecNonexistent(t *testing.T) {
	p := t.TempDir() + "/does-not-exist"
	if isExec(p) {
		t.Errorf("isExec(%q) = true, want false for a nonexistent path", p)
	}
}

// isExec's name implies a permission check, but its actual implementation
// only checks existence + non-directory -- it does not inspect the execute
// bit. This pins the REAL current behavior (a non-executable file still
// reads as "exec") so a future change here is deliberate, not a silent
// regression. Not fixed as part of this coverage-only pass; flagged in the
// roadmap note for the operator to decide.
func TestIsExecIgnoresPermissionBits(t *testing.T) {
	f := t.TempDir() + "/not-executable"
	if err := os.WriteFile(f, []byte("data"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(f, 0o644); err != nil {
		t.Fatal(err)
	}
	if !isExec(f) {
		t.Errorf("isExec(%q) = false; current implementation ignores the execute bit and should return true", f)
	}
}

func TestFirstBytesEmpty(t *testing.T) {
	if got := firstBytes(nil, 10); got != "" {
		t.Errorf("firstBytes(nil, 10) = %q, want empty", got)
	}
	if got := firstBytes([]byte{}, 10); got != "" {
		t.Errorf("firstBytes([]byte{}, 10) = %q, want empty", got)
	}
}

func TestFirstBytesShorterThanN(t *testing.T) {
	if got := firstBytes([]byte("hi"), 10); got != "hi" {
		t.Errorf("firstBytes short input = %q, want %q", got, "hi")
	}
}

func TestFirstBytesExactlyN(t *testing.T) {
	if got := firstBytes([]byte("hello"), 5); got != "hello" {
		t.Errorf("firstBytes exact-length input = %q, want %q", got, "hello")
	}
}

func TestFirstBytesLongerThanN(t *testing.T) {
	if got := firstBytes([]byte("hello world"), 5); got != "hello" {
		t.Errorf("firstBytes truncation = %q, want %q", got, "hello")
	}
}

func TestFirstBytesZeroN(t *testing.T) {
	if got := firstBytes([]byte("hello"), 0); got != "" {
		t.Errorf("firstBytes(_, 0) = %q, want empty", got)
	}
}

func TestValidateCaptureArgs(t *testing.T) {
	cases := []struct {
		name    string
		url     string
		outPath string
		wantErr bool
	}{
		{"both set", "http://localhost", "/tmp/o.png", false},
		{"empty url", "", "/tmp/o.png", true},
		{"empty outPath", "http://localhost", "", true},
		{"both empty", "", "", true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			err := validateCaptureArgs(c.url, c.outPath)
			if (err != nil) != c.wantErr {
				t.Errorf("validateCaptureArgs(%q, %q) error = %v, wantErr %v", c.url, c.outPath, err, c.wantErr)
			}
		})
	}
}

// TestCaptureLive exercises the REAL headless-Chrome capture. Opt-in
// (COMMANDEM_WEBSHOT_LIVE=1) so the normal suite stays fast + doesn't launch a
// browser; skipped when no browser is present.
func TestCaptureLive(t *testing.T) {
	if os.Getenv("COMMANDEM_WEBSHOT_LIVE") == "" {
		t.Skip("set COMMANDEM_WEBSHOT_LIVE=1 to run the real headless-Chrome capture")
	}
	if _, ok := ChromePath(); !ok {
		t.Skip("no headless browser found")
	}
	out := t.TempDir() + "/shot.png"
	if err := Capture(context.Background(), "data:text/html,<h1 style='color:teal'>polaris</h1>", out, Options{Width: 480, Height: 180, Wait: 300 * time.Millisecond}); err != nil {
		t.Fatalf("Capture: %v", err)
	}
	fi, err := os.Stat(out)
	if err != nil || fi.Size() == 0 {
		t.Fatalf("no PNG produced: %v", err)
	}
	t.Logf("captured %d bytes", fi.Size())
}
