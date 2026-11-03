//go:build darwin || linux

package e2e

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"
)

type attributionBinaryFixture struct {
	c                                                 *cli
	state, tools, settings, versionLog, unexpectedLog string
}

func attributionBinaryWrite(t *testing.T, path string, raw []byte, mode os.FileMode) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, raw, mode); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(path, mode); err != nil {
		t.Fatal(err)
	}
}
func attributionShellLiteral(s string) string {
	return "'" + strings.ReplaceAll(s, "'", "'\"'\"'") + "'"
}
func newAttributionBinaryFixture(t *testing.T) attributionBinaryFixture {
	t.Helper()
	c := newCLI(t)
	// The attribution settings store deliberately refuses any path with a
	// symlinked component (O_NOFOLLOW chain walk). On macOS an unset or default
	// TMPDIR is /var/folders/..., and /var is a symlink to /private/var, so a
	// non-canonical home made every fixture settings_unavailable. The product
	// refusal is correct; the fixture must hand it a canonical path.
	canonical, err := filepath.EvalSymlinks(c.home)
	if err != nil {
		t.Fatal(err)
	}
	c.home = canonical
	f := attributionBinaryFixture{c: c, state: filepath.Join(c.home, "selected-support"), tools: filepath.Join(c.home, "fixture-tools"), settings: filepath.Join(c.home, ".claude", "settings.json"), versionLog: filepath.Join(c.home, "version-delivery.log"), unexpectedLog: filepath.Join(c.home, "unexpected-delivery.log")}
	attributionBinaryWrite(t, f.versionLog, nil, 0600)
	attributionBinaryWrite(t, f.unexpectedLog, nil, 0600)
	// Literal private fixture log paths survive the version child's deliberate
	// environment allowlist. The fake admits exactly --version, never an agent turn.
	script := "#!/bin/sh\nif [ \"$#\" -eq 1 ] && [ \"$1\" = '--version' ]; then\n  printf '%s\\n' \"$1\" >> " + attributionShellLiteral(f.versionLog) + "\n  printf '2.1.281 (Claude Code)\\n'\n  exit 0\nfi\nprintf 'unexpected\\n' >> " + attributionShellLiteral(f.unexpectedLog) + "\nexit 97\n"
	attributionBinaryWrite(t, filepath.Join(f.tools, "claude"), []byte(script), 0700)
	attributionBinaryWrite(t, f.settings, []byte(`{"attribution":{"commit":"ATTRIBUTION_PRIVATE_TEXT","pr":"ATTRIBUTION_PRIVATE_PR","sessionUrl":false},"unrelated":{"secret":"ATTRIBUTION_SECRET_SENTINEL","number":900719925474099312345}}`+"\n"), 0640)
	attributionBinaryWrite(t, filepath.Join(c.home, ".claude", ".credentials.json"), []byte("AUTH_CLAUDE_SENTINEL"), 0600)
	attributionBinaryWrite(t, filepath.Join(c.home, ".codex", "auth.json"), []byte("AUTH_CODEX_SENTINEL"), 0600)
	attributionBinaryWrite(t, filepath.Join(c.home, ".gemini", "oauth_creds.json"), []byte("AUTH_GEMINI_SENTINEL"), 0600)
	attributionBinaryWrite(t, filepath.Join(c.home, ".copilot", "config.json"), []byte("AUTH_COPILOT_SENTINEL"), 0600)
	attributionBinaryWrite(t, filepath.Join(c.home, ".grok", "config.toml"), []byte("AUTH_GROK_SENTINEL"), 0600)
	attributionBinaryWrite(t, filepath.Join(c.home, ".aider.conf.yml"), []byte("AIDER_SETTINGS_SENTINEL"), 0600)
	attributionBinaryWrite(t, filepath.Join(f.state, "preferences.json"), []byte(`{"default_mode":"acceptEdits","lang":"en"}`), 0600)
	attributionBinaryWrite(t, filepath.Join(f.state, "workbench_usage_cache.json"), []byte("CACHE_SENTINEL"), 0640)
	attributionBinaryWrite(t, filepath.Join(f.state, "incognito", "synthetic-abandoned", "tombstone.json"), []byte(`{"schema_version":1,"id":"synthetic-abandoned","provider":"claude","pid":2147483647,"state":"active"}`), 0600)
	return f
}
func (f attributionBinaryFixture) env(extra ...string) []string {
	base := []string{"COMMANDEM_HOME=" + f.state, "POLARIS_HOME=", "PATH=" + f.tools, "COMMANDEM_CLAUDE_BIN=" + filepath.Join(f.tools, "claude"), "CLAUDE_CONFIG_DIR=" + filepath.Dir(f.settings), "COMMANDEM_NO_DOTENV=1", "POLARIS_NO_DOTENV=1", "NO_COLOR=1"}
	return append(base, extra...)
}
func (f attributionBinaryFixture) snapshot(t *testing.T) map[string]collaborationFileModesEntry {
	t.Helper()
	tree := collaborationFileModesTree(t, f.c.home)
	// Delivery is asserted separately; it is the only permitted changed file.
	delete(tree, "version-delivery.log")
	return tree
}
func (f attributionBinaryFixture) requirePreserved(t *testing.T, before map[string]collaborationFileModesEntry) {
	t.Helper()
	if !reflect.DeepEqual(before, f.snapshot(t)) {
		t.Fatal("attribution startup changed private state, settings/auth, modes, cache, migration or incognito sentinel")
	}
	if raw, err := os.ReadFile(f.unexpectedLog); err != nil || len(raw) != 0 {
		t.Fatal("fake provider received an operation other than the admitted version probe")
	}
}
func (f attributionBinaryFixture) requireProbeCount(t *testing.T, want int) {
	t.Helper()
	raw, err := os.ReadFile(f.versionLog)
	if err != nil {
		t.Fatal(err)
	}
	if string(raw) != strings.Repeat("--version\n", want) {
		t.Fatalf("version probe delivery count/argv mismatch: got %d bytes want %d calls", len(raw), want)
	}
}
func (f attributionBinaryFixture) requireNoLeaks(t *testing.T, out, stderr string) {
	t.Helper()
	for _, private := range []string{f.c.home, f.state, f.settings, "ATTRIBUTION_PRIVATE_TEXT", "ATTRIBUTION_PRIVATE_PR", "ATTRIBUTION_SECRET_SENTINEL", "AUTH_CLAUDE_SENTINEL", "AUTH_CODEX_SENTINEL", "AUTH_GEMINI_SENTINEL", "AUTH_COPILOT_SENTINEL", "AUTH_GROK_SENTINEL", "AIDER_SETTINGS_SENTINEL"} {
		if strings.Contains(out+stderr, private) {
			t.Fatal("attribution command exposed private fixture content or path")
		}
	}
}

