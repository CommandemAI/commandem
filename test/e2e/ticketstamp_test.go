package e2e

// Behavior of the ticket-stamp prepare-commit-msg hook (the emitting half of
// the roadmap binding: the pre-push gate ACCEPTS `Ticket: ...#<issue>`, this
// hook EMITS it). Driven the harness way: the real script installed into a
// hermetic repo, real `git commit` invocations, asserting on the resulting
// messages.

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func ticketStampHookSource(t *testing.T) []byte {
	t.Helper()
	p := filepath.Join("..", "..", "internal", "health", "preparemsg_hook.sh")
	data, err := os.ReadFile(p)
	if err != nil {
		t.Fatalf("read hook script: %v", err)
	}
	return data
}

func installTicketStamp(t *testing.T, work string) {
	t.Helper()
	hookDir := filepath.Join(work, ".git", "hooks")
	if err := os.WriteFile(filepath.Join(hookDir, "prepare-commit-msg"), ticketStampHookSource(t), 0o755); err != nil {
		t.Fatal(err)
	}
}

func lastMessage(t *testing.T, home, work string) string {
	t.Helper()
	out, errb, code := hookGit(t, home, work, nil, "log", "-1", "--format=%B")
	if code != 0 {
		t.Fatalf("git log: %s", errb)
	}
	return out
}

const stampManifest = `name = "stampproj"

# >>> commandem roadmap (managed: edit phases in the Commandem app or ` + "`commandem roadmap`" + `) >>>
[[phase]]
  title = "Unpromoted current work"
  status = "now"
  issue = 0

[[phase]]
  title = "Promoted current work"
  status = "now"
  issue = 12

[[phase]]
  title = "Promoted but not current"
  status = "next"
  issue = 99
# <<< commandem roadmap <<<
`

func TestTicketStampHook(t *testing.T) {
	t.Parallel()
	home := t.TempDir()
	work := newHookRepo(t, home, "stampproj", stampManifest)
	installTicketStamp(t, work)

	// feat commit: stamped from the FIRST now-status phase with issue > 0
	// (issue 12 -- not the unpromoted now-phase, not the next-phase's 99),
	// slug derived from the origin URL.
	commitFile(t, home, work, "a.go", "package main\n", "feat: stamped")
	msg := lastMessage(t, home, work)
	if !strings.Contains(msg, "Ticket: ") || !strings.Contains(msg, "#12") {
		t.Fatalf("feat commit not stamped with #12:\n%s", msg)
	}
	if strings.Contains(msg, "#99") {
		t.Fatalf("stamp took a non-now phase's issue:\n%s", msg)
	}

	// The stamped trailer satisfies the pre-push gate (issue 12 is a
	// promoted phase) -- the demo-capstone loop closed end to end.
	if out, errb, code := hookGit(t, home, work, nil, "push", "-q", "origin", "main"); code != 0 {
		t.Fatalf("push of auto-stamped commit refused (exit %d)\nstdout: %s\nstderr: %s", code, out, errb)
	}

	// Amend must not re-stamp or duplicate (source=commit is skipped).
	mustHookGit(t, home, work, "commit", "--amend", "--no-edit")
	if got := strings.Count(lastMessage(t, home, work), "Ticket: "); got != 1 {
		t.Fatalf("amend changed the stamp count: %d Ticket lines", got)
	}

	// chore commits are never stamped.
	commitFile(t, home, work, "b.txt", "notes\n", "chore: not stamped")
	if strings.Contains(lastMessage(t, home, work), "Ticket:") {
		t.Fatalf("chore commit was stamped:\n%s", lastMessage(t, home, work))
	}

	// An existing Ticket trailer is never duplicated.
	writeF(t, filepath.Join(work, "c.go"), "package main\n")
	mustHookGit(t, home, work, "add", "-A")
	mustHookGit(t, home, work, "commit", "-q", "-m", "fix: has trailer\n\nTicket: acme/other#12")
	if got := strings.Count(lastMessage(t, home, work), "Ticket: "); got != 1 {
		t.Fatalf("existing trailer duplicated: %d Ticket lines", got)
	}
}

func TestTicketStampFallbackAndSilence(t *testing.T) {
	t.Parallel()
	home := t.TempDir()
	// Manifest-less repo: no phase source, and the pre-push binding passes
	// silently there too -- the coherent home for the config fallback.
	work := newHookRepo(t, home, "bare-stamp", "")
	installTicketStamp(t, work)

	// No phase, no config: silence.
	commitFile(t, home, work, "a.go", "package main\n", "feat: no source")
	if strings.Contains(lastMessage(t, home, work), "Ticket:") {
		t.Fatalf("stamped with no ticket source:\n%s", lastMessage(t, home, work))
	}

	// git config commandem.ticket: used verbatim.
	mustHookGit(t, home, work, "config", "commandem.ticket", "acme/widgets#5")
	commitFile(t, home, work, "b.go", "package main\n", "fix: from config")
	msg := lastMessage(t, home, work)
	if !strings.Contains(msg, "Ticket: acme/widgets#5") {
		t.Fatalf("config fallback not stamped:\n%s", msg)
	}
}
