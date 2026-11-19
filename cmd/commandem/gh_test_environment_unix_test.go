//go:build !windows

package main

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	ghsource "github.com/CommandemAI/commandem/internal/sources/gh"
)

// Re-exec the real package TestMain with synthetic ambient GitHub settings.
// Only the owned fake gh can run; no network or detached writer is needed to
// prove whether package initialization delivers a safe child environment.
func TestCommandEnvironmentIsolatesGitHubChildren(t *testing.T) {
	const childKey = "COMMANDEM_CMD_GH_ENV_CHILD"
	if os.Getenv(childKey) == "1" {
		tools, witness := os.Getenv("COMMANDEM_CMD_GH_ENV_TOOLS"), os.Getenv("COMMANDEM_CMD_GH_ENV_WITNESS")
		resolved, err := exec.LookPath("gh")
		if err != nil || tools == "" || witness == "" || resolved != filepath.Join(tools, "gh") {
			t.Fatal("GH_ENV_INSTRUMENT_INVALID: owned executable was not pinned")
		}
		ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
		defer cancel()
		if got := ghsource.CurrentUser(ctx); got != "fixture-login" {
			t.Fatal("GH_ENV_INSTRUMENT_INVALID: actual CurrentUser did not complete through the owned fake")
		}
		raw, err := os.ReadFile(witness)
		if err != nil {
			t.Fatal(err)
		}
		lines := strings.Split(strings.TrimSpace(string(raw)), "\n")
		if len(lines) != 3 || lines[2] != "api user --jq .login" {
			t.Fatal("GH_ENV_INSTRUMENT_INVALID: actual gh request was not observed")
		}
		if lines[0] != "0" {
			t.Error("GH_ENV_TELEMETRY_NOT_DISABLED: package initialization did not disable gh telemetry")
		}
		if lines[1] != "||||" {
			t.Error("GH_ENV_OWNER_AUTH_NOT_STRIPPED: child received an ambient token or config override")
		}
		return
	}

	tools := t.TempDir()
	witness := filepath.Join(t.TempDir(), "child-environment")
	script := `#!/bin/sh
printf '%s\n' "${GH_TELEMETRY-unset}" "${GH_TOKEN+x}|${GITHUB_TOKEN+x}|${GH_ENTERPRISE_TOKEN+x}|${GITHUB_ENTERPRISE_TOKEN+x}|${GH_CONFIG_DIR+x}" "$*" > "$COMMANDEM_CMD_GH_ENV_WITNESS"
printf 'fixture-login\n'
`
	if err := os.WriteFile(filepath.Join(tools, "gh"), []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	child := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestCommandEnvironmentIsolatesGitHubChildren$", "-test.count=1", "-test.v")
	child.Env = append(os.Environ(), childKey+"=1",
		"COMMANDEM_CMD_GH_ENV_TOOLS="+tools, "COMMANDEM_CMD_GH_ENV_WITNESS="+witness,
		"PATH="+tools+string(os.PathListSeparator)+os.Getenv("PATH"),
		"GH_TELEMETRY=1", "GH_TOKEN=synthetic-fixture", "GITHUB_TOKEN=synthetic-fixture",
		"GH_ENTERPRISE_TOKEN=synthetic-fixture", "GITHUB_ENTERPRISE_TOKEN=synthetic-fixture", "GH_CONFIG_DIR="+t.TempDir())
	child.WaitDelay = time.Second
	out, err := child.CombinedOutput()
	if err != nil {
		t.Fatalf("GH_TEST_MAIN_ENVIRONMENT_NOT_ISOLATED: %v\n%s", err, out)
	}
}
