package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/agentaccount"
	"github.com/CommandemAI/commandem/internal/agents"
	"github.com/CommandemAI/commandem/internal/chathistorywire"
)

type sessionsPageIntegrationFixture struct {
	home, project, otherProject, profileHome, otherHome, path, marker string
}

func newSessionsPageIntegrationFixture(t *testing.T, count int) sessionsPageIntegrationFixture {
	t.Helper()
	home := t.TempDir()
	for key, value := range map[string]string{
		"HOME": home, "USERPROFILE": home, "COMMANDEM_HOME": filepath.Join(home, "support"),
		"CODEX_HOME": filepath.Join(home, ".codex"), "CLAUDE_CONFIG_DIR": filepath.Join(home, "claude"),
		"GEMINI_CLI_HOME": filepath.Join(home, "gemini"), "COMMANDEM_NO_DOTENV": "1",
	} {
		t.Setenv(key, value)
	}
	f := sessionsPageIntegrationFixture{home: home, project: filepath.Join(home, "project-a"), otherProject: filepath.Join(home, "project-b"), marker: filepath.Join(home, "vendor-marker")}
	for _, project := range []struct{ name, path string }{{"PageA", f.project}, {"PageB", f.otherProject}} {
		if err := os.MkdirAll(project.path, 0700); err != nil {
			t.Fatal(err)
		}
		registryDir := filepath.Join(home, "support", "projects")
		if err := os.MkdirAll(registryDir, 0700); err != nil {
			t.Fatal(err)
		}
		manifest := fmt.Sprintf("name = %q\nworking_dir = %q\n", project.name, project.path)
		if err := os.WriteFile(filepath.Join(registryDir, project.name+".toml"), []byte(manifest), 0600); err != nil {
			t.Fatal(err)
		}
	}
	profile, err := agentaccount.Add("codex", "work")
	if err != nil {
		t.Fatal(err)
	}
	other, err := agentaccount.Add("codex", "other")
	if err != nil {
		t.Fatal(err)
	}
	f.profileHome, f.otherHome = profile.Home, other.Home
	f.path = writeSessionsPageIntegrationTranscript(t, profile.Home, f.project, "exact-pages", "message", count)
	writeSessionsPageIntegrationTranscript(t, profile.Home, f.project, "distractor-pages", "distractor", 1)
	writeSessionsPageIntegrationTranscript(t, filepath.Join(home, ".codex"), f.project, "exact-pages", "default-profile", 1)
	writeSessionsPageIntegrationTranscript(t, other.Home, f.project, "exact-pages", "other-profile", 1)
	writeSessionsPageIntegrationTranscript(t, profile.Home, f.otherProject, "exact-pages", "other-project", 1)
	// Admit the independent fixture before calling the product parser. An
	// accidental same-ID overwrite is an instrument failure, never product RED.
	data, err := os.ReadFile(f.path)
	if err != nil {
		t.Fatal(err)
	}
	lines := bytes.Split(data, []byte{'\n'})
	var selectedMeta struct {
		Type    string
		Payload struct{ ID, Cwd string }
	}
	if len(lines) != count+2 || json.Unmarshal(lines[0], &selectedMeta) != nil || selectedMeta.Payload.Cwd != f.project || selectedMeta.Payload.ID != "exact-pages" {
		t.Fatal("INVALID synthetic selected-file inventory")
	}
	resolved, err := agentaccount.Resolve("codex", "work")
	if err != nil || resolved.Home != profile.Home {
		t.Fatal("INVALID synthetic named Profile binding")
	}
	bin := filepath.Join(home, "bin")
	if err := os.Mkdir(bin, 0700); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"codex", "claude", "gemini"} {
		if err := os.WriteFile(filepath.Join(bin, name), []byte("#!/bin/sh\nprintf '%s\\n' sentinel >> \"$HISTORY_PAGE_VENDOR_MARKER\"\nexit 91\n"), 0700); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", bin)
	t.Setenv("HISTORY_PAGE_VENDOR_MARKER", f.marker)
	// Prove the instrument can go red using only our owned fake executable.
	if err := exec.Command(filepath.Join(bin, "codex")).Run(); err == nil {
		t.Fatal("sentinel expected exit91")
	}
	if data, err := os.ReadFile(f.marker); err != nil || string(data) != "sentinel\n" {
		t.Fatal("vendor sentinel instrument invalid")
	}
	if err := os.Remove(f.marker); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if _, err := os.Stat(f.marker); !os.IsNotExist(err) {
			t.Errorf("sessions handler invoked vendor sentinel: %v", err)
		}
	})
	return f
}

