package e2e

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/agents"
	"github.com/CommandemAI/commandem/internal/announce"
	"github.com/CommandemAI/commandem/internal/ownerask"
)

func TestAdmiralRelayResolvesLiveSession(t *testing.T) {
	const (
		project = "relay-fixture"
		session = "original-session"
		old     = "claude@00000000-0000-4000-8000-000000000001"
		current = "claude@00000000-0000-4000-8000-000000000002"
		other   = "claude@00000000-0000-4000-8000-000000000003"
	)
	pid := os.Getpid()
	birth := agents.ProcLstart(pid)
	if birth == "" {
		t.Fatal("cannot verify the e2e fixture process start time")
	}

	for _, tc := range []struct {
		name    string
		live    bool
		address string
		status  string
	}{
		{name: "stale cached address finds live session", live: true, address: current, status: "staged"},
		{name: "cached address without a live session is unresolved", status: "failed"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := newCLI(t)
			state := filepath.Join(c.home, "relay-state")
			if err := os.Mkdir(state, 0o700); err != nil {
				t.Fatal(err)
			}
			entry := ownerask.RelayEntry{
				Project: project, TaskID: "t-reply", Title: "Approve fixture", Kind: "decision",
				Lane: old, SessionID: session, Answer: "Yes",
			}
			writeJSONFile(t, filepath.Join(state, "owner_step_answers.json"), ownerask.AnswersFile{
				SchemaVersion: ownerask.AnswersSchema,
				Answers: map[string]ownerask.AnswerEntry{
					project + ":m-fixture:t-reply": {Answered: true, Relay: &entry},
				},
			})
			row := func(address, sid, start string) map[string]any {
				return map[string]any{"address": address, "session_id": sid, "project": project,
					"pid": pid, "lstart": start, "state": "idle", "agent": "claude"}
			}
			rows := []map[string]any{
				row(old, session, "different process start"),
				row(other, "different-session", birth),
			}
			if tc.live {
				rows = append(rows, row(current, session, birth))
			}
			writeJSONFile(t, filepath.Join(state, "chat_processes.json"), rows)

			out, stderr, code := c.runEnv([]string{"COMMANDEM_SUPPORT_DIR=" + state}, "admiral", "relay", "--json")
			if code != 0 {
				t.Fatalf("relay exit %d: %s\n%s", code, out, stderr)
			}
			var result struct {
				Relay struct {
					Rows []struct {
						Status string `json:"status"`
						Error  string `json:"error"`
					} `json:"relayed"`
				} `json:"admiral_relay"`
			}
			if err := json.Unmarshal([]byte(out), &result); err != nil || len(result.Relay.Rows) != 1 {
				t.Fatalf("relay result: %v\n%s", err, out)
			}
			stagedDir := filepath.Join(state, "announce")
			staged, err := os.ReadDir(stagedDir)
			if err != nil && !errors.Is(err, os.ErrNotExist) {
				t.Fatal(err)
			}
			if !tc.live {
				if row := result.Relay.Rows[0]; row.Status != tc.status || !strings.Contains(row.Error, "unresolved") || len(staged) != 0 {
					t.Fatalf("unresolved session staged %d note(s): %s", len(staged), out)
				}
				return
			}
			if result.Relay.Rows[0].Status != tc.status || len(staged) != 1 {
				t.Fatalf("live session staged %d note(s): %s", len(staged), out)
			}
			data, err := os.ReadFile(filepath.Join(stagedDir, staged[0].Name()))
			if err != nil {
				t.Fatal(err)
			}
			var note announce.Record
			if err := json.Unmarshal(data, &note); err != nil || note.To != tc.address {
				t.Fatalf("staged destination = %q, want %q: %v", note.To, tc.address, err)
			}
		})
	}
}