type attributionBinaryReport struct {
	SchemaVersion int    `json:"schema_version"`
	Mode          string `json:"mode"`
	Operation     string `json:"operation"`
	Items         []struct {
		Agent   string                                 `json:"agent"`
		Scope   string                                 `json:"scope"`
		Project string                                 `json:"project"`
		Commit  struct{ Configured, Effective string } `json:"commit"`
		PR      struct{ Configured, Effective string } `json:"pr"`
	} `json:"items"`
}

func TestDoctorAttributionBinaryReportStartupReadOnly(t *testing.T) {
	f := newAttributionBinaryFixture(t)
	before := f.snapshot(t)
	out, stderr, code := f.c.runEnv(f.env(), "doctor", "--attribution", "--json")
	if code != 0 || stderr != "" {
		t.Fatalf("report exit=%d stderr=%s", code, stderr)
	}
	if !strings.HasPrefix(strings.TrimSpace(out), "{") {
		t.Fatal("report is not a top-level object")
	}
	var report attributionBinaryReport
	if err := json.Unmarshal([]byte(out), &report); err != nil {
		t.Fatal("invalid report JSON")
	}
	if report.SchemaVersion != 1 || report.Mode != "attribution" || report.Operation != "inspect" || len(report.Items) != 6 {
		t.Fatalf("wrong report envelope/count: version%d count%d", report.SchemaVersion, len(report.Items))
	}
	for i, a := range []string{"claude", "codex", "gemini", "copilot", "aider", "grok"} {
		item := report.Items[i]
		if item.Agent != a || item.Commit.Effective != "unknown" || item.PR.Effective != "unknown" {
			t.Fatalf("report ordering/effective claims incorrect at%d", i)
		}
	}
	if report.Items[0].Commit.Configured != "custom" || report.Items[0].PR.Configured != "custom" {
		t.Fatal("fake-version selected Claude settings were not decoded")
	}
	f.requireProbeCount(t, 1)
	f.requirePreserved(t, before)
	f.requireNoLeaks(t, out, stderr)
}

