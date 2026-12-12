package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/brief"

	"github.com/CommandemAI/commandem/internal/support"
)

// seedDirectiveSyncProject registers one real Git project with no CLAUDE.md
// yet, so it starts out of date, under a temp HOME's registry.
func seedDirectiveSyncProject(t *testing.T, name string) string {
	t.Helper()
	dir := t.TempDir()
	// The shared guidance writer refuses an unverifiable .git marker. Use a
	// real repository while keeping fixture config and hooks private.
	for _, args := range [][]string{
		{"init", "--quiet", "-b", "main", "--template=" + t.TempDir()},
		{"config", "--local", "core.hooksPath", t.TempDir()},
	} {
		cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
		cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL="+os.DevNull, "GIT_CONFIG_NOSYSTEM=1")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("fixture git %v: %v\n%s", args, err, out)
		}
	}
	if code, out := execVerb(t, "init", dir, "--name", name); code != 0 {
		t.Fatalf("init %s failed: %s", name, out)
	}
	if code, out := execVerb(t, "add", dir); code != 0 {
		t.Fatalf("add %s failed: %s", name, out)
	}
	return dir
}

// captureSender is a notifySender test double recording every call.
type captureSender struct {
	calls []string
}

func (c *captureSender) send(project, reason string) error {
	c.calls = append(c.calls, project+": "+reason)
	return nil
}

// TestCheckDirectiveSyncOffDoesNothing: directive_sync=off must never
// notify, apply, or write any state, even with an out-of-date project.
func TestCheckDirectiveSyncOffDoesNothing(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	dir := seedDirectiveSyncProject(t, "offproj")
	prefs, err := support.LoadPreferences()
	if err != nil {
		t.Fatal(err)
	}
	prefs.DirectiveSync = "off"
	if err := support.SavePreferences(prefs); err != nil {
		t.Fatal(err)
	}

	cs := &captureSender{}
	if err := checkDirectiveSync(cs.send); err != nil {
		t.Fatalf("checkDirectiveSync: %v", err)
	}
	if len(cs.calls) != 0 {
		t.Fatalf("send called %d times under off, want 0: %v", len(cs.calls), cs.calls)
	}
	if _, err := os.Stat(filepath.Join(dir, "CLAUDE.md")); !os.IsNotExist(err) {
		t.Fatal("off mode must never write CLAUDE.md")
	}
}

// TestCheckDirectiveSyncAskNotifiesOnceThenDedupes: the default "ask" mode
// raises exactly ONE notification for an out-of-date project, and a
// repeated tick against the SAME directive state (nothing changed) must
// not notify again -- the episode-dedup contract.
func TestCheckDirectiveSyncAskNotifiesOnceThenDedupes(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	seedDirectiveSyncProject(t, "askproj")
	// default pref is "ask"; no explicit set needed.

	cs := &captureSender{}
	if err := checkDirectiveSync(cs.send); err != nil {
		t.Fatalf("checkDirectiveSync (1st): %v", err)
	}
	if len(cs.calls) != 1 {
		t.Fatalf("send called %d times, want exactly 1: %v", len(cs.calls), cs.calls)
	}

	if err := checkDirectiveSync(cs.send); err != nil {
		t.Fatalf("checkDirectiveSync (2nd): %v", err)
	}
	if len(cs.calls) != 1 {
		t.Fatalf("send called %d times after a repeat tick with no change, want still 1: %v", len(cs.calls), cs.calls)
	}
}

