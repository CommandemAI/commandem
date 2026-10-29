package quick

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func TestNeedsInput(t *testing.T) {
	cases := []struct {
		tmpl string
		want bool
	}{
		{"review {{diff}}", false},
		{"do the thing: {{input}}", true},
		{"spaced {{ input }}", true},
		{"no placeholders at all", false},
		{"{{Input}} case-sensitive miss", false}, // placeholders are lowercase by convention
	}
	for _, c := range cases {
		if got := NeedsInput(c.tmpl); got != c.want {
			t.Errorf("NeedsInput(%q) = %v, want %v", c.tmpl, got, c.want)
		}
	}
}

func TestRedactedPreviewRedactsBeforeTruncating(t *testing.T) {
	secret := "sk-ant-api03-" + strings.Repeat("a", 40)
	raw := secret + strings.Repeat("x", 100)
	preview, orig, truncated := RedactedPreview(raw, 20)
	if strings.Contains(preview, "sk-ant-api03-") {
		t.Fatalf("preview leaked the secret prefix: %q", preview)
	}
	if !truncated {
		t.Fatalf("expected truncated=true for a long redacted string")
	}
	if orig == 0 {
		t.Fatalf("expected a nonzero original byte length")
	}
}

func TestRedactedPreviewUnderCapIsNotTruncated(t *testing.T) {
	preview, orig, truncated := RedactedPreview("short", 100)
	if truncated {
		t.Fatalf("short input should not be reported truncated")
	}
	if preview != "short" || orig != 5 {
		t.Fatalf("preview=%q orig=%d, want %q/5", preview, orig, "short")
	}
}

func TestRunScriptCapturesExitCodeAndOutput(t *testing.T) {
	res := RunScript(context.Background(), t.TempDir(), "echo hello; exit 3", time.Second)
	if res.ExitCode != 3 {
		t.Errorf("exit code = %d, want 3", res.ExitCode)
	}
	if !strings.Contains(res.Output, "hello") {
		t.Errorf("output = %q, want it to contain hello", res.Output)
	}
	if res.Error != "" {
		t.Errorf("a non-zero exit is not a Go error: got %q", res.Error)
	}
}

func TestRunScriptRunsInWorkingDir(t *testing.T) {
	dir := t.TempDir()
	res := RunScript(context.Background(), dir, "pwd", time.Second)
	if res.ExitCode != 0 {
		t.Fatalf("pwd failed: %+v", res)
	}
	got := strings.TrimSpace(res.Output)
	if !strings.HasSuffix(got, strings.TrimPrefix(dir, "/private")) && got != dir {
		t.Errorf("pwd = %q, want it to resolve to %q", got, dir)
	}
}

func TestRunScriptTimesOut(t *testing.T) {
	res := RunScript(context.Background(), t.TempDir(), "sleep 5", 50*time.Millisecond)
	if !res.TimedOut {
		t.Fatalf("expected TimedOut=true, got %+v", res)
	}
	if res.Error == "" {
		t.Errorf("expected a non-empty Error on timeout")
	}
}

func TestRunScriptTruncatesLargeOutput(t *testing.T) {
	// Print well past MaxScriptOutputBytes.
	res := RunScript(context.Background(), t.TempDir(), "yes x | head -c 40000", 5*time.Second)
	if !res.Truncated {
		t.Fatalf("expected Truncated=true for 40000 bytes of output")
	}
	if len(res.Output) > MaxScriptOutputBytes {
		t.Errorf("output len %d exceeds cap %d", len(res.Output), MaxScriptOutputBytes)
	}
}

func TestRunScriptRedactsSecretsInOutput(t *testing.T) {
	secret := "AKIAABCDEFGHIJKLMNOP" // AWS-access-key-shaped
	res := RunScript(context.Background(), t.TempDir(), "echo "+secret, time.Second)
	if strings.Contains(res.Output, secret) {
		t.Fatalf("script output leaked a secret-shaped token: %q", res.Output)
	}
}

// TestQuickSectionsRoundTripJSON pins the wire shape: every section carries
// status/reason/items at the same level (embedded Section, not nested).
func TestQuickSectionsRoundTripJSON(t *testing.T) {
	q := Quick{
		Project:  "demo",
		Frequent: FrequentSection{Section: OK(), Items: []FrequentItem{{Text: "run the tests"}}},
		Saved:    SavedSection{Section: Empty("no saved templates"), Items: nil},
		Scripts:  ScriptsSection{Section: OK(), Items: []ScriptItem{{ID: "check", Name: "check", Kind: ScriptKindManifest}}},
		Context:  ContextSection{Section: Unavailable("no in-repo commandem.toml"), Items: nil},
	}
	b, err := json.Marshal(q)
	if err != nil {
		t.Fatal(err)
	}
	var decoded map[string]any
	if err := json.Unmarshal(b, &decoded); err != nil {
		t.Fatal(err)
	}
	saved, ok := decoded["saved"].(map[string]any)
	if !ok {
		t.Fatalf("saved section missing or wrong shape: %#v", decoded["saved"])
	}
	if saved["status"] != "empty" || saved["reason"] != "no saved templates" {
		t.Errorf("saved section = %#v, want status=empty reason set", saved)
	}
	ctx, ok := decoded["context"].(map[string]any)
	if !ok || ctx["status"] != "unavailable" {
		t.Errorf("context section = %#v, want status=unavailable", decoded["context"])
	}
}
