package pushexec

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestReadRegularRefusesASymlinkAndAFifoAndOversize(t *testing.T) {
	d := t.TempDir()
	real := filepath.Join(d, "real.json")
	if err := os.WriteFile(real, []byte("{}"), 0o600); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(d, "link.json")
	if err := os.Symlink(real, link); err != nil {
		t.Fatal(err)
	}
	if _, err := readRegular(real, 100, false); err != nil {
		t.Fatalf("regular file refused: %v", err)
	}
	if _, err := readRegular(link, 100, false); err == nil {
		t.Error("a symlink request was read")
	}
	if _, err := readRegular(real, 1, false); err == nil {
		t.Error("an oversize file was read")
	}
	loose := filepath.Join(d, "loose")
	_ = os.WriteFile(loose, []byte("x"), 0o644)
	if _, err := readRegular(loose, 10, true); err == nil {
		t.Error("a group/other-readable key file was accepted")
	}
}

func signed(t *testing.T, a Auth, id, project, remote, branch string) queued {
	t.Helper()
	q := queued{SchemaVersion: 1, ID: id, Project: project, Remote: remote, Branch: branch, Created: time.Now().UTC().Format(time.RFC3339), KeyID: a.KeyID}
	q.MAC = a.mac(q)
	return q
}

func TestMACBindsEveryField(t *testing.T) {
	a, _, err := NewAuth(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	q := signed(t, a, "0123456789abcdef", "p", "origin", "main")
	if !a.verify(q) {
		t.Fatal("own signature rejected")
	}
	for name, mut := range map[string]func(*queued){
		"project": func(q *queued) { q.Project = "q" }, "remote": func(q *queued) { q.Remote = "x" },
		"branch": func(q *queued) { q.Branch = "dev" }, "id": func(q *queued) { q.ID = "fedcba9876543210" },
		"created": func(q *queued) { q.Created = "2030-01-01T00:00:00Z" }, "lane": func(q *queued) { q.Requester.Lane = "x" },
		"mac": func(q *queued) { q.MAC = "" },
	} {
		c := q
		mut(&c)
		if a.verify(c) {
			t.Errorf("changing %s kept the signature valid", name)
		}
	}
	b, _, _ := NewAuth(t.TempDir())
	if b.verify(q) {
		t.Error("another chat's key verified this request")
	}
}

func drainFor(t *testing.T, home, repo string, chat Chat) []Receipt {
	t.Helper()
	return Drain(context.Background(), home, chat, func(string) (string, bool) { return repo, true }, "test")
}

func TestDrainEnforcesUnattendedOnTheVerifiedRequesterNotEnv(t *testing.T) {
	home, repo, bare, branch := unitRepo(t)
	t.Setenv("COMMANDEM_AGENT_RUN", "")
	t.Setenv("COMMANDEM_PLUGIN", "")
	a, _, _ := NewAuth(t.TempDir())
	if err := Enqueue(Request{ID: "0123456789abcdef", Project: "p", Remote: "origin", Branch: branch}, a); err != nil {
		t.Fatal(err)
	}
	rcs := drainFor(t, home, repo, Chat{Project: "p", Auth: a, Unattended: true, NoSandbox: true})
	if len(rcs) != 1 || rcs[0].Outcome != OutcomeRefused || !strings.Contains(rcs[0].Reason, "unattended") {
		t.Fatalf("receipts: %+v", rcs)
	}
	if out, _ := exec.Command("git", "-C", bare, "rev-parse", "--verify", "--quiet", "refs/heads/"+branch).Output(); len(out) != 0 {
		t.Fatal("an unattended chat pushed")
	}
	// The same request from an attended chat goes through (the control).
	if err := Enqueue(Request{ID: "0123456789abcde0", Project: "p", Remote: "origin", Branch: branch}, a); err != nil {
		t.Fatal(err)
	}
	rcs = drainFor(t, home, repo, Chat{Project: "p", Auth: a, NoSandbox: true})
	if len(rcs) != 1 || rcs[0].Outcome != OutcomePushed || !rcs[0].Requester.Authenticated {
		t.Fatalf("attended receipts: %+v", rcs)
	}
}

func TestDrainIgnoresAnotherChatsRequestAndRefusesAnUnsignedOne(t *testing.T) {
	home, repo, _, branch := unitRepo(t)
	mine, _, _ := NewAuth(t.TempDir())
	other, _, _ := NewAuth(t.TempDir())
	if err := Enqueue(Request{ID: "0123456789abcdef", Project: "p", Remote: "origin", Branch: branch}, other); err != nil {
		t.Fatal(err)
	}
	if rcs := drainFor(t, home, repo, Chat{Project: "p", Auth: mine, NoSandbox: true}); len(rcs) != 0 {
		t.Fatalf("drained another chat's request: %+v", rcs)
	}
	if !Pending("0123456789abcdef") {
		t.Fatal("another chat's request was consumed")
	}
	if err := os.WriteFile(filepath.Join(QueueDir(), "0123456789abcde1.json"),
		[]byte(`{"id":"0123456789abcde1","project":"p","remote":"origin","branch":"`+branch+`","created":"`+time.Now().UTC().Format(time.RFC3339)+`"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	rcs := drainFor(t, home, repo, Chat{Project: "p", Auth: mine, NoSandbox: true})
	if len(rcs) != 1 || !strings.Contains(rcs[0].Reason, "unauthenticated") {
		t.Fatalf("unsigned request: %+v", rcs)
	}
}

func TestDrainRefusesASymlinkedRequest(t *testing.T) {
	home, repo, _, branch := unitRepo(t)
	a, _, _ := NewAuth(t.TempDir())
	if err := Enqueue(Request{ID: "0123456789abcdef", Project: "p", Remote: "origin", Branch: branch}, a); err != nil {
		t.Fatal(err)
	}
	real := filepath.Join(QueueDir(), "0123456789abcdef.json")
	elsewhere := filepath.Join(t.TempDir(), "r.json")
	if err := os.Rename(real, elsewhere); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(elsewhere, real); err != nil {
		t.Fatal(err)
	}
	if rcs := drainFor(t, home, repo, Chat{Project: "p", Auth: a, NoSandbox: true}); len(rcs) != 0 {
		t.Fatalf("a symlinked request ran: %+v", rcs)
	}
}

func hookRepo(t *testing.T, body string) (home, repo, bare, branch, log string) {
	home, repo, bare, branch = unitRepo(t)
	log = filepath.Join(home, "hook.log")
	hook := "#!/bin/sh\necho ran >> " + log + "\n" + body + "\n"
	if err := os.WriteFile(filepath.Join(repo, ".git", "hooks", "pre-push"), []byte(hook), 0o755); err != nil {
		t.Fatal(err)
	}
	return
}

func remoteSHA(bare, branch string) string {
	out, _ := exec.Command("git", "-C", bare, "rev-parse", "--verify", "--quiet", "refs/heads/"+branch).Output()
	return strings.TrimSpace(string(out))
}

func TestExecuteRefusesToRunTheHookWithoutASandbox(t *testing.T) {
	home, repo, bare, branch, log := hookRepo(t, "exit 0")
	rc := Execute(context.Background(), home, repo, Request{ID: "0123456789abcdef", Project: "p", Remote: "origin", Branch: branch}, "test", ExecOpts{})
	if rc.Outcome != OutcomeRefused || !strings.Contains(rc.Reason, "no_sandbox") {
		t.Fatalf("outcome=%q reason=%q", rc.Outcome, rc.Reason)
	}
	if _, err := os.Stat(log); err == nil || remoteSHA(bare, branch) != "" {
		t.Fatal("the hook ran or the push went out without a sandbox")
	}
}

func TestExecuteHookFailureBlocksAndPassRunsTheHookOnce(t *testing.T) {
	home, repo, bare, branch, log := hookRepo(t, "exit 1")
	rc := runExecute(t, home, repo, Request{ID: "0123456789abcdef", Project: "p", Remote: "origin", Branch: branch})
	if rc.Outcome != OutcomeFailed || remoteSHA(bare, branch) != "" {
		t.Fatalf("a failing hook must block: %+v", rc)
	}
	if err := os.WriteFile(filepath.Join(repo, ".git", "hooks", "pre-push"), []byte("#!/bin/sh\necho ran >> "+log+"\ncat >> "+log+"\nexit 0\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	_ = os.Remove(log)
	rc = runExecute(t, home, repo, Request{ID: "0123456789abcde0", Project: "p", Remote: "origin", Branch: branch})
	if rc.Outcome != OutcomePushed {
		t.Fatalf("outcome: %+v", rc)
	}
	b, _ := os.ReadFile(log)
	if strings.Count(string(b), "ran") != 1 {
		t.Fatalf("the hook must run exactly once: %q", b)
	}
	if !strings.Contains(string(b), "refs/heads/"+branch+" "+rc.SHA+" refs/heads/"+branch+" 0000") {
		t.Fatalf("hook stdin lacks the pre-push line: %q", b)
	}
}

// Finding 4: the branch moves after the check; the checked sha is what is sent.
func TestExecutePushesTheCheckedSHAWhenTheBranchMoves(t *testing.T) {
	home, repo, bare, branch, _ := hookRepo(t, "git commit -q --allow-empty -m moved && true")
	checked := gitT(t, repo, "rev-parse", branch)
	rc := runExecute(t, home, repo, Request{ID: "0123456789abcdef", Project: "p", Remote: "origin", Branch: branch})
	if rc.Outcome != OutcomePushed {
		t.Fatalf("%+v", rc)
	}
	if now := gitT(t, repo, "rev-parse", branch); now == checked {
		t.Fatal("the hook did not move the branch; the test proves nothing")
	}
	if got := remoteSHA(bare, branch); got != checked || rc.SHA != checked {
		t.Fatalf("remote has %s, receipt %s, checked %s", got, rc.SHA, checked)
	}
}
