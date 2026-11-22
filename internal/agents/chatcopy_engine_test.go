package agents

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/acpagent"
	"github.com/CommandemAI/commandem/internal/chatcopy"
	"github.com/CommandemAI/commandem/internal/interactionevents"
)

const noticeText = "Earlier messages appear after you send a message."

func parseEvents(t *testing.T, out string) []ChatEvent {
	t.Helper()
	var events []ChatEvent
	for _, line := range strings.Split(out, "\n") {
		var e ChatEvent
		if json.Unmarshal([]byte(line), &e) == nil && e.Event != "" {
			events = append(events, e)
		}
	}
	return events
}

func runChatEvents(t *testing.T, agent TurnAgent, opts ChatOpts, input string) []ChatEvent {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	var out strings.Builder
	if err := ChatViaAgent(ctx, agent, opts, strings.NewReader(input), &out); err != nil {
		t.Fatal(err)
	}
	return parseEvents(t, out.String())
}

// copyHistoryBeforeReady returns the historical messages that arrived before
// ready, and the notices seen before ready.
func copyHistoryBeforeReady(events []ChatEvent) (msgs []ChatEvent, notices []string) {
	for _, e := range events {
		if e.Event == "ready" {
			break
		}
		switch e.Event {
		case "message":
			if e.Historical {
				msgs = append(msgs, e)
			}
		case "notice":
			notices = append(notices, e.Text)
		}
	}
	return
}

