package main

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/acpagent"
	"github.com/CommandemAI/commandem/internal/agentinstall"
)

// hermeticSetupEnv builds "missing" and "present" instead of reading the host:
// a private HOME, a private PATH dir (empty until a case adds a fake tool),
// and an empty standard-install-dir list so a host copy of an agent in
// /opt/homebrew/bin or /usr/local/bin is invisible. It returns the PATH dir.
func hermeticSetupEnv(t *testing.T) string {
	t.Helper()
	bin := t.TempDir()
	t.Setenv("HOME", t.TempDir())
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	t.Setenv("COMMANDEM_SUPPORT_DIR", t.TempDir())
	t.Setenv("PATH", bin)
	t.Setenv(acpagent.StandardDirsEnv, "")
	return bin
}

func writeExec(t *testing.T, path string) {
	t.Helper()
	if err := os.WriteFile(path, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
}

func copilotEntry(t *testing.T) agentinstall.Entry {
	t.Helper()
	e, ok := agentinstall.Lookup("copilot")
	if !ok || e.Method != agentinstall.MethodNPM {
		t.Fatalf("copilot must be an npm catalog entry for this test: %+v", e)
	}
	return e
}

// A not-installed npm agent says npm is missing before any install is tried.
func TestSetupAgentRowNamesMissingNPMPrerequisite(t *testing.T) {
	hermeticSetupEnv(t)
	e := copilotEntry(t)

	row := setupAgentRowFor(context.Background(), e, "")
	if row.Installed || row.VersionState != "missing" {
		t.Fatalf("constructed-missing agent reads installed=%v version_state=%q", row.Installed, row.VersionState)
	}
	if row.Prerequisite != "npm" {
		t.Fatalf("no npm on PATH: prerequisite=%q", row.Prerequisite)
	}
	raw, _ := json.Marshal(row)
	if !strings.Contains(string(raw), `"prerequisite":"npm"`) {
		t.Fatalf("json lacks the additive field: %s", raw)
	}
}

func TestSetupAgentRowHasNoPrerequisiteWhenNPMResolves(t *testing.T) {
	bin := hermeticSetupEnv(t)
	writeExec(t, filepath.Join(bin, "npm"))
	row := setupAgentRowFor(context.Background(), copilotEntry(t), "")
	if row.Installed || row.Prerequisite != "" {
		t.Fatalf("npm present: installed=%v prerequisite=%q", row.Installed, row.Prerequisite)
	}
	raw, _ := json.Marshal(row)
	if strings.Contains(string(raw), "prerequisite") {
		t.Fatalf("empty field must be omitted: %s", raw)
	}
}

func TestSetupAgentRowHasNoPrerequisiteWhenAlreadyInstalled(t *testing.T) {
	bin := hermeticSetupEnv(t)
	writeExec(t, filepath.Join(bin, "copilot")) // installed, and no npm on PATH
	row := setupAgentRowFor(context.Background(), copilotEntry(t), "")
	if !row.Installed || row.Prerequisite != "" {
		t.Fatalf("installed agent: installed=%v prerequisite=%q", row.Installed, row.Prerequisite)
	}
}

func TestSetupAgentRowOmitsPrerequisiteForNonNPMAgents(t *testing.T) {
	hermeticSetupEnv(t)
	for _, e := range agentinstall.Catalog() {
		if e.Method == agentinstall.MethodNPM {
			continue
		}
		if row := setupAgentRowFor(context.Background(), e, ""); row.Prerequisite != "" {
			t.Fatalf("%s (%s) got prerequisite %q", e.ID, e.Method, row.Prerequisite)
		}
	}
}
