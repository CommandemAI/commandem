package agents

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/reseed"
)

func TestCodexResumeReplaysBeforeReadyWithoutVendorTurn(t *testing.T) {
	root := t.TempDir()
	t.Setenv("CODEX_HOME", root)
	// If opening history accidentally invokes Codex, the test must fail.
	t.Setenv("COMMANDEM_CODEX_BIN", filepath.Join(root, "does-not-exist"))
	dir := filepath.Join(root, "sessions")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	meta, _ := json.Marshal(map[string]any{"type": "session_meta", "payload": map[string]string{"id": "saved-thread", "cwd": root}})
	seededPrompt, _ := json.Marshal(map[string]any{"type": "event_msg", "payload": map[string]string{
		"type": "user_message", "message": reseed.Compose("- keep the hard floor", "", "") + "previous prompt",
	}})
	data := string(meta) + "\n" + string(seededPrompt) + "\n" + `{"type":"event_msg","payload":{"type":"agent_message","message":"previous answer"}}` + "\n"
	if err := os.WriteFile(filepath.Join(dir, "rollout-date-saved-thread.jsonl"), []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"saved-thread", "missing-thread", "@latest"} {
		t.Run(id, func(t *testing.T) {
			var out strings.Builder
			if err := ChatViaAgent(context.Background(), codexAgent{}, ChatOpts{Project: "fixture", WorkingDir: root, ResumeID: id, PagedHistoryDisplay: true}, strings.NewReader(""), &out); err != nil {
				t.Fatal(err)
			}
			var events []ChatEvent
			for _, line := range strings.Split(strings.TrimSpace(out.String()), "\n") {
				var e ChatEvent
				if err := json.Unmarshal([]byte(line), &e); err != nil {
					t.Fatal(err)
				}
				events = append(events, e)
			}
			if events[len(events)-1].Event != "ready" {
				t.Fatalf("ready not last: %+v", events)
			}
			if id == "@latest" {
				if events[0].Resumed != "" {
					t.Fatal("claimed an unresolved latest was resumed")
				}
				return
			}
			if events[0].Resumed != id || events[1].Event != "session" || events[1].Session != id {
				t.Fatalf("lost requested identity: %+v", events)
			}
			if id == "saved-thread" {
				if len(events) != 6 || !events[2].Historical || events[2].Text != "previous prompt" || events[3].Text != "previous answer" || events[4].Event != "history_page" || events[4].HistoryPage == nil || events[4].HistoryPage.HasMore {
					t.Fatalf("replay: %+v", events)
				}
			} else if events[2].Event != "notice" {
				t.Fatal("missing transcript must be explained without switching sessions")
			}
		})
	}
}

// Owner report 2026-10-30/31: a resumed Codex chat's paged OLDER history kept
// showing "Older Codex messages aren't loaded yet." even after the menubar's
// paged viewport was verified (ChatHistoryPresentation.configure/
// savedHistoryScope, wired from this exact replay burst via
// historyReplay.isAdmitted) to auto-load older pages on scroll-up
// (ChatHistoryViewport.userScrolled's near-top threshold -- the SAME
// requestOlder() path the explicit "Older" button uses). CONVICTED
// mechanism: the notice's REAL source is Go, not Swift --
// internal/agents/agentproxy.go's codex resume branch emitted the notice
// unconditionally whenever historyPageNeedsLimitDisclosure(page), including
// the page.HasMore==true case, where "not loaded yet" is simply false (more
// WILL load, via scroll). RED before the fix: this notice fired for every
// HasMore page; GREEN after: it fires only for the genuinely terminal
// !HasMore-but-limited case (a body-preview cap or an excluded legacy
// representation -- content the viewport can never recover because there is
// nothing left to page in).
func TestCodexResumePagedHistoryHasMoreOmitsTheStaleNotLoadedNotice(t *testing.T) {
	root := t.TempDir()
	root, err := filepath.EvalSymlinks(root)
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("CODEX_HOME", root)
	t.Setenv("COMMANDEM_CODEX_BIN", filepath.Join(root, "does-not-exist"))
	session, _ := historyDisplayCompatRollout(t, root, root)

	var out strings.Builder
	if err := ChatViaAgent(context.Background(), codexAgent{}, ChatOpts{Project: "fixture", WorkingDir: root,
		ResumeID: session, PagedHistoryDisplay: true}, strings.NewReader(""), &out); err != nil {
		t.Fatal(err)
	}
	var sawHasMorePage bool
	for _, line := range strings.Split(strings.TrimSpace(out.String()), "\n") {
		var e ChatEvent
		if err := json.Unmarshal([]byte(line), &e); err != nil {
			t.Fatal(err)
		}
		if e.Event == "history_page" && e.HistoryPage != nil {
			if !e.HistoryPage.HasMore {
				t.Fatalf("FIXTURE_INVALID: expected a HasMore page, got %+v", e.HistoryPage)
			}
			sawHasMorePage = true
		}
		if e.Event == "notice" && e.NoticeCategory == "history_display_limit" {
			t.Fatalf("a HasMore page must never emit the history_display_limit notice (saw %q): "+
				"the paged viewport already loads more on scroll-up", e.Text)
		}
	}
	if !sawHasMorePage {
		t.Fatal("FIXTURE_INVALID: no history_page event with HasMore observed")
	}
}

// The terminal !HasMore-but-limited case keeps its (different, honest) real
// notice -- unaffected by the fix above, and the control that proves the
// change didn't just delete the whole disclosure mechanism.
func TestCodexResumePagedHistoryBodyPreviewLimitKeepsItsNotice(t *testing.T) {
	root := t.TempDir()
	t.Setenv("CODEX_HOME", root)
	t.Setenv("COMMANDEM_CODEX_BIN", filepath.Join(root, "does-not-exist"))
	dir := filepath.Join(root, "sessions")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	const session = "body-limit-thread"
	meta, _ := json.Marshal(map[string]any{"type": "session_meta", "payload": map[string]string{"id": session, "cwd": root}})
	huge, _ := json.Marshal(map[string]any{"type": "response_item", "payload": map[string]any{
		"type": "message", "role": "assistant",
		"content": []map[string]string{{"type": "output_text", "text": strings.Repeat("x", 300000)}},
	}})
	data := string(meta) + "\n" + string(huge) + "\n"
	if err := os.WriteFile(filepath.Join(dir, "rollout-fixture-"+session+".jsonl"), []byte(data), 0600); err != nil {
		t.Fatal(err)
	}

	var out strings.Builder
	if err := ChatViaAgent(context.Background(), codexAgent{}, ChatOpts{Project: "fixture", WorkingDir: root,
		ResumeID: session, PagedHistoryDisplay: true}, strings.NewReader(""), &out); err != nil {
		t.Fatal(err)
	}
	var sawNotice bool
	for _, line := range strings.Split(strings.TrimSpace(out.String()), "\n") {
		var e ChatEvent
		if err := json.Unmarshal([]byte(line), &e); err != nil {
			t.Fatal(err)
		}
		if e.Event == "history_page" && e.HistoryPage != nil && e.HistoryPage.HasMore {
			t.Fatalf("FIXTURE_INVALID: expected a terminal (non-HasMore) page, got %+v", e.HistoryPage)
		}
		if e.Event == "notice" && e.NoticeCategory == "history_display_limit" {
			sawNotice = true
			if e.Text != "Some Codex transcript content couldn't be fully displayed." {
				t.Fatalf("unexpected notice text: %q", e.Text)
			}
		}
	}
	if !sawNotice {
		t.Fatal("the genuinely-limited, terminal case must still disclose it")
	}
}
