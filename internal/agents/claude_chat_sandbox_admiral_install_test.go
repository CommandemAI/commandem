package agents

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/contract"
)

// Owner decision 2026-12-09 (Mission m-f3cedb8a): the Admiral lane may
// install the Commandem CLI (GOBIN) and app (/Applications/Commandem.app,
// including build.sh's Commandem.app.old.<pid> swap path). Only the Admiral
// gets these roots, and they are disclosed. Checked structurally: a test
// must never write the real /Applications.
func TestClaudeChatFloorAdmiralInstallRoots(t *testing.T) {
	skipUnlessDarwin(t, "the macOS sandbox-exec chat floor (PrepareClaudeChatSandbox builds no sandbox context off darwin)")
	resolve := func(p string) string {
		r, err := filepath.EvalSymlinks(p)
		if err != nil {
			t.Fatal(err)
		}
		return r
	}
	home, support, tmpBase := resolve(t.TempDir()), resolve(t.TempDir()), resolve(t.TempDir())
	t.Setenv("TMPDIR", resolve(t.TempDir()))
	t.Setenv("HOME", home)
	t.Setenv("COMMANDEM_HOME", support)
	t.Setenv("COMMANDEM_SUPPORT_DIR", support)
	t.Setenv("CLAUDE_CONFIG_DIR", "")
	t.Setenv("GOCACHE", "")
	t.Setenv("GOMODCACHE", "")
	gobin := filepath.Join(home, "go", "bin")
	t.Setenv("GOBIN", gobin)
	if err := os.MkdirAll(gobin, 0o755); err != nil {
		t.Fatal(err)
	}
	old := claudeScratchTmp
	claudeScratchTmp = tmpBase
	t.Cleanup(func() { claudeScratchTmp = old })
	work := filepath.Join(home, "Code", "proj")
	if err := os.MkdirAll(work, 0o700); err != nil {
		t.Fatal(err)
	}

	prepare := func(role contract.OperationalLaneRole) claudeChatSandbox {
		ctx, cleanup, err := PrepareClaudeChatSandbox(t.Context(), ChatOpts{WorkingDir: work, Mode: "default", LaneRole: role})
		if err != nil {
			t.Fatalf("prepare floor (%q): %v", role, err)
		}
		t.Cleanup(cleanup)
		return ctx.Value(claudeChatSandboxKey{}).(claudeChatSandbox)
	}
	hasRoot := func(p claudeChatSandbox, path string) bool {
		for _, r := range p.roots {
			if r == path {
				return true
			}
		}
		return false
	}
	allowed := func(p claudeChatSandbox, path string) bool {
		for _, a := range p.allows {
			if regexp.MustCompile(a).MatchString(path) {
				return true
			}
		}
		return false
	}
	installPaths := []string{
		"/Applications/Commandem.app",
		"/Applications/Commandem.app/Contents/MacOS/Commandem",
		"/Applications/Commandem.app.old.4242",
		"/Applications/Commandem.app.old.4242/Contents/Info.plist",
	}

	t.Run("admiral", func(t *testing.T) {
		p := prepare(contract.LaneRoleAdmiral)
		// Sandbox review 2026-12-09, finding 7: only the installed CLI and
		// the installer's staging folder, never the whole GOBIN (a planted
		// binary there runs unconfined later).
		bin := resolve(gobin)
		for _, path := range []string{filepath.Join(bin, "commandem"), filepath.Join(bin, ".commandem-install-ab12", "commandem")} {
			if err := floorCovers(p, path); err != nil {
				t.Errorf("admiral floor refused install path %s: %v", path, err)
			}
		}
		for _, path := range []string{filepath.Join(bin, "other"), filepath.Join(bin, "gopls"), filepath.Join(bin, "commandem-sweep")} {
			if err := floorCovers(p, path); err == nil {
				t.Errorf("admiral floor allowed %s", path)
			}
		}
		for _, path := range installPaths {
			if !allowed(p, path) {
				t.Errorf("admiral floor refuses install path %s", path)
			}
		}
		for _, path := range []string{"/Applications/Other.app", "/Applications/Commandem.appx", "/Applications/Commandem.app.old.x", "/Applications/x"} {
			if allowed(p, path) {
				t.Errorf("admiral floor allows unrelated path %s", path)
			}
		}
		if !strings.Contains(p.widened, "/Applications/Commandem.app") || !strings.Contains(p.widened, gobin) {
			t.Errorf("install roots not disclosed: %q", p.widened)
		}
	})
	for _, role := range []contract.OperationalLaneRole{contract.LaneRoleCoordinator, ""} {
		t.Run("not admiral "+string(role), func(t *testing.T) {
			p := prepare(role)
			if hasRoot(p, resolve(gobin)) || floorCovers(p, filepath.Join(resolve(gobin), "commandem")) == nil {
				t.Errorf("role %q got GOBIN", role)
			}
			for _, path := range installPaths {
				if allowed(p, path) {
					t.Errorf("role %q may write %s", role, path)
				}
			}
		})
	}
}