// copyFixture gives a private HOME/support for engine tests and returns the
// support dir.
func copyFixture(t *testing.T) string {
	t.Helper()
	home := t.TempDir()
	sup := filepath.Join(home, "support")
	if err := os.Mkdir(sup, 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", home)
	t.Setenv("COMMANDEM_HOME", filepath.Join(home, "commandem"))
	t.Setenv("COMMANDEM_SUPPORT_DIR", sup)
	t.Setenv("COMMANDEM_AGENT_RUN", "")
	t.Cleanup(interactionevents.FlushApprovalJournal)
	return sup
}

// onlySupport points the support dir at a fresh private folder without touching
// HOME or COMMANDEM_HOME (a fixture may already have saved profiles there).
func onlySupport(t *testing.T) string {
	t.Helper()
	sup := filepath.Join(t.TempDir(), "support")
	if err := os.Mkdir(sup, 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("COMMANDEM_SUPPORT_DIR", sup)
	return sup
}

type namedFake struct {
	fakeAgent
	name string
}

func (n *namedFake) Name() string { return n.name }

func TestChatCopyEnabledConditions(t *testing.T) {
	cases := []struct {
		name  string
		agent string
		opts  ChatOpts
		want  bool
	}{
		{"standard", "grok", ChatOpts{}, true},
		{"explicit standard", "acp:x", ChatOpts{PrivacyMode: "standard"}, true},
		{"incognito flag", "grok", ChatOpts{Incognito: true}, false},
		{"incognito mode", "grok", ChatOpts{PrivacyMode: "incognito"}, false},
		{"strict mode", "grok", ChatOpts{PrivacyMode: "strict"}, false},
		{"unknown mode", "grok", ChatOpts{PrivacyMode: "mystery"}, false},
		{"skip list", "gemini", ChatOpts{}, false},
	}
	for _, c := range cases {
		if got := chatCopyEnabled(c.opts, c.agent); got != c.want {
			t.Errorf("%s: got %v want %v", c.name, got, c.want)
		}
	}
}

// (1) An agent with no reader gets its history from the copy after a relaunch,
// and the agent is not started to fetch it.
func TestChatCopyServesACPAgentWithoutReaderAfterRelaunch(t *testing.T) {
	marker, _ := copilotHistoryFixture(t)
	sup := onlySupport(t)
	exe, _ := os.Executable()
	other := filepath.Join(filepath.Dir(marker), "fake-other")
	started := filepath.Join(filepath.Dir(marker), "other-started")
	body := "#!/bin/sh\ntouch '" + started + "'\nCOMMANDEM_CUSTOM_ACP_FIXTURE=1 exec '" + exe + "' -test.run=^TestCustomACPFixture$\n"
	if err := os.WriteFile(other, []byte(body), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := acpagent.Save(acpagent.Profile{Name: "other", Label: "Other", Command: other, Sandbox: acpagent.SandboxNone}); err != nil {
		t.Fatal(err)
	}
	opts := ChatOpts{Project: "fixture-project", WorkingDir: t.TempDir()}
	events := runChatEvents(t, newACPCustomAgent("other"), opts, "{\"text\":\"my first question\"}\n")
	var sid string
	for _, e := range events {
		if e.Event == "result" {
			sid = e.Session
		}
	}
	if sid == "" {
		t.Fatal("chat 1 produced no session")
	}
	h, err := chatcopy.Read(sup, "acp:other", sid)
	if err != nil || len(h.Messages) != 2 || h.Messages[0].Role != "user" || h.Messages[0].Text != "my first question" ||
		h.Messages[1].Role != "assistant" || !strings.Contains(h.Messages[1].Text, "hello from fixture") {
		t.Fatalf("copy after chat 1: %v %+v", err, h)
	}
	if strings.Contains(readAll(t, filepath.Join(sup, "chat_copy")), "rm -rf") {
		t.Fatal("tool text leaked into the copy")
	}
	os.Remove(started)

	// Synthetic relaunch: a new chat resumes the session with no prompt.
	opts.ResumeID = sid
	events = runChatEvents(t, newACPCustomAgent("other"), opts, "")
	msgs, notices := copyHistoryBeforeReady(events)
	if len(msgs) != 2 || msgs[0].Text != "my first question" || msgs[0].HistorySource != HistorySourceCopy ||
		msgs[1].Role != "assistant" || msgs[1].HistorySource != HistorySourceCopy || len(notices) != 0 {
		t.Fatalf("history before ready: %+v notices=%v", msgs, notices)
	}
	if _, err := os.Stat(started); err == nil {
		t.Fatal("the agent was started just to show history")
	}
}

func readAll(t *testing.T, dir string) string {
	t.Helper()
	var b strings.Builder
	filepath.Walk(dir, func(p string, fi os.FileInfo, err error) error {
		if err == nil && fi.Mode().IsRegular() {
			data, _ := os.ReadFile(p)
			b.Write(data)
		}
		return nil
	})
	return b.String()
}

// The resume-per-turn adapter path (fake agent) writes and reads the same way,
// and without a copy behaves as before (nothing shown).
func TestChatCopyResumePerTurnWriteAndRead(t *testing.T) {
	sup := copyFixture(t)
	f := &fakeAgent{}
	opts := ChatOpts{Project: "p", WorkingDir: t.TempDir()}
	runChatEvents(t, f, opts, "{\"text\":\"question one\"}\n")
	h, _ := chatcopy.Read(sup, "fake", "S1")
	if len(h.Messages) != 2 || h.Messages[0].Text != "question one" || h.Messages[1].Text != "hi" {
		t.Fatalf("copy: %+v", h)
	}
	f2 := &fakeAgent{}
	opts.ResumeID = "S1"
	msgs, _ := copyHistoryBeforeReady(runChatEvents(t, f2, opts, ""))
	if len(msgs) != 2 || msgs[1].Text != "hi" || msgs[0].HistorySource != HistorySourceCopy || f2.commands != 0 {
		t.Fatalf("relaunch: %+v commands=%d", msgs, f2.commands)
	}
	opts.ResumeID = "no-such-copy"
	msgs, notices := copyHistoryBeforeReady(runChatEvents(t, &fakeAgent{}, opts, ""))
	if len(msgs) != 0 || len(notices) != 0 {
		t.Fatalf("no copy must behave as before: %+v %v", msgs, notices)
	}
}

func privateCopyDirEmpty(t *testing.T, sup string) bool {
	t.Helper()
	_, err := os.Stat(filepath.Join(sup, "chat_copy"))
	return os.IsNotExist(err)
}

// (2) A private or non-standard privacy tab writes nothing; the standard
// control with the identical agent does write, so the check can fail.
func TestChatCopyPrivateAndNonStandardTabsWriteNothing(t *testing.T) {
	sup := copyFixture(t)
	runChatEvents(t, &fakeAgent{}, ChatOpts{Project: "p", WorkingDir: t.TempDir(), PrivacyMode: "standard"}, "{\"text\":\"control\"}\n")
	if h, _ := chatcopy.Read(sup, "fake", "S1"); len(h.Messages) != 2 {
		t.Fatalf("control did not write: %+v", h)
	}
	for _, mode := range []string{"incognito", "strict", "mystery"} {
		sup := copyFixture(t)
		ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
		// A refused turn may return an error; only the absence of state matters.
		_ = ChatViaAgent(ctx, &fakeAgent{}, ChatOpts{Project: "p", WorkingDir: t.TempDir(), PrivacyMode: mode}, strings.NewReader("{\"text\":\"secret plans\"}\n"), io.Discard)
		cancel()
		if !privateCopyDirEmpty(t, sup) {
			t.Errorf("privacy mode %q wrote a copy", mode)
		}
	}
	sup = copyFixture(t)
	_ = ChatViaAgent(t.Context(), &fakeAgent{}, ChatOpts{Project: "p", WorkingDir: t.TempDir(), Incognito: true}, strings.NewReader("{\"text\":\"x\"}\n"), io.Discard)
	if !privateCopyDirEmpty(t, sup) {
		t.Error("Incognito wrote a copy")
	}
}

// (3) A privacy-held message (the gate refuses it before the agent runs) writes
// nothing, not even the owner's text.
func TestChatCopyPrivacyHeldMessageWritesNothing(t *testing.T) {
	origPath := os.Getenv("PATH")
	opts, _, _, _ := privacyChatFixture(t, "classification = \"internal\"\n")
	sup := filepath.Join(t.TempDir(), "support")
	t.Setenv("COMMANDEM_SUPPORT_DIR", sup)
	credential := "AKIA" + strings.Repeat("8", 16)
	input, _ := json.Marshal(userTurn{Text: "token=" + credential})
	agent := &fakeAgent{}
	var out bytes.Buffer
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	if err := ChatViaAgent(ctx, agent, opts, bytes.NewReader(append(input, '\n')), &out); err != nil {
		t.Fatal(err)
	}
	if agent.commands != 0 {
		t.Fatal("held message reached the agent")
	}
	if !privateCopyDirEmpty(t, sup) {
		t.Fatalf("held message wrote a copy: %s", readAll(t, sup))
	}
	// Control: the same fixture with an ordinary message writes (the fixture
	// narrows PATH to its fake provider; the fake agent needs printf).
	t.Setenv("PATH", origPath)
	ok, _ := json.Marshal(userTurn{Text: "an ordinary message"})
	if err := ChatViaAgent(ctx, &fakeAgent{}, opts, bytes.NewReader(append(ok, '\n')), io.Discard); err != nil {
		t.Fatal(err)
	}
	if h, _ := chatcopy.Read(sup, "fake", "S1"); len(h.Messages) != 2 {
		t.Fatalf("control did not write: %+v", h)
	}
}

// (4) A skip-list agent writes no copy, and the copy is never read for it.
func TestChatCopySkipListAgentsWriteAndReadNothing(t *testing.T) {
	sup := copyFixture(t)
	for _, name := range []string{"gemini", "antigravity", "codex", "claude", "local"} {
		if err := chatcopy.Append(sup, "acp:seed", "S1", chatcopy.Entry{Role: "user", Text: "seed"}); err != nil {
			t.Fatal(err)
		}
		a := &namedFake{name: name}
		_ = ChatViaAgent(t.Context(), a, ChatOpts{Project: "p", WorkingDir: t.TempDir()}, strings.NewReader("{\"text\":\"hello\"}\n"), io.Discard)
		for _, dir := range []string{name} {
			if _, err := os.Stat(filepath.Join(sup, "chat_copy", dir)); err == nil {
				t.Errorf("%s wrote a copy", name)
			}
		}
		if _, ok := chatCopyHistory(ChatOpts{}, name, "S1"); ok {
			t.Errorf("%s read a copy", name)
		}
	}
}

// (5) Grok and the Copilot preset with an unreadable-format store show the copy
// INSTEAD of the notice and never start the agent; with no copy they show
// exactly the notice as before.
func TestChatCopyReplacesNoticeForGrok(t *testing.T) {
	grokQualBeforeRun = func(root string) {
		if err := chatcopy.Append(filepath.Join(root, "support"), "grok", "grok-synthetic-owned",
			chatcopy.Entry{Role: "user", Text: "kept question", Ts: "2026-11-20T10:00:00Z"},
			chatcopy.Entry{Role: "assistant", Text: "kept answer", Ts: "2026-11-20T10:00:01Z"}); err != nil {
			t.Fatal(err)
		}
	}
	defer func() { grokQualBeforeRun = nil }()
	err, _, events, _ := grokQualificationRun(t, "resume-idle-badversion")
	if err != nil {
		t.Fatal(err)
	}
	msgs, notices := copyHistoryBeforeReady(events)
	for _, n := range notices {
		if n == noticeText {
			t.Fatal("the notice was shown although a copy exists")
		}
	}
	if len(msgs) != 2 || msgs[0].Text != "kept question" || msgs[1].Text != "kept answer" ||
		msgs[0].HistorySource != HistorySourceCopy {
		t.Fatalf("copy instead of notice: %+v %v", msgs, notices)
	}
}

func TestChatCopyAbsentKeepsGrokNoticeExactly(t *testing.T) {
	for _, scenario := range []string{"resume-idle-badversion", "resume-idle-nostore"} {
		err, _, events, _ := grokQualificationRun(t, scenario)
		if err != nil {
			t.Fatal(err)
		}
		msgs, notices := copyHistoryBeforeReady(events)
		var grokNotices []string
		for _, n := range notices {
			if n == noticeText {
				grokNotices = append(grokNotices, n)
			}
		}
		if len(msgs) != 0 || len(grokNotices) != 1 {
			t.Fatalf("%s: msgs=%+v notices=%v", scenario, msgs, notices)
		}
	}
}

// (6) Grok whose reader works never reads the copy.
func TestChatCopyNotReadWhenGrokReaderWorks(t *testing.T) {
	grokQualBeforeRun = func(root string) {
		if err := chatcopy.Append(filepath.Join(root, "support"), "grok", "grok-synthetic-owned",
			chatcopy.Entry{Role: "user", Text: "COPY TEXT must not show"}); err != nil {
			t.Fatal(err)
		}
	}
	defer func() { grokQualBeforeRun = nil }()
	err, _, events, _ := grokQualificationRun(t, "resume-idle")
	if err != nil {
		t.Fatal(err)
	}
	msgs, _ := copyHistoryBeforeReady(events)
	if len(msgs) != 2 || msgs[0].Text != "saved Grok message" || msgs[0].HistorySource != "" {
		t.Fatalf("reader output: %+v", msgs)
	}
	for _, m := range msgs {
		if strings.Contains(m.Text, "COPY TEXT") {
			t.Fatal("copy was read although the reader worked")
		}
	}
}

func TestChatCopyCopilotNoticeReplacedOnlyWhenReaderFails(t *testing.T) {
	marker, home := copilotHistoryFixture(t)
	sup := onlySupport(t)
	seed := func(text string) {
		if err := chatcopy.Append(sup, "acp:copilot", copilotHistoryID, chatcopy.Entry{Role: "user", Text: text, Ts: "2026-11-20T10:00:00Z"}); err != nil {
			t.Fatal(err)
		}
	}
	// Unsupported version, no copy: exactly the notice.
	seedCopilotStore(t, home, copilotHistoryID, "2")
	msgs, notices := copyHistoryBeforeReady(copilotChat(t, "copilot", ""))
	if len(msgs) != 0 || len(notices) != 1 || notices[0] != noticeText {
		t.Fatalf("no copy: %+v %v", msgs, notices)
	}
	// Unsupported version with a copy: the copy replaces the notice.
	seed("kept copilot question")
	msgs, notices = copyHistoryBeforeReady(copilotChat(t, "copilot", ""))
	if len(msgs) != 1 || msgs[0].Text != "kept copilot question" || msgs[0].HistorySource != HistorySourceCopy || len(notices) != 0 {
		t.Fatalf("copy: %+v %v", msgs, notices)
	}
	// Working reader: the reader's text, never the copy.
	seedCopilotStore(t, home, copilotHistoryID, "1")
	msgs, _ = copyHistoryBeforeReady(copilotChat(t, "copilot", ""))
	if len(msgs) != 2 || msgs[0].Text != "saved Copilot message" || msgs[0].HistorySource != "" {
		t.Fatalf("reader: %+v", msgs)
	}
	// A never-ran Copilot session stays empty even with a copy present.
	if err := os.RemoveAll(filepath.Join(home, "session-state", copilotHistoryID)); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(home, "session-state", copilotHistoryID)
	os.MkdirAll(dir, 0o700)
	os.WriteFile(filepath.Join(dir, "workspace.yaml"), []byte("id: "+copilotHistoryID+"\n"), 0o600)
	msgs, notices = copyHistoryBeforeReady(copilotChat(t, "copilot", ""))
	if len(msgs) != 0 || len(notices) != 0 {
		t.Fatalf("empty session: %+v %v", msgs, notices)
	}
	if _, err := os.Stat(marker); err == nil {
		t.Fatal("Copilot was started")
	}
}

// (7) A write failure never fails the turn.
func TestChatCopyWriteFailureDoesNotFailTheTurn(t *testing.T) {
	sup := copyFixture(t)
	if err := os.WriteFile(filepath.Join(sup, "chat_copy"), []byte("not a folder"), 0o600); err != nil {
		t.Fatal(err)
	}
	events := runChatEvents(t, &fakeAgent{}, ChatOpts{Project: "p", WorkingDir: t.TempDir()}, "{\"text\":\"hello\"}\n")
	results, errs := 0, 0
	for _, e := range events {
		switch e.Event {
		case "result":
			results++
		case "error":
			errs++
		}
	}
	if results != 1 || errs != 0 {
		t.Fatalf("results=%d errors=%d", results, errs)
	}
}
