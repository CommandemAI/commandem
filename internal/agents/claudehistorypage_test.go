//go:build darwin || linux

package agents

import (
	"encoding/json"
	"fmt"
	"github.com/CommandemAI/commandem/internal/reseed"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/sources/claude"
)

func TestClaudePagedReplayKeepsEarlierHistoryReachable(t *testing.T) {
	home := t.TempDir()
	work := "/fixture/paged-claude"
	session := "paged-replay-fixture"
	dir := filepath.Join(home, "projects", claude.EncodePath(work))
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	var data []byte
	for i := 0; i < 200; i++ {
		row, _ := json.Marshal(map[string]any{"type": "user", "message": map[string]any{"role": "user", "content": fmt.Sprintf("turn-%03d", i)}})
		data = append(data, row...)
		data = append(data, '\n')
	}
	if err := os.WriteFile(filepath.Join(dir, session+".jsonl"), data, 0600); err != nil {
		t.Fatal(err)
	}
	opts := ChatOpts{AgentHome: home, WorkingDir: work, ResumeID: session, Account: "default", PagedHistoryDisplay: true}
	events, page, err := replayClaudeDisplay(opts)
	if err != nil {
		t.Fatal(err)
	}
	if page == nil {
		t.Error("CLAUDE_HISTORY_UNREACHABLE: paged client has no continuation metadata")
	} else {
		if page.Provider != "claude" || page.Representation != "claude_jsonl" || !page.HasMore || page.NextCursor == "" {
			t.Errorf("paged identity/continuation: %+v", page)
		}
	}
	if len(events) != 40 || events[0].Text != "turn-160" || events[len(events)-1].Text != "turn-199" {
		t.Errorf("paged tail len%d want exact latest40", len(events))
	}
	opts.PagedHistoryDisplay = false
	legacy, metadata, err := replayClaudeDisplay(opts)
	if err != nil || metadata != nil || len(legacy) != 150 || legacy[0].Text != "turn-050" {
		t.Fatalf("legacy opposite changed: rows%d page%v err%v", len(legacy), metadata, err)
	}
}

func TestClaudePagedReplayUnreadableSourceHasNoSessionClaim(t *testing.T) {
	for _, kind := range []string{"missing", "malformed"} {
		t.Run(kind, func(t *testing.T) {
			home := t.TempDir()
			work := "/fixture/failed-history"
			id := "missing-session"
			if kind == "malformed" {
				dir := filepath.Join(home, "projects", claude.EncodePath(work))
				if err := os.MkdirAll(dir, 0700); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(filepath.Join(dir, id+".jsonl"), []byte("{malformed}\n"), 0600); err != nil {
					t.Fatal(err)
				}
			}
			events, page, err := replayClaudeDisplay(ChatOpts{AgentHome: home, WorkingDir: work, ResumeID: id, PagedHistoryDisplay: true})
			if len(events) != 0 {
				t.Fatalf("unreadable local source invented events: %+v", events)
			}
			if kind == "missing" {
				if err == nil || page != nil {
					t.Fatal("missing local source confirmed metadata")
				}
			} else {
				if err != nil || page == nil || len(page.Rows) != 0 || len(page.Limits) == 0 {
					t.Fatal("malformed source not explicitly limited")
				}
			}
			// A metadata session is display binding, never a provider/session
			// acknowledgement; helper emits no session/hello/ready proof.
			for _, event := range events {
				if event.Event == "session" || event.Event == "hello" || event.Event == "ready" {
					t.Fatal("invented provider proof")
				}
			}
		})
	}
}
func TestClaudePagedReplayProjectsLeadingSeedBeforeClipping(t *testing.T) {
	home := t.TempDir()
	work := "/fixture/seeded-pages"
	id := "seeded-pages"
	dir := filepath.Join(home, "projects", claude.EncodePath(work))
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	seed := reseed.Compose(strings.Repeat("seed fact ", 2000), "", "")
	row, _ := json.Marshal(map[string]any{"type": "user", "message": map[string]any{"role": "user", "content": seed + "visible request"}})
	if err := os.WriteFile(filepath.Join(dir, id+".jsonl"), append(row, '\n'), 0600); err != nil {
		t.Fatal(err)
	}
	events, page, err := replayClaudeDisplay(ChatOpts{AgentHome: home, WorkingDir: work, ResumeID: id, PagedHistoryDisplay: true})
	if err != nil || page == nil || len(events) != 1 || events[0].Text != "visible request" || events[0].MessageBodyTruncated {
		t.Fatal("leading generated seed leaked or consumed visible preview budget")
	}
}

func TestClaudePagedReplayPrivacyOptInDoesNotGrantRetention(t *testing.T) {
	home := t.TempDir()
	work := "/fixture/private-pages"
	id := "private-pages"
	dir := filepath.Join(home, "projects", claude.EncodePath(work))
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	row := []byte(`{"type":"user","message":{"role":"user","content":"retained-source-witness"}}` + "\n")
	if err := os.WriteFile(filepath.Join(dir, id+".jsonl"), row, 0600); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name, mode         string
		incognito, visible bool
	}{
		{"standard_empty", "", false, true}, {"standard_named", "standard", false, true},
		{"incognito_flag", "", true, false}, {"incognito_mode", "incognito", false, false}, {"strict", "strict", false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			events, page, err := replayClaudeDisplay(ChatOpts{AgentHome: home, WorkingDir: work, ResumeID: id, PagedHistoryDisplay: true, Incognito: tc.incognito, PrivacyMode: tc.mode})
			if err != nil {
				t.Fatal(err)
			}
			if tc.visible {
				if len(events) != 1 || page == nil || events[0].Text != "retained-source-witness" {
					t.Fatal("healthy source/opt-in invalid")
				}
			} else if len(events) != 0 || page != nil {
				t.Fatal("display opt-in bypassed retention suppression")
			}
		})
	}
}
