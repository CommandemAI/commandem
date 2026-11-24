package commitidentity

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/gitenvtest"
)

// TestMain scrubs git's hook-exported repo pins so these fixtures can never
// operate on the real repository when the suite runs under a git hook.
func TestMain(m *testing.M) {
	gitenvtest.Scrub()
	os.Exit(m.Run())
}

const (
	testLogin = "octo-owner"
	testID    = int64(4242)
	noreply   = "4242+octo-owner@users.noreply.github.com"
)

// isolate gives the test a private HOME and support directory, so neither the
// owner's settings nor the owner's global git config can be read or written.
func isolate(t *testing.T) string {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("COMMANDEM_SUPPORT_DIR", filepath.Join(home, "support"))
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	t.Setenv("GIT_CONFIG_GLOBAL", filepath.Join(home, ".gitconfig"))
	return home
}

func run(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

// repo makes a temp repository with one commit by firstEmail.
func repo(t *testing.T, firstEmail string) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "repo")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	run(t, dir, "init", "-q", "-b", "main")
	run(t, dir, "config", "user.name", "Fixture")
	commitAs(t, dir, firstEmail, "first")
	return dir
}

// commitAs commits with an explicit identity, bypassing hooks: it builds the
// fixture history, it is not the behavior under test.
func commitAs(t *testing.T, dir, email, msg string) {
	t.Helper()
	run(t, dir, "-c", "user.name=Fixture", "-c", "user.email="+email,
		"commit", "-q", "--no-verify", "--allow-empty", "-m", msg)
}

// tryCommit makes a normal commit (hooks run) under the repo's own config,
// optionally overriding the author email, and returns git's combined output.
func tryCommit(dir, overrideEmail string) (string, error) {
	args := []string{"-C", dir}
	if overrideEmail != "" {
		args = append(args, "-c", "user.email="+overrideEmail)
	}
	args = append(args, "commit", "-q", "--allow-empty", "-m", "work")
	out, err := exec.Command("git", args...).CombinedOutput()
	return string(out), err
}

func githubConfig() Config {
	return Config{Mode: ModeGitHubNoreply, GitHubLogin: testLogin, GitHubID: testID}
}

func TestResolveEachMode(t *testing.T) {
	off := false
	c := Config{Mode: ModeGitHubNoreply, Name: "Pen Name", GitHubLogin: testLogin, GitHubID: testID, Enforce: true,
		Email: "fleet@example.com",
		Projects: map[string]Override{
			"custom":   {Mode: ModeCustom, Email: "work@example.com"},
			"left":     {Mode: ModeLeave},
			"relaxed":  {Enforce: &off},
			"renamed":  {Name: "Other Name"},
			"fallback": {Mode: ModeCustom},
		}}
	cases := []struct {
		project string
		want    Effective
	}{
		{"plain", Effective{Mode: ModeGitHubNoreply, Name: "Pen Name", Email: noreply, Enforce: true, Source: "fleet"}},
		{"custom", Effective{Mode: ModeCustom, Name: "Pen Name", Email: "work@example.com", Enforce: true, Source: "project"}},
		{"left", Effective{Mode: ModeLeave, Source: "project"}},
		{"relaxed", Effective{Mode: ModeGitHubNoreply, Name: "Pen Name", Email: noreply, Enforce: false, Source: "project"}},
		{"renamed", Effective{Mode: ModeGitHubNoreply, Name: "Other Name", Email: noreply, Enforce: true, Source: "project"}},
		{"fallback", Effective{Mode: ModeCustom, Name: "Pen Name", Email: "fleet@example.com", Enforce: true, Source: "project"}},
	}
	for _, tc := range cases {
		if got := c.Resolve(tc.project); got != tc.want {
			t.Errorf("%s: got %+v, want %+v", tc.project, got, tc.want)
		}
	}
	if got := Default().Resolve("anything"); got.Mode != ModeLeave || got.Email != "" || got.Enforce {
		t.Errorf("the default must be leave with nothing to write: %+v", got)
	}
}

