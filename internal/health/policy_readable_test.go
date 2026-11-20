package health

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/support"
)

func policyFixture(t *testing.T, global, project string) string {
	t.Helper()
	home := t.TempDir()
	state := filepath.Join(home, "state")
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("CFFIXED_USER_HOME", home)
	t.Setenv("COMMANDEM_HOME", state)
	t.Setenv("COMMANDEM_SUPPORT_DIR", state)
	if support.Dir() != state {
		t.Fatal("support dir escaped the private fixture; refusing to write the real policy.toml")
	}
	if global != "" {
		gp := support.Path("policy.toml")
		if err := os.MkdirAll(filepath.Dir(gp), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(gp, []byte(global), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	dir := t.TempDir()
	if project != "" {
		if err := os.WriteFile(filepath.Join(dir, "commandem.toml"), []byte(project), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func TestCheckPolicyReadable(t *testing.T) {
	cases := []struct {
		name, global, project string
		want                  Status
		mention               string
	}{
		{"nothing on disk is the shipped default", "", "", StatusPass, ""},
		{"valid files pass", "[policy]\n", "name = \"x\"\n", StatusPass, ""},
		{"malformed global policy is a fleet item, not a project failure", "this is = = not toml\n", "", StatusPass, ""},
		{"malformed project manifest fails", "", "name = \n[[", StatusFail, "commandem.toml"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dir := policyFixture(t, tc.global, tc.project)
			r := checkPolicyReadable(dir)
			if r.Name != "policy_readable" || r.Status != tc.want {
				t.Fatalf("got %s/%s (%s), want policy_readable/%s", r.Name, r.Status, r.Message, tc.want)
			}
			if tc.mention != "" && !strings.Contains(r.Message, tc.mention) {
				t.Errorf("message %q does not name %s", r.Message, tc.mention)
			}
			if tc.want == StatusFail && r.FixHint == "" {
				t.Error("a failing policy_readable check must say how to repair")
			}
		})
	}
}

func TestCheckPolicyReadableUnreadableFile(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root reads any file")
	}
	dir := policyFixture(t, "", "name = \"x\"\n")
	p := filepath.Join(dir, "commandem.toml")
	if err := os.Chmod(p, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(p, 0o644) })
	if r := checkPolicyReadable(dir); r.Status != StatusFail || !strings.Contains(r.Message, "cannot be read") {
		t.Fatalf("unreadable file: %s (%s)", r.Status, r.Message)
	}
}

// A malformed GLOBAL policy.toml is one fleet problem, not one per project
// (it raised ~80 attention entries). A project's own file stays per-project.
func TestPolicyReadableIgnoresTheGlobalFile(t *testing.T) {
	dir := policyFixture(t, "this is = = not toml\n", "name = \"x\"\n")
	if r := checkPolicyReadable(dir); r.Status != StatusPass {
		t.Fatalf("a bad global file must not fail the project check: %s (%s)", r.Status, r.Message)
	}
}

func TestPolicyReadableProjectHintSaysRepairNotMoveAside(t *testing.T) {
	dir := policyFixture(t, "", "name = \n[[")
	r := checkPolicyReadable(dir)
	if r.Status != StatusFail {
		t.Fatalf("malformed project manifest: %s", r.Status)
	}
	hint := strings.ToLower(r.FixHint)
	if !strings.Contains(hint, "repair") || strings.Contains(hint, "move it aside") || strings.Contains(hint, "moving") {
		t.Errorf("project hint must say repair the file, not move it aside: %q", r.FixHint)
	}
}

func TestFleetChecksReportAGlobalPolicyOnce(t *testing.T) {
	policyFixture(t, "this is = = not toml\n", "")
	got := FleetChecks()
	if len(got) != 1 || got[0].Name != "policy_readable" || got[0].Status != StatusFail {
		t.Fatalf("want exactly one failing policy_readable fleet item, got %+v", got)
	}
	if !strings.Contains(got[0].Message, "policy.toml") || got[0].FixHint == "" {
		t.Errorf("fleet item must name the file and a repair: %+v", got[0])
	}
	policyFixture(t, "[policy]\n", "")
	if got := FleetChecks(); len(got) != 1 || got[0].Status != StatusPass {
		t.Fatalf("a readable global file passes: %+v", got)
	}
}

func TestCheckPolicyReadableNamesConflictMarkersAndFallback(t *testing.T) {
	good := "name = \"x\"\n[policy]\ndeny = [\"make deploy\"]\n"
	bad := good + "<<<<<<< HEAD\n[[mission]]\nid = \"m-1\"\n=======\n[[mission]]\nid = \"m-2\"\n>>>>>>> f\n"

	dir := policyFixture(t, "", bad)
	r := checkPolicyReadable(dir)
	if r.Status != StatusFail || !strings.Contains(r.Message, "git conflict markers from a merge at lines 4-10") {
		t.Fatalf("no cache: %s %q", r.Status, r.Message)
	}
	if !strings.Contains(r.FixHint, "roadmap repair") {
		t.Errorf("fix hint = %q", r.FixHint)
	}

	dir = policyFixture(t, "", good)
	if r := checkPolicyReadable(dir); r.Status != StatusPass {
		t.Fatalf("good: %s %q", r.Status, r.Message)
	}
	if err := os.WriteFile(filepath.Join(dir, "commandem.toml"), []byte(bad), 0o644); err != nil {
		t.Fatal(err)
	}
	r = checkPolicyReadable(dir)
	if r.Status != StatusFail || !strings.Contains(r.Message, "last-known-good") || !strings.Contains(r.Message, "lines 4-10") {
		t.Fatalf("fallback must be a visible finding: %s %q", r.Status, r.Message)
	}
}
