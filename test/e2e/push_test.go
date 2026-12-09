package e2e

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// pushFixture is a registered repo with a local BARE remote named origin, so
// no test ever touches the network or a real remote. The repo's pre-push hook
// appends to hook.log, which is how a test sees that the hook really ran.
type pushFixture struct {
	c       *cli
	name    string
	repo    string
	bare    string
	hookLog string
	branch  string
}

func newPushFixture(t *testing.T, hookExit int) *pushFixture {
	t.Helper()
	c := newCLI(t)
	f := &pushFixture{c: c, name: "pushfix"}
	f.repo = c.gitRepo(f.name)
	f.bare = filepath.Join(c.home, "remotes", "origin.git")
	f.hookLog = filepath.Join(c.home, "hook.log")
	f.git(t, "", "init", "-q", "--bare", f.bare)
	f.git(t, f.repo, "remote", "add", "origin", f.bare)
	f.branch = strings.TrimSpace(f.git(t, f.repo, "symbolic-ref", "--short", "HEAD"))
	hook := "#!/bin/sh\necho ran >> " + f.hookLog + "\nexit " + string(rune('0'+hookExit)) + "\n"
	hp := filepath.Join(f.repo, ".git", "hooks", "pre-push")
	if err := os.WriteFile(hp, []byte(hook), 0o755); err != nil {
		t.Fatal(err)
	}
	return f
}

func (f *pushFixture) git(t *testing.T, dir string, args ...string) string {
	t.Helper()
	if dir != "" {
		args = append([]string{"-C", dir}, args...)
	}
	out, err := exec.Command("git", args...).CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return string(out)
}

func (f *pushFixture) remoteHas(t *testing.T, bare, branch string) bool {
	t.Helper()
	out, _ := exec.Command("git", "-C", bare, "rev-parse", "--verify", "--quiet", "refs/heads/"+branch).CombinedOutput()
	return strings.TrimSpace(string(out)) != ""
}

func (f *pushFixture) hookRan() bool {
	b, err := os.ReadFile(f.hookLog)
	return err == nil && strings.Contains(string(b), "ran")
}

func (f *pushFixture) run(extraEnv []string, args ...string) (string, string, int) {
	env := extraEnv
	return f.c.runEnv(env, args...)
}

type pushOut struct {
	Push struct {
		Outcome  string   `json:"outcome"`
		Rule     string   `json:"rule"`
		Reason   string   `json:"reason"`
		SHA      string   `json:"sha"`
		Pin      string   `json:"pin"`
		Executor string   `json:"executor"`
		Argv     []string `json:"argv"`
	} `json:"push"`
}

func parsePush(t *testing.T, out string) pushOut {
	t.Helper()
	var p pushOut
	if err := json.Unmarshal([]byte(out), &p); err != nil {
		t.Fatalf("push json: %v: %q", err, out)
	}
	return p
}

func TestPushHappyPathRunsTheHookAndWritesReceipt(t *testing.T) {
	t.Parallel()
	f := newPushFixture(t, 0)
	out, stderr, code := f.run(nil, "push", f.name, "--json")
	if code != 0 {
		t.Fatalf("push exit=%d stderr=%q out=%q", code, stderr, out)
	}
	p := parsePush(t, out)
	if p.Push.Outcome != "pushed" || p.Push.Pin != "new" {
		t.Fatalf("outcome: %+v", p.Push)
	}
	if !f.remoteHas(t, f.bare, f.branch) {
		t.Fatal("the branch did not reach the bare remote")
	}
	if !f.hookRan() {
		t.Fatal("the pre-push hook did not run")
	}
	rc, err := os.ReadFile(supportPath(f.c.home, "push-receipts.jsonl"))
	if err != nil || !strings.Contains(string(rc), `"outcome":"pushed"`) || !strings.Contains(string(rc), `"schema_version":1`) {
		t.Fatalf("receipt missing or wrong: %v %q", err, rc)
	}
	// The second push matches the pin.
	f.git(t, f.repo, "commit", "-q", "--allow-empty", "-m", "second")
	out, stderr, code = f.run(nil, "push", f.name, "--json")
	if code != 0 || parsePush(t, out).Push.Pin != "match" {
		t.Fatalf("second push: exit=%d stderr=%q out=%q", code, stderr, out)
	}
}