func TestValidate(t *testing.T) {
	bad := []Config{
		{Mode: "nonsense"},
		{Mode: ModeGitHubNoreply}, // no login or id
		{Mode: ModeGitHubNoreply, GitHubLogin: "a b", GitHubID: 1}, // not a login
		{Mode: ModeCustom}, // no email
		{Mode: ModeCustom, Email: "not-an-email"},
		{Mode: ModeLeave, Name: "Evil <x@y>"},
		{Mode: ModeLeave, Projects: map[string]Override{"p": {Mode: ModeGitHubNoreply}}},
		{Mode: ModeLeave, Projects: map[string]Override{"p": {Mode: ModeCustom}}},
		{Mode: ModeLeave, Projects: map[string]Override{"p": {Mode: "nope"}}},
	}
	for i, c := range bad {
		if err := c.Validate(); err == nil {
			t.Errorf("bad config %d passed validation: %+v", i, c)
		}
	}
	good := []Config{
		Default(),
		githubConfig(),
		{Mode: ModeCustom, Email: "me@example.com", Name: "Pen Name"},
		{Mode: ModeLeave, Projects: map[string]Override{"p": {Mode: ModeCustom, Email: "p@example.com"}}},
	}
	for i, c := range good {
		if err := c.Validate(); err != nil {
			t.Errorf("good config %d refused: %v", i, err)
		}
	}
}

