package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/chatcopy"
	"github.com/CommandemAI/commandem/internal/interactionevents"
	"github.com/CommandemAI/commandem/internal/support"
)

func TestMetricsDiagnosticExportIsAtomicPrivateAndRedacted(t *testing.T) {
	home := t.TempDir()
	t.Setenv("COMMANDEM_HOME", home)
	event := interactionevents.Event{
		ID: "event-local", Family: "chat", Stage: "submitted", ProjectID: "private-project",
		SessionID: "private-session", AccountID: "private-profile", Producer: "go_proxy",
		ObservedAt: time.Now().UTC(), Redaction: "content-free",
	}
	j := interactionevents.Journal{Path: interactionJournalPaths()[0], MaxLines: 20}
	if ok, err := j.Append(event, false); err != nil || !ok {
		t.Fatalf("append=(%v,%v)", ok, err)
	}
	output := filepath.Join(home, "diagnostics", "interaction.json")
	code, stdout := execVerb(t, "metrics", "--export", output, "--max-events", "10")
	if code != 0 || !strings.Contains(stdout, "wrote 1 redacted interaction event") {
		t.Fatalf("code=%d output=%q", code, stdout)
	}
	info, err := os.Stat(output)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("mode=%o", info.Mode().Perm())
	}
	b, err := os.ReadFile(output)
	if err != nil {
		t.Fatal(err)
	}
	for _, forbidden := range []string{"event-local", "private-project", "private-session", "private-profile"} {
		if strings.Contains(string(b), forbidden) {
			t.Fatalf("export leaked %q: %s", forbidden, b)
		}
	}
	var bundle interactionevents.DiagnosticBundle
	if err := json.Unmarshal(b, &bundle); err != nil {
		t.Fatal(err)
	}
	if bundle.Kind != "commandem.interaction-diagnostic" || len(bundle.Events) != 1 || !strings.HasPrefix(bundle.Events[0].ID, "xid-") {
		t.Fatalf("bundle=%+v", bundle)
	}
}

func TestMetricsDiagnosticExportRefusesStdoutAndUnboundedVolume(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	for _, args := range [][]string{
		{"metrics", "--export", "-"},
		{"metrics", "--export", filepath.Join(t.TempDir(), "x.json"), "--max-events", "20001"},
		{"metrics", "--export", filepath.Join(t.TempDir(), "x.json"), "--json"},
	} {
		if code, _ := execVerb(t, args...); code != 2 {
			t.Fatalf("args=%v code=%d, want usage failure", args, code)
		}
	}
}

// Trigger (unit 5): Go-side notification evidence moved to its own file; the
// verb must read it, or `metrics --family notification` reports nothing.
func TestMetricsNotificationFamilyReadsDedicatedJournal(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	interactionevents.RecordGoNotification(interactionevents.DefaultJournal(), "attention", "osascript", nil)
	code, stdout := execVerb(t, "metrics", "--family", "notification", "--json")
	if code != 0 {
		t.Fatalf("code=%d output=%q", code, stdout)
	}
	var out struct {
		Metrics struct {
			Notifications struct {
				Requests int `json:"requests"`
				Shown    int `json:"shown"`
			} `json:"notifications"`
		} `json:"metrics"`
	}
	if err := json.Unmarshal([]byte(stdout), &out); err != nil {
		t.Fatalf("%v: %s", err, stdout)
	}
	if out.Metrics.Notifications.Requests != 1 || out.Metrics.Notifications.Shown != 1 {
		t.Fatalf("notification evidence not read: %s", stdout)
	}
}

// A Commandem-kept chat copy holds conversation text. The diagnostics export
// reads only the explicit interaction journal files, so a canary seeded into a
// copy must not appear in the bundle, and the copy folder is not an input.
func TestMetricsDiagnosticExportExcludesChatCopy(t *testing.T) {
	home := t.TempDir()
	t.Setenv("COMMANDEM_HOME", home)
	t.Setenv("COMMANDEM_SUPPORT_DIR", filepath.Join(home, "support"))
	const canary = "CANARY-CHAT-COPY-7f3a91"
	if err := chatcopy.Append(support.Dir(), "grok", "canary-session",
		chatcopy.Entry{Role: "user", Text: canary}, chatcopy.Entry{Role: "assistant", Text: canary}); err != nil {
		t.Fatal(err)
	}
	event := interactionevents.Event{
		ID: "event-local", Family: "chat", Stage: "submitted", ProjectID: "p", SessionID: "canary-session",
		AccountID: "a", Producer: "go_proxy", ObservedAt: time.Now().UTC(), Redaction: "content-free",
	}
	j := interactionevents.Journal{Path: interactionJournalPaths()[0], MaxLines: 20}
	if ok, err := j.Append(event, false); err != nil || !ok {
		t.Fatalf("append=(%v,%v)", ok, err)
	}
	for _, p := range interactionJournalPaths() {
		if strings.Contains(p, "chat_copy") {
			t.Fatalf("chat copy is a diagnostics input: %s", p)
		}
	}
	output := filepath.Join(home, "diagnostics", "interaction.json")
	if code, out := execVerb(t, "metrics", "--export", output, "--max-events", "10"); code != 0 {
		t.Fatalf("export code=%d %q", code, out)
	}
	b, err := os.ReadFile(output)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(b), canary) || strings.Contains(string(b), "chat_copy") {
		t.Fatalf("export leaked chat copy: %s", b)
	}
	// The canary really is on disk where a careless exporter could find it.
	if data, _ := os.ReadFile(filepath.Join(support.Dir(), "chat_copy", "grok", "canary-session.jsonl")); !strings.Contains(string(data), canary) {
		t.Fatal("canary was not seeded")
	}
}
