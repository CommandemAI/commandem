package e2e

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// TestInboxSurfacesDueOwnedReminder is the end-to-end proof for the D6 Inbox
// integration the 778 owned reminders design note (internal) left open ("This unit
// implements the existing notify channel only. Inbox integration ... [is]
// outside this unit."): a due, project-agent-owned reminder must appear in
// `commandem inbox --json` with no watcher (`notify`/`daemon --notify`)
// ever started, and must stop appearing once disabled -- all through the
// real built binary and the real `reminders --add`/`--disable`/`inbox`
// verbs, never an internal package call.
func TestInboxSurfacesDueOwnedReminder(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	supportDir := filepath.Join(c.home, "inbox-owned-support")
	projectDir := filepath.Join(c.home, "inbox-owned-project")
	emptyBin := filepath.Join(c.home, "empty-bin")
	if err := os.Mkdir(emptyBin, 0o700); err != nil {
		t.Fatal(err)
	}
	write := func(path, body string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	manifest := "name = \"InboxOwnedFixture\"\n[[mission]]\nid = \"m-inbox-owned-fixture\"\ntitle = \"Ship the release\"\nstatus = \"now\"\n"
	definition := "schema = \"commandem.agent\"\nversion = 1\nname = \"Reviewer\"\nslug = \"reviewer\"\nsystem = \"inbox-owned-fixture-source\"\n"
	write(filepath.Join(projectDir, "commandem.toml"), manifest)
	write(filepath.Join(projectDir, ".commandem", "agents", "reviewer.toml"), definition)
	write(filepath.Join(supportDir, "projects", "inbox-owned-fixture.toml"),
		fmt.Sprintf("name = \"InboxOwnedFixture\"\nworking_dir = %q\n", projectDir))

	env := []string{
		"COMMANDEM_HOME=" + supportDir, "POLARIS_HOME=", "USERPROFILE=" + c.home, "CFFIXED_USER_HOME=" + c.home,
		"XDG_DATA_HOME=" + filepath.Join(c.home, "xdg-data"), "XDG_CONFIG_HOME=" + filepath.Join(c.home, "xdg-config"),
		"LOCALAPPDATA=" + filepath.Join(c.home, "local-app-data"), "APPDATA=" + filepath.Join(c.home, "app-data"),
		"PATH=" + emptyBin, "COMMANDEM_NO_DOTENV=1", "POLARIS_NO_DOTENV=1", "COMMANDEM_NO_ROADMAP_AUTOSYNC=1",
		"NO_COLOR=1", "COMMANDEM_COLOR=never", "COMMANDEM_HOOK_DRYRUN=1",
	}
	run := func(args ...string) string {
		t.Helper()
		out, stderr, code := c.runEnv(env, args...)
		if code != 0 {
			t.Fatalf("command %q failed: code=%d stdout=%q stderr=%q", args, code, out, stderr)
		}
		return out
	}

	// Baseline: inbox has no reminder before one exists. No watcher
	// (`notify`/`daemon --notify`) is ever started in this test.
	var before struct {
		Items []struct{ Kind string }
		Total int
	}
	if err := json.Unmarshal([]byte(run("inbox", "--no-prs", "--json")), &before); err != nil {
		t.Fatal(err)
	}
	for _, it := range before.Items {
		if it.Kind == "reminder" {
			t.Fatal("a reminder item appeared before any reminder was created")
		}
	}

	// Create a reminder due very soon (the store refuses a due time that is
	// not strictly in the future relative to wall-clock creation time, so
	// it cannot be created already-overdue through the public surface).
	// RFC3339 has whole-second precision, so the due time is truncated:
	// Now()+1.2s could land as little as 0.2s ahead, and under machine load
	// the next `inbox` spawn took longer than that (pre-push failure
	// 2026-10-23: "not-yet-due reminder already appeared"). Pick a
	// whole-second due time at least 3s out and sleep until just past it.
	dueTime := time.Now().Truncate(time.Second).Add(4 * time.Second)
	dueAt := dueTime.UTC().Format(time.RFC3339)
	created := run("reminders", "InboxOwnedFixture", "--add", "Ship the release notes",
		"--owner", "reviewer", "--mission", "m-inbox-owned-fixture", "--at", dueAt, "--json")
	var createdResult struct {
		Reminder struct{ ID string } `json:"reminder"`
	}
	if err := json.Unmarshal([]byte(created), &createdResult); err != nil {
		t.Fatal(err)
	}
	id := createdResult.Reminder.ID
	if !strings.HasPrefix(id, "owned:") {
		t.Fatalf("unexpected reminder id %q", id)
	}

	// Not yet due: must not appear.
	var notYetDue struct {
		Items []struct{ Kind, Ref string }
	}
	if err := json.Unmarshal([]byte(run("inbox", "--no-prs", "--json")), &notYetDue); err != nil {
		t.Fatal(err)
	}
	for _, it := range notYetDue.Items {
		if it.Kind == "reminder" {
			t.Fatal("not-yet-due reminder already appeared in the inbox")
		}
	}

	// Wait past the due time (no watcher runs; this is purely the clock
	// passing, not a poll loop).
	time.Sleep(time.Until(dueTime) + 400*time.Millisecond)

	var due struct {
		Items []struct {
			Kind, Project, Title, Ref, Action string
			Notify                            bool
		}
		Total  int
		ByKind map[string]int `json:"by_kind"`
	}
	if err := json.Unmarshal([]byte(run("inbox", "--no-prs", "--json")), &due); err != nil {
		t.Fatal(err)
	}
	var found bool
	for _, it := range due.Items {
		if it.Kind != "reminder" {
			continue
		}
		found = true
		if it.Project != "InboxOwnedFixture" {
			t.Errorf("project = %q, want InboxOwnedFixture", it.Project)
		}
		if it.Title != "Ship the release notes" {
			t.Errorf("title = %q, want the reminder text", it.Title)
		}
		if it.Ref != id {
			t.Errorf("ref = %q, want the reminder id %q", it.Ref, id)
		}
		if it.Action != "reminders --disable "+id {
			t.Errorf("action = %q, want the exact disable command", it.Action)
		}
		if !it.Notify {
			t.Error("a due owned reminder should default to notify")
		}
	}
	if !found {
		t.Fatalf("due reminder did not appear in inbox: %+v", due)
	}
	if due.ByKind["reminder"] != 1 {
		t.Errorf("by_kind[reminder] = %d, want 1", due.ByKind["reminder"])
	}

	// --kind=reminder filters to exactly this item.
	var filtered struct {
		Items []struct{ Kind string }
		Total int
	}
	if err := json.Unmarshal([]byte(run("inbox", "--no-prs", "--kind", "reminder", "--json")), &filtered); err != nil {
		t.Fatal(err)
	}
	if filtered.Total != 1 || len(filtered.Items) != 1 || filtered.Items[0].Kind != "reminder" {
		t.Fatalf("--kind=reminder did not isolate exactly the reminder item: %+v", filtered)
	}

	// Disabling it via the exact advertised action removes it from the inbox.
	run("reminders", "--disable", id)
	var after struct {
		Items []struct{ Kind string }
	}
	if err := json.Unmarshal([]byte(run("inbox", "--no-prs", "--json")), &after); err != nil {
		t.Fatal(err)
	}
	for _, it := range after.Items {
		if it.Kind == "reminder" {
			t.Fatal("disabled reminder still appeared in the inbox")
		}
	}

	// It is still listed (as cancelled) via the existing reminders surface --
	// disabling it from the inbox never deletes the record.
	var list struct {
		Reminders []struct{ ID, State string }
	}
	if err := json.Unmarshal([]byte(run("reminders", "--include-owned", "--json")), &list); err != nil {
		t.Fatal(err)
	}
	var stillListed bool
	for _, r := range list.Reminders {
		if r.ID == id {
			stillListed = true
			if r.State != "cancelled" {
				t.Errorf("state = %q, want cancelled", r.State)
			}
		}
	}
	if !stillListed {
		t.Fatal("disabled reminder vanished from `reminders --include-owned` entirely")
	}
}
