package main

import (
	"os"
	"runtime"
	"strings"
	"testing"
)

// Current-API follow-up against the first wired candidate. A selected read
// cannot be normalized by ordinary stripAllWorkspaces after startup.
func TestAnnounceLanesExecuteGlobalPrefixRefusesWithoutStartupEffects(t *testing.T) {
	f := chatLanesCLIIsolate(t)
	if runtime.GOOS == "darwin" {
		f = chatLanesLegacyOnly(t, f)
	} else {
		f.seed(t, chatLanesLegacyFixture)
	}
	t.Setenv("COMMANDEM_ALL_WORKSPACES", "0")
	t.Setenv("POLARIS_ALL_WORKSPACES", "legacy-fixture")
	before := chatLanesTree(t, f.home)
	defer chatLanesTreeUnchanged(t, f.home, before)
	values := map[string]string{}
	for _, key := range []string{"COMMANDEM_ALL_WORKSPACES", "POLARIS_ALL_WORKSPACES", "COMMANDEM_HOME", "POLARIS_HOME"} {
		values[key] = os.Getenv(key)
	}
	result := chatLanesRun(t, true, "--all-workspaces", "announce", "--lanes", "--json")
	t.Logf("CHAT_LANES_GLOBAL exit=%d all_workspaces_before=%q after=%q", result.code, values["COMMANDEM_ALL_WORKSPACES"], os.Getenv("COMMANDEM_ALL_WORKSPACES"))
	if result.code != 2 || strings.TrimSpace(result.stdout) != "" {
		t.Errorf("incompatible global prefix must refuse2/empty stdout: code=%d stdout_bytes=%d stderr=%q", result.code, len(result.stdout), result.stderr)
	}
	if !strings.Contains(strings.ToLower(result.stderr), "lane") {
		t.Errorf("global refusal lacks fixed read-mode diagnostic: %q", result.stderr)
	}
	for key, value := range values {
		if got := os.Getenv(key); got != value {
			t.Errorf("inspection changed global environment %s: before=%q after=%q", key, value, got)
		}
	}
}

// Healthy classifier opposite: a known string flag's operand is not a
// standalone global flag. The incompatible options flag still refuses cleanly.
func TestAnnounceLanesExecuteGlobalTokenAsStringValueStaysAnOperand(t *testing.T) {
	f := chatLanesCLIIsolate(t)
	f.seed(t, chatLanesLegacyFixture)
	t.Setenv("COMMANDEM_ALL_WORKSPACES", "0")
	t.Setenv("POLARIS_ALL_WORKSPACES", "legacy-fixture")
	before := chatLanesTree(t, f.home)
	defer chatLanesTreeUnchanged(t, f.home, before)
	result := chatLanesRun(t, true, "announce", "--options", "--all-workspaces", "--lanes", "--json")
	if result.code != 2 || strings.TrimSpace(result.stdout) != "" {
		t.Errorf("selected read with options operand must refuse cleanly: code=%d stdout_bytes=%d", result.code, len(result.stdout))
	}
	if os.Getenv("COMMANDEM_ALL_WORKSPACES") != "0" || os.Getenv("POLARIS_ALL_WORKSPACES") != "legacy-fixture" {
		t.Error("literal string operand was executed as a global flag")
	}
}
