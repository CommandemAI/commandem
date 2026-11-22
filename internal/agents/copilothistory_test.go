package agents

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/acpagent"
	"github.com/CommandemAI/commandem/internal/interactionevents"
)

const copilotHistoryID = "0b1c2d3e-aaaa-bbbb-cccc-000000000003"

// copilotHistoryFixture saves an ACP profile named "copilot" whose command is a
// wrapper that first records that it started (marker file) and then runs the
// generic ACP fixture. It returns the marker path and a private COPILOT_HOME.
func copilotHistoryFixture(t *testing.T) (marker, copilotHome string) {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("COMMANDEM_HOME", filepath.Join(home, "commandem"))
	t.Setenv("COMMANDEM_AGENT_RUN", "")
	t.Cleanup(interactionevents.FlushApprovalJournal)
	copilotHome = filepath.Join(home, "copilot-home")
	t.Setenv("COPILOT_HOME", copilotHome)
	marker = filepath.Join(home, "copilot-started")
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	quote := func(s string) string { return "'" + strings.ReplaceAll(s, "'", "'\\''") + "'" }
	wrapper := filepath.Join(home, "fake-copilot")
	body := "#!/bin/sh\ntouch " + quote(marker) + "\nCOMMANDEM_CUSTOM_ACP_FIXTURE=1 exec " + quote(exe) + " -test.run=^TestCustomACPFixture$\n"
	if err := os.WriteFile(wrapper, []byte(body), 0700); err != nil {
		t.Fatal(err)
	}
	if err := acpagent.Save(acpagent.Profile{Name: "copilot", Label: "GitHub Copilot", Command: wrapper, Sandbox: acpagent.SandboxNone}); err != nil {
		t.Fatal(err)
	}
	return marker, copilotHome
}

