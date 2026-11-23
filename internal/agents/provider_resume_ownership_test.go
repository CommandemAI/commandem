package agents

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// These controls exercise actual provider command construction and process
// execution, rather than treating a missing display transcript as a verdict.
func TestProviderResumeOwnershipDispatch(t *testing.T) {
	for _, provider := range []string{"codex", "gemini"} {
		for _, state := range []string{"own", "foreign", "missing", "malformed", "profile-own", "profile-foreign", "profile-missing", "primary-from-workbench", "workbench-from-primary"} {
			t.Run(provider+"/"+state, func(t *testing.T) {
				root := t.TempDir()
				t.Setenv("HOME", root)
				t.Setenv("COMMANDEM_HOME", filepath.Join(root, "support"))
				t.Setenv("COMMANDEM_AGENT_RUN", "")
				mine, other := filepath.Join(root, "mine"), filepath.Join(root, "other")
				for _, dir := range []string{mine, other} {
					if err := os.MkdirAll(dir, 0700); err != nil {
						t.Fatal(err)
					}
				}
				ambient, selected := filepath.Join(root, "ambient"), ""
				t.Setenv("CODEX_HOME", ambient)
				t.Setenv("GEMINI_CLI_HOME", ambient)
				// A configured key reroutes Gemini through a throwaway home
				// (geminikeyhome.go); this test pins the selected-home route.
				t.Setenv("GEMINI_API_KEY", "")
				t.Setenv("GOOGLE_AI_STUDIO_API_KEY", "")
				if strings.HasPrefix(state, "profile-") {
					selected = filepath.Join(root, "selected")
				}
				home := ambient
				if selected != "" {
					home = selected
				}
				const id = "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa"
				owner := mine
				if state == "primary-from-workbench" || state == "workbench-from-primary" {
					primary, bench := ownershipWorktrees(t, root)
					mine, owner = primary, bench
					if state == "primary-from-workbench" {
						mine, owner = bench, primary
					}
				}
				if state == "foreign" || state == "profile-foreign" {
					owner = other
				}
				var transcript string
				if !strings.HasSuffix(state, "missing") {
					transcript = writeProviderOwnershipFixture(t, provider, home, owner, id, state == "malformed")
				}
				if selected != "" {
					ambientOwner := other
					if owner == other {
						ambientOwner = mine
					}
					writeProviderOwnershipFixture(t, provider, ambient, ambientOwner, id, false)
				}
				before, _ := os.ReadFile(transcript)
				trace := filepath.Join(root, "provider-argv")
				t.Setenv("CM_RESUME_FIXTURE_TRACE", trace)
				bin := filepath.Join(root, "provider-fixture")
				wire := `'{"type":"thread.started","thread_id":"fixture-result"}' '{"type":"turn.completed"}'`
				providerHomeVar := "$CODEX_HOME"
				mode := "plan"
				if provider == "gemini" {
					wire = `'{"type":"init","session_id":"fixture-result"}' '{"type":"result","status":"success"}'`
					providerHomeVar = "$GEMINI_CLI_HOME"
					mode = "bypassPermissions" // Exercise Gemini's native resume path with the fixture binary.
				}
				script := "#!/bin/sh\nprintf '%s\\n' fixture-start \"$@\" >> \"$CM_RESUME_FIXTURE_TRACE\"\n" +
					"printf 'provider-home=%s\\n' \"" + providerHomeVar + "\" >> \"$CM_RESUME_FIXTURE_TRACE\"\nprintf '%s\\n' " + wire + "\n"
				if err := os.WriteFile(bin, []byte(script), 0700); err != nil {
					t.Fatal(err)
				}
				t.Setenv("COMMANDEM_CODEX_BIN", bin)
				t.Setenv("COMMANDEM_GEMINI_BIN", bin)
				agent, ok := LookupTurnAgent(provider)
				if !ok {
					t.Fatal("provider adapter absent")
				}
				ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
				defer cancel()
				var out strings.Builder
				if err := ChatViaAgent(ctx, agent, ChatOpts{Project: "resume-fixture", WorkingDir: mine,
					AgentHome: selected, ResumeID: id, Mode: mode, PrivacyAcknowledged: true},
					strings.NewReader("{\"text\":\"bounded fixture turn\"}\n"), &out); err != nil {
					t.Fatalf("INVALID dispatch: %v", err)
				}
				argv, err := os.ReadFile(trace)
				if err != nil || !strings.HasPrefix(string(argv), "fixture-start\n") {
					t.Fatalf("INVALID fixture not delivered: %v", err)
				}
				if strings.Count(string(argv), "fixture-start\n") != 1 || strings.Count(string(argv), "bounded fixture turn\n") != 1 {
					t.Fatalf("INVALID turn receipt: %q", argv)
				}
				if !strings.Contains(string(argv), "provider-home="+home+"\n") {
					t.Fatal("INVALID selected provider home was not delivered")
				}
				var events []ChatEvent
				results := 0
				for _, line := range strings.Split(strings.TrimSpace(out.String()), "\n") {
					var e ChatEvent
					if err := json.Unmarshal([]byte(line), &e); err != nil {
						t.Fatal(err)
					}
					events = append(events, e)
					if e.Event == "result" {
						results++
					}
					if e.Event == "error" {
						t.Fatalf("INVALID provider result: %+v", e)
					}
				}
				if results != 1 || len(events) == 0 || events[0].Event != "hello" {
					t.Fatalf("INVALID completion: %+v", events)
				}
				foreign := state == "foreign" || state == "profile-foreign"
				passedID := strings.Contains("\n"+string(argv), "\n"+id+"\n")
				t.Logf("provider=%s state=%s starts=1 results=%d resume_id_delivered=%t", provider, state, results, passedID)
				if foreign {
					if passedID {
						t.Errorf("foreign resume ID reached actual provider argv")
					}
					if events[0].Resumed != "" || events[0].SkippedResume != id {
						t.Errorf("false resume announcement: %+v", events[0])
					}
					notice := false
					for _, e := range events {
						if e.Event == "session" && e.Session == id {
							t.Error("foreign ID announced as session")
						}
						if e.Event == "notice" && strings.Contains(e.Text, "different") {
							notice = true
						}
					}
					if !notice {
						t.Error("foreign refusal explanation absent")
					}
				} else if !passedID || events[0].Resumed != id || events[0].SkippedResume != "" {
					t.Errorf("own/missing/uncertain resume behavior changed: delivered=%t hello=%+v", passedID, events[0])
				}
				if transcript != "" {
					after, err := os.ReadFile(transcript)
					if err != nil || string(after) != string(before) {
						t.Errorf("provider store changed: %v", err)
					}
				}
			})
		}
	}
}

