package main

import "testing"

func TestAuditPluginCannotApproveMutatePolicyOrInstallJobs(t *testing.T) {
	t.Setenv("COMMANDEM_PLUGIN", "1")
	for _, args := range [][]string{
		{"approve-tool", "prompt", "--allow", "--scope", "global"}, {"chat", "p"},
		{"policy", "add", "allow", "ssh"}, {"prefs", "--set", "x=y"}, {"persona", "apply", "full", "--yes"}, {"env", "--allow"}, {"env", "--revoke"},
		{"roles", "set", "worker", "codex/gpt"}, {"mcp", "add", "server"}, {"plugins", "install", "fixture", "--yes"}, {"skills", "install", "fixture", "--yes"},
		{"daemon", "--install"}, {"notify", "--install"}, {"links", "--install"}, {"vulns", "--install"}, {"clis", "--install"},
	} {
		if refused, code := pluginFleetGate(args); !refused || code != 1 {
			t.Errorf("plugin effect admitted: %v (%v %d)", args, refused, code)
		}
	}
	for _, args := range [][]string{{"policy", "ls"}, {"policy", "test", "ssh"}, {"prefs"}, {"persona", "ls"}, {"env"}, {"roles"}, {"mcp", "ls"}, {"plugins", "ls"}, {"skills"}} {
		if refused, _ := pluginFleetGate(args); refused {
			t.Errorf("inspection blocked: %v", args)
		}
	}
	t.Setenv("COMMANDEM_PLUGIN", "")
	if refused, _ := pluginFleetGate([]string{"chat", "p"}); refused {
		t.Fatal("owner chat capability removed")
	}
}