func TestPushDryRunSendsNothingAndRunsNoHook(t *testing.T) {
	t.Parallel()
	f := newPushFixture(t, 0)
	out, stderr, code := f.run(nil, "push", f.name, "--dry-run", "--json")
	if code != 0 {
		t.Fatalf("dry-run exit=%d stderr=%q", code, stderr)
	}
	p := parsePush(t, out)
	if p.Push.Outcome != "dry-run" || len(p.Push.Argv) == 0 {
		t.Fatalf("dry-run output: %+v", p.Push)
	}
	for _, a := range p.Push.Argv {
		if strings.Contains(a, "force") || strings.HasPrefix(a, "+") || a == "--no-verify" {
			t.Fatalf("fixed argv carries %q", a)
		}
	}
	if f.remoteHas(t, f.bare, f.branch) || f.hookRan() {
		t.Fatal("dry-run pushed or ran the hook")
	}
	if _, err := os.Stat(supportPath(f.c.home, "push-receipts.jsonl")); err == nil {
		t.Fatal("dry-run wrote a receipt")
	}
}

func TestPushRefusesForceFlagsAndRefspecs(t *testing.T) {
	t.Parallel()
	f := newPushFixture(t, 0)
	for _, flag := range []string{"--force", "--force-with-lease", "--mirror", "--delete", "--no-verify", "--tags"} {
		if _, stderr, code := f.run(nil, "push", f.name, flag); code != 2 || !strings.Contains(stderr, "never accepted") {
			t.Errorf("%s: exit=%d stderr=%q", flag, code, stderr)
		}
	}
	for br, rule := range map[string]string{"+" + f.branch: "force_refspec", f.branch + ":other": "bad_branch",
		"--force": "bad_branch", f.branch + "^": "bad_branch", "HEAD": "bad_branch", "../x": "bad_branch"} {
		if _, stderr, code := f.run(nil, "push", f.name, "--branch="+br); code != 1 || !strings.Contains(stderr, "("+rule+")") {
			t.Errorf("branch %q: want rule %s: exit=%d stderr=%q", br, rule, code, stderr)
		}
	}
	if _, stderr, code := f.run(nil, "push", f.name, "extra"); code != 2 || !strings.Contains(stderr, "extra arguments") {
		t.Errorf("extra arg: exit=%d stderr=%q", code, stderr)
	}
	if f.remoteHas(t, f.bare, f.branch) || f.hookRan() {
		t.Fatal("a refused request pushed")
	}
}

