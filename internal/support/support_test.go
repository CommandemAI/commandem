package support

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func nativeStateSuffix() string {
	if runtime.GOOS == "darwin" {
		return filepath.Join("Library", "Application Support", "commandem")
	}
	return filepath.Join(".local", "share", "commandem")
}

func nativeLogSuffix() string {
	if runtime.GOOS == "darwin" {
		return filepath.Join("Library", "Logs")
	}
	return filepath.Join(".local", "state", "commandem", "logs")
}

func TestHomeCollapseExpand(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)

	// Round-trip: collapse then expand must recover the original absolute path.
	for _, abs := range []string{
		filepath.Join(home, "Code", "proj"),
		home,
		"/tmp/not-under-home",
		"/Users/someoneelse/Code/y",
	} {
		if got := ExpandHome(CollapseHome(abs)); got != abs {
			t.Errorf("round-trip %q -> %q -> %q", abs, CollapseHome(abs), got)
		}
	}

	// A home path collapses to ~/...; a non-home path is untouched.
	if got := CollapseHome(filepath.Join(home, "Code", "proj")); got != "~/Code/proj" {
		t.Errorf("collapse = %q, want ~/Code/proj", got)
	}
	if got := CollapseHome("/tmp/z"); got != "/tmp/z" {
		t.Errorf("non-home path should be unchanged, got %q", got)
	}
	// Expand handles ~ and ~/...; leaves absolute + relative alone.
	if ExpandHome("~") != home {
		t.Error("~ should expand to home")
	}
	if ExpandHome("/abs/x") != "/abs/x" || ExpandHome("rel/x") != "rel/x" {
		t.Error("absolute + relative paths must pass through unchanged")
	}
}

// TestExpandHomeAcceptsStoredSlashForm pins a real bug found via
// internal/registry's TestLoadManifestExpandsTildeWorkingDir failing on a
// native Windows ARM64 run (2026-10-15): the old ExpandHome only
// recognized "~" + the HOST's native separator ("~\" on Windows), but
// CollapseHome -- and every manifest/doc in this codebase -- stores a
// tilde path with a forward slash ("~/Code/x"), including ones written on
// a different OS or committed before this fix. A forward-slash tilde path
// silently failed the prefix check and was returned UNCHANGED, which is
// exactly the "<repoPath>/~/Code/x" doubled-path bug CollapseHome's own
// doc comment already names as the thing it exists to prevent -- just
// reopened for the one separator Windows uses natively. Passes on every
// OS (darwin/Linux's native separator already IS "/", so this is not
// Windows-only in principle, just Windows-only in what it newly catches).
func TestExpandHomeAcceptsStoredSlashForm(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)

	want := filepath.Join(home, "Code", "proj")
	if got := ExpandHome("~/Code/proj"); got != want {
		t.Errorf("ExpandHome(%q) = %q, want %q", "~/Code/proj", got, want)
	}

	// CollapseHome must always emit that SAME portable forward-slash form
	// (not the host's native separator), so a round-trip through
	// ExpandHome recovers the original path regardless of host OS.
	abs := filepath.Join(home, "Code", "proj")
	collapsed := CollapseHome(abs)
	if collapsed != "~/Code/proj" {
		t.Errorf("CollapseHome(%q) = %q, want ~/Code/proj", abs, collapsed)
	}
	if got := ExpandHome(collapsed); got != abs {
		t.Errorf("round-trip CollapseHome->ExpandHome: %q -> %q -> %q", abs, collapsed, got)
	}
}

// os.UserHomeDir() honors $HOME on darwin/unix, so the whole package
// is testable via a temp HOME (the same override the store tests use).
func TestDirAndPathHonorHome(t *testing.T) {
	t.Setenv("XDG_DATA_HOME", "")
	t.Setenv("XDG_STATE_HOME", "")
	home := t.TempDir()
	t.Setenv("HOME", home)

	wantBase := filepath.Join(home, nativeStateSuffix())
	if got := Dir(); got != wantBase {
		t.Errorf("Dir() = %q, want %q", got, wantBase)
	}
	if got := Path("agents.json"); got != filepath.Join(wantBase, "agents.json") {
		t.Errorf("Path(agents.json) = %q", got)
	}
	if got := Path("a", "b", "c"); got != filepath.Join(wantBase, "a", "b", "c") {
		t.Errorf("Path(a,b,c) = %q", got)
	}
	if got := Path(); got != wantBase {
		t.Errorf("Path() with no parts = %q, want %q", got, wantBase)
	}
	if got := LogDir(); got != filepath.Join(home, nativeLogSuffix()) {
		t.Errorf("LogDir() = %q", got)
	}
}

