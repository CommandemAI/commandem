package policy

import (
	"os"
	"path/filepath"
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
