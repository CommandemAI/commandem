package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/interactionevents"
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