func TestSaveLoadAndFileSafety(t *testing.T) {
	isolate(t)
	if c, err := Load(); err != nil || c.Mode != ModeLeave {
		t.Fatalf("a missing file must read as leave: %+v %v", c, err)
	}
	on := true
	want := githubConfig()
	want.Name, want.Enforce = "Pen Name", true
	want.Projects = map[string]Override{"alpha": {Mode: ModeCustom, Email: "a@example.com", Enforce: &on}, "empty": {}}
	if err := Save(want); err != nil {
		t.Fatal(err)
	}
	got, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if got.Mode != ModeGitHubNoreply || got.FleetEmail() != noreply || got.Name != "Pen Name" || !got.Enforce {
		t.Fatalf("round trip lost the fleet default: %+v", got)
	}
	if o := got.Projects["alpha"]; o.Mode != ModeCustom || o.Email != "a@example.com" || o.Enforce == nil || !*o.Enforce {
		t.Fatalf("round trip lost the override: %+v", o)
	}
	if _, ok := got.Projects["empty"]; ok {
		t.Fatal("an empty override must not be stored")
	}
	if err := Save(Config{Mode: ModeCustom}); err == nil {
		t.Fatal("an invalid setting must not be saved")
	}

	// A file stamped newer than this build is read but never rewritten.
	newer := "schema_version = 99\nmode = \"custom\"\nemail = \"future@example.com\"\n"
	if err := os.WriteFile(Path(), []byte(newer), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := Save(githubConfig()); err == nil || !strings.Contains(err.Error(), "newer") {
		t.Fatalf("a newer-schema file must be refused: %v", err)
	}
	if b, _ := os.ReadFile(Path()); string(b) != newer {
		t.Fatal("the newer-schema file changed")
	}

	// A corrupt file is quarantined and read as the default.
	if err := os.WriteFile(Path(), []byte("mode = [broken"), 0o600); err != nil {
		t.Fatal(err)
	}
	if c, err := Load(); err != nil || c.Mode != ModeLeave {
		t.Fatalf("corrupt file: %+v %v", c, err)
	}
	if b, err := os.ReadFile(Path() + ".corrupt"); err != nil || string(b) != "mode = [broken" {
		t.Fatalf("corrupt bytes were not kept: %q %v", b, err)
	}
}

func TestPlanWritesNothingAndApplyWritesRepoLocalOnly(t *testing.T) {
	home := isolate(t)
	dir := repo(t, "old@example.com")
	run(t, dir, "config", "user.email", "old@example.com")
	c := githubConfig()
	c.Name, c.Enforce = "Pen Name", true
	targets := []Target{{Project: "alpha", Dir: dir}}

	rows := Plan(c, targets, false)
	if len(rows) != 1 {
		t.Fatalf("rows: %+v", rows)
	}
	r := rows[0]
	if r.EmailAction != "set" || r.NameAction != "set" || r.Hook != "install" || !r.Changes || r.Applied ||
		r.WantEmail != noreply || r.WantName != "Pen Name" || r.Kind != "project" {
		t.Fatalf("plan: %+v", r)
	}
	if r.CurrentEmail != "" {
		t.Fatalf("the current email must stay out of the plan unless asked for: %+v", r)
	}
	if got := Plan(c, targets, true)[0].CurrentEmail; got != "old@example.com" {
		t.Fatalf("show emails: %q", got)
	}
	if got := run(t, dir, "config", "--local", "--get", "user.email"); got != "old@example.com" {
		t.Fatalf("a plan must not write git config (user.email is %q)", got)
	}
	if _, err := os.Stat(filepath.Join(dir, ".git", "hooks", HookFile)); err == nil {
		t.Fatal("a plan must not install the hook")
	}

	applied := Apply(c, targets, false)[0]
	if !applied.Applied || applied.Error != "" {
		t.Fatalf("apply: %+v", applied)
	}
	if got := run(t, dir, "config", "--local", "--get", "user.email"); got != noreply {
		t.Fatalf("user.email after apply: %q", got)
	}
	if got := run(t, dir, "config", "--local", "--get", "user.name"); got != "Pen Name" {
		t.Fatalf("user.name after apply: %q", got)
	}
	if got := run(t, dir, "config", "--local", "--get", ConfigKey); got != noreply {
		t.Fatalf("%s after apply: %q", ConfigKey, got)
	}
	if b, err := os.ReadFile(filepath.Join(dir, ".git", "hooks", HookFile)); err != nil || string(b) != HookScript {
		t.Fatalf("hook after apply: %v", err)
	}
	if _, err := os.Stat(filepath.Join(home, ".gitconfig")); err == nil {
		t.Fatal("apply must never write global git config")
	}

	// Applying again is a no-op.
	again := Apply(c, targets, false)[0]
	if again.Changes || again.Applied || again.EmailAction != "ok" || again.NameAction != "ok" || again.Hook != "current" {
		t.Fatalf("second apply must find nothing to do: %+v", again)
	}
}

func TestCustomModeAndNoNameLeavesUserNameAlone(t *testing.T) {
	isolate(t)
	dir := repo(t, "old@example.com")
	run(t, dir, "config", "user.name", "Kept Name")
	c := Config{Mode: ModeCustom, Email: "me@example.com"}
	r := Apply(c, []Target{{Project: "alpha", Dir: dir}}, false)[0]
	if r.EmailAction != "set" || r.NameAction != "none" || r.Hook != "none" || !r.Applied {
		t.Fatalf("custom apply: %+v", r)
	}
	if got := run(t, dir, "config", "--local", "--get", "user.email"); got != "me@example.com" {
		t.Fatalf("user.email: %q", got)
	}
	if got := run(t, dir, "config", "--local", "--get", "user.name"); got != "Kept Name" {
		t.Fatalf("user.name must be left alone without a chosen name: %q", got)
	}
}

func TestLeaveModeTouchesNothing(t *testing.T) {
	isolate(t)
	dir := repo(t, "old@example.com")
	run(t, dir, "config", "user.email", "old@example.com")
	r := Apply(Default(), []Target{{Project: "alpha", Dir: dir}}, false)[0]
	if r.Changes || r.Applied || r.EmailAction != "none" || r.Hook != "none" {
		t.Fatalf("leave: %+v", r)
	}
	if got := run(t, dir, "config", "--local", "--get", "user.email"); got != "old@example.com" {
		t.Fatalf("leave changed user.email to %q", got)
	}
}

func TestHookRefusesWrongEmailAndAllowsRightOne(t *testing.T) {
	isolate(t)
	dir := repo(t, noreply)
	c := githubConfig()
	c.Enforce = true
	if r := Apply(c, []Target{{Project: "alpha", Dir: dir}}, false)[0]; !r.Applied || r.Hook != "install" {
		t.Fatalf("apply: %+v", r)
	}

	out, err := tryCommit(dir, "personal@example.com")
	if err == nil {
		t.Fatalf("a commit under another email must be refused; git said:\n%s", out)
	}
	for _, want := range []string{"commandem", "personal@example.com", noreply, "git config user.email"} {
		if !strings.Contains(out, want) {
			t.Errorf("refusal must name %q so the fix is plain:\n%s", want, out)
		}
	}
	if strings.Contains(out, "—") {
		t.Errorf("no em-dashes in user-facing text:\n%s", out)
	}
	if n := run(t, dir, "rev-list", "--count", "HEAD"); n != "1" {
		t.Fatalf("the refused commit landed anyway (%s commits)", n)
	}

	if out, err := tryCommit(dir, ""); err != nil {
		t.Fatalf("a commit under the chosen identity must pass: %v\n%s", err, out)
	}
	// Email addresses compare without regard to case.
	if out, err := tryCommit(dir, strings.ToUpper(noreply)); err != nil {
		t.Fatalf("case must not matter: %v\n%s", err, out)
	}
	if n := run(t, dir, "rev-list", "--count", "HEAD"); n != "3" {
		t.Fatalf("want 3 commits, got %s", n)
	}
}

func TestEnforcementIsSkippablePerProject(t *testing.T) {
	isolate(t)
	dir := repo(t, noreply)
	targets := []Target{{Project: "alpha", Dir: dir}}
	c := githubConfig()
	c.Enforce = true
	Apply(c, targets, false)
	if _, err := tryCommit(dir, "personal@example.com"); err == nil {
		t.Fatal("precondition: the hook must refuse before the project opts out")
	}

	off := false
	c.Projects = map[string]Override{"alpha": {Enforce: &off}}
	plan := Plan(c, targets, false)[0]
	if plan.Hook != "remove" || !plan.Changes {
		t.Fatalf("opting out must plan to remove our hook: %+v", plan)
	}
	if r := Apply(c, targets, false)[0]; !r.Applied || r.Error != "" {
		t.Fatalf("apply opt-out: %+v", r)
	}
	if _, err := os.Stat(filepath.Join(dir, ".git", "hooks", HookFile)); err == nil {
		t.Fatal("our hook is still installed after the project opted out")
	}
	if out, err := exec.Command("git", "-C", dir, "config", "--local", "--get", ConfigKey).Output(); err == nil {
		t.Fatalf("%s still set: %s", ConfigKey, out)
	}
	if out, err := tryCommit(dir, "personal@example.com"); err != nil {
		t.Fatalf("an opted-out project must not be checked: %v\n%s", err, out)
	}
}

func TestForeignHookIsRefusedAndKept(t *testing.T) {
	isolate(t)
	dir := repo(t, noreply)
	hook := filepath.Join(dir, ".git", "hooks", HookFile)
	foreign := "#!/bin/sh\n# the owner's own pre-commit\nexit 0\n"
	if err := os.MkdirAll(filepath.Dir(hook), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(hook, []byte(foreign), 0o755); err != nil {
		t.Fatal(err)
	}
	c := githubConfig()
	c.Enforce = true
	r := Apply(c, []Target{{Project: "alpha", Dir: dir}}, false)[0]
	if r.Hook != "foreign" || r.HookNote == "" {
		t.Fatalf("a foreign pre-commit must be reported, not replaced: %+v", r)
	}
	if b, _ := os.ReadFile(hook); string(b) != foreign {
		t.Fatal("the foreign hook was changed")
	}
	// The identity itself is still applied; only enforcement is withheld.
	if got := run(t, dir, "config", "--local", "--get", "user.email"); got != noreply {
		t.Fatalf("user.email: %q", got)
	}
	// The expected address is recorded all the same, so the owner's hook
	// can chain `commandem identity --check` (CheckCommit).
	if got := run(t, dir, "config", "--local", "--get", ConfigKey); got != noreply {
		t.Fatalf("%s with a foreign hook: %q", ConfigKey, got)
	}
	t.Setenv("GIT_AUTHOR_EMAIL", "personal@example.com")
	if ok, want, have := CheckCommit(dir); ok || want != noreply || have != "personal@example.com" {
		t.Fatalf("chained check must refuse another email: %v %q %q", ok, want, have)
	}
	t.Setenv("GIT_AUTHOR_EMAIL", strings.ToUpper(noreply))
	if ok, _, _ := CheckCommit(dir); !ok {
		t.Fatal("chained check must allow the chosen email")
	}
	os.Unsetenv("GIT_AUTHOR_EMAIL")
	if ok, want, _ := CheckCommit(repo(t, "x@example.com")); !ok || want != "" {
		t.Fatal("a repository that is not held to an identity must pass")
	}
	// Turning enforcement off never removes someone else's hook either.
	c.Enforce = false
	if r := Apply(c, []Target{{Project: "alpha", Dir: dir}}, false)[0]; r.Hook != "none" {
		t.Fatalf("disable with a foreign hook: %+v", r)
	}
	if b, _ := os.ReadFile(hook); string(b) != foreign {
		t.Fatal("the foreign hook was removed or changed on disable")
	}
}

func TestOutdatedHookUpdatesInPlace(t *testing.T) {
	isolate(t)
	dir := repo(t, noreply)
	hook := filepath.Join(dir, ".git", "hooks", HookFile)
	if err := os.MkdirAll(filepath.Dir(hook), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(hook, []byte("#!/bin/sh\n# "+HookMarker+" OLD\nexit 0\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	c := githubConfig()
	c.Enforce = true
	targets := []Target{{Project: "alpha", Dir: dir}}
	if r := Plan(c, targets, false)[0]; r.Hook != "update" {
		t.Fatalf("stale marked copy: %+v", r)
	}
	Apply(c, targets, false)
	if b, _ := os.ReadFile(hook); string(b) != HookScript {
		t.Fatal("update in place did not land the current script")
	}
}

func TestCustomHooksPathIsNotWritten(t *testing.T) {
	isolate(t)
	dir := repo(t, noreply)
	run(t, dir, "config", "core.hooksPath", ".husky")
	c := githubConfig()
	c.Enforce = true
	r := Apply(c, []Target{{Project: "alpha", Dir: dir}}, false)[0]
	if r.Hook != "unsupported" || r.HookNote == "" {
		t.Fatalf("core.hooksPath: %+v", r)
	}
	if _, err := os.Stat(filepath.Join(dir, ".husky")); err == nil {
		t.Fatal("nothing may be written into the repository's own hooks folder")
	}
	if _, err := os.Stat(filepath.Join(dir, ".git", "hooks", HookFile)); err == nil {
		t.Fatal("a hook git would ignore was installed")
	}
}

func TestWorkbenchSharesItsBaseRepository(t *testing.T) {
	isolate(t)
	dir := repo(t, noreply)
	wb := filepath.Join(filepath.Dir(dir), "wb")
	run(t, dir, "worktree", "add", "-q", "-b", "lane", wb)
	c := githubConfig()
	c.Enforce = true
	// Listed workbench first: the base checkout must still own the writes.
	rows := Apply(c, []Target{{Project: "alpha-wb", Dir: wb}, {Project: "alpha", Dir: dir}}, false)
	if rows[0].Kind != "workbench" || rows[0].SharedWith != "alpha" || rows[0].Changes || rows[0].Applied {
		t.Fatalf("workbench row: %+v", rows[0])
	}
	if rows[1].Kind != "project" || !rows[1].Applied || rows[1].Hook != "install" {
		t.Fatalf("base row: %+v", rows[1])
	}
	// The shared config and hook hold the workbench to the identity too.
	if got := run(t, wb, "config", "--get", "user.email"); got != noreply {
		t.Fatalf("workbench user.email: %q", got)
	}
	if _, err := tryCommit(wb, "personal@example.com"); err == nil {
		t.Fatal("a wrong-email commit in the workbench must be refused")
	}
	if out, err := tryCommit(wb, ""); err != nil {
		t.Fatalf("a right-email commit in the workbench must pass: %v\n%s", err, out)
	}
}

func TestSkippedTargets(t *testing.T) {
	isolate(t)
	plain := t.TempDir()
	dir := repo(t, noreply)
	sub := filepath.Join(dir, "sub")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	c := githubConfig()
	rows := Apply(c, []Target{
		{Project: "gone", Dir: filepath.Join(plain, "missing")},
		{Project: "plain", Dir: plain},
		{Project: "sub", Dir: sub},
	}, false)
	for i, want := range []string{"folder not found", "not a git repository", "not the root of its git repository"} {
		if rows[i].Skipped != want || rows[i].Applied || rows[i].Changes {
			t.Errorf("%s: %+v, want skipped %q", rows[i].Project, rows[i], want)
		}
	}
	if out, err := exec.Command("git", "-C", dir, "config", "--local", "--get", "user.email").Output(); err == nil {
		t.Fatalf("a project inside a larger repository must not configure that repository: %s", out)
	}
}

func TestScanCountsOtherAuthors(t *testing.T) {
	isolate(t)
	dir := repo(t, noreply) // 1 commit by the chosen identity
	commitAs(t, dir, "personal@example.com", "two")
	commitAs(t, dir, "Personal@Example.com", "three") // same address, other case
	commitAs(t, dir, "third@example.com", "four")
	commitAs(t, dir, strings.ToUpper(noreply), "five")
	head := run(t, dir, "rev-parse", "HEAD")
	targets := []Target{{Project: "alpha", Dir: dir}}

	s := Scan(githubConfig(), targets, false)[0]
	if s.Commits != 5 || s.Authors != 3 || s.OtherCommits == nil || *s.OtherCommits != 3 ||
		s.OtherAuthors == nil || *s.OtherAuthors != 2 || s.Branch != "main" {
		t.Fatalf("scan: %+v", s)
	}
	if s.Emails != nil {
		t.Fatalf("emails must stay out of the result unless asked for: %+v", s.Emails)
	}
	shown := Scan(githubConfig(), targets, true)[0]
	if shown.Emails["personal@example.com"] != 2 || shown.Emails["third@example.com"] != 1 || shown.Emails[noreply] != 2 {
		t.Fatalf("show emails: %+v", shown.Emails)
	}
	if got := shown.SortedEmails(); len(got) != 3 || got[2] != "third@example.com" {
		t.Fatalf("sorted emails: %v", got)
	}

	// With no identity chosen there is nothing to compare against.
	none := Scan(Default(), targets, false)[0]
	if none.Commits != 5 || none.Authors != 3 || none.OtherCommits != nil {
		t.Fatalf("scan under leave: %+v", none)
	}
	if got := run(t, dir, "rev-parse", "HEAD"); got != head {
		t.Fatal("a scan must not rewrite history")
	}
}

func TestGlobalConfigOnlyThroughApplyGlobal(t *testing.T) {
	home := isolate(t)
	c := githubConfig()
	c.Name = "Pen Name"
	plan := ApplyGlobal(c, false)
	if plan.EmailAction != "set" || plan.NameAction != "set" || plan.Applied {
		t.Fatalf("global plan: %+v", plan)
	}
	if _, err := os.Stat(filepath.Join(home, ".gitconfig")); err == nil {
		t.Fatal("a global plan must not write")
	}
	if got := ApplyGlobal(c, true); !got.Applied || got.Error != "" {
		t.Fatalf("global apply: %+v", got)
	}
	out, err := exec.Command("git", "config", "--global", "--get", "user.email").Output()
	if err != nil || strings.TrimSpace(string(out)) != noreply {
		t.Fatalf("global user.email: %q %v", out, err)
	}
	if got := ApplyGlobal(Default(), true); got.Applied || got.EmailAction != "none" {
		t.Fatalf("leave must not touch global config: %+v", got)
	}
}

func TestDetectGitHubUsesThePinnedBinary(t *testing.T) {
	isolate(t)
	bin := filepath.Join(t.TempDir(), "gh")
	script := "#!/bin/sh\n[ \"$1 $2\" = \"api user\" ] || exit 9\necho '4242 octo-owner'\n"
	if err := os.WriteFile(bin, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("COMMANDEM_GH_BIN", bin)
	login, id, err := DetectGitHub(context.Background())
	if err != nil || login != testLogin || id != testID {
		t.Fatalf("detect: %q %d %v", login, id, err)
	}
	if got := NoreplyEmail(id, login); got != noreply {
		t.Fatalf("noreply address: %q", got)
	}
	if err := os.WriteFile(bin, []byte("#!/bin/sh\necho 'not what we asked for'\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if _, _, err := DetectGitHub(context.Background()); err == nil {
		t.Fatal("a malformed answer must be an error, never a guessed address")
	}
	t.Setenv("COMMANDEM_GH_BIN", filepath.Join(t.TempDir(), "absent"))
	if _, _, err := DetectGitHub(context.Background()); err == nil {
		t.Fatal("a missing gh must be an error")
	}
}

func TestDirectiveOverlay(t *testing.T) {
	c := githubConfig()
	c.Name = " Pen Name "
	if owned, hide, name := c.DirectiveOverlay(); !owned || !hide || name != "Pen Name" {
		t.Fatalf("github-noreply: %v %v %q", owned, hide, name)
	}
	custom := Config{Mode: ModeCustom, Email: "me@example.com"}
	if owned, hide, name := custom.DirectiveOverlay(); !owned || hide || name != "" {
		t.Fatalf("custom: %v %v %q", owned, hide, name)
	}
	if owned, _, _ := Default().DirectiveOverlay(); owned {
		t.Fatal("leave must not own the directive")
	}
}
