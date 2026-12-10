package pushexec

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Second security review 2026-12-09 (PASS-WITH-FIXES), unit level.

func receiptRows(t *testing.T, id string) []Receipt {
	t.Helper()
	b, _ := os.ReadFile(ReceiptsPath())
	var rows []Receipt
	for _, ln := range strings.Split(string(b), "\n") {
		var r Receipt
		if json.Unmarshal([]byte(ln), &r) == nil && r.ID == id {
			rows = append(rows, r)
		}
	}
	return rows
}

// MEDIUM: the receipt names the drainer's own lane; the request's words are
// recorded as claims, and key_verified says the signature held.
func TestReceiptRecordsDrainerIdentityAndClaims(t *testing.T) {
	home, repo, _, branch := unitRepo(t)
	a, _, _ := NewAuth(t.TempDir())
	if err := Enqueue(Request{ID: "0123456789abcdef", Project: "p", Remote: "origin", Branch: branch,
		Requester: Requester{Agent: "forged-agent", Lane: "forged-lane"}}, a); err != nil {
		t.Fatal(err)
	}
	rcs := drainFor(t, home, repo, Chat{Project: "p", Auth: a, NoSandbox: true,
		Identify: func() (string, string) { return "claude", "chat-7" }})
	if len(rcs) != 1 || rcs[0].Outcome != OutcomePushed {
		t.Fatalf("%+v", rcs)
	}
	r := rcs[0]
	if r.Requester.Lane != "chat-7" || r.Requester.Agent != "claude" || !r.KeyVerified || r.ClaimedLane != "forged-lane" || r.ClaimedAgent != "forged-agent" {
		t.Fatalf("receipt identity: %+v", r)
	}
}

// MEDIUM: a hook that rewrites the remote's URL after validation must not
// redirect the push. Here the hook points origin at a second bare repository.
func TestExecuteRefusesWhenTheHookChangesTheRemoteURL(t *testing.T) {
	home, repo, bare, branch, _ := hookRepo(t, "")
	other := filepath.Join(home, "other.git")
	if out, err := exec.Command("git", "init", "-q", "--bare", other).CombinedOutput(); err != nil {
		t.Fatalf("%v %s", err, out)
	}
	hook := "#!/bin/sh\ngit remote set-url origin " + other + "\n"
	if err := os.WriteFile(filepath.Join(repo, ".git", "hooks", "pre-push"), []byte(hook), 0o755); err != nil {
		t.Fatal(err)
	}
	rc := runExecute(t, home, repo, Request{ID: "0123456789abcdef", Project: "p", Remote: "origin", Branch: branch})
	if rc.Outcome != OutcomeRefused || !strings.Contains(rc.Reason, "changed_during_hook") {
		t.Fatalf("outcome=%q reason=%q", rc.Outcome, rc.Reason)
	}
	if remoteSHA(bare, branch) != "" || remoteSHA(other, branch) != "" {
		t.Fatal("something was pushed")
	}
}

// MEDIUM: the final argv pins the ssh command and credential helper, and names
// the resolved URL, not the remote.
func TestPlanArgvPinsSSHCredentialAndURL(t *testing.T) {
	home, repo, bare, branch := unitRepo(t)
	plan, rf := Validate(context.Background(), home, repo, "origin", branch)
	if rf != nil {
		t.Fatal(rf)
	}
	j := " " + strings.Join(plan.Argv, " ") + " "
	for _, want := range []string{" core.sshCommand=ssh ", " credential.helper= ", " " + bare + " "} {
		if !strings.Contains(j, want) {
			t.Errorf("argv lacks %q: %v", want, plan.Argv)
		}
	}
}

