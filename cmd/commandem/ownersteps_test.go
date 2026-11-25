package main

import (
	"context"
	"encoding/json"
	"fmt"
	"github.com/CommandemAI/commandem/internal/snapshot"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/registry"
	"github.com/CommandemAI/commandem/internal/rules"
)

// ownerStepFixture registers two projects, each with one Mission and one plain
// task, under a private HOME and support dir. Returns the Mission ids.
func ownerStepFixture(t *testing.T) (alpha, beta string) {
	t.Helper()
	home := t.TempDir()
	for _, key := range []string{"HOME", "USERPROFILE", "CFFIXED_USER_HOME"} {
		t.Setenv(key, home)
	}
	t.Setenv("COMMANDEM_HOME", filepath.Join(home, "support"))
	for _, key := range []string{"POLARIS_HOME", "COMMANDEM_WORKSPACE", "COMMANDEM_ALL_WORKSPACES", "COMMANDEM_AGENT_RUN", "COMMANDEM_PLUGIN", "COMMANDEM_CHAT_ADDRESS"} {
		t.Setenv(key, "")
	}
	t.Setenv("COMMANDEM_NO_DOTENV", "1")
	t.Setenv("COMMANDEM_LANG", "en")
	withMCPAllowlist(t, nil)
	ids := map[string]string{"stepalpha": "m-0000000a", "stepbeta": "m-0000000b"}
	for name, id := range ids {
		dir := filepath.Join(home, "projects", name)
		if err := os.MkdirAll(dir, 0700); err != nil {
			t.Fatal(err)
		}
		body := fmt.Sprintf("name = %q\nforge = \"none\"\n[[mission]]\nid = %q\ntitle = %q\nstatus = \"now\"\n", name, id, name+" mission")
		if err := os.WriteFile(filepath.Join(dir, registry.ManifestName), []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := registry.Register(registry.ProjectConfig{Name: name, WorkingDir: dir}); err != nil {
			t.Fatal(err)
		}
	}
	return ids["stepalpha"], ids["stepbeta"]
}

func addOwnerStep(t *testing.T, project, missionID, title, note string, extra ...string) {
	t.Helper()
	args := append([]string{"roadmap", project, "--set", "1", "--expect-id", missionID,
		"--add-task", title, "--task-state", "ask"}, extra...)
	if note != "" {
		args = append(args, "--task-note", note)
	}
	if code, _, stderr := ownedReminderCLI(t, args...); code != 0 {
		t.Fatalf("add owner step: exit %d: %s", code, stderr)
	}
}

type ownerStepsPayload struct {
	OwnerSteps []struct {
		ID          string `json:"id"`
		Project     string `json:"project"`
		MissionID   string `json:"mission_id"`
		TaskID      string `json:"task_id"`
		Title       string `json:"title"`
		Note        string `json:"note"`
		Asked       string `json:"asked"`
		ChatSession string `json:"chat_session"`
		Anchor      string `json:"anchor"`
		Category    string `json:"category"`
	} `json:"owner_steps"`
	Count int `json:"count"`
}

func listOwnerSteps(t *testing.T, args ...string) ownerStepsPayload {
	t.Helper()
	code, out, stderr := ownedReminderCLI(t, append([]string{"owner-steps", "--json"}, args...)...)
	if code != 0 {
		t.Fatalf("owner-steps %v: exit %d: %s", args, code, stderr)
	}
	var p ownerStepsPayload
	if err := json.Unmarshal([]byte(out), &p); err != nil {
		t.Fatalf("invalid JSON %q: %v", out, err)
	}
	return p
}

func TestOwnerStepsCreateAndListAcrossProjects(t *testing.T) {
	alpha, beta := ownerStepFixture(t)
	addOwnerStep(t, "stepalpha", alpha, "Create the App Store Connect record", "https://appstoreconnect.apple.com  then: xcrun altool --help")
	addOwnerStep(t, "stepbeta", beta, "Back up the upload keystore", "")
	// A plain pending task is not an owner step.
	if code, _, stderr := ownedReminderCLI(t, "roadmap", "stepalpha", "--set", "1", "--add-task", "ordinary work"); code != 0 {
		t.Fatalf("plain task: %s", stderr)
	}
	p := listOwnerSteps(t)
	if p.Count != 2 || len(p.OwnerSteps) != 2 {
		t.Fatalf("want 2 steps across projects, got %+v", p)
	}
	byProject := map[string]int{}
	for _, s := range p.OwnerSteps {
		byProject[s.Project]++
		if s.TaskID == "" || s.MissionID == "" || s.Asked == "" || s.Category != rules.CategoryYourSteps {
			t.Errorf("incomplete step row: %+v", s)
		}
		if s.Project == "stepalpha" && !strings.Contains(s.Note, "xcrun altool") {
			t.Errorf("note lost: %q", s.Note)
		}
	}
	if byProject["stepalpha"] != 1 || byProject["stepbeta"] != 1 {
		t.Errorf("per-project counts: %v", byProject)
	}
	if one := listOwnerSteps(t, "stepbeta"); one.Count != 1 || one.OwnerSteps[0].Project != "stepbeta" {
		t.Errorf("pattern scope: %+v", one)
	}
}

func TestOwnerStepRecordsChatSourceFromFlagsAndEnv(t *testing.T) {
	alpha, beta := ownerStepFixture(t)
	addOwnerStep(t, "stepalpha", alpha, "Approve the EC2 instance", "", "--from-chat", "sess-1", "--anchor", "msg-42")
	t.Setenv("COMMANDEM_CHAT_ADDRESS", "claude:tab-9")
	addOwnerStep(t, "stepbeta", beta, "Upload the first AAB", "")
	for _, s := range listOwnerSteps(t).OwnerSteps {
		switch s.Project {
		case "stepalpha":
			if s.ChatSession != "sess-1" || s.Anchor != "msg-42" {
				t.Errorf("explicit source lost: %+v", s)
			}
		case "stepbeta":
			if s.ChatSession != "claude:tab-9" || s.Anchor != "latest" {
				t.Errorf("env-derived source wrong: %+v", s)
			}
		}
	}
}

func TestOwnerStepCompletionRefusedInUnattendedRun(t *testing.T) {
	alpha, _ := ownerStepFixture(t)
	t.Setenv("COMMANDEM_AGENT_RUN", "1")
	// An agent MAY create a step.
	addOwnerStep(t, "stepalpha", alpha, "Buy the domain", "")
	id := listOwnerSteps(t).OwnerSteps[0].TaskID
	for _, args := range [][]string{
		{"owner-steps", "--done", id},
		{"roadmap", "stepalpha", "--set", "1", "--toggle-task", "1"},
		{"roadmap", "stepalpha", "--set", "1", "--cycle-task", "1"},
		{"roadmap", "stepalpha", "--set", "1", "--task-state", "1=done"},
	} {
		if code, _, stderr := ownedReminderCLI(t, args...); code == 0 {
			t.Errorf("%v must be refused in an unattended run (stderr %q)", args, stderr)
		}
	}
	if n := listOwnerSteps(t).Count; n != 1 {
		t.Fatalf("step must still be open after refused completions, count %d", n)
	}
	// The owner (no unattended env) completes it.
	t.Setenv("COMMANDEM_AGENT_RUN", "")
	if code, _, stderr := ownedReminderCLI(t, "owner-steps", "--done", id); code != 0 {
		t.Fatalf("owner done: %s", stderr)
	}
	if n := listOwnerSteps(t).Count; n != 0 {
		t.Errorf("done step still listed, count %d", n)
	}
}

func TestOwnerStepSnoozeHidesAndRestores(t *testing.T) {
	alpha, _ := ownerStepFixture(t)
	addOwnerStep(t, "stepalpha", alpha, "Pick the signing provider", "")
	id := listOwnerSteps(t).OwnerSteps[0].TaskID
	if code, _, stderr := ownedReminderCLI(t, "owner-steps", "--snooze", id, "--for", "4h"); code != 0 {
		t.Fatalf("snooze: %s", stderr)
	}
	if n := listOwnerSteps(t).Count; n != 0 {
		t.Errorf("snoozed step visible, count %d", n)
	}
	if n := listOwnerSteps(t, "--all").Count; n != 1 {
		t.Errorf("--all must include snoozed, count %d", n)
	}
	if code, _, stderr := ownedReminderCLI(t, "owner-steps", "--unsnooze", id); code != 0 {
		t.Fatalf("unsnooze: %s", stderr)
	}
	if n := listOwnerSteps(t).Count; n != 1 {
		t.Errorf("unsnoozed step missing, count %d", n)
	}
}

func TestOwnerStepInboxRowNotifiesOncePerEpisode(t *testing.T) {
	alpha, _ := ownerStepFixture(t)
	addOwnerStep(t, "stepalpha", alpha, "Set up Azure Trusted Signing", "az login")
	now := time.Now()
	first, second := inboxOwnerSteps(now), inboxOwnerSteps(now.Add(time.Hour))
	if len(first) != 1 || len(second) != 1 {
		t.Fatalf("want one row each read, got %d and %d", len(first), len(second))
	}
	if !first[0].Notify || first[0].Episode == "" || first[0].Episode != second[0].Episode {
		t.Errorf("episode must be stable across reads so the app notifies once: %q vs %q", first[0].Episode, second[0].Episode)
	}
	if first[0].Kind != "owner_step" || first[0].Detail != "az login" {
		t.Errorf("row: %+v", first[0])
	}
}

func TestOwnerStepWaitingRowCarriesChatAnchor(t *testing.T) {
	alpha, _ := ownerStepFixture(t)
	addOwnerStep(t, "stepalpha", alpha, "Approve the EC2 instance", "ask in chat", "--from-chat", "sess-7", "--anchor", "msg-9")
	res := gatherWaiting(t.Context(), nextSources{
		inbox: func(_ context.Context, _ time.Time, _ bool) ([]inboxItem, map[string]error) {
			return inboxOwnerSteps(time.Now()), nil
		},
		snapshot: func(context.Context) (*snapshot.Snapshot, error) { return &snapshot.Snapshot{}, nil },
		state:    func() *State { return &State{} },
		agents:   func(*snapshot.Snapshot, *State, time.Time) []StalledSession { return nil },
	}, time.Now().Add(-time.Hour), true)
	if len(res.Items) != 1 {
		t.Fatalf("want 1 item, got %+v", res.Items)
	}
	it := res.Items[0]
	if it.Category != rules.CategoryYourSteps || it.ChatSession != "sess-7" || it.Anchor != "msg-9" ||
		it.MissionID != "m-0000000a" || it.Note != "ask in chat" || it.Reason != "Approve the EC2 instance" {
		t.Errorf("owner step wire row: %+v", it)
	}
}