// Variadic Path must not alias or mutate a caller-provided slice (the
// implementation prepends base via append to a fresh slice).
func TestPathDoesNotMutateCallerSlice(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	parts := []string{"x", "y"}
	_ = Path(parts...)
	if parts[0] != "x" || parts[1] != "y" || len(parts) != 2 {
		t.Errorf("caller slice mutated: %v", parts)
	}
}

// TestDirIsUnderExpectedBase verifies the returned path ends with the
// commandem-specific suffix regardless of the home dir value.
func TestDirIsUnderExpectedBase(t *testing.T) {
	t.Setenv("XDG_DATA_HOME", "")
	t.Setenv("XDG_STATE_HOME", "")
	home := t.TempDir()
	t.Setenv("HOME", home)

	dir := Dir()
	want := nativeStateSuffix()
	// Use Rel to confirm the relative path from home to dir is exactly the suffix.
	rel, err := filepath.Rel(home, dir)
	if err != nil {
		t.Fatalf("Rel(%q, %q): %v", home, dir, err)
	}
	if rel != want {
		t.Errorf("Dir() relative to HOME = %q, want %q", rel, want)
	}
}

// TestWindowsStateDirUsesLocalAppData pins the fix for a real gap: resolveDir
// had NO runtime.GOOS == "windows" case at all, so a Windows run fell through
// to the Linux/XDG branch and silently created a dotfile-style
// `C:\Users\<name>\.local\share\commandem\` tree instead of the standard
// %LOCALAPPDATA%\commandem location. windowsStateDir is a pure function of
// its two inputs (no runtime.GOOS check, no syscall), so the Windows path
// logic is directly unit-testable here on any host -- it needs no build tag
// and no actual Windows machine to run on, unlike internal/filelock's and
// internal/process's windows_test.go files (which DO carry //go:build windows
// because they wrap real platform syscalls).
func TestWindowsStateDirUsesLocalAppData(t *testing.T) {
	home := filepath.Join("C:", "Users", "jane")
	localAppData := filepath.Join(home, "AppData", "Local")
	got := windowsStateDir(home, localAppData)
	want := filepath.Join(localAppData, "commandem")
	if got != want {
		t.Errorf("windowsStateDir(%q, %q) = %q, want %q", home, localAppData, got, want)
	}
	if strings.Contains(got, filepath.Join(".local", "share")) {
		t.Errorf("windowsStateDir leaked the Unix .local/share convention: %q", got)
	}
}

// TestWindowsStateDirFallsBackWithoutLocalAppData matches the existing
// override-first/home-fallback pattern COMMANDEM_HOME already uses: an unset
// LOCALAPPDATA degrades to the pre-existing behavior rather than erroring.
func TestWindowsStateDirFallsBackWithoutLocalAppData(t *testing.T) {
	home := filepath.Join("C:", "Users", "jane")
	got := windowsStateDir(home, "")
	want := filepath.Join(home, ".local", "share", "commandem")
	if got != want {
		t.Errorf("windowsStateDir(%q, \"\") = %q, want %q", home, got, want)
	}
}

// TestLogDirIsUnderExpectedBase verifies the log directory path.
func TestLogDirIsUnderExpectedBase(t *testing.T) {
	t.Setenv("XDG_DATA_HOME", "")
	t.Setenv("XDG_STATE_HOME", "")
	home := t.TempDir()
	t.Setenv("HOME", home)

	ld := LogDir()
	rel, err := filepath.Rel(home, ld)
	if err != nil {
		t.Fatalf("Rel: %v", err)
	}
	if rel != nativeLogSuffix() {
		t.Errorf("LogDir() relative to HOME = %q, want %q", rel, nativeLogSuffix())
	}
}

