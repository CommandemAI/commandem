//go:build !windows

package main

import (
	"bufio"
	"context"
	"github.com/CommandemAI/commandem/internal/claudebin"
	"github.com/CommandemAI/commandem/internal/codexbin"
	"github.com/CommandemAI/commandem/internal/geminibin"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestAuditProviderChildrenDoNotInheritDispatchToken(t *testing.T) {
	roleFixture(t, "")
	t.Setenv("COMMANDEM_WEB_TOKEN", "owned-audit-placeholder")
	t.Setenv("POLARIS_WEB_TOKEN", "owned-legacy-placeholder")
	t.Setenv("OPENAI_API_KEY", "owned-provider-placeholder")
	t.Setenv("COMMANDEM_POLICY_PIN_SHA256", strings.Repeat("0", 64))
	t.Setenv("AUDIT_CHILD_MARKER", "kept")
	for name, env := range map[string][]string{
		"claude": claudebin.CleanEnvAt(t.TempDir()),
		"codex":  codexbin.EnvAt("/bin/sh", t.TempDir()),
		"gemini": geminibin.EnvAt("/bin/sh", t.TempDir()),
	} {
		cmd := exec.Command("/bin/sh", "-c", `printf '%s:%s:%s:%s:%s\n' "${COMMANDEM_WEB_TOKEN+x}" "${POLARIS_WEB_TOKEN+x}" "${OPENAI_API_KEY+x}" "${COMMANDEM_POLICY_PIN_SHA256+x}" "$AUDIT_CHILD_MARKER"`)
		cmd.Env = env
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatal(err)
		}
		// Only presence markers are ever printed, never credential values.
		if string(out) != "::x:x:kept\n" {
			t.Errorf("%s inherited server credential or lost required context: presence=%q", name, out)
		}
	}
	if os.Getenv("COMMANDEM_WEB_TOKEN") != "owned-audit-placeholder" {
		t.Error("parent server token was mutated")
	}
}

func TestAuditNodeRunnerDoesNotInheritDispatchToken(t *testing.T) {
	roleFixture(t, "")
	t.Setenv("COMMANDEM_WEB_TOKEN", "owned-audit-placeholder")
	t.Setenv("POLARIS_WEB_TOKEN", "owned-legacy-placeholder")
	bin := filepath.Join(t.TempDir(), "runner-fixture")
	script := `#!/bin/sh
printf '%s:%s:%s\n' "${COMMANDEM_WEB_TOKEN+x}" "${POLARIS_WEB_TOKEN+x}" "$COMMANDEM_NODE_RUNNER"
`
	if err := os.WriteFile(bin, []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	reader, writer, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	previous := os.Stderr
	os.Stderr = writer
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- superviseRunner(ctx, bin) }()
	defer func() {
		cancel()
		select {
		case <-done:
		case <-time.After(3 * time.Second):
			t.Error("owned runner did not stop")
		}
		os.Stderr = previous
		_ = writer.Close()
		_ = reader.Close()
	}()
	line := make(chan string, 1)
	go func() { s, _ := bufio.NewReader(reader).ReadString('\n'); line <- s }()
	select {
	case got := <-line:
		os.Stderr = previous
		if got != "::1\n" {
			t.Errorf("runner inherited server credential or lost node marker: presence=%q", got)
		}
	case <-time.After(3 * time.Second):
		os.Stderr = previous
		t.Error("owned runner did not receive the treatment")
	}
	cancel()
}
