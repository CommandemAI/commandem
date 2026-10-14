package main

import (
	"github.com/CommandemAI/commandem/internal/support"
	"testing"
)

func TestPrefsAgentFormatLifecycle(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	t.Run("registered", func(t *testing.T) {
		if !isKnownPref("agent_format") {
			t.Fatal("agent_format not registered")
		}
	})
	t.Run("getter", func(t *testing.T) {
		if got := prefsGetValue(support.Preferences{AgentFormat: "yaml"}, "agent_format"); got != "yaml" {
			t.Fatalf("got %q", got)
		}
	})
	for _, f := range []string{"toml", "yaml", "json"} {
		t.Run(f, func(t *testing.T) {
			p := support.Preferences{DefaultMode: "plan"}
			if err := prefsSet(&p, "agent_format", f); err != nil {
				t.Fatal(err)
			}
			if err := support.SavePreferences(p); err != nil {
				t.Fatal(err)
			}
			loaded, err := support.LoadPreferences()
			if err != nil {
				t.Fatal(err)
			}
			if loaded.AgentFormat != f || loaded.DefaultMode != "plan" {
				t.Fatal("format or unrelated setting lost")
			}
		})
	}
	t.Run("clear", func(t *testing.T) {
		p := support.Preferences{AgentFormat: "yaml", DefaultMode: "plan"}
		if err := prefsClear(&p, "agent_format"); err != nil {
			t.Fatal(err)
		}
		if p.AgentFormat != "" || p.AgentFormatOr("toml") != "toml" || p.DefaultMode != "plan" {
			t.Fatal("clear failed or changed unrelated setting")
		}
	})
	for _, bad := range []string{"xml", "yml", "YAML", ""} {
		t.Run("invalid-"+bad, func(t *testing.T) {
			p := support.Preferences{AgentFormat: "yaml", DefaultMode: "plan"}
			before := p
			if err := prefsSet(&p, "agent_format", bad); err == nil {
				t.Fatal("invalid format accepted")
			}
			if p.AgentFormat != before.AgentFormat || p.DefaultMode != before.DefaultMode {
				t.Fatal("invalid format mutated settings")
			}
		})
	}
}