func TestCheckDirectiveSyncAutoAppliesAndLogsActivity(t *testing.T) {
	f := guidanceContractNew(t)
	guidanceContractDirectiveChange(t, f)
	missing := seedDirectiveSyncProject(t, "missing")
	current := seedDirectiveSyncProject(t, "current")
	dirty := seedDirectiveSyncProject(t, "dirty")
	untracked := seedDirectiveSyncProject(t, "untracked")
	directives, _, err := brief.LoadOrScaffoldDirectives()
	if err != nil {
		t.Fatal(err)
	}
	write := func(dir, contents string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, "CLAUDE.md"), []byte(contents), 0600); err != nil {
			t.Fatal(err)
		}
	}
	read := func(dir string) string {
		t.Helper()
		data, err := os.ReadFile(filepath.Join(dir, "CLAUDE.md"))
		if err != nil {
			t.Fatal(err)
		}
		return string(data)
	}
	track := func(dir string) {
		t.Helper()
		guidanceContractGit(t, dir, "add", "--", "CLAUDE.md")
		guidanceContractGit(t, dir, "commit", "-qm", "guidance baseline")
	}
	currentBlock := brief.RenderBlock(brief.ComposeForProjectWithoutLessons("current", current, "", directives))
	write(current, currentBlock)
	track(current)
	write(dirty, f.original)
	track(dirty)
	dirtyBlock := "Local change\n" + f.original
	write(dirty, dirtyBlock)
	write(untracked, f.original)

	off := seedDirectiveSyncProject(t, "opted-out")
	write(off, f.original)
	track(off)
	manifest := filepath.Join(off, "commandem.toml")
	data, err := os.ReadFile(manifest)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(manifest, append([]byte("brief = 'off'\n"), data...), 0600); err != nil {
		t.Fatal(err)
	}
	public := seedDirectiveSyncProject(t, "public-remote")
	write(public, f.original)
	track(public)
	guidanceContractGit(t, public, "remote", "add", "origin", "https://github.com/CommandemAI/commandem.git")
	guidanceContractGit(t, f.dir, "remote", "set-url", "origin", "https://github.com/example/private.git")
	for _, dir := range []string{dirty, current, untracked, missing} {
		guidanceContractGit(t, dir, "remote", "add", "origin", "https://github.com/example/private.git")
	}
	gh := filepath.Join(strings.Split(os.Getenv("PATH"), ":")[0], "gh")
	if err := os.WriteFile(gh, []byte(`#!/bin/sh
case "$3" in
    example/private) printf '{"visibility":"PRIVATE"}\n';;
    commandemai/commandem) printf '{"visibility":"PUBLIC"}\n';;
    *) exit 1;;
esac
`), 0700); err != nil {
		t.Fatal(err)
	}
	linked := filepath.Join(t.TempDir(), "linked")
	guidanceContractGit(t, off, "worktree", "add", "--detach", linked)
	if code, out := execVerb(t, "init", linked, "--name", "linked-fixture"); code != 0 {
		t.Fatalf("init linked: %s", out)
	}
	if code, out := execVerb(t, "add", linked); code != 0 {
		t.Fatalf("add linked: %s", out)
	}
	cs := &captureSender{}
	if err := checkDirectiveSync(cs.send); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(read(f.dir), "Deliver the exact synthetic directive.") {
		t.Error("did not refresh clean tracked drift")
	}
	if read(current) != currentBlock || read(dirty) != dirtyBlock || read(untracked) != f.original {
		t.Error("current, dirty or untracked guidance changed")
	}
	if _, err := os.Stat(filepath.Join(missing, "CLAUDE.md")); !os.IsNotExist(err) {
		t.Error("auto created missing guidance")
	}
	if !strings.Contains(strings.Join(cs.calls, "\n"), "dirty_tracked_guidance") {
		t.Errorf("dirty guidance did not ask the owner: %v", cs.calls)
	}
	if read(off) != f.original || read(public) != f.original || read(linked) != f.original {
		t.Error("opted-out, remote or linked checkout was changed")
	}
	if !strings.Contains(strings.Join(cs.calls, "\n"), "Directives updated") {
		t.Errorf("missing auto-update summary: %v", cs.calls)
	}
	write(dirty, f.original)
	before := len(cs.calls)
	if err := checkDirectiveSync(cs.send); err != nil {
		t.Fatal(err)
	}
	if read(dirty) != f.original || len(cs.calls) != before {
		t.Error("same directive hash retried deferred work or sent another notice")
	}
	log, err := os.ReadFile(support.Path("directive_sync.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(log), "skipped (public_remote)") {
		t.Errorf("Log did not disclose the public skip: %s", log)
	}
	if !strings.Contains(string(log), guidanceContractProject) || strings.Contains(string(log), `"missing"`) ||
		strings.Contains(string(log), `"untracked"`) || strings.Contains(string(log), `"current"`) {
		t.Errorf("Log did not disclose only the project that was updated: %s", log)
	}
}

