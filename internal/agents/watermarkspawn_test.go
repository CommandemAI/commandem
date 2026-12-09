//go:build darwin

package agents

import (
	"context"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/policy"
	"github.com/CommandemAI/commandem/internal/watermarkhook"
)

func TestWatermarkChatExcludedContextsDoNotInspectConfiguration(t *testing.T) {
	for _, tc := range []struct {
		name, privacy, marker string
		incognito, unattended bool
	}{
		{name: "incognito", incognito: true}, {name: "unattended", unattended: true},
		{name: "strict", privacy: "strict"}, {name: "private", privacy: "incognito"},
		{name: "unknown", privacy: "unknown"},
		{name: "agent-marker", marker: "COMMANDEM_AGENT_RUN"},
		{name: "plugin-marker", marker: "COMMANDEM_PLUGIN"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("COMMANDEM_AGENT_RUN", "")
			t.Setenv("COMMANDEM_PLUGIN", "")
			if tc.marker != "" {
				t.Setenv(tc.marker, "1")
			}
			args := []string{"-p", "--permission-mode", "default"}
			got, err := watermarkChatArgs(ChatOpts{WorkingDir: "/nonexistent-watermark-fixture", PrivacyMode: tc.privacy,
				Incognito: tc.incognito, Unattended: tc.unattended}, args)
			if err != nil || !reflect.DeepEqual(got, args) {
				t.Fatal("excluded context inspected scope or changed arguments")
			}
		})
	}
}

func TestWatermarkChatOffAcceptsPhysicalAliasesWithoutChangingArguments(t *testing.T) {
	home, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", home)
	t.Setenv("COMMANDEM_HOME", filepath.Join(home, "state"))
	t.Setenv("POLARIS_HOME", "")
	root := filepath.Join(home, "real")
	alias := filepath.Join(home, "alias")
	if os.Mkdir(root, 0700) != nil || os.Symlink(root, alias) != nil {
		t.Fatal("fixture root unavailable")
	}
	args := []string{"-p", "--permission-mode", "default"}
	got, err := watermarkChatArgs(ChatOpts{WorkingDir: alias}, args)
	if err != nil || !reflect.DeepEqual(got, args) {
		t.Fatal("default Off changed legacy alias-folder startup")
	}
	if _, err := os.Lstat(filepath.Join(home, "state")); !os.IsNotExist(err) {
		t.Fatal("default Off created support state")
	}
}

func TestWatermarkChatContributionReachesOnlyOwnedFakeClaude(t *testing.T) {
	home, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", home)
	t.Setenv("COMMANDEM_HOME", filepath.Join(home, "state"))
	t.Setenv("POLARIS_HOME", "")
	root := filepath.Join(home, "workspace")
	scripts := filepath.Join(home, "bundle", "service", "scripts")
	for _, p := range []string{root, scripts} {
		if err := os.MkdirAll(p, 0700); err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range []string{"hook_written_file.py", "audit_lib.py", "common.py", "clean_file.py"} {
		if err := os.WriteFile(filepath.Join(scripts, name), []byte("# inert fixture\n"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	python := filepath.Join(home, "python-fixture")
	if err := os.WriteFile(python, []byte("#!/bin/sh\nexit 91\n"), 0700); err != nil {
		t.Fatal(err)
	}
	if _, err := watermarkhook.Bind(root, filepath.Join(home, "bundle"), python); err != nil {
		t.Fatal("fixture binding unavailable")
	}
	if _, err := watermarkhook.SetMode(root, "check"); err != nil {
		t.Fatal("fixture mode unavailable")
	}
	output := filepath.Join(home, "actual-argv")
	fake := filepath.Join(home, "claude-fixture")
	program := "#!/bin/sh\numask 077\nprintf '%s\\n' \"$@\" > " + shellQuote(output) + "\nexit 0\n"
	if err := os.WriteFile(fake, []byte(program), 0700); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	resume := ""
	var stderr strings.Builder
	cmd, stdin, stdout, _, err := spawnClaudeAttempt(ctx, ChatOpts{WorkingDir: root, Project: "WatermarkFixture", Mode: "default"},
		&resume, &stderr, fake, policy.EffectiveFor(root), "", false, false, nil)
	if err != nil {
		t.Fatal("owned fake Claude did not start: ", err)
	}
	_ = stdin.Close()
	_, readErr := io.ReadAll(io.LimitReader(stdout, 1024))
	waitErr := cmd.Wait()
	if readErr != nil || waitErr != nil {
		t.Fatal("owned fake provider did not close naturally")
	}
	raw, err := os.ReadFile(output)
	if err != nil {
		t.Fatal(err)
	}
	args := strings.Split(strings.TrimSpace(string(raw)), "\n")
	settings := watermarkSettings(t, args)
	var hooks map[string]json.RawMessage
	if json.Unmarshal(settings["hooks"], &hooks) != nil || !strings.Contains(string(hooks["PostToolUse"]), "__watermark-file-hook") {
		t.Fatal("actual provider spawn lost the owned post-write contribution")
	}
	if len(hooks["PreToolUse"]) != 0 {
		t.Fatal("addon fabricated a live approval gate")
	}
	base := chatArgs(policy.EffectiveFor(root), "default", "", false, "", "", "", false, false, AutonomyStandard)
	var without []string
	for i := 0; i < len(args); i++ {
		// --settings is the owned addon; --add-dir is Mission m-7d8da19f's
		// read-only extra directory. Neither is a permission argument.
		if args[i] == "--settings" || args[i] == "--add-dir" {
			i++
			continue
		}
		without = append(without, args[i])
	}
	if !reflect.DeepEqual(without, base) {
		t.Fatal("actual provider permission arguments changed")
	}
}
