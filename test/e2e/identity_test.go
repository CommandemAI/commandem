package e2e

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

type identityOut struct {
	Identity struct {
		Settings struct {
			Mode        string `json:"mode"`
			Name        string `json:"name"`
			GitHubLogin string `json:"github_login"`
			Enforce     bool   `json:"enforce"`
		} `json:"settings"`
		FleetEmail   string `json:"fleet_email"`
		NoreplyEmail string `json:"noreply_email"`
		Detected     *struct {
			Login string `json:"login"`
			ID    int64  `json:"id"`
			Email string `json:"email"`
		} `json:"detected"`
		Directive struct {
			Owned     bool   `json:"owned"`
			HideEmail bool   `json:"hide_email"`
			Pseudonym string `json:"pseudonym"`
		} `json:"directive"`
		Changed bool `json:"changed"`
		Saved   bool `json:"saved"`
		DryRun  bool `json:"dry_run"`
		Plan    []struct {
			Project      string `json:"project"`
			Kind         string `json:"kind"`
			WantEmail    string `json:"want_email"`
			EmailAction  string `json:"email_action"`
			NameAction   string `json:"name_action"`
			CurrentEmail string `json:"current_email"`
			Hook         string `json:"hook"`
			Changes      bool   `json:"changes"`
			Applied      bool   `json:"applied"`
		} `json:"plan"`
		Global *struct {
			EmailAction string `json:"email_action"`
			Applied     bool   `json:"applied"`
		} `json:"global"`
		Scan []struct {
			Project      string         `json:"project"`
			Commits      int            `json:"commits"`
			Authors      int            `json:"authors"`
			OtherCommits *int           `json:"other_commits"`
			Emails       map[string]int `json:"emails"`
		} `json:"scan"`
	} `json:"identity"`
}

const identityNoreply = "4242+octo-owner@users.noreply.github.com"

func identityDecode(t *testing.T, out string) identityOut {
	t.Helper()
	var r identityOut
	if err := json.Unmarshal([]byte(out), &r); err != nil {
		t.Fatalf("not JSON: %v\n%s", err, out)
	}
	return r
}

func identityGit(t *testing.T, home, dir string, args ...string) (string, error) {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
	cmd.Env = append(baseEnv(home), "GIT_CONFIG_NOSYSTEM=1")
	out, err := cmd.CombinedOutput()
	return strings.TrimSpace(string(out)), err
}

