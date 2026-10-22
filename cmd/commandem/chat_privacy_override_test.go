//go:build darwin || linux

package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/agents"
	"github.com/CommandemAI/commandem/internal/privacygate"
	"github.com/spf13/cobra"
)

func privacyOverrideChatCmd(t *testing.T, args ...string) *cobra.Command {
	t.Helper()
	root := newRootCmd()
	cmd, _, err := root.Find([]string{"chat"})
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.ParseFlags(args); err != nil {
		t.Fatal(err)
	}
	return cmd
}

func TestChatPrivacyOverrideEntryRequiresExplicitLocalCapability(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	for _, tc := range []struct {
		name string
		args []string
		deny bool
	}{
		{"legacy", nil, false},
		{"explicit", []string{"--authorize-project-privacy", "--privacy-override-client=chat-v1"}, false},
		{"missing_contract", []string{"--authorize-project-privacy"}, true},
		{"contract_alone", []string{"--privacy-override-client=chat-v1"}, true},
		{"unknown_contract", []string{"--authorize-project-privacy", "--privacy-override-client=chat-v2"}, true},
		{"unix", []string{"--authorize-project-privacy", "--privacy-override-client=chat-v1", "--transport=unix-v1"}, true},
		{"attach", []string{"--authorize-project-privacy", "--privacy-override-client=chat-v1", "--transport-attach"}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if (validateChatPrivacyOverrideEntry(privacyOverrideChatCmd(t, tc.args...)) != nil) != tc.deny {
				t.Error("explicit local capability boundary differs")
			}
		})
	}
}

func TestChatPrivacyOverrideCaptureHasNoEnablingEnvironment(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	t.Setenv("COMMANDEM_AUTHORIZE_PROJECT_PRIVACY", "1")
	t.Setenv("COMMANDEM_CHAT_AUTHORIZE_PROJECT_PRIVACY", "1")
	// Bad settings would fail explicit inspection; the default entry must not
	// even invoke that reader or a migration path.
	path := filepath.Join(os.Getenv("COMMANDEM_HOME"), "settings.toml")
	if err := os.WriteFile(path, []byte("broken settings ["), 0600); err != nil {
		t.Fatal(err)
	}
	grant, err := captureChatPrivacyAuthorization(privacyOverrideChatCmd(t), "claude", agents.ChatOpts{})
	if err != nil || grant != nil {
		t.Error("environment alone enabled capture")
	}
	data, _ := os.ReadFile(path)
	if string(data) != "broken settings [" {
		t.Error("legacy entry modified settings")
	}
}

func TestChatPrivacyOverrideExplicitCaptureFrozenAndExcluded(t *testing.T) {
	for _, exclude := range []string{"none", "unattended", "agent", "plugin"} {
		t.Run(exclude, func(t *testing.T) {
			state := t.TempDir()
			profile := t.TempDir()
			root := t.TempDir()
			root, _ = filepath.EvalSymlinks(root)
			t.Setenv("COMMANDEM_HOME", state)
			t.Setenv("CLAUDE_CONFIG_DIR", profile)
			t.Setenv("COMMANDEM_AGENT_RUN", "")
			t.Setenv("COMMANDEM_PLUGIN", "")
			if exclude == "agent" {
				t.Setenv("COMMANDEM_AGENT_RUN", "1")
			}
			if exclude == "plugin" {
				t.Setenv("COMMANDEM_PLUGIN", "1")
			}
			if err := os.WriteFile(filepath.Join(root, "commandem.toml"), []byte("name = \"privacy-cli-fixture\"\n[privacy]\ncategories=[\"customer_data\"]\n"), 0600); err != nil {
				t.Fatal(err)
			}
			settings := "[privacy]\nproject_override_schema=1\n[[privacy.project_overrides]]\nproject_name=\"privacy-cli-fixture\"\ncanonical_root=\"" + root + "\"\nallow_sensitive_review=true\nallow_classified_posture=false\n"
			if err := os.WriteFile(filepath.Join(state, "settings.toml"), []byte(settings), 0600); err != nil {
				t.Fatal(err)
			}
			opts := agents.ChatOpts{Project: "privacy-cli-fixture", WorkingDir: root, Account: "default", AgentHome: profile, PrivacyProfileHome: profile, PrivacyMode: "standard", Unattended: exclude == "unattended"}
			a, err := captureChatPrivacyAuthorization(privacyOverrideChatCmd(t, "--authorize-project-privacy", "--privacy-override-client=chat-v1"), "claude", opts)
			if exclude != "none" {
				if err == nil || a != nil {
					t.Error("excluded entry captured authority")
				}
				return
			}
			if err != nil || a == nil {
				t.Fatalf("explicit capture: %v", err)
			}
			// Later preference corruption cannot recapture or broaden this snapshot.
			if err := os.WriteFile(filepath.Join(state, "settings.toml"), []byte("bad replacement ["), 0600); err != nil {
				t.Fatal(err)
			}
			uses := 0
			_, err = privacygate.Check(privacygate.Request{Project: opts.Project, WorkingDir: root, Provider: "claude", Account: "default", ProfileHome: profile, RuntimeHome: profile, PrivacyMode: "standard", OpaqueWorkspace: true, OverrideAuthorization: a, OverrideOrigin: "owner", OverrideDisclose: func(privacygate.OverrideDisclosure) error { uses++; return nil }})
			if err != nil || uses != 1 {
				t.Errorf("captured selection was re-read or lost: %v uses=%d", err, uses)
			}
		})
	}
}

