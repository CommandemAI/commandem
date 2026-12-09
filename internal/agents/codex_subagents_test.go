package agents

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"os"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/squadron"
	"github.com/CommandemAI/commandem/internal/support"
)

func TestCodexSubagentProgressReachesOneAgentRow(t *testing.T) {
	for _, scenario := range []string{"subagent-progress", "subagent-activity"} {
		t.Run(scenario, func(t *testing.T) { assertCodexSubagentProgress(t, scenario) })
	}
}

func assertCodexSubagentProgress(t *testing.T, scenario string) {
	t.Helper()
	codexSteeringFixture(t, scenario)
	t.Setenv("COMMANDEM_SUPPORT_DIR", t.TempDir())
	t.Setenv("COMMANDEM_NO_SUBAGENT_ENROLL", "")
	var store *squadron.Store
	var group *squadron.Squadron
	if runtime.GOOS == "darwin" || runtime.GOOS == "linux" {
		birth := ProcLstart(os.Getpid())
		if birth == "" {
			t.Fatal("cannot establish fixture process birth")
		}
		ledger, err := json.Marshal([]map[string]any{{
			"agent": "codex", "project": "codex-child-fixture", "pid": os.Getpid(), "lstart": birth,
			"address": "codex@11111111-1111-4111-8111-111111111111", "preferenceKey": "codex-child-fixture",
		}})
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(support.Path("chat_processes.json"), ledger, 0600); err != nil {
			t.Fatal(err)
		}
		store = squadron.Open()
		group = squadron.New("child progress", "codex-child-fixture", time.Now())
		if err := store.Create(group); err != nil {
			t.Fatal(err)
		}
	}
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	var out bytes.Buffer
	opts := ChatOpts{Project: "codex-child-fixture", WorkingDir: t.TempDir(), Mode: "default", InteractiveApproval: true}
	if err := ChatViaAgent(ctx, codexAgent{}, opts, strings.NewReader("{\"text\":\"Fixture prompt\"}\n"), &out); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out.String(), "PRIVATE CHILD") || strings.Contains(out.String(), "outside-thread") {
		t.Fatalf("child text escaped its progress projection: %s", &out)
	}
	var id string
	var rows, results int
	var progress bool
	decoder := json.NewDecoder(&out)
	for {
		var event ChatEvent
		if err := decoder.Decode(&event); err == io.EOF {
			break
		} else if err != nil {
			t.Fatal(err)
		}
		switch event.Event {
		case "tool":
			if event.Tool == "Agent" {
				rows++
				id = event.ToolID
			}
		case "tool_progress":
			progress = progress || (id != "" && event.ToolID == id && event.Tool == "Bash")
		case "tool_result":
			if id != "" && event.ToolID == id && !event.ToolError {
				results++
			}
		}
	}
	if rows != 1 || results != 1 || !progress {
		t.Fatalf("want one Agent row with bound Bash progress and a terminal result; rows=%d results=%d progress=%t", rows, results, progress)
	}
	if store != nil {
		got, err := store.Load(group.ID)
		if err != nil || len(got.Members) != 1 {
			t.Fatalf("want one Bridge member after duplicate provider events: %+v %v", got, err)
		}
		m := got.Members[0]
		if m.Agent != "codex" || m.SubagentTaskID != "fixture-child" || m.Status != squadron.StatusDone || m.ReadyHead != "" {
			t.Fatalf("unexpected Bridge member: %+v", m)
		}
	}
}
