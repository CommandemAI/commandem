package acpagent

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestValidateRejectsBadProfiles(t *testing.T) {
	ok := Profile{Name: "mycli", Command: "mycli", Sandbox: SandboxConfined}
	if err := ok.Validate(); err != nil {
		t.Fatalf("valid profile rejected: %v", err)
	}
	cases := []Profile{
		{Name: "MyCLI", Command: "mycli", Sandbox: SandboxNone},                                            // uppercase
		{Name: "-mycli", Command: "mycli", Sandbox: SandboxNone},                                           // leading hyphen
		{Name: "mycli", Command: "", Sandbox: SandboxNone},                                                 // empty command
		{Name: "mycli", Command: "mycli", Sandbox: "unconfined"},                                           // unknown sandbox
		{Name: "mycli", Command: "mycli", Sandbox: ""},                                                     // no sandbox stated
		{Name: "mycli", Command: "mycli", Sandbox: SandboxNone, EgressHosts: []string{".example.com"}},     // egress without confinement
		{Name: "mycli", Command: "mycli", Sandbox: SandboxConfined, Env: map[string]string{"": "v"}},       // empty env key
		{Name: "mycli", Command: "mycli", Sandbox: SandboxConfined, Env: map[string]string{"K": "v\nX=1"}}, // newline injection
		{Name: "mycli", Command: "mycli\n", Sandbox: SandboxNone},                                          // newline in command
	}
	for i, c := range cases {
		if err := c.Validate(); err == nil {
			t.Fatalf("case %d: %+v should have been rejected", i, c)
		}
	}
}

func TestProfileRoundTrip(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	p := Profile{
		Name: "mycli", Label: "My CLI", Command: "/usr/local/bin/mycli",
		Args: []string{"--acp"}, Env: map[string]string{"MYCLI_HOME": "/tmp/mycli"},
		Sandbox: SandboxConfined, EgressHosts: []string{".example.com"},
	}
	if err := Save(p); err != nil {
		t.Fatal(err)
	}
	got, err := Get("mycli")
	if err != nil || !reflect.DeepEqual(got, p) {
		t.Fatalf("round trip: %#v %v", got, err)
	}
	st, err := os.Stat(path())
	if err != nil || st.Mode().Perm() != 0600 {
		t.Fatalf("permissions: %v %v", st, err)
	}
	p.Name = "other"
	p.Sandbox = SandboxNone
	p.EgressHosts = nil
	if err := Save(p); err != nil {
		t.Fatal(err)
	}
	ps, err := List()
	if err != nil || len(ps) != 2 || ps[0].Name != "mycli" || ps[1].Name != "other" {
		t.Fatalf("list: %+v %v", ps, err)
	}
	if err := Remove("mycli"); err != nil {
		t.Fatal(err)
	}
	if _, err := Get("mycli"); err == nil {
		t.Fatal("removed profile remains")
	}
	if ps, err := List(); err != nil || len(ps) != 1 {
		t.Fatalf("list after remove: %+v %v", ps, err)
	}
}

func TestSaveRefusesInvalidProfile(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	if err := Save(Profile{Name: "bad name", Command: "x", Sandbox: SandboxNone}); err == nil {
		t.Fatal("expected a validation error")
	}
	if ps, err := List(); err != nil || len(ps) != 0 {
		t.Fatalf("invalid save mutated the registry: %+v %v", ps, err)
	}
}

func TestLoadMissingFileIsEmptyRegistry(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	ps, err := Load()
	if err != nil || len(ps) != 0 {
		t.Fatalf("missing file: %+v %v", ps, err)
	}
}

func TestLoadRejectsCorruptFile(t *testing.T) {
	home := t.TempDir()
	t.Setenv("COMMANDEM_HOME", home)
	if err := os.MkdirAll(home, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, "acp_agents.toml"), []byte("not valid toml {{{"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(); err == nil {
		t.Fatal("expected a decode error")
	}
}

func TestPathResolvesAbsoluteAndPATH(t *testing.T) {
	dir := t.TempDir()
	exe := filepath.Join(dir, "fake-acp")
	if err := os.WriteFile(exe, []byte("#!/bin/sh\nexit 0\n"), 0700); err != nil {
		t.Fatal(err)
	}
	abs := Profile{Name: "a", Command: exe, Sandbox: SandboxNone}
	if abs.Path() != exe || !abs.Available() {
		t.Fatalf("absolute path: %q", abs.Path())
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	byName := Profile{Name: "b", Command: "fake-acp", Sandbox: SandboxNone}
	if !byName.Available() || !strings.HasSuffix(byName.Path(), "fake-acp") {
		t.Fatalf("PATH lookup: %q", byName.Path())
	}
	missing := Profile{Name: "c", Command: "definitely-not-on-path-xyz", Sandbox: SandboxNone}
	if missing.Available() || missing.Path() != "" {
		t.Fatalf("missing binary resolved: %q", missing.Path())
	}
}

func TestRoutingNameRoundTrip(t *testing.T) {
	if RoutingName("mycli") != "acp:mycli" {
		t.Fatalf("RoutingName: %q", RoutingName("mycli"))
	}
	name, ok := NameFromRouting("acp:mycli")
	if !ok || name != "mycli" {
		t.Fatalf("NameFromRouting: %q %v", name, ok)
	}
	if _, ok := NameFromRouting("acp:"); ok {
		t.Fatal("empty suffix should not resolve")
	}
	if _, ok := NameFromRouting("codex"); ok {
		t.Fatal("non-acp routing id should not resolve")
	}
}

// Proves: COMMANDEM_STANDARD_BIN_DIRS replaces the standard install folders
// (a test-only seam, like COMMANDEM_CLAUDE_BIN), and with it unset the real
// standard folders are still the ones searched.
func TestStandardExecutableDirsSeam(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)

	t.Setenv(StandardDirsEnv, "")
	os.Unsetenv(StandardDirsEnv)
	got := standardExecutableDirs()
	want := []string{filepath.Join(home, ".local", "bin"), "/opt/homebrew/bin", "/usr/local/bin"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("unset seam changed the product lookup: %v, want %v", got, want)
	}

	dir := t.TempDir()
	t.Setenv("PATH", t.TempDir())
	bin := filepath.Join(dir, "seam-only-cli")
	if err := os.WriteFile(bin, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	p := Profile{Name: "seam-only-cli", Command: "seam-only-cli"}
	if p.Path() != "" {
		t.Fatalf("resolved without the seam: %q", p.Path())
	}
	t.Setenv(StandardDirsEnv, dir)
	if got := standardExecutableDirs(); !reflect.DeepEqual(got, []string{dir}) {
		t.Fatalf("override dirs = %v", got)
	}
	if p.Path() != bin {
		t.Fatalf("override not honored: %q", p.Path())
	}
	// Set but empty: no standard folder is searched at all.
	t.Setenv(StandardDirsEnv, "")
	if got := standardExecutableDirs(); len(got) != 0 {
		t.Fatalf("empty override still searched %v", got)
	}
}
