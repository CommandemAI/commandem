package e2e

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

// `setup cli --status --json` says, in Go, when the commandem on PATH is not
// the bundled one. Additive fields only; the app renders them.
func TestSetupCLIStatusReportsDrift(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX PATH fixture")
	}
	c := newCLI(t)
	bin := filepath.Join(c.home, "pathbin")
	if err := os.MkdirAll(bin, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(bin, "commandem"), []byte("#!/bin/sh\necho '{\"version\":\"older-build\"}'\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	out, errOut, code := c.runEnv([]string{"COMMANDEM_LOGIN_PATH=" + bin}, "setup", "cli", "--status", "--json")
	if code != 0 {
		t.Fatalf("exit %d: %s", code, errOut)
	}
	var env struct {
		CLI struct {
			State  string `json:"state"`
			Drift  string `json:"drift"`
			Advice string `json:"advice"`
		} `json:"cli"`
	}
	if err := json.Unmarshal([]byte(out), &env); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	if env.CLI.State != "not_installed" || env.CLI.Drift != "older_build" || env.CLI.Advice == "" {
		t.Fatalf("%+v", env.CLI)
	}
}
