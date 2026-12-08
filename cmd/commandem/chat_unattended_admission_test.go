package main

import (
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/childenv"
)

func TestChatRefusesUnattendedCallerBeforeProjectResolution(t *testing.T) {
	for _, key := range []string{"COMMANDEM_AGENT_RUN", "POLARIS_AGENT_RUN", "COMMANDEM_PLUGIN", "POLARIS_PLUGIN"} {
		t.Run(key, func(t *testing.T) {
			roleFixture(t, "")
			t.Setenv(key, "fixture")
			code, out, diag := roleVerb(t, "chat", "unregistered-chat-admission-fixture")
			if code == 0 || out != "" || !strings.Contains(diag, "chat is refused inside an unattended agent run") {
				t.Fatalf("chat admission: exit %d, stdout %q, stderr %q", code, out, diag)
			}
		})
	}
}

func TestChatChildIdentityPreservesOwnerVerbRefusals(t *testing.T) {
	roleFixture(t, "")
	t.Setenv("COMMANDEM_CHAT_ADDRESS", "")
	// Exercise the receiver guards with the same filtered environment as a
	// provider child. The invalid register target and dry-run announce are
	// both synthetic and cannot change a real lane or send a note.
	engineEnv := childenv.WithoutChatLauncherControls([]string{
		"COMMANDEM_CHAT_ADDRESS=claude@12345678-1234-1234-1234-123456789001",
		"COMMANDEM_CHAT_INCOGNITO=1",
		"COMMANDEM_CHAT_AGENT=claude",
		"COMMANDEM_CHAT_PROJECT=role-fixture",
		"COMMANDEM_CHAT_APPROVE_ALL=fixture",
	})
	for _, entry := range engineEnv {
		name, value, _ := strings.Cut(entry, "=")
		t.Setenv(name, value)
	}

	code, _, diag := roleVerb(t, "admiral", "register", "--chat", "fixture-unregistered-address")
	if code != 1 || !strings.Contains(diag, "refused from inside a chat lane") {
		t.Fatalf("Admiral register guard: exit %d, stderr %q", code, diag)
	}

	code, _, diag = roleVerb(t, "announce", "--dry-run", "--as-owner", "role-fixture", "fixture")
	if code == 0 || !strings.Contains(diag, "--as-owner cannot be confirmed from an agent") {
		t.Fatalf("announce owner guard: exit %d, stderr %q", code, diag)
	}
	if !persistentChatChecksRefused() {
		t.Fatal("incognito child identity must refuse persistent chat checks")
	}
}
