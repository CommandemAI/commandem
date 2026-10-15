package llm

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func cliTimeoutFixture(t *testing.T) string {
	t.Helper()
	isolateHome(t)
	marker := filepath.Join(t.TempDir(), "entered")
	quoted := "'" + strings.ReplaceAll(marker, "'", "'\"'\"'") + "'"
	// Shell is replaced by sleep: the CLI context owns/reaps the only child.
	// No background grandchildren inherit stdout/stderr after cancellation.
	bin := fakeBin(t, "claude", "#!/bin/sh\nprintf entered > "+quoted+"\nexec /bin/sleep 1\n")
	t.Setenv("COMMANDEM_CLAUDE_BIN", bin)
	return marker
}

// Existing API only: current source ignores the explicit duration and returns
// normally after the fake CLI's sleep, so this is a semantic RED, not a build
// failure from introducing a new helper/field/flag into the baseline.
func TestCLIQueryTimeoutOverrideBoundsActualClaudeChild(t *testing.T) {
	marker := cliTimeoutFixture(t)
	t.Setenv("COMMANDEM_LLM_CLI_TIMEOUT", "200ms")
	_, err := queryClaudeConfigured("ordinary fixture", 10, QueryOptions{})
	entry, readErr := os.ReadFile(marker)
	if readErr != nil || string(entry) != "entered" {
		t.Fatal("instrument_invalid: deadline child entry was not witnessed")
	}
	if err == nil || !strings.Contains(err.Error(), "timed out after 200ms") {
		t.Errorf("explicit short timeout was not applied: error=%v", err)
	}
}

func TestCLIQueryTimeoutHealthyLongerBudgetAllowsSameChild(t *testing.T) {
	marker := cliTimeoutFixture(t)
	t.Setenv("COMMANDEM_LLM_CLI_TIMEOUT", "10s")
	if _, err := queryClaudeConfigured("ordinary fixture", 10, QueryOptions{}); err != nil {
		t.Fatal(err)
	}
	entry, err := os.ReadFile(marker)
	if err != nil || string(entry) != "entered" {
		t.Fatal("healthy opposite child not witnessed")
	}
}

func TestCLIQueryTimeoutInvalidOverrideRefusesBeforeChild(t *testing.T) {
	for _, value := range []string{"", "0s", "-1s", "not-a-duration", "1h-invalid"} {
		t.Run(strings.ReplaceAll(value, "/", "_"), func(t *testing.T) {
			marker := cliTimeoutFixture(t)
			t.Setenv("COMMANDEM_LLM_CLI_TIMEOUT", value)
			_, err := queryClaudeConfigured("ordinary fixture", 10, QueryOptions{})
			if err == nil || !strings.Contains(err.Error(), "must be a positive duration") {
				t.Error("invalid explicit timeout must refuse with fixed configuration diagnostic")
			}
			if _, err := os.Stat(marker); !os.IsNotExist(err) {
				t.Error("invalid override launched fake CLI")
			}
		})
	}
}

func TestCLIQueryTimeoutDefaultAllowsLargeAudits(t *testing.T) {
	if cliQueryTimeout != 10*time.Minute {
		t.Errorf("default CLI timeout = %s, want 10m", cliQueryTimeout)
	}
}
