package e2e

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/announce"
	"github.com/CommandemAI/commandem/internal/board"
	"github.com/CommandemAI/commandem/internal/messagehistory"
)

func TestMessagingHistoryCLIExactReplyAndReadOnlyPrivacy(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	c.gitRepo("alpha")
	c.gitRepo("beta")
	out, stderr, code := c.run("tell", "beta", "PRIVATE ORIGINAL", "--from", "alpha")
	if code != 0 {
		t.Fatal(out, stderr)
	}
	out, _, _ = c.run("board", "beta", "--json")
	var thread struct {
		Messages []board.Message `json:"messages"`
	}
	if err := json.Unmarshal([]byte(out), &thread); err != nil || len(thread.Messages) != 1 {
		t.Fatal(out, err)
	}
	id := thread.Messages[0].ID
	for _, args := range [][]string{{"tell", "beta", "echo", "--from", "alpha", "--reply-to", id, "--acknowledge"}, {"tell", "alpha", "missing", "--from", "beta", "--acknowledge"}, {"tell", "alpha", "unknown", "--from", "beta", "--reply-to", "absent", "--acknowledge"}} {
		if o, e, code := c.run(args...); code == 0 {
			t.Fatal("invalid acknowledgement accepted", args, o, e)
		}
	}
	if o, e, code := c.run("tell", "alpha", "read", "--from", "beta", "--reply-to", id, "--acknowledge"); code != 0 {
		t.Fatal(o, e)
	}
	if o, e, code := c.run("tell", "alpha", "ACK mismatched-probe", "--from", "beta"); code != 0 {
		t.Fatal(o, e)
	}
	root := filepath.Join(c.home, "Library", "Application Support", "commandem")
	if runtime.GOOS != "darwin" {
		root = filepath.Join(c.home, ".local", "share", "commandem")
	}
	logPath := filepath.Join(root, "board", "board.jsonl")
	f, err := os.OpenFile(logPath, os.O_APPEND|os.O_WRONLY, 0600)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = f.WriteString("{torn\n")
	_ = f.Close()
	before, _ := os.ReadFile(logPath)
	read := func(args ...string) messagehistory.Report {
		t.Helper()
		o, e, code := c.run(args...)
		if code != 0 {
			t.Fatal(o, e)
		}
		var r messagehistory.Report
		if err := json.Unmarshal([]byte(o), &r); err != nil {
			t.Fatal(o, err)
		}
		return r
	}
	r := read("board", "beta", "--history", "--json", "--source", "board", "--outcome", "acknowledged")
	if len(r.Entries) != 1 || r.Entries[0].ReplyTo != "board:"+id || r.Entries[0].Body != "" {
		t.Fatal(r)
	}
	r = read("board", "beta", "--history", "--json", "--include-bodies", "--history-privacy", "strict")
	for _, e := range r.Entries {
		if e.Body != "" {
			t.Fatal("strict body exposure")
		}
	}
	if r.Coverage[0].Invalid != 1 {
		t.Fatal("invalid row not disclosed", r)
	}
	r = read("board", "beta", "--history", "--json", "--include-bodies")
	found := false
	for _, e := range r.Entries {
		found = found || strings.Contains(e.Body, "PRIVATE ORIGINAL")
	}
	if !found {
		t.Fatal("opt-in excerpt absent")
	}
	r = read("board", "--history", "--json", "--history-privacy", "incognito")
	if len(r.Entries) != 0 || len(r.Coverage) != 0 {
		t.Fatal("incognito read")
	}
	for _, args := range [][]string{{"board", "--history", "--mark-read"}, {"board", "--history", "-n", "0"}, {"board", "--source", "bus"}} {
		if o, e, code := c.run(args...); code == 0 {
			t.Fatal("invalid read-only invocation accepted", args, o, e)
		}
	}
	after, _ := os.ReadFile(logPath)
	if string(before) != string(after) {
		t.Fatal("reader rewrote source")
	}
	paths, _ := filepath.Glob(logPath + "*")
	if len(paths) != 1 {
		t.Fatal("reader quarantined source")
	}
}
func TestMessagingHistoryCLIProviderFilterAndSourceIdentity(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	c.gitRepo("alpha")
	root := filepath.Join(c.home, "Library", "Application Support", "commandem")
	if runtime.GOOS != "darwin" {
		root = filepath.Join(c.home, ".local", "share", "commandem")
	}
	dir := filepath.Join(root, "announce_receipts")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	tm := time.Date(2026, 10, 4, 12, 0, 0, 0, time.UTC)
	r := announce.Receipt{SchemaVersion: 1, ID: "receipt", Project: "alpha", From: "codex@11111111-1111-4111-8111-111111111111", To: "claude", StagedAt: tm, ResolvedAt: tm, Outcome: announce.OutcomeDelivered, Reason: announce.ReasonLiveLaneAccepted, MatchingLanes: 1}
	b, _ := json.Marshal(r)
	if err := os.WriteFile(filepath.Join(dir, "receipt.json"), b, 0600); err != nil {
		t.Fatal(err)
	}
	out, stderr, code := c.run("board", "alpha", "--history", "--source", "announce", "--lane", "codex", "--json")
	if code != 0 {
		t.Fatal(out, stderr)
	}
	var got messagehistory.Report
	if err := json.Unmarshal([]byte(out), &got); err != nil {
		t.Fatal(err)
	}
	if len(got.Entries) != 1 || got.Entries[0].Stage != "delivered" || got.Entries[0].LinkStatus != "not_recorded" {
		t.Fatal(got)
	}
}