// `commandem identity`: the Commit identity setting, end to end against the
// real binary, temp repositories and a private HOME.
func TestIdentityVerb(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	alpha := c.gitRepo("alpha") // one commit by t@e.com, user.email t@e.com
	beta := c.gitRepo("beta")
	foreign := "#!/bin/sh\n# the owner's own pre-commit\nexit 0\n"
	betaHook := filepath.Join(beta, ".git", "hooks", "pre-commit")
	writeF(t, betaHook, foreign)
	if err := os.Chmod(betaHook, 0o755); err != nil {
		t.Fatal(err)
	}
	settings := supportPath(c.home, "commit-identity.toml")
	alphaHook := filepath.Join(alpha, ".git", "hooks", "pre-commit")

	// Default: mode leave, a plan with nothing to do, nothing written.
	out, errOut, code := c.run("identity", "--json")
	r := identityDecode(t, out)
	if code != 0 || errOut != "" || r.Identity.Settings.Mode != "leave" || !r.Identity.DryRun || len(r.Identity.Plan) != 2 {
		t.Fatalf("default: exit %d err=%q %+v", code, errOut, r.Identity)
	}
	for _, row := range r.Identity.Plan {
		if row.Changes || row.EmailAction != "none" || row.Hook != "none" {
			t.Fatalf("leave must plan nothing: %+v", row)
		}
	}
	if r.Identity.Directive.Owned {
		t.Fatal("leave must not own the privacy directive")
	}

	// Dry run of a real choice: shows the plan, saves and writes nothing.
	choose := []string{"identity", "--mode", "github-noreply", "--login", "octo-owner", "--id", "4242", "--name", "Pen Name", "--enforce", "on", "--json"}
	out, _, code = c.run(choose...)
	r = identityDecode(t, out)
	if code != 0 || !r.Identity.Changed || r.Identity.Saved || !r.Identity.DryRun || r.Identity.FleetEmail != identityNoreply {
		t.Fatalf("dry run: exit %d %+v", code, r.Identity)
	}
	if strings.Contains(out, "t@e.com") {
		t.Fatalf("the current email must stay out of --json unless --show-emails:\n%s", out)
	}
	var sawAlpha, sawBeta bool
	for _, row := range r.Identity.Plan {
		switch row.Project {
		case "alpha":
			sawAlpha = row.EmailAction == "set" && row.NameAction == "set" && row.Hook == "install" && row.WantEmail == identityNoreply && !row.Applied
		case "beta":
			sawBeta = row.EmailAction == "set" && row.Hook == "foreign"
		}
	}
	if !sawAlpha || !sawBeta {
		t.Fatalf("dry-run plan: %+v", r.Identity.Plan)
	}
	if _, err := os.Stat(settings); err == nil {
		t.Fatal("a dry run saved the setting")
	}
	if got, _ := identityGit(t, c.home, alpha, "config", "--local", "--get", "user.email"); got != "t@e.com" {
		t.Fatalf("a dry run wrote git config: %q", got)
	}
	if _, err := os.Stat(alphaHook); err == nil {
		t.Fatal("a dry run installed the hook")
	}

	// Bad input: a non-zero exit, the reason on stderr, clean stdout.
	for _, bad := range [][]string{
		{"identity", "--mode", "custom", "--json"},
		{"identity", "--mode", "nonsense", "--json"},
		{"identity", "--mode", "custom", "--email", "not-an-email", "--json"},
		{"identity", "--scan", "--apply", "--json"},
		{"identity", "--settings-only", "--json"},
		{"identity", "--clear", "--json"},
		{"identity", "--no-plan", "--apply", "--json"},
	} {
		out, errOut, code := c.run(bad...)
		if code == 0 || out != "" || !strings.HasPrefix(errOut, "commandem: ") {
			t.Fatalf("%v: exit %d out=%q err=%q", bad, code, out, errOut)
		}
	}

	// Refused inside an unattended agent run or a plugin when it would
	// write or disclose; the read-only plan stays available there.
	for _, marker := range []string{"COMMANDEM_AGENT_RUN=1", "COMMANDEM_PLUGIN=1"} {
		for _, args := range [][]string{append(append([]string{}, choose...), "--apply"), {"identity", "--scan", "--show-emails", "--json"}} {
			out, errOut, code := c.runEnv([]string{marker}, args...)
			if code == 0 || out != "" || !strings.Contains(errOut, "refused") {
				t.Fatalf("%s %v must be refused with clean stdout: exit %d out=%q err=%q", marker, args, code, out, errOut)
			}
		}
		if _, _, code := c.runEnv([]string{marker}, "identity", "--json"); code != 0 {
			t.Fatalf("%s: the read-only plan must still work (exit %d)", marker, code)
		}
	}
	if _, err := os.Stat(settings); err == nil {
		t.Fatal("a refused run saved the setting")
	}

	// --apply saves the setting and writes repo-local config and the hook.
	out, errOut, code = c.run(append(append([]string{}, choose...), "--apply")...)
	r = identityDecode(t, out)
	if code != 0 || !r.Identity.Saved || r.Identity.DryRun {
		t.Fatalf("apply: exit %d err=%q %+v", code, errOut, r.Identity)
	}
	if got, _ := identityGit(t, c.home, alpha, "config", "--local", "--get", "user.email"); got != identityNoreply {
		t.Fatalf("user.email after apply: %q", got)
	}
	if got, _ := identityGit(t, c.home, alpha, "config", "--local", "--get", "user.name"); got != "Pen Name" {
		t.Fatalf("user.name after apply: %q", got)
	}
	if b, err := os.ReadFile(alphaHook); err != nil || !strings.Contains(string(b), "commandem commit-identity pre-commit") {
		t.Fatalf("hook after apply: %v", err)
	}
	if b, _ := os.ReadFile(betaHook); string(b) != foreign {
		t.Fatal("the foreign pre-commit hook was changed")
	}
	if _, err := os.Stat(filepath.Join(c.home, ".gitconfig")); err == nil {
		t.Fatal("apply without --global wrote global git config")
	}

	// beta keeps its own pre-commit hook, so the owner chains --check: it
	// refuses another author email there and is silent on the chosen one.
	checkIn := func(dir, authorEmail string) (string, string, int) {
		cmd := exec.Command(binPath, "identity", "--check")
		cmd.Dir = dir
		cmd.Env = append(baseEnv(c.home), "GIT_AUTHOR_EMAIL="+authorEmail)
		var so, se strings.Builder
		cmd.Stdout, cmd.Stderr = &so, &se
		err := cmd.Run()
		code := 0
		if ee, ok := err.(*exec.ExitError); ok {
			code = ee.ExitCode()
		}
		return so.String(), se.String(), code
	}
	if out, errOut, code := checkIn(beta, "personal@example.com"); code != 1 || out != "" || !strings.Contains(errOut, "commit refused") {
		t.Fatalf("--check with another email: exit %d out=%q err=%q", code, out, errOut)
	}
	if out, errOut, code := checkIn(beta, identityNoreply); code != 0 || out != "" || errOut != "" {
		t.Fatalf("--check with the chosen email must be silent: exit %d out=%q err=%q", code, out, errOut)
	}

	// The hook refuses another author email and allows the chosen one.
	if msg, err := identityGit(t, c.home, alpha, "-c", "user.email=personal@example.com", "commit", "-q", "--allow-empty", "-m", "x"); err == nil ||
		!strings.Contains(msg, "commit refused") || !strings.Contains(msg, identityNoreply) {
		t.Fatalf("a wrong-email commit must be refused with the fix: %v\n%s", err, msg)
	}
	if msg, err := identityGit(t, c.home, alpha, "commit", "-q", "--allow-empty", "-m", "x"); err != nil {
		t.Fatalf("a right-email commit must pass: %v\n%s", err, msg)
	}

	// One source of truth: the privacy directive follows the setting, and
	// an edit that would contradict it is refused.
	out, _, _ = c.run("onboard", "--json")
	if !strings.Contains(out, `"hide_email": "true"`) || !strings.Contains(out, `"pseudonym": "Pen Name"`) {
		t.Fatalf("the privacy directive must follow the setting:\n%s", out)
	}
	if _, errOut, code := c.run("onboard", "--set", "privacy.hide_email=false"); code == 0 || !strings.Contains(errOut, "commandem identity") {
		t.Fatalf("turning hide_email off under github-noreply must be refused: exit %d %q", code, errOut)
	}
	if _, _, code := c.run("onboard", "--set", "privacy.pseudonym=New Name"); code != 0 {
		t.Fatalf("a pseudonym edit must write through: exit %d", code)
	}
	out, _, _ = c.run("identity", "--json")
	if r = identityDecode(t, out); r.Identity.Settings.Name != "New Name" || r.Identity.Directive.Pseudonym != "New Name" {
		t.Fatalf("pseudonym write-through: %+v", r.Identity)
	}

	// History check: counts only, emails only on request, no rewriting.
	head, _ := identityGit(t, c.home, alpha, "rev-parse", "HEAD")
	out, _, code = c.run("identity", "alpha", "--scan", "--json")
	r = identityDecode(t, out)
	if code != 0 || len(r.Identity.Scan) != 1 {
		t.Fatalf("scan: exit %d %+v", code, r.Identity)
	}
	s := r.Identity.Scan[0]
	if s.Commits != 2 || s.Authors != 2 || s.OtherCommits == nil || *s.OtherCommits != 1 || s.Emails != nil {
		t.Fatalf("scan counts: %+v", s)
	}
	if strings.Contains(out, "t@e.com") {
		t.Fatalf("author emails must stay out of --json unless --show-emails:\n%s", out)
	}
	out, _, _ = c.run("identity", "alpha", "--scan", "--show-emails", "--json")
	if r = identityDecode(t, out); r.Identity.Scan[0].Emails["t@e.com"] != 1 {
		t.Fatalf("--show-emails: %+v", r.Identity.Scan[0])
	}
	if after, _ := identityGit(t, c.home, alpha, "rev-parse", "HEAD"); after != head {
		t.Fatal("a scan rewrote history")
	}

	// A project can opt out of enforcement; our hook is removed.
	out, _, code = c.run("identity", "alpha", "--enforce", "off", "--apply", "--json")
	if r = identityDecode(t, out); code != 0 || !r.Identity.Saved || len(r.Identity.Plan) != 1 || r.Identity.Plan[0].Hook != "remove" || !r.Identity.Plan[0].Applied {
		t.Fatalf("project opt-out: exit %d %+v", code, r.Identity)
	}
	if _, err := os.Stat(alphaHook); err == nil {
		t.Fatal("our hook is still installed after the project opted out")
	}
	if msg, err := identityGit(t, c.home, alpha, "-c", "user.email=personal@example.com", "commit", "-q", "--allow-empty", "-m", "x"); err != nil {
		t.Fatalf("an opted-out project must not be checked: %v\n%s", err, msg)
	}

	// --detect reads the account from the pinned gh.
	gh := filepath.Join(c.home, "fake-gh")
	writeF(t, gh, "#!/bin/sh\n[ \"$1 $2\" = \"api user\" ] || exit 9\necho '77 other-login'\n")
	if err := os.Chmod(gh, 0o755); err != nil {
		t.Fatal(err)
	}
	out, _, code = c.runEnv([]string{"COMMANDEM_GH_BIN=" + gh}, "identity", "--detect", "--json")
	if r = identityDecode(t, out); code != 0 || r.Identity.Detected == nil || r.Identity.Detected.Email != "77+other-login@users.noreply.github.com" || r.Identity.Saved {
		t.Fatalf("detect: exit %d %+v", code, r.Identity)
	}

	// Global git config: planned only with --global, written only with
	// --global --apply.
	out, _, _ = c.run("identity", "--global", "--json")
	if r = identityDecode(t, out); r.Identity.Global == nil || r.Identity.Global.EmailAction != "set" || r.Identity.Global.Applied {
		t.Fatalf("global plan: %+v", r.Identity.Global)
	}
	if _, err := os.Stat(filepath.Join(c.home, ".gitconfig")); err == nil {
		t.Fatal("a global plan wrote global git config")
	}
	out, _, code = c.run("identity", "--global", "--apply", "--json")
	if r = identityDecode(t, out); code != 0 || r.Identity.Global == nil || !r.Identity.Global.Applied {
		t.Fatalf("global apply: exit %d %+v", code, r.Identity.Global)
	}
	if b, _ := os.ReadFile(filepath.Join(c.home, ".gitconfig")); !strings.Contains(string(b), identityNoreply) {
		t.Fatalf("global git config after --global --apply:\n%s", b)
	}

	// --no-plan shows the setting and inspects no repository.
	out, _, code = c.run("identity", "--no-plan", "--json")
	if r = identityDecode(t, out); code != 0 || r.Identity.Settings.Mode != "github-noreply" || r.Identity.Plan != nil || r.Identity.NoreplyEmail != identityNoreply {
		t.Fatalf("--no-plan: exit %d %+v", code, r.Identity)
	}

	// The human view names the plan and never uses an em-dash.
	out, _, code = c.run("identity")
	if code != 0 || !strings.Contains(out, "Commit identity") || !strings.Contains(out, "alpha") || strings.Contains(out, "—") {
		t.Fatalf("human view: exit %d\n%s", code, out)
	}
}