// LOW: a started row precedes the outcome row.
func TestExecuteWritesAStartedReceiptBeforeThePush(t *testing.T) {
	home, repo, _, branch, _ := hookRepo(t, "exit 0")
	rc := runExecute(t, home, repo, Request{ID: "0123456789abcdef", Project: "p", Remote: "origin", Branch: branch})
	rows := receiptRows(t, rc.ID)
	if rc.Outcome != OutcomePushed || len(rows) != 2 || rows[0].Outcome != OutcomeStarted || rows[1].Outcome != OutcomePushed {
		t.Fatalf("rows: %+v", rows)
	}
	if f, ok := FindFinalReceipt(rc.ID); !ok || f.Outcome != OutcomePushed {
		t.Fatalf("final: %+v", f)
	}
}

// LOW: malformed and unreadable requests get a refusal row, not silence, and
// never run.
func TestDrainRefusesMalformedAndUnreadableRequestsWithAReceipt(t *testing.T) {
	home, repo, bare, branch := unitRepo(t)
	a, _, _ := NewAuth(t.TempDir())
	if err := os.MkdirAll(QueueDir(), 0o700); err != nil {
		t.Fatal(err)
	}
	bad := "0123456789abcde1"
	if err := os.WriteFile(filepath.Join(QueueDir(), bad+".json"), []byte("{not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	link := "0123456789abcde2"
	if err := os.Symlink("/etc/hosts", filepath.Join(QueueDir(), link+".json")); err != nil {
		t.Fatal(err)
	}
	if rcs := drainFor(t, home, repo, Chat{Project: "p", Auth: a, NoSandbox: true}); len(rcs) != 0 {
		t.Fatalf("unattributable rows must not read as this chat's result: %+v", rcs)
	}
	for id, want := range map[string]string{bad: "malformed", link: "unreadable"} {
		rows := receiptRows(t, id)
		if len(rows) != 1 || rows[0].Outcome != OutcomeRefused || !strings.Contains(rows[0].Reason, want) {
			t.Errorf("%s: %+v", id, rows)
		}
		if Pending(id) {
			t.Errorf("%s still queued", id)
		}
	}
	if remoteSHA(bare, branch) != "" {
		t.Fatal("pushed")
	}
}

// LOW: another chat's request that no live drainer claimed is expired.
func TestDrainExpiresAForeignRequestNobodyClaimed(t *testing.T) {
	home, repo, _, branch := unitRepo(t)
	mine, _, _ := NewAuth(t.TempDir())
	other, _, _ := NewAuth(t.TempDir())
	if err := Enqueue(Request{ID: "0123456789abcdef", Project: "p", Remote: "origin", Branch: branch}, other); err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(QueueDir(), "0123456789abcdef.json")
	b, _ := os.ReadFile(p)
	var q queued
	_ = json.Unmarshal(b, &q)
	q.Created = time.Now().Add(-3 * RequestTTL).UTC().Format(time.RFC3339)
	b, _ = json.Marshal(q)
	_ = os.WriteFile(p, b, 0o600)
	drainFor(t, home, repo, Chat{Project: "p", Auth: mine, NoSandbox: true})
	rows := receiptRows(t, "0123456789abcdef")
	if Pending("0123456789abcdef") || len(rows) != 1 || !strings.Contains(rows[0].Reason, "expired") {
		t.Fatalf("rows %+v", rows)
	}
}

// Final review 2026-12-09 (MEDIUM): if the started receipt cannot be written
// the push must not run, or it would go out with no record that it started.
func TestExecuteRefusesToPushWhenTheStartedReceiptCannotBeWritten(t *testing.T) {
	home, repo, bare, branch, _ := hookRepo(t, "exit 0")
	// A directory where the receipts file belongs makes every append fail.
	if err := os.MkdirAll(ReceiptsPath(), 0o700); err != nil {
		t.Fatal(err)
	}
	rc := runExecute(t, home, repo, Request{ID: "0123456789abcdef", Project: "p", Remote: "origin", Branch: branch})
	if rc.Outcome == OutcomePushed || !strings.Contains(rc.Reason, "receipt") {
		t.Fatalf("expected a receipt refusal, got %+v", rc)
	}
	if remoteSHA(bare, branch) != "" {
		t.Fatal("the push went out without a started receipt")
	}
}