// TestPathConsistentWithDir verifies that Path("x") ==
// filepath.Join(Dir(), "x") -- the two must agree.
func TestPathConsistentWithDir(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	dir := Dir()
	if dir == "" {
		t.Fatal("Dir() returned empty")
	}
	got := Path("state.json")
	want := filepath.Join(dir, "state.json")
	if got != want {
		t.Errorf("Path(state.json) = %q, want %q (Dir()=%q)", got, want, dir)
	}
}

// TestPathNestedParts verifies that multi-part paths build correctly.
func TestPathNestedParts(t *testing.T) {
	t.Setenv("XDG_DATA_HOME", "")
	t.Setenv("XDG_STATE_HOME", "")
	home := t.TempDir()
	t.Setenv("HOME", home)
	got := Path("projects", "proj", "commandem.toml")
	want := filepath.Join(home, nativeStateSuffix(), "projects", "proj", "commandem.toml")
	if got != want {
		t.Errorf("nested Path = %q, want %q", got, want)
	}
}

// TestDirIsAbsolute verifies the returned path is absolute (not
// relative), which is a safety invariant callers depend on.
func TestDirIsAbsolute(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	dir := Dir()
	if dir == "" {
		t.Fatal("Dir() empty")
	}
	if !filepath.IsAbs(dir) {
		t.Errorf("Dir() = %q is not absolute", dir)
	}
}

// TestPathIsAbsolute verifies Path() returns an absolute path.
func TestPathIsAbsolute(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	p := Path("foo")
	if p == "" {
		t.Fatal("Path() empty")
	}
	if !filepath.IsAbs(p) {
		t.Errorf("Path(foo) = %q is not absolute", p)
	}
}

// TestMigrateLegacyDir verifies the one-time Polaris->Commandem support-dir
// move: the legacy "commandem" tree is renamed to "commandem" (carrying its
// contents), it's a no-op when the new dir already exists, and it never
// destroys the legacy data. Tested via migrateLegacyDir directly because the
// public Dir() migration runs behind a process-wide sync.Once.
func TestMigrateLegacyDir(t *testing.T) {
	// Case 1: legacy exists, new absent -> moved with contents intact.
	base := t.TempDir()
	legacy := filepath.Join(base, legacyDirName)
	if err := os.MkdirAll(filepath.Join(legacy, "projects"), 0o755); err != nil {
		t.Fatal(err)
	}
	marker := filepath.Join(legacy, "state.json")
	if err := os.WriteFile(marker, []byte(`{"schema_version":1}`), 0o644); err != nil {
		t.Fatal(err)
	}
	newDir := filepath.Join(base, dirName)
	migrateLegacyDir(base, newDir)
	if _, err := os.Stat(filepath.Join(newDir, "state.json")); err != nil {
		t.Errorf("migrated state.json not found in new dir: %v", err)
	}
	if _, err := os.Stat(legacy); !os.IsNotExist(err) {
		t.Errorf("legacy dir should be gone after a successful rename")
	}

	// Case 2: new dir already exists -> no-op, legacy left untouched.
	base2 := t.TempDir()
	legacy2 := filepath.Join(base2, legacyDirName)
	newDir2 := filepath.Join(base2, dirName)
	_ = os.MkdirAll(legacy2, 0o755)
	_ = os.WriteFile(filepath.Join(legacy2, "old.txt"), []byte("x"), 0o644)
	_ = os.MkdirAll(newDir2, 0o755)
	_ = os.WriteFile(filepath.Join(newDir2, "new.txt"), []byte("y"), 0o644)
	migrateLegacyDir(base2, newDir2)
	if _, err := os.Stat(filepath.Join(newDir2, "new.txt")); err != nil {
		t.Errorf("existing new dir must be preserved: %v", err)
	}
	if _, err := os.Stat(filepath.Join(legacy2, "old.txt")); err != nil {
		t.Errorf("legacy must be left intact when new dir exists: %v", err)
	}

	// Case 3: no legacy dir -> no-op, no new dir created.
	base3 := t.TempDir()
	migrateLegacyDir(base3, filepath.Join(base3, dirName))
	if _, err := os.Stat(filepath.Join(base3, dirName)); !os.IsNotExist(err) {
		t.Errorf("no dir should be created when there's nothing to migrate")
	}
}