// TestCheckDirectiveSyncNoProjectsIsQuiet: an empty registry must never
// error or notify.
func TestCheckDirectiveSyncNoProjectsIsQuiet(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	cs := &captureSender{}
	if err := checkDirectiveSync(cs.send); err != nil {
		t.Fatalf("checkDirectiveSync: %v", err)
	}
	if len(cs.calls) != 0 {
		t.Fatalf("send called %d times with no registered projects, want 0", len(cs.calls))
	}
}

func TestCheckDirectiveSyncAutoRefusesAgentAndPlugin(t *testing.T) {
	for _, key := range []string{"COMMANDEM_AGENT_RUN", "COMMANDEM_PLUGIN"} {
		t.Run(key, func(t *testing.T) {
			f := guidanceContractNew(t)
			guidanceContractDirectiveChange(t, f)
			t.Setenv(key, "1")
			if err := checkDirectiveSync((&captureSender{}).send); err != nil {
				t.Fatal(err)
			}
			got, err := os.ReadFile(filepath.Join(f.dir, "CLAUDE.md"))
			if err != nil || string(got) != f.original {
				t.Fatalf("%s allowed an automatic write (read error: %v)", key, err)
			}
		})
	}
}

func TestCheckDirectiveSyncDirtySummaryAndSaveFailure(t *testing.T) {
	f := guidanceContractNew(t)
	dirty := func(dir string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, "CLAUDE.md"), []byte("Local change\n"+f.original), 0600); err != nil {
			t.Fatal(err)
		}
	}
	second := seedDirectiveSyncProject(t, "second-dirty-fixture")
	if err := os.WriteFile(filepath.Join(second, "CLAUDE.md"), []byte(f.original), 0600); err != nil {
		t.Fatal(err)
	}
	guidanceContractGit(t, second, "add", "CLAUDE.md")
	guidanceContractGit(t, second, "commit", "-qm", "synthetic baseline")
	for i, dir := range []string{f.dir, second} {
		guidanceContractGit(t, dir, "config", "remote.origin.url", fmt.Sprintf("https://github.com/example/private-%d.git", i))
		dirty(dir)
	}
	gh := filepath.Join(strings.Split(os.Getenv("PATH"), ":")[0], "gh")
	if err := os.WriteFile(gh, []byte("#!/bin/sh\nprintf '{\"visibility\":\"PRIVATE\"}\n'\n"), 0700); err != nil {
		t.Fatal(err)
	}
	guidanceContractDirectiveChange(t, f)
	statePath := support.Path(directiveSyncStateFile)
	if err := os.Mkdir(statePath, 0700); err != nil {
		t.Fatal(err)
	}
	cs := &captureSender{}
	for range 2 {
		if err := checkDirectiveSync(cs.send); err == nil {
			t.Error("expected state save error")
		}
	}
	if len(cs.calls) > 1 {
		t.Errorf("repeated owner notice while state cannot be saved: %v", cs.calls)
	}
	if err := os.Remove(statePath); err != nil {
		t.Fatal(err)
	}
	cs = &captureSender{}
	if err := checkDirectiveSync(cs.send); err != nil {
		t.Fatal(err)
	}
	if len(cs.calls) != 1 || !strings.Contains(cs.calls[0], guidanceContractProject) || !strings.Contains(cs.calls[0], "second-dirty-fixture") {
		t.Errorf("wanted one dirty-project summary naming both projects: %v", cs.calls)
	}
}
