package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/agentaccount"
)

// fakeAgyRecordingHome installs a fake agy that records the HOME it was
// launched with and answers `models` with one synthetic row. It never reads
// or writes anything under the real home.
func fakeAgyRecordingHome(t *testing.T) (record string) {
	t.Helper()
	dir := t.TempDir()
	record = filepath.Join(dir, "home-seen")
	script := "#!/bin/sh\nprintf '%s' \"$HOME\" > '" + record + "'\nprintf 'synthetic-model\\tSynthetic Model\\n'\n"
	bin := filepath.Join(dir, "agy")
	if err := os.WriteFile(bin, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("COMMANDEM_ANTIGRAVITY_BIN", bin)
	return record
}

func TestAntigravityModelCatalogRunsUnderTheAccountHome(t *testing.T) {
	support, realHome := t.TempDir(), t.TempDir()
	t.Setenv("COMMANDEM_HOME", support)
	t.Setenv("HOME", realHome)
	record := fakeAgyRecordingHome(t)

	named, err := agentaccount.Add("antigravity", "work")
	if err != nil {
		t.Fatal(err)
	}
	if code, _, stderr := runModelAgentWithAccount(t, named); code != 0 {
		t.Fatalf("named catalog failed: %d %s", code, stderr)
	}
	if got, _ := os.ReadFile(record); string(got) != named.Home {
		t.Fatalf("named account: agy saw HOME=%q, want the managed home %q", got, named.Home)
	}

	_ = os.Remove(record)
	def, err := agentaccount.Resolve("antigravity", "")
	if err != nil {
		t.Fatal(err)
	}
	if code, _, stderr := runModelAgentWithAccount(t, def); code != 0 {
		t.Fatalf("default catalog failed: %d %s", code, stderr)
	}
	if got, _ := os.ReadFile(record); strings.TrimSpace(string(got)) != realHome {
		t.Fatalf("default account: agy saw HOME=%q, want the unchanged real home %q", got, realHome)
	}
}