func TestPushRefusesAnUnattendedRunUnlessPolicyAllows(t *testing.T) {
	t.Parallel()
	f := newPushFixture(t, 0)
	for _, e := range []string{"COMMANDEM_AGENT_RUN=1", "COMMANDEM_PLUGIN=1"} {
		_, stderr, code := f.run([]string{e}, "push", f.name)
		if code != 1 || !strings.Contains(stderr, "unattended") {
			t.Fatalf("%s: exit=%d stderr=%q", e, code, stderr)
		}
	}
	if f.remoteHas(t, f.bare, f.branch) {
		t.Fatal("an unattended run pushed")
	}
	if err := os.MkdirAll(supportPath(f.c.home), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(supportPath(f.c.home, "push-policy.toml"), []byte("allow_unattended = true\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if out, stderr, code := f.run([]string{"COMMANDEM_AGENT_RUN=1"}, "push", f.name); code != 0 {
		t.Fatalf("policy-allowed unattended push: exit=%d stderr=%q out=%q", code, stderr, out)
	}
	if !f.remoteHas(t, f.bare, f.branch) {
		t.Fatal("the policy-allowed push did not arrive")
	}
}

func TestPushRefusesAnUnknownRemoteAndAMismatchedOne(t *testing.T) {
	t.Parallel()
	f := newPushFixture(t, 0)
	for r, rule := range map[string]string{"nope": "unknown_remote", "https://example.invalid/x/y.git": "bad_remote", f.bare: "bad_remote", "-o": "bad_remote"} {
		if _, stderr, code := f.run(nil, "push", f.name, "--remote="+r); code != 1 || !strings.Contains(stderr, "("+rule+")") {
			t.Errorf("remote %q: want rule %s: exit=%d stderr=%q", r, rule, code, stderr)
		}
	}
	other := filepath.Join(f.c.home, "remotes", "other.git")
	f.git(t, "", "init", "-q", "--bare", other)
	f.git(t, f.repo, "remote", "add", "mirror", other)
	// Before a pin exists only origin may be the first destination.
	if _, stderr, code := f.run(nil, "push", f.name, "--remote=mirror"); code != 1 || !strings.Contains(stderr, "unpinned_remote") {
		t.Fatalf("unpinned mirror: exit=%d stderr=%q", code, stderr)
	}
	if _, stderr, code := f.run(nil, "push", f.name); code != 0 {
		t.Fatalf("first push: exit=%d stderr=%q", code, stderr)
	}
	// Once pinned, a remote that resolves to a different repository is refused.
	if _, stderr, code := f.run(nil, "push", f.name, "--remote=mirror"); code != 1 || !strings.Contains(stderr, "remote_mismatch") {
		t.Fatalf("pinned mirror: exit=%d stderr=%q", code, stderr)
	}
	if f.remoteHas(t, other, f.branch) {
		t.Fatal("the mismatched remote received the branch")
	}
}

func TestPushNeverSkipsAFailingPrePushHook(t *testing.T) {
	t.Parallel()
	f := newPushFixture(t, 1)
	out, _, code := f.run(nil, "push", f.name, "--json")
	if code != 1 {
		t.Fatalf("exit=%d out=%q", code, out)
	}
	if p := parsePush(t, out); p.Push.Outcome != "failed" {
		t.Fatalf("outcome: %+v", p.Push)
	}
	if !f.hookRan() || f.remoteHas(t, f.bare, f.branch) {
		t.Fatal("a failing hook must run and block the push")
	}
	if _, err := os.Stat(supportPath(f.c.home, "push-pins.json")); err == nil {
		t.Fatal("a failed push pinned the destination")
	}
}

// A confined caller files a request and a drainer (the chat proxy in
// production, `push --drain` here) pushes it.
func TestPushConfinedCallerQueuesAndTheDrainerPushes(t *testing.T) {
	t.Parallel()
	f := newPushFixture(t, 0)
	type res struct {
		out, stderr string
		code        int
	}
	done := make(chan res, 1)
	go func() {
		o, e, c := f.run([]string{"COMMANDEM_PUSH_FORCE_QUEUE=1"}, "push", f.name, "--json")
		done <- res{o, e, c}
	}()
	var r res
loop:
	for i := 0; i < 600; i++ {
		select {
		case r = <-done:
			break loop
		default:
		}
		if out, _, code := f.run(nil, "push", f.name, "--drain"); code == 0 && !strings.Contains(out, "drained 0") {
			r = <-done
			break loop
		}
		time.Sleep(100 * time.Millisecond)
	}
	if r.code != 0 {
		t.Fatalf("queued push: exit=%d stderr=%q out=%q", r.code, r.stderr, r.out)
	}
	p := parsePush(t, r.out)
	if p.Push.Outcome != "pushed" || p.Push.Executor != "chat-proxy" {
		t.Fatalf("outcome: %+v", p.Push)
	}
	if !f.remoteHas(t, f.bare, f.branch) || !f.hookRan() {
		t.Fatal("the queued push did not run the hook and arrive")
	}
}

// The drainer trusts nothing in a request file: a forged one asking for a
// force refspec, a flag, an unknown project or a stale push is refused.
func TestPushDrainerRefusesForgedRequests(t *testing.T) {
	t.Parallel()
	f := newPushFixture(t, 0)
	dir := filepath.Join(supportPath(f.c.home), "slots", "push-requests")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC().Format(time.RFC3339)
	old := time.Now().Add(-time.Hour).UTC().Format(time.RFC3339)
	forged := map[string]string{
		"aaaaaaaaaaaaaaa1": `{"id":"aaaaaaaaaaaaaaa1","project":"pushfix","remote":"origin","branch":"+` + f.branch + `","created":"` + now + `"}`,
		"aaaaaaaaaaaaaaa2": `{"id":"aaaaaaaaaaaaaaa2","project":"pushfix","remote":"--force","branch":"` + f.branch + `","created":"` + now + `"}`,
		"aaaaaaaaaaaaaaa3": `{"id":"aaaaaaaaaaaaaaa3","project":"pushfix","remote":"origin","branch":"` + f.branch + `","created":"` + old + `"}`,
		"aaaaaaaaaaaaaaa4": `{"id":"aaaaaaaaaaaaaaa9","project":"pushfix","remote":"origin","branch":"` + f.branch + `","created":"` + now + `"}`,
	}
	for id, body := range forged {
		if err := os.WriteFile(filepath.Join(dir, id+".json"), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if out, stderr, code := f.run(nil, "push", f.name, "--drain"); code != 0 {
		t.Fatalf("drain exit=%d out=%q stderr=%q", code, out, stderr)
	}
	if f.remoteHas(t, f.bare, f.branch) || f.hookRan() {
		t.Fatal("a forged request pushed")
	}
	rc, _ := os.ReadFile(supportPath(f.c.home, "push-receipts.jsonl"))
	for _, want := range []string{"force_refspec", "bad_remote", "expired"} {
		if !strings.Contains(string(rc), want) {
			t.Errorf("receipts lack %q: %s", want, rc)
		}
	}
	if strings.Contains(string(rc), `"outcome":"pushed"`) {
		t.Fatal("a receipt says pushed")
	}
}
