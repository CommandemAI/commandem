package localchat

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func seedSession(t *testing.T, wd, id string, rows []Msg) {
	t.Helper()
	for _, m := range rows {
		if err := appendMessage(wd, id, m); err != nil {
			t.Fatal(err)
		}
	}
}

func turn(role, text string, in, out int) Msg {
	m := Msg{Role: role, Text: text, TS: "2026-12-04T10:00:00Z"}
	if in+out > 0 {
		m.UsageReported, m.PromptTokens, m.OutputTokens, m.Cwd, m.Model = true, in, out, "/work/alpha", "qwen-local"
	}
	return m
}

func savedTokens(t *testing.T, wd, id string) (in, out int) {
	t.Helper()
	_, h, err := readSessionFile(sessionPath(wd, id), id)
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range h.Messages {
		in += m.PromptTokens
		out += m.OutputTokens
	}
	return in, out
}

// A fork is a new session with the same conversation. It is not new model
// spend, so the copied rows carry no token counts (the Usage pane would
// otherwise count every forked turn twice); the source is untouched; the two
// diverge afterwards.
func TestForkSessionCopiesTheConversationWithoutDoubleCountingTokens(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	wd := t.TempDir()
	seedSession(t, wd, "src", []Msg{turn("user", "q1", 0, 0), turn("assistant", "a1", 100, 20), turn("user", "q2", 0, 0), turn("assistant", "a2", 150, 30)})
	before, _ := os.ReadFile(sessionPath(wd, "src"))

	forked, err := ForkSession(wd, "src")
	if err != nil {
		t.Fatal(err)
	}
	if forked == "" || forked == "src" || !generatedSessionID.MatchString(forked) {
		t.Fatalf("fork id = %q", forked)
	}
	h, err := ReadHistory(wd, forked)
	if err != nil || len(h.Messages) != 4 || h.Messages[1].Text != "a1" || h.Messages[3].Text != "a2" {
		t.Fatalf("fork history = %+v, %v", h.Messages, err)
	}
	if in, out := savedTokens(t, wd, forked); in != 0 || out != 0 {
		t.Fatalf("fork copied token counts (%d, %d); they would be counted twice", in, out)
	}
	if in, out := savedTokens(t, wd, "src"); in != 250 || out != 50 {
		t.Fatalf("source tokens = (%d, %d), want (250, 50)", in, out)
	}
	if after, _ := os.ReadFile(sessionPath(wd, "src")); string(after) != string(before) {
		t.Fatal("fork modified the source session")
	}
	if err := Append(wd, forked, "user", "only in the fork"); err != nil {
		t.Fatal(err)
	}
	if src, _ := ReadHistory(wd, "src"); len(src.Messages) != 4 {
		t.Fatal("a fork write reached the source")
	}
	if _, err := ForkSession(wd, "missing"); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("forking a missing session = %v, want not-exist (never a silent empty fork)", err)
	}
}

func TestPlanCompactionKeepsAnAssistantLedTailAndSummarizesTheRest(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	wd := t.TempDir()
	seedSession(t, wd, "s", []Msg{
		turn("user", "q1", 0, 0), turn("assistant", "a1", 10, 2),
		turn("user", "q2", 0, 0), turn("assistant", "a2", 20, 4),
		turn("user", "q3", 0, 0), turn("assistant", "a3", 30, 6),
		{Role: "thinking", Text: "scratch", TS: "2026-12-04T10:00:00Z"},
	})
	plan, err := PlanCompaction(wd, "s", 3)
	if err != nil {
		t.Fatal(err)
	}
	var kept []string
	for _, m := range plan.Keep {
		kept = append(kept, m.Text)
	}
	if strings.Join(kept, ",") != "a2,q3,a3" {
		t.Fatalf("kept = %v, want the last 3 user/assistant rows led by an assistant (a2,q3,a3)", kept)
	}
	var sum []string
	for _, m := range plan.Summarize {
		sum = append(sum, m.Text)
	}
	if strings.Join(sum, ",") != "q1,a1,q2" {
		t.Fatalf("summarize = %v, want q1,a1,q2 (the leading user row trimmed from the tail is summarized, not lost)", sum)
	}
	// keep=2 would start the tail at a user row (q3): it is trimmed forward to
	// the assistant row, and q3 moves into the summarized half rather than
	// being dropped.
	trimmed, err := PlanCompaction(wd, "s", 2)
	if err != nil {
		t.Fatal(err)
	}
	if len(trimmed.Keep) != 1 || trimmed.Keep[0].Text != "a3" {
		t.Fatalf("trimmed keep = %+v, want only a3", trimmed.Keep)
	}
	var sum2 []string
	for _, m := range trimmed.Summarize {
		sum2 = append(sum2, m.Text)
	}
	if strings.Join(sum2, ",") != "q1,a1,q2,a2,q3" {
		t.Fatalf("trimmed summarize = %v, want q1,a1,q2,a2,q3 (the trimmed user row q3 must be summarized, not lost)", sum2)
	}
	if _, err := PlanCompaction(wd, "s", 50); !errors.Is(err, ErrNothingToCompact) {
		t.Fatalf("short session = %v, want ErrNothingToCompact", err)
	}
}

func TestApplyCompactionReplacesTheTailKeepsBackupAndConservesTokens(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	wd := t.TempDir()
	seedSession(t, wd, "s", []Msg{
		turn("user", "q1", 0, 0), turn("assistant", "a1", 10, 2),
		turn("user", "q2", 0, 0), turn("assistant", "a2", 20, 4),
		turn("user", "q3", 0, 0), turn("assistant", "a3", 30, 6),
	})
	plan, err := PlanCompaction(wd, "s", 3)
	if err != nil {
		t.Fatal(err)
	}
	if err := ApplyCompaction(wd, "s", plan, "We discussed q1 and q2.", 500, 40); err != nil {
		t.Fatal(err)
	}
	h, err := ReadHistory(wd, "s")
	if err != nil || len(h.Messages) != 4 {
		t.Fatalf("compacted history = %+v, %v", h.Messages, err)
	}
	first := h.Messages[0]
	if first.Role != "user" || !strings.HasPrefix(first.Text, CompactedPrefix) || !strings.Contains(first.Text, "We discussed q1 and q2.") {
		t.Fatalf("summary row = %+v", first)
	}
	if h.Messages[1].Text != "a2" || h.Messages[3].Text != "a3" {
		t.Fatalf("kept rows = %+v", h.Messages[1:])
	}
	// Tokens are conserved: everything the dropped rows reported plus the
	// summary call's own spend; none is lost to the compaction or counted twice.
	if in, out := savedTokens(t, wd, "s"); in != 10+20+30+500 || out != 2+4+6+40 {
		t.Fatalf("tokens after compaction = (%d, %d), want (560, 52)", in, out)
	}
	// The pre-compaction conversation is kept, but it is not a session.
	backups, _ := filepath.Glob(filepath.Join(sessionsDir(wd), "s.precompact*"))
	if len(backups) != 1 || strings.HasSuffix(backups[0], ".jsonl") {
		t.Fatalf("backup = %v, want one non-.jsonl file", backups)
	}
	listed, _ := ListSessionInfo(wd)
	if len(listed) != 1 || listed[0].ID != "s" {
		t.Fatalf("sessions listed = %+v, want only s", listed)
	}
	if err := ApplyCompaction(wd, "s", plan, "  ", 0, 0); err == nil {
		t.Fatal("an empty summary must be refused: it would erase the conversation")
	}
}