func writeSessionsPageIntegrationTranscript(t *testing.T, home, cwd, id, prefix string, count int) string {
	t.Helper()
	// Different project fixtures deliberately share an exact session ID. Keep
	// them in distinct rollout subdirectories, as the real resolver permits.
	dir := filepath.Join(home, "sessions", filepath.Base(cwd))
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	var data strings.Builder
	meta, _ := json.Marshal(map[string]any{"type": "session_meta", "payload": map[string]string{"id": id, "cwd": cwd}})
	data.Write(meta)
	data.WriteByte('\n')
	for i := 0; i < count; i++ {
		line, _ := json.Marshal(map[string]any{"type": "response_item", "payload": map[string]any{"type": "message", "role": "user", "content": []map[string]string{{"type": "input_text", "text": fmt.Sprintf("%s-%04d", prefix, i)}}}})
		data.Write(line)
		data.WriteByte('\n')
	}
	path := filepath.Join(dir, "rollout-test-"+id+".jsonl")
	if err := os.WriteFile(path, []byte(data.String()), 0600); err != nil {
		t.Fatal(err)
	}
	return path
}

type sessionsPageIntegrationEnvelope struct {
	SchemaVersion int                            `json:"schema_version"`
	Page          *agents.ChatHistoryPage        `json:"history_page"`
	Error         *struct{ Code, Reason string } `json:"history_page_error"`
}

func readSessionsPageIntegration(t *testing.T, project, account, session, before string) (int, sessionsPageIntegrationEnvelope, string) {
	t.Helper()
	args := []string{"sessions", project, "--view", "--page", "--json", "--agent", "codex", "--account", account, "--session", session}
	if before != "" {
		args = append(args, "--before", before)
	}
	code, out := execVerbStdout(t, args...)
	var response sessionsPageIntegrationEnvelope
	if err := json.Unmarshal([]byte(out), &response); err != nil {
		t.Fatalf("machine JSON invalid: code=%d stdout=%q error=%v", code, out, err)
	}
	if response.SchemaVersion != 1 {
		t.Fatalf("schema=%d", response.SchemaVersion)
	}
	return code, response, out
}

func requireSessionsPageIntegration(t *testing.T, project, account, session, before string) agents.ChatHistoryPage {
	t.Helper()
	code, response, output := readSessionsPageIntegration(t, project, account, session, before)
	if code != 0 || response.Error != nil || response.Page == nil {
		t.Fatalf("page request code=%d response=%s", code, output)
	}
	page := *response.Page
	if page.Account != account || page.Session != session || page.Provider != "codex" {
		t.Fatalf("binding=%s/%s/%s", page.Provider, page.Account, page.Session)
	}
	return page
}

func TestSessionsHistoryPageIntegrationThousandChain(t *testing.T) {
	f := newSessionsPageIntegrationFixture(t, 1000)
	original, err := os.ReadFile(f.path)
	if err != nil {
		t.Fatal(err)
	}
	initial := requireSessionsPageIntegration(t, "PageA", "work", "exact-pages", "")
	if len(initial.Rows) != 40 || initial.Rows[0].Text != "message-0960" || initial.Rows[39].Text != "message-0999" || !initial.HasMore || initial.NextCursor == "" {
		t.Fatalf("initial page rows=%d cursor=%v has_more=%v", len(initial.Rows), initial.NextCursor != "", initial.HasMore)
	}
	var all []chathistorywire.HistoryRow
	page := initial
	pages := 0
	seenCursors := map[string]bool{}
	for {
		pages++
		all = append(page.Rows, all...)
		if !page.HasMore {
			break
		}
		if page.NextCursor == "" || seenCursors[page.NextCursor] {
			t.Fatal("page chain stopped or repeated without EOF")
		}
		seenCursors[page.NextCursor] = true
		page = requireSessionsPageIntegration(t, "PageA", "work", "exact-pages", page.NextCursor)
	}
	if len(all) != 1000 {
		t.Fatalf("union=%d", len(all))
	}
	seen := map[string]bool{}
	for i, row := range all {
		if row.SourceID == "" || row.RecordRevision == "" || seen[row.SourceID] || row.Event != "message" || row.Text != fmt.Sprintf("message-%04d", i) || !row.Historical {
			t.Fatalf("inventory row%d=%+v", i, row)
		}
		seen[row.SourceID] = true
	}
	repeatA := requireSessionsPageIntegration(t, "PageA", "work", "exact-pages", initial.NextCursor)
	repeatB := requireSessionsPageIntegration(t, "PageA", "work", "exact-pages", initial.NextCursor)
	if !reflect.DeepEqual(repeatA.Rows, repeatB.Rows) {
		t.Fatal("unchanged cursor identities/revisions changed")
	}
	after, err := os.ReadFile(f.path)
	if err != nil || !bytes.Equal(original, after) {
		t.Fatal("pure page reads changed source")
	}
	t.Logf("actual_Cobra_cmdSessions_chain=true canonical_rows=%d distinct_source_ids=%d pages=%d private_named_Profile=work fake_vendor_calls=0", len(all), len(seen), pages)
}