func TestDoctorAttributionBinaryInvalidStartupReadOnly(t *testing.T) {
	cases := [][]string{
		{"doctor", "--attribution", "--scope=invalid", "--json"},
		{"doctor", "--attribution", "--agent=claude", "--agent=codex", "--json"},
		{"doctor", "--attribution", "--json", "--profile"},
		{"doctor", "--attribution", "--unknown-attribution-flag", "--json"},
		{"doctor", "--attribution=false", "--json"},
		{"doctor", "--attribution", "--agent=claude", "--apply", "--json"},
		{"doctor", "--attribution", "--project", "not-positional", "--json"},
	}
	for i, args := range cases {
		t.Run(fmt.Sprint(i), func(t *testing.T) {
			f := newAttributionBinaryFixture(t)
			before := f.snapshot(t)
			out, stderr, code := f.c.runEnv(f.env(), args...)
			if code != 2 || out != "" || !strings.HasPrefix(stderr, "commandem:") {
				t.Fatalf("invalid invocation exit=%d stdout_bytes%d stderr=%s", code, len(out), stderr)
			}
			f.requireProbeCount(t, 0)
			f.requirePreserved(t, before)
			f.requireNoLeaks(t, out, stderr)
		})
	}
}

func TestDoctorAttributionBinaryApplyGuardsBeforeProbe(t *testing.T) {
	for _, marker := range []string{"COMMANDEM_AGENT_RUN=1", "COMMANDEM_PLUGIN=1"} {
		t.Run(strings.Split(marker, "=")[0], func(t *testing.T) {
			f := newAttributionBinaryFixture(t)
			before := f.snapshot(t)
			out, stderr, code := f.c.runEnv(f.env(marker), "doctor", "--attribution", "--agent=claude", "--scope=user", "--apply", "--json")
			if code != 1 || out != "" || !strings.HasPrefix(stderr, "commandem:") {
				t.Fatalf("apply guard exit=%d stdout_bytes%d stderr=%s", code, len(out), stderr)
			}
			f.requireProbeCount(t, 0)
			f.requirePreserved(t, before)
			f.requireNoLeaks(t, out, stderr)
			// The same process marker permits a read-only report, so the fixture
			// proves the guard is effect-specific rather than a blanket mode denial.
			out, stderr, code = f.c.runEnv(f.env(marker), "doctor", "--attribution", "--agent=claude", "--json")
			if code != 0 || stderr != "" {
				t.Fatalf("read-only under marker exit=%d stderr=%s", code, stderr)
			}
			f.requireProbeCount(t, 1)
			f.requirePreserved(t, before)
			f.requireNoLeaks(t, out, stderr)
		})
	}
}