// TestLogDirIsAbsolute verifies LogDir() returns an absolute path.
func TestLogDirIsAbsolute(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	ld := LogDir()
	if ld == "" {
		t.Fatal("LogDir() empty")
	}
	if !filepath.IsAbs(ld) {
		t.Errorf("LogDir() = %q is not absolute", ld)
	}
}

func TestDirHonorsCommandemHome(t *testing.T) {
	// The explicit override a Docker node sets wins over any OS default.
	t.Setenv("COMMANDEM_HOME", "/data/commandem")
	if got := Dir(); got != "/data/commandem" {
		t.Errorf("COMMANDEM_HOME override: got %q, want /data/commandem", got)
	}
	if got := LogDir(); got != "/data/commandem/logs" {
		t.Errorf("LogDir under override: got %q", got)
	}
	// legacy POLARIS_HOME still honored (env rename is aliased).
	os.Unsetenv("COMMANDEM_HOME")
	t.Setenv("POLARIS_HOME", "/legacy/dir/")
	if got := Dir(); got != "/legacy/dir" { // trailing slash trimmed
		t.Errorf("POLARIS_HOME fallback: got %q, want /legacy/dir", got)
	}
}

// TestWindowsIsolatedHomeOverridesLocalAppData pins a real safety fix found
// via a native Windows ARM64 `go test` run (2026-10-15), not a cross-
// compile: os.UserHomeDir() reads USERPROFILE on Windows, never HOME, so
// the t.Setenv("HOME", t.TempDir()) isolation idiom every other test in
// this file (and this whole repo) relies on was a COMPLETE NO-OP for
// Dir()/LogDir() on Windows -- every native Windows test run resolved
// through the REAL %LOCALAPPDATA%\commandem regardless of isolation,
// which is exactly the class of incident CLAUDE.md's "Settings reverting
// = test leak" memory already names for darwin/Linux, just never visible
// before because nobody had run native Windows tests.
//
// Windows-only by necessity, not by choice: the fix lives entirely inside
// resolveDir's/LogDir's runtime.GOOS == "windows" branch, dead code on any
// other host, so this cannot be exercised by a cross-compiled test or by
// calling a pure function directly (unlike TestWindowsStateDirUsesLocal-
// AppData, which tests windowsStateDir in isolation precisely so it CAN
// run anywhere). Confirmed RED on a real Windows ARM64 VM before the
// testHomeOverride fix landed (both Dir() and LogDir() resolved through
// the real, unisolated %LOCALAPPDATA%), GREEN after.
func TestWindowsIsolatedHomeOverridesLocalAppData(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("windows-only: exercises resolveDir/LogDir's runtime.GOOS==\"windows\" branch, unreachable elsewhere")
	}
	saved := startupHome
	startupHome = filepath.Join(os.TempDir(), "TestWindowsIsolatedHomeOverridesLocalAppData-startup-sentinel")
	t.Cleanup(func() { startupHome = saved })

	isolated := t.TempDir()
	t.Setenv("HOME", isolated)

	wantDir := filepath.Join(isolated, ".local", "share", dirName)
	if got := Dir(); got != wantDir {
		t.Fatalf("Dir() = %q, want %q (an isolated HOME must override the real %%LOCALAPPDATA%%, not be silently ignored)", got, wantDir)
	}
	if !strings.HasPrefix(Dir(), isolated) {
		t.Fatalf("Dir() = %q escaped the isolated HOME %q", Dir(), isolated)
	}

	wantLog := filepath.Join(isolated, ".local", "state", dirName, "logs")
	if got := LogDir(); got != wantLog {
		t.Fatalf("LogDir() = %q, want %q", got, wantLog)
	}
}
