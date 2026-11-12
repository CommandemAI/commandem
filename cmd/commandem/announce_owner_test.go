package main

import "testing"

func ownerEnv(m map[string]string) func(string) string {
	return func(k string) string { return m[k] }
}

func TestAnnounceOwnerDecision(t *testing.T) {
	cases := []struct {
		name        string
		asOwner     bool
		notOwner    bool
		from        string
		role        string
		env         map[string]string
		interactive bool
		want        bool
		wantErr     bool
	}{
		{name: "human at a terminal", interactive: true, want: true},
		{name: "script without a tty is not confirmed", interactive: false, want: false},
		{name: "agent run env", interactive: true, env: map[string]string{"COMMANDEM_AGENT_RUN": "1"}, want: false},
		{name: "plugin env", interactive: true, env: map[string]string{"COMMANDEM_PLUGIN": "1"}, want: false},
		{name: "legacy agent run env", interactive: true, env: map[string]string{"POLARIS_AGENT_RUN": "1"}, want: false},
		{name: "chat tab agent", interactive: true, env: map[string]string{"COMMANDEM_CHAT_AGENT": "codex"}, want: false},
		{name: "chat tab address", interactive: true, env: map[string]string{"COMMANDEM_CHAT_ADDRESS": "codex@x"}, want: false},
		{name: "chat tab project only", interactive: true, env: map[string]string{"COMMANDEM_CHAT_PROJECT": "p"}, want: false},
		{name: "explicit sender", interactive: true, from: "codex", want: false},
		{name: "explicit role needs an agent", interactive: true, role: "developer", want: false},
		{name: "not-owner wins at a terminal", interactive: true, notOwner: true, want: false},
		{name: "as-owner from a script", asOwner: true, want: true},
		{name: "as-owner inside agent env is refused", asOwner: true, env: map[string]string{"COMMANDEM_AGENT_RUN": "1"}, wantErr: true},
		{name: "as-owner with a sender is refused", asOwner: true, from: "codex", wantErr: true},
		{name: "both flags are refused", asOwner: true, notOwner: true, wantErr: true},
	}
	for _, c := range cases {
		got, err := announceOwnerDecision(c.asOwner, c.notOwner, c.from, c.role, ownerEnv(c.env), c.interactive)
		if (err != nil) != c.wantErr || got != c.want {
			t.Fatalf("%s: got %v err=%v, want %v wantErr=%v", c.name, got, err, c.want, c.wantErr)
		}
	}
}