func TestChatPrivacyOverrideActualCLIStartup(t *testing.T) {
	for _, scenario := range []string{"owner", "legacy", "stale_identity", "duplicate"} {
		t.Run(scenario, func(t *testing.T) {
			root, marker := webPrivacyErrorFixture(t, "classification = \"restricted\"\n")
			t.Setenv("COMMANDEM_AGENT_RUN", "")
			t.Setenv("COMMANDEM_PLUGIN", "")
			project, _ := filepath.EvalSymlinks(filepath.Join(root, "project"))
			settings := "[privacy]\nproject_override_schema=1\n[[privacy.project_overrides]]\nproject_name=\"web-privacy-fixture\"\ncanonical_root=\"" + project + "\"\nallow_sensitive_review=false\nallow_classified_posture=true\n"
			if scenario == "stale_identity" {
				settings = strings.ReplaceAll(settings, "web-privacy-fixture", "previous-project-name")
			}
			if scenario == "duplicate" {
				settings += "[[privacy.project_overrides]]\nproject_name=\"web-privacy-fixture\"\ncanonical_root=\"" + project + "\"\nallow_classified_posture=true\n"
			}
			if err := os.WriteFile(filepath.Join(root, "state", "settings.toml"), []byte(settings), 0600); err != nil {
				t.Fatal(err)
			}
			in, err := os.Open(os.DevNull)
			if err != nil {
				t.Fatal(err)
			}
			defer in.Close()
			previous := os.Stdin
			os.Stdin = in
			defer func() { os.Stdin = previous }()
			args := []string{"chat", "web-privacy-fixture", "--mode=plan", "--agent=claude"}
			if scenario != "legacy" {
				args = append(args, "--authorize-project-privacy", "--privacy-override-client=chat-v1")
			}
			code, out := execVerb(t, args...)
			_, started := os.Stat(marker)
			if scenario == "owner" {
				if code != 0 || started != nil || !strings.Contains(out, `"privacy_override"`) || !strings.Contains(out, "Restricted classification") {
					t.Errorf("actual CLI did not capture/disclose before fake startup: code%d started%v output%s", code, started == nil, out)
				}
			} else {
				if code == 0 || !os.IsNotExist(started) || strings.Contains(out, `"privacy_override"`) {
					t.Errorf("invalid CLI entry launched/disclosed an override: code%d started%v", code, started == nil)
				}
				if scenario == "stale_identity" && !strings.Contains(out, "saved settings no longer match this exact project name and canonical root") {
					t.Error("stale owner preference lost its explicit identity explanation")
				}
			}
		})
	}
}
