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
	"github.com/CommandemAI/commandem/internal/sources/claude"
)

// ownerStepFixture registers two projects, each with one Mission and one plain
// task, under a private HOME and support dir. Returns the Mission ids.
func ownerStepFixture(t *testing.T) (alpha, beta string) {
	t.Helper()
	// Most fixtures file legacy or deliberately incomplete steps; the guard
	// tests turn it back on (see guardFixture).
	ownerStepGuardOff = true
	t.Cleanup(func() { ownerStepGuardOff = false })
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
		ID           string `json:"id"`
		Project      string `json:"project"`
		MissionID    string `json:"mission_id"`
		TaskID       string `json:"task_id"`
		Title        string `json:"title"`
		Note         string `json:"note"`
		Asked        string `json:"asked"`
		ChatSession  string `json:"chat_session"`
		Anchor       string `json:"anchor"`
		AskExcerpt   string `json:"ask_excerpt"`
		AskExcerptAt string `json:"ask_excerpt_at"`
		AnchorNote   string `json:"anchor_note"`
		Category     string `json:"category"`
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
			if s.ChatSession != "claude:tab-9" || s.Anchor != "" || s.Anchor == "latest" {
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

// writeAskTranscript writes a Claude transcript for dir with the given
// (uuid, role, text) records and returns the session id.
func writeAskTranscript(t *testing.T, dir string, recs [][3]string) string {
	t.Helper()
	t.Setenv("CLAUDE_CONFIG_DIR", "")
	sid := "11111111-2222-3333-4444-555555555555"
	pdir := filepath.Join(os.Getenv("HOME"), ".claude", "projects", claude.EncodePath(dir))
	if err := os.MkdirAll(pdir, 0700); err != nil {
		t.Fatal(err)
	}
	var b strings.Builder
	for i, r := range recs {
		line, _ := json.Marshal(map[string]any{
			"type": r[1], "uuid": r[0], "timestamp": fmt.Sprintf("2026-11-25T10:00:%02dZ", i),
			"message": map[string]any{"role": r[1], "content": r[2]},
		})
		b.Write(line)
		b.WriteString("\n")
	}
	if err := os.WriteFile(filepath.Join(pdir, sid+".jsonl"), []byte(b.String()), 0600); err != nil {
		t.Fatal(err)
	}
	return sid
}

func TestOwnerStepResolvesConcreteAnchorAndKeepsRedactedExcerpt(t *testing.T) {
	alpha, _ := ownerStepFixture(t)
	dir := filepath.Join(os.Getenv("HOME"), "projects", "stepalpha")
	secret := "Authorization: Bearer abcdefghijklmnopqrstuvwxyz0123456789ABCD"
	sid := writeAskTranscript(t, dir, [][3]string{
		{"u-1", "user", "set up the account"},
		{"a-early", "assistant", "an earlier answer"},
		{"u-2", "user", "ok"},
		{"a-ask", "assistant", "Use " + secret + " then approve the EC2 instance. Do you approve?"},
		{"u-3", "user", "later chatter"},
		{"a-late", "assistant", "much later message that must not be the anchor"},
	})
	t.Setenv("COMMANDEM_PRIVACY_MODE", "standard")
	addOwnerStep(t, "stepalpha", alpha, "Approve the EC2 instance", "", "--from-chat", sid, "--anchor", "uuid:a-ask")
	s := listOwnerSteps(t).OwnerSteps[0]
	if s.Anchor != "uuid:a-ask" {
		t.Fatalf("anchor = %q, want the sender uuid, not the later assistant message", s.Anchor)
	}
	if strings.Contains(s.AskExcerpt, "abcdefghijklmnopqrstuvwxyz") || !strings.Contains(s.AskExcerpt, "Do you approve?") || strings.Contains(s.AskExcerpt, "much later message") || s.AskExcerptAt == "" {
		t.Errorf("excerpt = %q at %q", s.AskExcerpt, s.AskExcerptAt)
	}
}

func TestOwnerStepExcerptMasksSecretsAndIsCapped(t *testing.T) {
	alpha, _ := ownerStepFixture(t)
	dir := filepath.Join(os.Getenv("HOME"), "projects", "stepalpha")
	secret := "Authorization: Bearer abcdefghijklmnopqrstuvwxyz0123456789ABCD"
	long := strings.Repeat("filler words ", 400) + secret + " approve?"
	sid := writeAskTranscript(t, dir, [][3]string{{"a-1", "assistant", long}})
	t.Setenv("COMMANDEM_PRIVACY_MODE", "standard")
	addOwnerStep(t, "stepalpha", alpha, "Approve", "", "--from-chat", sid, "--anchor", "uuid:a-1")
	s := listOwnerSteps(t).OwnerSteps[0]
	if s.Anchor != "uuid:a-1" || strings.Contains(s.AskExcerpt, "abcdefghijklmnopqrstuvwxyz") || !strings.Contains(s.AskExcerpt, "[redacted") {
		t.Errorf("secret not masked: %q", s.AskExcerpt)
	}
	if len(s.AskExcerpt) > 2048+8 || !strings.HasSuffix(s.AskExcerpt, "approve?") {
		t.Errorf("excerpt cap/tail wrong: len %d", len(s.AskExcerpt))
	}
}

func TestOwnerStepKeepsNoExcerptOutsideStandardPrivacy(t *testing.T) {
	alpha, _ := ownerStepFixture(t)
	dir := filepath.Join(os.Getenv("HOME"), "projects", "stepalpha")
	sid := writeAskTranscript(t, dir, [][3]string{{"a-1", "assistant", "approve the thing?"}})
	t.Setenv("COMMANDEM_PRIVACY_MODE", "incognito")
	addOwnerStep(t, "stepalpha", alpha, "Approve", "", "--from-chat", sid, "--anchor", "uuid:a-1")
	s := listOwnerSteps(t).OwnerSteps[0]
	if s.Anchor != "uuid:a-1" || s.AskExcerpt != "" || s.AnchorNote != "excerpt_withheld_privacy" {
		t.Errorf("incognito kept an excerpt: %+v", s)
	}
}

func TestOwnerStepUnresolvedAnchorStaysBlankAndSaysWhy(t *testing.T) {
	alpha, _ := ownerStepFixture(t)
	t.Setenv("COMMANDEM_PRIVACY_MODE", "standard")
	addOwnerStep(t, "stepalpha", alpha, "Approve", "", "--from-chat", "claude@no-such-lane")
	s := listOwnerSteps(t).OwnerSteps[0]
	if s.Anchor != "" || s.Anchor == "latest" || s.AnchorNote != "session_unknown" || s.AskExcerpt != "" {
		t.Errorf("fallback: %+v", s)
	}
}

func TestOwnerStepRejectsAnchorLatest(t *testing.T) {
	alpha, _ := ownerStepFixture(t)
	code, _, stderr := ownedReminderCLI(t, "roadmap", "stepalpha", "--set", "1", "--expect-id", alpha,
		"--add-task", "Approve", "--task-state", "ask", "--from-chat", "sess-1", "--anchor", "latest")
	if code == 0 || !strings.Contains(stderr, "uuid:") || !strings.Contains(stderr, "latest") {
		t.Fatalf("latest must be refused: %d %s", code, stderr)
	}
	if n := listOwnerSteps(t).Count; n != 0 {
		t.Fatalf("refused ask was recorded, count %d", n)
	}
	addOwnerStep(t, "stepalpha", alpha, "Approve", "", "--from-chat", "sess-1", "--anchor", "uuid:sender-known")
	s := listOwnerSteps(t).OwnerSteps[0]
	if s.Anchor != "uuid:sender-known" {
		t.Fatalf("sender uuid not recorded: %+v", s)
	}
}

func TestOwnerStepsWeekCount(t *testing.T) {
	steps := []rules.OwnerStep{{Urgency: rules.UrgencyWeek}, {Urgency: rules.UrgencyLater}, {Urgency: rules.UrgencyWeek}}
	if got := ownerStepsWeekCount(steps); got != 2 {
		t.Fatalf("week count = %d, want 2", got)
	}
}