func TestDoctorAttributionBinaryExactProject(t *testing.T) {
	f := newAttributionBinaryFixture(t)
	project := filepath.Join(f.c.home, "Code", "fixture-project")
	attributionBinaryWrite(t, filepath.Join(project, ".claude", "settings.json"), []byte(`{"attribution":{"commit":"","pr":""},"opaque":"PROJECT_PRIVATE_SENTINEL"}`), 0640)
	attributionBinaryWrite(t, filepath.Join(f.state, "projects", "fixture.toml"), []byte(fmt.Sprintf("name = %q\nworking_dir = %q\n", "Fixture Exact", project)), 0600)
	before := f.snapshot(t)
	out, stderr, code := f.c.runEnv(f.env(), "doctor", "Fixture Exact", "--attribution", "--agent=claude", "--json")
	if code != 0 || stderr != "" {
		t.Fatalf("exact project exit=%d stderr=%s", code, stderr)
	}
	var report attributionBinaryReport
	if json.Unmarshal([]byte(out), &report) != nil || len(report.Items) != 1 || report.Items[0].Project != "Fixture Exact" || report.Items[0].Scope != "project" || report.Items[0].Commit.Configured != "disabled" {
		t.Fatal("exact registered project selection not delivered")
	}
	f.requireProbeCount(t, 1)
	f.requirePreserved(t, before)
	f.requireNoLeaks(t, out, stderr)
	if strings.Contains(out+stderr, "PROJECT_PRIVATE_SENTINEL") {
		t.Fatal("project setting private data leaked")
	}
	out, stderr, code = f.c.runEnv(f.env(), "doctor", "Fixture", "--attribution", "--agent=claude", "--json")
	if code != 1 || out != "" {
		t.Fatalf("prefix project should refuse before version probe: exit%d", code)
	}
	f.requireProbeCount(t, 1)
	f.requirePreserved(t, before)
	f.requireNoLeaks(t, out, stderr)
}

func TestDoctorAttributionBinaryMissingSupportNoCreation(t *testing.T) {
	c := newCLI(t)
	support := filepath.Join(c.home, "never-created-support")
	tools := filepath.Join(c.home, "empty-tools")
	if err := os.Mkdir(tools, 0700); err != nil {
		t.Fatal(err)
	}
	before := collaborationFileModesTree(t, c.home)
	out, stderr, code := c.runEnv([]string{"COMMANDEM_HOME=" + support, "POLARIS_HOME=", "PATH=" + tools}, "doctor", "--attribution", "--agent=codex", "--json")
	if code != 0 || stderr != "" {
		t.Fatalf("unknown provider report exit=%d stderr=%s", code, stderr)
	}
	if !reflect.DeepEqual(before, collaborationFileModesTree(t, c.home)) {
		t.Fatal("unknown provider report created Commandem state")
	}
	if _, err := os.Lstat(support); !os.IsNotExist(err) {
		t.Fatal("missing support directory was created")
	}
	if strings.Contains(out, c.home) {
		t.Fatal("report exposed synthetic home path")
	}
}

func TestDoctorAttributionBinaryLegacySupportNoMigration(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("macOS-specific legacy support migration control")
	}
	f := newAttributionBinaryFixture(t)
	legacy := filepath.Join(f.c.home, "Library", "Application Support", "polaris")
	attributionBinaryWrite(t, filepath.Join(legacy, "preferences.json"), []byte(`{"default_mode":"acceptEdits"}`), 0600)
	before := f.snapshot(t)
	out, stderr, code := f.c.runEnv(f.env("COMMANDEM_HOME="), "doctor", "--attribution", "--agent=claude", "--json")
	if code != 0 || stderr != "" {
		t.Fatalf("legacy report exit=%d stderr=%s", code, stderr)
	}
	f.requireProbeCount(t, 1)
	f.requirePreserved(t, before)
	f.requireNoLeaks(t, out, stderr)
	if _, err := os.Lstat(filepath.Join(f.c.home, "Library", "Application Support", "commandem")); !os.IsNotExist(err) {
		t.Fatal("inspection migrated legacy support")
	}
}
