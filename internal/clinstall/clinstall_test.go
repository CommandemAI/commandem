package clinstall

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func yes(string) bool { return true }

func TestChooseTargetPrefersFirstWritableOnPath(t *testing.T) {
	home := "/Users/x"
	got := ChooseTarget([]string{"/usr/bin", "/usr/local/bin", "/opt/homebrew/bin"}, home, yes)
	if got.Dir != "/opt/homebrew/bin" || !got.OnPath {
		t.Fatalf("got %+v", got)
	}
	// Homebrew not writable: fall to /usr/local/bin.
	got = ChooseTarget([]string{"/opt/homebrew/bin", "/usr/local/bin"}, home,
		func(d string) bool { return d == "/usr/local/bin" })
	if got.Dir != "/usr/local/bin" {
		t.Fatalf("got %+v", got)
	}
}

func TestChooseTargetSkipsWritableDirOffPath(t *testing.T) {
	got := ChooseTarget([]string{"/usr/bin"}, "/Users/x", yes)
	if got.Dir != "/Users/x/.local/bin" || got.OnPath || !strings.Contains(got.ShellLine, ".local/bin") {
		t.Fatalf("got %+v", got)
	}
}

func TestChooseTargetLocalBinOnPathNeedsNoShellLine(t *testing.T) {
	got := ChooseTarget([]string{"/Users/x/.local/bin"}, "/Users/x", func(string) bool { return false })
	if got.Dir != "/Users/x/.local/bin" || !got.OnPath || got.ShellLine != "" {
		t.Fatalf("got %+v", got)
	}
}

func fakeApp(t *testing.T, name string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), name+".app", "Contents", "Helpers", "commandem")
	os.MkdirAll(filepath.Dir(p), 0o755)
	os.WriteFile(p, []byte("#!/bin/sh\n"), 0o755)
	return p
}

func TestInstallCreatesLinkAndReplacesOtherBundleLink(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "bin") // does not exist yet
	a, b := fakeApp(t, "A"), fakeApp(t, "B")
	link, err := Install(dir, a)
	if err != nil {
		t.Fatal(err)
	}
	if d, _ := os.Readlink(link); d != a {
		t.Fatalf("link -> %s", d)
	}
	if _, err := Install(dir, b); err != nil {
		t.Fatalf("replace own link: %v", err)
	}
	if d, _ := os.Readlink(link); d != b {
		t.Fatalf("not replaced: %s", d)
	}
}

func TestInstallRefusesForeignFileAndForeignLink(t *testing.T) {
	src := fakeApp(t, "A")
	dir := t.TempDir()
	link := filepath.Join(dir, LinkName)
	os.WriteFile(link, []byte("mine"), 0o755)
	if _, err := Install(dir, src); err == nil {
		t.Fatal("overwrote a real file")
	}
	if b, _ := os.ReadFile(link); string(b) != "mine" {
		t.Fatal("file changed")
	}
	os.Remove(link)
	goBin := filepath.Join(t.TempDir(), "go", "bin", "commandem")
	os.MkdirAll(filepath.Dir(goBin), 0o755)
	os.WriteFile(goBin, nil, 0o755)
	os.Symlink(goBin, link)
	if _, err := Install(dir, src); err == nil {
		t.Fatal("replaced a link to a go install copy")
	}
	if d, _ := os.Readlink(link); d != goBin {
		t.Fatal("link changed")
	}
}

func TestInstallRefusesNonBundleSource(t *testing.T) {
	if _, err := Install(t.TempDir(), "/Users/x/go/bin/commandem"); err == nil {
		t.Fatal("linked a non-bundle binary")
	}
}

func TestUninstallOnlyOwnLink(t *testing.T) {
	src := fakeApp(t, "A")
	dir := t.TempDir()
	if ok, err := Uninstall(dir); ok || err != nil {
		t.Fatalf("absent: %v %v", ok, err)
	}
	Install(dir, src)
	if ok, err := Uninstall(dir); !ok || err != nil {
		t.Fatalf("own: %v %v", ok, err)
	}
	link := filepath.Join(dir, LinkName)
	os.WriteFile(link, []byte("x"), 0o755)
	if ok, err := Uninstall(dir); ok || err == nil {
		t.Fatal("removed a foreign file")
	}
	if _, err := os.Stat(link); err != nil {
		t.Fatal("foreign file gone")
	}
}

func TestResolveStates(t *testing.T) {
	src := fakeApp(t, "A")
	mine, other := t.TempDir(), t.TempDir()
	if s := Resolve([]string{mine}, []string{mine}); s.State != StateNotInstalled {
		t.Fatalf("%+v", s)
	}
	Install(mine, src)
	if s := Resolve([]string{mine}, []string{mine}); s.State != StateInstalled || s.Path != filepath.Join(mine, LinkName) || !s.OnPath {
		t.Fatalf("%+v", s)
	}
	os.WriteFile(filepath.Join(other, LinkName), []byte("x"), 0o755)
	s := Resolve([]string{other, mine}, []string{mine})
	if s.State != StateShadowed || s.Shadow != filepath.Join(other, LinkName) {
		t.Fatalf("%+v", s)
	}
	if s := Resolve([]string{"/nonexistent"}, []string{mine}); s.State != StateInstalled || s.OnPath {
		t.Fatalf("off path: %+v", s)
	}
}

func TestLoginPathOverride(t *testing.T) {
	t.Setenv("COMMANDEM_LOGIN_PATH", "/a:/b::/c/")
	got := LoginPath(t.Context(), 1)
	if strings.Join(got, ",") != "/a,/b,/c" {
		t.Fatalf("%v", got)
	}
}

func TestAssessDrift(t *testing.T) {
	dir := t.TempDir()
	bundled := filepath.Join(dir, "bundled")
	other := filepath.Join(dir, "other")
	os.WriteFile(bundled, []byte("b"), 0o755)
	os.WriteFile(other, []byte("o"), 0o755)
	ver := func(v string) func(string) string { return func(string) string { return v } }
	cases := []struct {
		name, active, av, want string
	}{
		{"same file same build", bundled, "g1", DriftNone},
		{"same file older build", bundled, "g0", DriftOlder},
		{"other file", other, "g1", DriftNotBundled},
		{"other file older build", other, "g0", DriftOlder},
		{"nothing on PATH", "", "", DriftMissing},
	}
	for _, c := range cases {
		got := Assess(Status{State: StateInstalled}, c.active, bundled, "g1", ver(c.av))
		if got.Drift != c.want {
			t.Errorf("%s: drift %q want %q (%+v)", c.name, got.Drift, c.want, got)
		}
		if (c.want != DriftNone) != (got.Advice != "") {
			t.Errorf("%s: advice %q", c.name, got.Advice)
		}
	}
}
