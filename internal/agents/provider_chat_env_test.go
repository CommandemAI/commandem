package agents

import (
	"context"
	"os/exec"
	"slices"
	"strings"
	"testing"
)

func TestProviderChildKeepsChatControlsInTheParent(t *testing.T) {
	for _, inherited := range []bool{false, true} {
		name := "explicit-env"
		if inherited {
			name = "inherited-env"
		}
		t.Run(name, func(t *testing.T) {
			input := []string{
				"COMMANDEM_CHAT_APPROVE_ALL=fixture",
				"POLARIS_CHAT_ALLOW_OVERRIDE=fixture",
				"COMMANDEM_CHAT_AUTONOMY=fixture",
				"COMMANDEM_CHAT_MODEL=fixture",
				"COMMANDEM_CHAT_FUTURE_CONTROL=fixture",
				"POLARIS_CHAT_FUTURE_CONTROL=fixture",
				"COMMANDEM_AGENT_RUN=1",
				"PROVIDER_ENV_FIXTURE=kept",
				"COMMANDEM_TIER_SESSION_MODEL=fixture-model",
				"COMMANDEM_CHAT_ADDRESS=fixture-address",
				"COMMANDEM_CHAT_AGENT=fixture-agent",
				"COMMANDEM_CHAT_PROJECT=fixture-project",
				"COMMANDEM_CHAT_PREFERENCE_KEY=fixture-preference",
				"COMMANDEM_CHAT_ROLE=fixture-role",
				"COMMANDEM_CHAT_ACCOUNT=fixture-account",
				"COMMANDEM_CHAT_INCOGNITO=1",
			}
			cmd := exec.Command("not-executed-fixture")
			if inherited {
				for _, entry := range input {
					key, value, _ := strings.Cut(entry, "=")
					t.Setenv(key, value)
				}
			} else {
				cmd.Env = input
			}
			prepareProviderChild(context.Background(), cmd, "fixture", true)
			env := cmd.Environ()
			for _, entry := range input[:6] {
				if slices.Contains(env, entry) {
					name, _, _ := strings.Cut(entry, "=")
					t.Errorf("provider inherited a parent chat control: %q", name)
				}
			}
			for _, entry := range input[6:] {
				if !slices.Contains(env, entry) {
					t.Errorf("provider lost unrelated environment entry: %q", entry)
				}
			}
		})
	}
}

func TestACPHistoryChildKeepsIdentityWithoutLauncherControls(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	const identity = "COMMANDEM_CHAT_ADDRESS=fixture-address"
	const control = "COMMANDEM_CHAT_APPROVE_ALL=fixture"
	var childEnv []string
	cfg := acpConfig{
		provider: "fixture",
		buildCommand: func(ctx context.Context, _ ChatOpts) (*exec.Cmd, func(), error) {
			cmd := exec.CommandContext(ctx, "/usr/bin/true")
			cmd.Env = []string{identity, control}
			return cmd, func() {}, nil
		},
		onSpawn: func(cmd *exec.Cmd) { childEnv = cmd.Environ() },
	}
	peer, err := openACPPeer(ctx, cfg, ChatOpts{}, false)
	if err != nil {
		t.Fatal(err)
	}
	defer peer.close()
	if !slices.Contains(childEnv, identity) || slices.Contains(childEnv, control) {
		t.Fatal("ACP history child must keep chat identity without launcher approval controls")
	}
}
