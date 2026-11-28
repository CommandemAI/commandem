package agents

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/agentaccount"
	"github.com/CommandemAI/commandem/internal/sources/claude"
)

const acctSessID = "aaaaaaaa-bbbb-cccc-dddd-eeeeeeeeeeee"

func acctFixture(t *testing.T) (work string, old, cur string, profiles []agentaccount.Profile) {
	t.Helper()
	root := t.TempDir()
	work = filepath.Join(root, "proj")
	if err := os.MkdirAll(work, 0o700); err != nil {
		t.Fatal(err)
	}
	old, cur = filepath.Join(root, "acct-old"), filepath.Join(root, "acct-new")
	profiles = []agentaccount.Profile{{Name: "old", Home: old}, {Name: "new", Home: cur}}
	return
}

func acctPut(t *testing.T, home, work, body string) string {
	t.Helper()
	dir := filepath.Join(home, "projects", claude.EncodePath(work))
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(dir, acctSessID+".jsonl")
	if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestAccountResumeNoticeOrdinaryChatNamesOwnerAndClearsResume(t *testing.T) {
	work, old, cur, profiles := acctFixture(t)
	src := acctPut(t, old, work, "x\n")
	opts := &ChatOpts{WorkingDir: work, AgentHome: cur, ResumeID: acctSessID}
	note := accountResumeNotice(opts, profiles)
	if !strings.Contains(note, `"old"`) || !strings.Contains(strings.ToLower(note), "switch back") {
		t.Fatalf("notice must name the owning account and offer switching back: %q", note)
	}
	if strings.Contains(note, "—") {
		t.Fatalf("no em-dashes: %q", note)
	}
	if opts.ResumeID != "" {
		t.Fatal("an ordinary chat must not --resume an id the account cannot see")
	}
	if _, ok := claude.SessionPathAt(cur, work, acctSessID); ok {
		t.Fatal("an ordinary chat must never copy the session")
	}
	if _, err := os.Stat(src); err != nil {
		t.Fatal(err)
	}
}

func TestAccountResumeNoticeAdmiralCarriesOver(t *testing.T) {
	work, old, cur, profiles := acctFixture(t)
	src := acctPut(t, old, work, "history\n")
	opts := &ChatOpts{WorkingDir: work, AgentHome: cur, ResumeID: acctSessID, CarryOverSession: true}
	note := accountResumeNotice(opts, profiles)
	if opts.ResumeID != acctSessID {
		t.Fatalf("the carried session must still be resumed, got %q", opts.ResumeID)
	}
	if !strings.Contains(note, `"old"`) || !strings.Contains(note, `"new"`) || !strings.Contains(strings.ToLower(note), "copied") {
		t.Fatalf("carry-over must be disclosed: %q", note)
	}
	if p, ok := claude.SessionPathAt(cur, work, acctSessID); !ok {
		t.Fatal("transcript not present under the new account")
	} else if b, _ := os.ReadFile(p); string(b) != "history\n" {
		t.Fatalf("copy = %q", b)
	}
	if _, err := os.Stat(src); err != nil {
		t.Fatal("original must remain as the backup")
	}
}

func TestAccountResumeNoticeAdmiralAmbiguousOrConflictFallsBackToNotice(t *testing.T) {
	work, old, cur, profiles := acctFixture(t)
	third := filepath.Join(filepath.Dir(old), "acct-third")
	profiles = append(profiles, agentaccount.Profile{Name: "third", Home: third})
	acctPut(t, old, work, "a\n")
	acctPut(t, third, work, "b\n")
	opts := &ChatOpts{WorkingDir: work, AgentHome: cur, ResumeID: acctSessID, CarryOverSession: true}
	note := accountResumeNotice(opts, profiles)
	if note == "" || opts.ResumeID != "" {
		t.Fatalf("ambiguous: want notice and cleared resume, got %q / %q", note, opts.ResumeID)
	}
	if _, ok := claude.SessionPathAt(cur, work, acctSessID); ok {
		t.Fatal("ambiguous carry-over must copy nothing")
	}

	// Conflict: a single owner, but the target holds different content.
	work2, old2, cur2, profiles2 := acctFixture(t)
	acctPut(t, old2, work2, "a\n")
	acctPut(t, cur2, work2, "different\n") // exists at target: not missing, so no notice needed
	opts2 := &ChatOpts{WorkingDir: work2, AgentHome: cur2, ResumeID: acctSessID, CarryOverSession: true}
	if n := accountResumeNotice(opts2, profiles2); n != "" || opts2.ResumeID != acctSessID {
		t.Fatalf("session visible to the active account is left alone: %q / %q", n, opts2.ResumeID)
	}
}

func TestAccountResumeNoticeSilentWhenNobodyHasIt(t *testing.T) {
	work, _, cur, profiles := acctFixture(t)
	opts := &ChatOpts{WorkingDir: work, AgentHome: cur, ResumeID: acctSessID}
	if n := accountResumeNotice(opts, profiles); n != "" || opts.ResumeID != acctSessID {
		t.Fatalf("missing everywhere keeps the existing fallback path: %q / %q", n, opts.ResumeID)
	}
}
