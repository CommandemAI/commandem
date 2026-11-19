package main

import (
	"github.com/CommandemAI/commandem/internal/agentaccount"
	"testing"
)

func TestChatAuthProvenanceDoesNotChangeSelection(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	t.Setenv("HOME", t.TempDir())
	t.Setenv("CODEX_HOME", "")
	named, err := agentaccount.Add("codex", "work.B")
	if err != nil {
		t.Fatal(err)
	}
	native, err := agentaccount.Resolve("codex", "default")
	if err != nil {
		t.Fatal(err)
	}
	if got := chatAuthAccountSource("codex", native, false); got != "default" {
		t.Fatal(got)
	}
	if got := chatAuthAccountSource("codex", named, true); got != "flag" {
		t.Fatal(got)
	}
	before := named.RuntimeHome("codex")
	_ = chatAuthAccountSource("codex", named, true)
	if named.RuntimeHome("codex") != before {
		t.Fatal("changed selected home")
	}
	t.Setenv("CODEX_HOME", named.Home)
	overridden, err := agentaccount.Resolve("codex", "default")
	if err != nil {
		t.Fatal(err)
	}
	if got := chatAuthAccountSource("codex", overridden, false); got != "env" {
		t.Fatal(got)
	}
	if overridden.Name != "default" || overridden.RuntimeHome("codex") != named.Home {
		t.Fatal("attribution changed runtime identity")
	}
	t.Setenv("CODEX_HOME", t.TempDir())
	unknown, err := agentaccount.Resolve("codex", "default")
	if err != nil {
		t.Fatal(err)
	}
	if got := chatAuthAccountSource("codex", unknown, false); got != "env" {
		t.Fatal(got)
	}
}