func TestSessionsHistoryPageIntegrationAppend(t *testing.T) {
	f := newSessionsPageIntegrationFixture(t, 100)
	initial := requireSessionsPageIntegration(t, "PageA", "work", "exact-pages", "")
	older := requireSessionsPageIntegration(t, "PageA", "work", "exact-pages", initial.NextCursor)
	file, err := os.OpenFile(f.path, os.O_WRONLY|os.O_APPEND, 0600)
	if err != nil {
		t.Fatal(err)
	}
	_, err = file.WriteString(`{"type":"response_item","payload":{"type":"message","role":"user","content":[{"type":"input_text","text":"appended"}]}}` + "\n")
	file.Close()
	if err != nil {
		t.Fatal(err)
	}
	after := requireSessionsPageIntegration(t, "PageA", "work", "exact-pages", initial.NextCursor)
	if !reflect.DeepEqual(older.Rows, after.Rows) {
		t.Fatal("suffix append changed older cursor response")
	}
}

func TestSessionsHistoryPageIntegrationRefusals(t *testing.T) {
	for _, kind := range []string{"missing-session", "wrong-project", "wrong-Profile", "wrong-session", "truncated", "replaced", "unknown-Profile"} {
		t.Run(kind, func(t *testing.T) {
			f := newSessionsPageIntegrationFixture(t, 100)
			initial := requireSessionsPageIntegration(t, "PageA", "work", "exact-pages", "")
			project, account, session, before, want := "PageA", "work", "exact-pages", initial.NextCursor, "invalid_cursor"
			switch kind {
			case "missing-session":
				session = "missing-exact"
				before = ""
				want = "source_unavailable"
			case "wrong-project":
				project = "PageB"
			case "wrong-Profile":
				account = "other"
			case "wrong-session":
				session = "distractor-pages"
			case "truncated":
				info, err := os.Stat(f.path)
				if err != nil {
					t.Fatal(err)
				}
				if err = os.Truncate(f.path, info.Size()-1); err != nil {
					t.Fatal(err)
				}
				want = "refresh_required"
			case "replaced":
				data, err := os.ReadFile(f.path)
				if err != nil {
					t.Fatal(err)
				}
				replacement := filepath.Join(filepath.Dir(f.path), "replacement")
				if err = os.WriteFile(replacement, data, 0600); err != nil {
					t.Fatal(err)
				}
				if err = os.Rename(replacement, f.path); err != nil {
					t.Fatal(err)
				}
				want = "refresh_required"
			case "unknown-Profile":
				account = "missing-Profile"
				want = "" // The contract requires a typed refusal, not one fixed code.
			}
			code, response, _ := readSessionsPageIntegration(t, project, account, session, before)
			if code == 0 || response.Page != nil || response.Error == nil || response.Error.Code == "" || (want != "" && response.Error.Code != want) || response.Error.Reason == "" {
				t.Fatalf("refusal code=%d response=%+v want=%s", code, response, want)
			}
		})
	}
}

func TestSessionsHistoryPageIntegrationLegacyNDJSON(t *testing.T) {
	newSessionsPageIntegrationFixture(t, 1000)
	for _, limit := range []int{0, 2} {
		t.Run(fmt.Sprintf("limit-%d", limit), func(t *testing.T) {
			args := []string{"sessions", "PageA", "--view", "--json", "--agent", "codex", "--account", "work", "--session", "exact-pages"}
			want := 20
			if limit > 0 {
				want = limit
				args = append(args, "--limit", fmt.Sprint(limit))
			}
			code, out := execVerbStdout(t, args...)
			if code != 0 {
				t.Fatalf("legacy code=%d output=%s", code, out)
			}
			lines := strings.Split(strings.TrimSpace(out), "\n")
			if len(lines) != want {
				t.Fatalf("legacy lines=%d want%d", len(lines), want)
			}
			for i, line := range lines {
				var row map[string]string
				if err := json.Unmarshal([]byte(line), &row); err != nil {
					t.Fatal(err)
				}
				if len(row) != 3 || row["role"] != "user" || row["text"] != fmt.Sprintf("message-%04d", 1000-want+i) || row["ts"] != "" {
					t.Fatalf("legacy row=%v", row)
				}
			}
		})
	}
}
