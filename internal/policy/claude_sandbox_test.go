package policy

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestClaudeSandboxSetting(t *testing.T) {
	support := t.TempDir()
	t.Setenv("COMMANDEM_SUPPORT_DIR", support)
	project, _ := filepath.EvalSymlinks(t.TempDir())
	other, _ := filepath.EvalSymlinks(t.TempDir())
	cases := []struct {
		name, file, dir string
		mode, source    string
		note            bool
	}{
		{"missing file defaults on", "", project, "on", "default", false},
		{"global off", "[claude_sandbox]\nmode = \"off\"\n", project, "off", "global", false},
		{"project override lifts one project", "[claude_sandbox.projects.\"" + project + "\"]\nmode = \"off\"\n", project, "off", "project " + project, false},
		{"project override leaves others on", "[claude_sandbox.projects.\"" + project + "\"]\nmode = \"off\"\n", other, "on", "default", false},
		{"project on beats global off", "[claude_sandbox]\nmode = \"off\"\n[claude_sandbox.projects.\"" + project + "\"]\nmode = \"on\"\n", project, "on", "project " + project, false},
		{"subdirectory inherits", "[claude_sandbox.projects.\"" + project + "\"]\nmode = \"off\"\n", filepath.Join(project, "sub"), "off", "project " + project, false},
		{"junk value stays on", "[claude_sandbox]\nmode = \"yes\"\n", project, "on", "global", true},
		{"invalid TOML stays on", "[claude_sandbox\nmode = off", project, "on", "default", true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			path := GlobalPath()
			_ = os.Remove(path)
			if tc.file != "" {
				if err := os.WriteFile(path, []byte(tc.file), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			got := SnapshotClaudeSandbox(tc.dir)
			if got.Mode != tc.mode || got.Source != tc.source || (got.Note != "") != tc.note {
				t.Fatalf("got %+v, want mode=%s source=%s note=%v", got, tc.mode, tc.source, tc.note)
			}
		})
	}
}

func TestClaudeSandboxNetworkSetting(t *testing.T) {
	t.Setenv("COMMANDEM_SUPPORT_DIR", t.TempDir())
	project, _ := filepath.EvalSymlinks(t.TempDir())
	write := func(body string) {
		if err := os.WriteFile(GlobalPath(), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("")
	if got := SnapshotClaudeSandbox(project); got.Network != "off" || len(got.AllowHosts) != 0 {
		t.Fatalf("default network must be off, got %+v", got)
	}
	write("[claude_sandbox]\nnetwork = \"allowlist\"\nallow_hosts = [\"github.com\", \".npmjs.org\", \"*\", \"https://x\"]\n")
	got := SnapshotClaudeSandbox(project)
	if got.Network != "allowlist" || len(got.AllowHosts) != 2 || got.Note == "" {
		t.Fatalf("allowlist with two valid hosts and a note for the invalid ones, got %+v", got)
	}
	write("[claude_sandbox]\nnetwork = \"open\"\n[claude_sandbox.projects.\"" + project + "\"]\nnetwork = \"off\"\n")
	if got := SnapshotClaudeSandbox(project); got.Network != "off" {
		t.Fatalf("project override must win, got %+v", got)
	}
	write("[claude_sandbox]\nnetwork = \"wide\"\n")
	if got := SnapshotClaudeSandbox(project); got.Network != "off" || got.Note == "" {
		t.Fatalf("junk network must fail closed with a note, got %+v", got)
	}
}

// Nested project overrides must resolve the same way every time: the longest
// path wins, a child that sets only network inherits mode from its parent, and
// allow_hosts accumulate in path order. Map iteration order is random, so the
// check repeats.
func TestClaudeSandboxNestedProjectsAreDeterministic(t *testing.T) {
	t.Setenv("COMMANDEM_SUPPORT_DIR", t.TempDir())
	root, _ := filepath.EvalSymlinks(t.TempDir())
	parent := filepath.Join(root, "parent")
	child := filepath.Join(parent, "child")
	grand := filepath.Join(child, "grand")
	if err := os.MkdirAll(grand, 0o700); err != nil {
		t.Fatal(err)
	}
	body := "[claude_sandbox.projects.\"" + parent + "\"]\nmode = \"off\"\nnetwork = \"allowlist\"\nallow_hosts = [\"a.example\"]\n" +
		"[claude_sandbox.projects.\"" + child + "\"]\nnetwork = \"allowlist\"\nallow_hosts = [\"b.example\"]\n" +
		"[claude_sandbox.projects.\"" + grand + "\"]\nmode = \"on\"\n"
	if err := os.WriteFile(GlobalPath(), []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 20; i++ {
		inChild := SnapshotClaudeSandbox(child)
		if inChild.Mode != "off" || inChild.Source != "project "+parent || inChild.Network != "allowlist" ||
			strings.Join(inChild.AllowHosts, ",") != "a.example,b.example" {
			t.Fatalf("run %d: child inherits the parent's mode and accumulates hosts, got %+v", i, inChild)
		}
		if g := SnapshotClaudeSandbox(grand); g.Mode != "on" || g.Network != "allowlist" || strings.Join(g.AllowHosts, ",") != "a.example,b.example" {
			t.Fatalf("run %d: grandchild sets mode and inherits the rest, got %+v", i, g)
		}
		if p := SnapshotClaudeSandbox(parent); p.Mode != "off" || strings.Join(p.AllowHosts, ",") != "a.example" {
			t.Fatalf("run %d: parent got %+v", i, p)
		}
	}
}

// Two keys that canonicalize to one path (a symlink spelling and a trailing
// slash) must not be ordered by map order: they disagree here, so the lookup
// is refused, stays confined, and gives the same answer every time.
func TestClaudeSandboxDuplicateCanonicalKeysAreRefused(t *testing.T) {
	t.Setenv("COMMANDEM_SUPPORT_DIR", t.TempDir())
	root, _ := filepath.EvalSymlinks(t.TempDir())
	real := filepath.Join(root, "real")
	link := filepath.Join(root, "link")
	if err := os.MkdirAll(real, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(real, link); err != nil {
		t.Fatal(err)
	}
	body := "[claude_sandbox.projects.\"" + link + "\"]\nmode = \"off\"\n" +
		"[claude_sandbox.projects.\"" + real + "/\"]\nmode = \"on\"\nnetwork = \"open\"\n"
	if err := os.WriteFile(GlobalPath(), []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 300; i++ {
		got := SnapshotClaudeSandbox(real)
		if got.Lifted() || got.Network != "off" || got.Mode != "on" || !strings.Contains(got.Note, "conflicting") {
			t.Fatalf("lookup %d: want confined with a conflict note, got %+v", i, got)
		}
	}
	// Identical duplicates are not a conflict and apply once.
	body = "[claude_sandbox.projects.\"" + link + "\"]\nnetwork = \"allowlist\"\nallow_hosts = [\"a.example\"]\n" +
		"[claude_sandbox.projects.\"" + real + "\"]\nnetwork = \"allowlist\"\nallow_hosts = [\"a.example\"]\n"
	if err := os.WriteFile(GlobalPath(), []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 300; i++ {
		if got := SnapshotClaudeSandbox(real); got.Network != "allowlist" || strings.Join(got.AllowHosts, ",") != "a.example" || got.Note != "" {
			t.Fatalf("lookup %d: identical duplicates should apply once, got %+v", i, got)
		}
	}
}
