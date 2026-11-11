package agents

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Live test 2026-11-05 G1: with GEMINI_API_KEY configured the unwatched
// headless turn still authenticated through the user's oauth-personal
// selection. A pinned fake gemini reports which auth type it was handed and
// writes a session file through GEMINI_CLI_HOME.
func keyRouteFixture(t *testing.T) (home, bin string) {
	t.Helper()
	home = t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("GEMINI_CLI_HOME", "")
	t.Setenv("COMMANDEM_HOME", filepath.Join(home, "commandem"))
	t.Setenv("COMMANDEM_AGENT_RUN", "")
	t.Setenv("GEMINI_API_KEY", "")
	t.Setenv("GOOGLE_AI_STUDIO_API_KEY", "")
	if err := os.MkdirAll(filepath.Join(home, ".gemini"), 0o700); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	bin = filepath.Join(dir, "gemini")
	script := `#!/bin/sh
echo "GEMINI_CLI_HOME=$GEMINI_CLI_HOME" >&2
echo "SYSTEM=$GEMINI_CLI_SYSTEM_SETTINGS_PATH" >&2
cat "${GEMINI_CLI_HOME:-$HOME}/.gemini/settings.json" >&2
mkdir -p "${GEMINI_CLI_HOME:-$HOME}/.gemini/tmp/proj/chats" && echo '{}' > "${GEMINI_CLI_HOME:-$HOME}/.gemini/tmp/proj/chats/s.jsonl"
exit 1
`
	if err := os.WriteFile(bin, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("COMMANDEM_GEMINI_BIN", bin)
	return home, bin
}

func TestGeminiHeadlessKeyConfiguredSelectsAPIKeyRoute(t *testing.T) {
	home, _ := keyRouteFixture(t)
	userSettings := filepath.Join(home, ".gemini", "settings.json")
	original := `{"security":{"auth":{"selectedType":"oauth-personal"}},"theme":"x"}`
	if err := os.WriteFile(userSettings, []byte(original), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GEMINI_API_KEY", "fixture-key-value")
	a, _ := LookupTurnAgent("gemini")
	_, err := runAgentTurn(context.Background(), a, ChatOpts{WorkingDir: t.TempDir(), Project: "t", Mode: "default"}, "", "hi", func(ChatEvent) {})
	if err == nil {
		t.Fatal("fake exits 1")
	}
	msg := err.Error()
	if !strings.Contains(msg, "gemini-api-key") || strings.Contains(msg, "oauth-personal") {
		t.Fatalf("headless turn did not get the key route: %s", msg)
	}
	if !strings.Contains(msg, `"theme":"x"`) {
		t.Fatalf("user's other settings were not preserved: %s", msg)
	}
	if strings.Contains(msg, "fixture-key-value") {
		t.Fatalf("key leaked into settings: %s", msg)
	}
	if strings.Contains(msg, "SYSTEM=/") {
		t.Fatalf("unsupported system-settings channel used: %s", msg)
	}
	got, _ := os.ReadFile(userSettings)
	if string(got) != original {
		t.Fatalf("user settings changed: %s", got)
	}
	if _, err := os.Stat(filepath.Join(home, ".gemini", "tmp", "proj", "chats", "s.jsonl")); err != nil {
		t.Fatalf("session did not land in the real archive: %v", err)
	}
}

func TestGeminiHeadlessNoKeyLeavesUserAuthAlone(t *testing.T) {
	home, _ := keyRouteFixture(t)
	if err := os.WriteFile(filepath.Join(home, ".gemini", "settings.json"), []byte(`{"security":{"auth":{"selectedType":"oauth-personal"}}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	a, _ := LookupTurnAgent("gemini")
	_, err := runAgentTurn(context.Background(), a, ChatOpts{WorkingDir: t.TempDir(), Project: "t", Mode: "default"}, "", "hi", func(ChatEvent) {})
	if err == nil || !strings.Contains(err.Error(), "oauth-personal") || strings.Contains(err.Error(), "commandem-gemini-home") {
		t.Fatalf("no-key turn must not be redirected: %v", err)
	}
}

func TestGeminiHeadlessSilentTurnEndsWithBoundedError(t *testing.T) {
	_, bin := keyRouteFixture(t)
	script := "#!/bin/sh\necho '{\"type\":\"init\",\"session_id\":\"s1\"}'\necho 'retrying after 429' >&2\nsleep 60\n"
	if err := os.WriteFile(bin, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GEMINI_API_KEY", "fixture-key-value")
	t.Setenv("COMMANDEM_GEMINI_FIRST_RESPONSE_TIMEOUT", "2")
	a, _ := LookupTurnAgent("gemini")
	var events []string
	start := time.Now()
	_, err := runAgentTurn(context.Background(), a, ChatOpts{WorkingDir: t.TempDir(), Project: "t", Mode: "default"}, "", "hi", func(e ChatEvent) { events = append(events, e.Event) })
	if err == nil || time.Since(start) > 15*time.Second {
		t.Fatalf("silent turn not bounded: err=%v elapsed=%v", err, time.Since(start))
	}
	if !strings.Contains(err.Error(), "no response") || !strings.Contains(err.Error(), "retrying after 429") || strings.Contains(err.Error(), "fixture-key-value") {
		t.Fatalf("error lacks explanation/stderr: %v", err)
	}
}

// Progress must disarm the watchdog: a slow tool or long generation after the
// first model event is legitimate.
func TestGeminiHeadlessWatchdogStopsAfterFirstEvent(t *testing.T) {
	_, bin := keyRouteFixture(t)
	script := "#!/bin/sh\necho '{\"type\":\"init\",\"session_id\":\"s1\"}'\necho '{\"type\":\"message\",\"role\":\"assistant\",\"content\":\"hi\"}'\nsleep 3\necho '{\"type\":\"result\",\"status\":\"success\"}'\n"
	if err := os.WriteFile(bin, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("COMMANDEM_GEMINI_FIRST_RESPONSE_TIMEOUT", "1")
	a, _ := LookupTurnAgent("gemini")
	if _, err := runAgentTurn(context.Background(), a, ChatOpts{WorkingDir: t.TempDir(), Project: "t", Mode: "default"}, "", "hi", func(ChatEvent) {}); err != nil {
		t.Fatalf("watchdog fired after progress: %v", err)
	}
}
