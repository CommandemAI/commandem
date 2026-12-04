package localchat

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"strings"
	"time"

	"github.com/CommandemAI/commandem/internal/store"
)

// Helpers behind /compact and /fork for local chat. The chat proxy
// (internal/agents/agentproxy.go) refuses both commands for every adapter
// today; these are the localchat half the engine calls once it routes them
// (see orchestration/local-compact-fork-engine-spec-2026-12-04.md). Nothing
// here talks to a model: the engine asks the local model for the summary and
// hands the text to ApplyCompaction.

// CompactedPrefix starts the summary row a compaction writes, so a reader (and
// a later compaction) can tell a summary from a typed prompt.
const CompactedPrefix = "[Summary of the earlier conversation]\n"

// ErrNothingToCompact means the session has no rows beyond the tail to keep.
var ErrNothingToCompact = errors.New("local session is too short to compact")

// CompactionPlan splits a session into the rows to summarize and the tail to
// keep verbatim. Keep begins with an assistant row so the replay after the
// summary (a user row) still alternates user/assistant, which strict chat
// templates require.
type CompactionPlan struct {
	Summarize []Msg
	Keep      []Msg
}

func readAllRows(workingDir, id string) ([]Msg, error) {
	f, err := os.Open(sessionPath(workingDir, id))
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var rows []Msg
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 64*1024), historyRecordBytes)
	for sc.Scan() {
		var m Msg
		if json.Unmarshal(sc.Bytes(), &m) != nil || m.Role == "" {
			continue // torn lines skip, per the jsonl doctrine
		}
		rows = append(rows, m)
	}
	return rows, sc.Err()
}

// ForkSession copies a session to a new id and returns it. The copy is a
// conversation, not new model spend, so its rows carry no token counts (the
// all-agents Usage archive would count every forked turn twice). The source is
// never modified, and a missing source is an error, never an empty fork.
func ForkSession(workingDir, id string) (string, error) {
	rows, err := readAllRows(workingDir, id)
	if err != nil {
		return "", err
	}
	if len(rows) == 0 {
		return "", fmt.Errorf("local session %s has nothing to fork: %w", id, fs.ErrNotExist)
	}
	var buf bytes.Buffer
	for _, m := range rows {
		m.UsageReported, m.PromptTokens, m.OutputTokens = false, 0, 0
		line, err := json.Marshal(m)
		if err != nil {
			return "", err
		}
		buf.Write(line)
		buf.WriteByte('\n')
	}
	newID := NewSessionID()
	if _, err := os.Stat(sessionPath(workingDir, newID)); err == nil {
		return "", fmt.Errorf("fork id %s already exists", newID)
	}
	if err := store.WriteAtomic(sessionPath(workingDir, newID), buf.Bytes(), 0o600); err != nil {
		return "", err
	}
	return newID, nil
}

// PlanCompaction chooses what to summarize and what to keep: the last `keep`
// user/assistant rows, trimmed forward to start at an assistant row (a trimmed
// leading user row moves into Summarize, so it is summarized, not lost).
// Thinking rows are display record and are dropped from both halves.
func PlanCompaction(workingDir, id string, keep int) (CompactionPlan, error) {
	rows, err := readAllRows(workingDir, id)
	if err != nil {
		return CompactionPlan{}, err
	}
	var chat []Msg
	for _, m := range rows {
		if (m.Role == "user" || m.Role == "assistant") && strings.TrimSpace(m.Text) != "" {
			chat = append(chat, m)
		}
	}
	if keep < 1 {
		keep = 1
	}
	if len(chat) <= keep {
		return CompactionPlan{}, ErrNothingToCompact
	}
	cut := len(chat) - keep
	for cut < len(chat) && chat[cut].Role != "assistant" {
		cut++
	}
	return CompactionPlan{Summarize: chat[:cut], Keep: chat[cut:]}, nil
}

// ApplyCompaction rewrites the session as one summary row plus plan.Keep. The
// previous file is kept beside it as <id>.precompact (not a .jsonl, so it is
// not listed as a session). Token counts are conserved: the dropped rows'
// reported usage plus the summary call's own spend (summaryIn, summaryOut)
// move onto the summary row. The caller must not append to the session while
// this runs (the chat proxy serializes a chat's turns).
func ApplyCompaction(workingDir, id string, plan CompactionPlan, summary string, summaryIn, summaryOut int) error {
	summary = strings.TrimSpace(summary)
	if summary == "" {
		return errors.New("refusing to compact with an empty summary: it would erase the conversation")
	}
	if len(plan.Summarize) == 0 {
		return ErrNothingToCompact
	}
	path := sessionPath(workingDir, id)
	old, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	// Usage the dropped rows reported, from the whole file (thinking rows and
	// all), so nothing the archive counted today disappears.
	rows, err := readAllRows(workingDir, id)
	if err != nil {
		return err
	}
	head := Msg{Role: "user", Text: CompactedPrefix + summary, TS: time.Now().UTC().Format(time.RFC3339)}
	// Everything reported in the file minus what the kept rows still carry.
	for _, m := range rows {
		if m.UsageReported {
			head.UsageReported = true
			head.PromptTokens += m.PromptTokens
			head.OutputTokens += m.OutputTokens
			if head.Cwd == "" {
				head.Cwd, head.Model = m.Cwd, m.Model
			}
		}
	}
	for _, m := range plan.Keep {
		head.PromptTokens -= m.PromptTokens
		head.OutputTokens -= m.OutputTokens
	}
	if summaryIn+summaryOut > 0 {
		head.UsageReported = true
		head.PromptTokens += summaryIn
		head.OutputTokens += summaryOut
	}
	var buf bytes.Buffer
	for _, m := range append([]Msg{head}, plan.Keep...) {
		line, err := json.Marshal(m)
		if err != nil {
			return err
		}
		buf.Write(line)
		buf.WriteByte('\n')
	}
	if err := store.WriteAtomic(strings.TrimSuffix(path, ".jsonl")+".precompact", old, 0o600); err != nil {
		return err
	}
	return store.WriteAtomic(path, buf.Bytes(), 0o600)
}