// seedCopilotStore writes a synthetic saved session in the real on-disk shape.
// Nothing here is real transcript content.
// seedCopilotStore writes a synthetic event log. version is the raw JSON text of
// session.start data.version: real Copilot sessions write the NUMBER 1, so a
// caller passes `1` (or `"1"` to check that the string form is refused).
func seedCopilotStore(t *testing.T, copilotHome, id, version string) {
	t.Helper()
	dir := filepath.Join(copilotHome, "session-state", id)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	body := strings.Join([]string{
		`{"id":"1","timestamp":"2026-11-18T00:00:00.000Z","type":"session.start","data":{"version":` + version + `}}`,
		`{"id":"2","timestamp":"2026-11-18T00:01:00.000Z","type":"user.message","data":{"content":"saved Copilot message","transformedContent":"saved Copilot message plus injected context"}}`,
		`{"id":"3","timestamp":"2026-11-18T00:01:01.000Z","type":"assistant.message","data":{"content":""}}`,
		`{"id":"4","timestamp":"2026-11-18T00:01:02.000Z","type":"tool.execution_complete","data":{"result":"tool output"}}`,
		`{"id":"5","timestamp":"2026-11-18T00:01:03.000Z","type":"assistant.message","data":{"content":"saved Copilot answer","phase":"final_answer"}}`,
	}, "\n") + "\n"
	if err := os.WriteFile(filepath.Join(dir, "events.jsonl"), []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
}

func copilotChat(t *testing.T, agentProfile, input string) []ChatEvent {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	opts := ChatOpts{Project: "fixture-project", WorkingDir: t.TempDir(), ResumeID: copilotHistoryID}
	var out strings.Builder
	if err := ChatViaAgent(ctx, newACPCustomAgent(agentProfile), opts, strings.NewReader(input), &out); err != nil {
		t.Fatal(err)
	}
	var events []ChatEvent
	for _, line := range strings.Split(out.String(), "\n") {
		var e ChatEvent
		if json.Unmarshal([]byte(line), &e) == nil && e.Event != "" {
			events = append(events, e)
		}
	}
	return events
}

func started(marker string) bool {
	_, err := os.Stat(marker)
	return err == nil
}

func TestCopilotSavedSessionShowsLocalHistoryWithoutStartingCopilot(t *testing.T) {
	marker, home := copilotHistoryFixture(t)
	seedCopilotStore(t, home, copilotHistoryID, "1")
	events := copilotChat(t, "copilot", "")
	if started(marker) {
		t.Fatal("Copilot must not start just to show history")
	}
	ready, session := false, false
	var shown []ChatEvent
	for _, e := range events {
		switch e.Event {
		case "ready":
			ready = true
		case "session":
			session = session || !ready && e.Session == copilotHistoryID
		case "message":
			if !ready && e.Historical {
				shown = append(shown, e)
			}
		}
	}
	if !ready || !session || len(shown) != 2 ||
		shown[0].Role != "user" || shown[0].Text != "saved Copilot message" || shown[0].Ts != "2026-11-18T00:01:00.000Z" ||
		shown[1].Role != "assistant" || shown[1].Text != "saved Copilot answer" || shown[1].Ts != "2026-11-18T00:01:03.000Z" {
		t.Fatalf("history before ready: ready=%t session=%t shown=%+v", ready, session, shown)
	}
}

func TestCopilotSavedSessionWithoutReadableStoreShowsOneNotice(t *testing.T) {
	const want = "Earlier messages appear after you send a message."
	for _, scenario := range []string{"nostore", "badversion", "stringversion"} {
		t.Run(scenario, func(t *testing.T) {
			marker, home := copilotHistoryFixture(t)
			switch scenario {
			case "badversion":
				seedCopilotStore(t, home, copilotHistoryID, "2")
			case "stringversion":
				seedCopilotStore(t, home, copilotHistoryID, `"1"`)
			}
			notices, ready := 0, false
			for _, e := range copilotChat(t, "copilot", "") {
				switch e.Event {
				case "notice":
					if e.Text != want {
						t.Fatalf("unexpected notice %q", e.Text)
					}
					notices++
				case "ready":
					ready = true
				case "message":
					t.Fatalf("no history may be shown: %+v", e)
				}
			}
			if started(marker) {
				t.Fatal("Copilot must not start")
			}
			if notices != 1 || !ready {
				t.Fatalf("notices=%d ready=%t", notices, ready)
			}
		})
	}
}

func TestCopilotFirstTurnStillResumesSavedSession(t *testing.T) {
	t.Setenv("COMMANDEM_CUSTOM_ACP_EXPECT_RESUME", copilotHistoryID)
	marker, home := copilotHistoryFixture(t)
	seedCopilotStore(t, home, copilotHistoryID, "1")
	results := 0
	historical := 0
	for _, e := range copilotChat(t, "copilot", "{\"text\":\"continue\"}\n") {
		if e.Event == "result" {
			results++
		}
		if e.Event == "message" && e.Historical {
			historical++
		}
	}
	// The fixture exits with status 6 if session/load names any other id.
	if !started(marker) || results != 1 || historical != 2 {
		t.Fatalf("started=%t results=%d historical=%d", started(marker), results, historical)
	}
}

func TestOtherACPAgentStillPreloadsThroughTheAgent(t *testing.T) {
	t.Setenv("COMMANDEM_CUSTOM_ACP_REPLAY", "1")
	t.Setenv("COMMANDEM_CUSTOM_ACP_EXPECT_RESUME", copilotHistoryID)
	marker, home := copilotHistoryFixture(t)
	// A Copilot store with the same id must not be read for another agent.
	seedCopilotStore(t, home, copilotHistoryID, "1")
	exe, _ := os.Executable()
	other := filepath.Join(filepath.Dir(marker), "fake-other")
	body := "#!/bin/sh\ntouch '" + marker + "'\nCOMMANDEM_CUSTOM_ACP_FIXTURE=1 exec '" + exe + "' -test.run=^TestCustomACPFixture$\n"
	if err := os.WriteFile(other, []byte(body), 0700); err != nil {
		t.Fatal(err)
	}
	if err := acpagent.Save(acpagent.Profile{Name: "other", Label: "Other", Command: other, Sandbox: acpagent.SandboxNone}); err != nil {
		t.Fatal(err)
	}
	var texts []string
	for _, e := range copilotChat(t, "other", "") {
		if e.Event == "message" && e.Historical {
			texts = append(texts, e.Text)
		}
	}
	if !started(marker) || len(texts) != 2 || texts[0] != "saved question" || texts[1] != "saved answer" {
		t.Fatalf("started=%t texts=%v", started(marker), texts)
	}
}

// A session Copilot created and never ran a turn in (a workspace.yaml and no
// events.jsonl) has no earlier messages, so the tab shows nothing: no history, no
// notice (the notice says messages WILL appear), and the agent is not started.
func TestCopilotEmptySavedSessionShowsNothing(t *testing.T) {
	marker, home := copilotHistoryFixture(t)
	dir := filepath.Join(home, "session-state", copilotHistoryID)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "workspace.yaml"), []byte("id: "+copilotHistoryID+"\ncwd: /work/demo\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	ready := false
	for _, e := range copilotChat(t, "copilot", "") {
		switch e.Event {
		case "ready":
			ready = true
		case "notice":
			t.Fatalf("an empty session must not show a notice: %q", e.Text)
		case "message":
			t.Fatalf("an empty session has no history: %+v", e)
		}
	}
	if started(marker) {
		t.Fatal("Copilot must not start")
	}
	if !ready {
		t.Fatal("chat never became ready")
	}
}
