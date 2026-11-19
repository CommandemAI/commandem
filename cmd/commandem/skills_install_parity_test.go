package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/recipehub"
	"github.com/CommandemAI/commandem/internal/support"
)

// userSkillFixture builds a source package and a private HOME.
func userSkillFixture(t *testing.T, body string) (src, home string) {
	t.Helper()
	home = t.TempDir()
	t.Setenv("HOME", home)
	src = filepath.Join(t.TempDir(), "demo")
	if err := os.MkdirAll(src, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(src, "SKILL.md"), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	return src, home
}

func runUserInstall(src string, o skillInstallOpts, stdin string) (code int, out, errOut string) {
	var ob, eb bytes.Buffer
	o.Out, o.Err = &ob, &eb
	o.In = strings.NewReader(stdin)
	if o.IsTTY == nil {
		o.IsTTY = func() bool { return false }
	}
	if o.Now == nil {
		o.Now = func() time.Time { return time.Date(2026, 11, 19, 12, 0, 0, 0, time.UTC) }
	}
	code = installSkillUserLevel(src, "demo", o)
	return code, ob.String(), eb.String()
}

func TestSkillInstallPreviewListsFilesSizesAndTarget(t *testing.T) {
	src, home := userSkillFixture(t, "# demo skill\n")
	code, out, _ := runUserInstall(src, skillInstallOpts{Yes: true}, "")
	if code != 0 {
		t.Fatalf("code %d: %s", code, out)
	}
	dest := filepath.Join(home, ".claude", "skills", "demo")
	for _, want := range []string{dest, "SKILL.md", "13 bytes"} {
		if !strings.Contains(out, want) {
			t.Errorf("preview missing %q:\n%s", want, out)
		}
	}
}

func TestSkillInstallRefusesWithoutTTYOrYes(t *testing.T) {
	src, home := userSkillFixture(t, "# demo\n")
	code, _, errOut := runUserInstall(src, skillInstallOpts{}, "y\n")
	if code == 0 || !strings.HasPrefix(errOut, "commandem: ") || !strings.Contains(errOut, "--yes") {
		t.Fatalf("expected refusal, got code %d err %q", code, errOut)
	}
	if _, err := os.Stat(filepath.Join(home, ".claude", "skills", "demo")); err == nil {
		t.Fatal("skill written despite refusal")
	}
}

func TestSkillInstallTTYPromptDeclineAndAccept(t *testing.T) {
	src, home := userSkillFixture(t, "# demo\n")
	tty := func() bool { return true }
	if code, _, _ := runUserInstall(src, skillInstallOpts{IsTTY: tty}, "n\n"); code == 0 {
		t.Fatal("declined prompt should not succeed")
	}
	if _, err := os.Stat(filepath.Join(home, ".claude", "skills", "demo")); err == nil {
		t.Fatal("written after decline")
	}
	if code, _, e := runUserInstall(src, skillInstallOpts{IsTTY: tty}, "y\n"); code != 0 {
		t.Fatalf("accepted prompt failed: %s", e)
	}
}

func TestSkillInstallOverwriteBacksUp(t *testing.T) {
	src, home := userSkillFixture(t, "# new\n")
	dest := filepath.Join(home, ".claude", "skills", "demo")
	os.MkdirAll(dest, 0o755)
	os.WriteFile(filepath.Join(dest, "SKILL.md"), []byte("# old\n"), 0o644)
	code, out, _ := runUserInstall(src, skillInstallOpts{Yes: true}, "")
	if code != 0 || !strings.Contains(out, "REPLACED") {
		t.Fatalf("code %d, no replace warning:\n%s", code, out)
	}
	bakDir := filepath.Join(support.Dir(), "skill-backups", "demo.bak-20261119-120000")
	bak, err := os.ReadFile(filepath.Join(bakDir, "SKILL.md"))
	if err != nil || string(bak) != "# old\n" {
		t.Fatalf("backup missing or wrong: %q %v", bak, err)
	}
	if !strings.Contains(out, bakDir) {
		t.Errorf("backup path not printed:\n%s", out)
	}
	// A backup inside the skills dir would load as a second skill.
	if strings.HasPrefix(bakDir, filepath.Join(home, ".claude", "skills")) {
		t.Fatalf("backup is under the skills directory: %s", bakDir)
	}
	if m, _ := filepath.Glob(dest + ".bak-*"); len(m) != 0 {
		t.Fatalf("stray backup beside the skill: %v", m)
	}
	if b, _ := os.ReadFile(filepath.Join(dest, "SKILL.md")); string(b) != "# new\n" {
		t.Fatalf("new content not installed: %q", b)
	}
}

// The real registry handler and the CLI must agree on the package hash.
func TestSkillInstallVerifiesRealRegistrySHA(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	st, _ := recipehub.Open(t.TempDir())
	md := "---\nname: demo\ndescription: d\n---\n# demo\n"
	if _, err := st.SubmitSkill("demo", md, "[[case]]\nprompt = \"x\"\nexpect_contains = [\"y\"]\n", "t", true, time.Now()); err != nil {
		t.Fatal(err)
	}
	if _, err := st.ModerateSkill("demo", true, true, "", time.Now()); err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(recipehub.Handler(st, "admin", 100, false, nil))
	defer srv.Close()
	t.Setenv("COMMANDEM_RECIPE_REGISTRY", srv.URL)
	_, _, cleanup, info, err := resolveSkillSourceInfo("demo")
	defer cleanup()
	if err != nil || !info.SHAChecked {
		t.Fatalf("real registry sha not verified: %v %+v", err, info)
	}
}

func registryServing(t *testing.T, sha string) {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		m := map[string]string{"slug": "demo", "skill_md": "# demo\n"}
		if sha != "" {
			m["sha256"] = sha
		}
		json.NewEncoder(w).Encode(m)
	}))
	t.Cleanup(srv.Close)
	t.Setenv("COMMANDEM_RECIPE_REGISTRY", srv.URL)
}

func TestSkillInstallRegistrySHAMismatchRefused(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	registryServing(t, strings.Repeat("0", 64))
	_, _, cleanup, _, err := resolveSkillSourceInfo("demo")
	defer cleanup()
	if err == nil || !strings.Contains(err.Error(), "sha256") {
		t.Fatalf("mismatch accepted: %v", err)
	}
}

func TestSkillInstallRegistrySHAMatchAndAbsent(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	// Compute the expected package hash the same way the CLI defines it.
	pkg := filepath.Join(t.TempDir(), "demo")
	os.MkdirAll(pkg, 0o755)
	os.WriteFile(filepath.Join(pkg, "SKILL.md"), []byte("# demo\n"), 0o644)
	want, _ := hashSkillDir(pkg)
	registryServing(t, want)
	dir, _, cleanup, info, err := resolveSkillSourceInfo("demo")
	if err != nil || !info.SHAChecked {
		t.Fatalf("matching sha not verified: %v %+v", err, info)
	}
	cleanup()
	_ = dir
	registryServing(t, "")
	dir, _, cleanup, info, err = resolveSkillSourceInfo("demo")
	defer cleanup()
	if err != nil || info.SHAChecked || !info.Registry {
		t.Fatalf("absent sha: %v %+v", err, info)
	}
	_, out, _ := runUserInstall(dir, skillInstallOpts{Yes: true, Info: info}, "")
	if !strings.Contains(out, "no sha256") || !strings.Contains(out, "UNVERIFIED") {
		t.Errorf("absent sha not reported:\n%s", out)
	}
}