func TestResumeCandidatesIncludePrimaryFromWorkbench(t *testing.T) {
	root := t.TempDir()
	repo, bench := ownershipWorktrees(t, root)
	home := filepath.Join(root, "claude-home")
	dropOwnershipTranscript(t, home, repo, ownedID)
	opts := ChatOpts{Project: "resume-fixture", WorkingDir: bench, AgentHome: home, ResumeID: ownedID}
	note, cleared := verifyResumeOwnership(&opts)
	if note != "" || cleared != "" || opts.ResumeID != ownedID {
		t.Fatalf("primary's own session refused from its agent workbench: note=%q cleared=%q resume=%q", note, cleared, opts.ResumeID)
	}
}

func ownershipWorktrees(t *testing.T, root string) (string, string) {
	t.Helper()
	root, err := filepath.EvalSymlinks(root)
	if err != nil {
		t.Fatal(err)
	}
	repo, bench := filepath.Join(root, "repo"), filepath.Join(root, "bench")
	if err := os.MkdirAll(repo, 0700); err != nil {
		t.Fatal(err)
	}
	runGit(t, repo, "init", "-q", "-b", "main")
	runGit(t, repo, "commit", "-q", "--allow-empty", "-m", "fixture")
	runGit(t, repo, "worktree", "add", "-q", "-b", "agent/resume-fixture", bench)
	return repo, bench
}

func writeProviderOwnershipFixture(t *testing.T, provider, home, cwd, id string, malformed bool) string {
	t.Helper()
	var path string
	var body []byte
	if provider == "codex" {
		path = filepath.Join(home, "sessions", "rollout-date-"+id+".jsonl")
		body, _ = json.Marshal(map[string]any{"type": "session_meta", "payload": map[string]string{"id": id, "cwd": cwd}})
	} else {
		mapping := filepath.Join(home, ".gemini", "history", "project", ".project_root")
		if err := os.MkdirAll(filepath.Dir(mapping), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(mapping, []byte(cwd), 0600); err != nil {
			t.Fatal(err)
		}
		path = filepath.Join(home, ".gemini", "tmp", "project", "chats", "session-fixture.jsonl")
		body, _ = json.Marshal(map[string]string{"sessionId": id})
	}
	if malformed {
		body = []byte("{malformed")
	}
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, append(body, '\n'), 0600); err != nil {
		t.Fatal(err)
	}
	return path
}
