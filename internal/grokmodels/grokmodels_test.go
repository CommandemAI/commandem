package grokmodels

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

func fakeGrok(t *testing.T, script string) {
	t.Helper()
	dir := t.TempDir()
	bin := filepath.Join(dir, "grok")
	if err := os.WriteFile(bin, []byte("#!/bin/sh\n"+script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("COMMANDEM_GROK_BIN", bin)
}

func TestParseReportedCatalog(t *testing.T) {
	out := "You are logged in with grok.com.\n\nDefault model: grok-4.7\n\nAvailable models:\n  * grok-4.7 (default)\n  - grok-code-fast-1\n"
	c := Parse(out)
	if c.State != StateReady {
		t.Fatalf("state = %q, want ready: %+v", c.State, c)
	}
	if len(c.Models) != 2 || c.Models[0] != "grok-4.7" || c.Models[1] != "grok-code-fast-1" {
		t.Fatalf("models = %v", c.Models)
	}
	if c.Default != "grok-4.7" {
		t.Fatalf("default = %q", c.Default)
	}
}

func TestParseNeverInventsModels(t *testing.T) {
	for _, out := range []string{
		"",
		"Please run `grok login` first.\n",
		"Available models:\n",
		"Available models:\n  (none)\n  not a model id!\n",
	} {
		c := Parse(out)
		if c.State != StateUnknown || len(c.Models) != 0 {
			t.Fatalf("output %q gave %+v; an unreadable list must be unknown with no models", out, c)
		}
		if c.Reason == "" {
			t.Fatalf("output %q: unknown state carries no reason", out)
		}
	}
}

func TestDiscoverRunsTheCLIAndReportsItsList(t *testing.T) {
	fakeGrok(t, "if [ \"$1\" = models ]; then printf 'Default model: grok-9\\n\\nAvailable models:\\n  * grok-9 (default)\\n  grok-9-mini\\n'; fi\n")
	c := Discover(context.Background(), "")
	if c.State != StateReady || len(c.Models) != 2 || c.Models[1] != "grok-9-mini" {
		t.Fatalf("catalog = %+v", c)
	}
}

func TestDiscoverIsUnknownWhenTheCLIIsMissingOrFails(t *testing.T) {
	t.Setenv("COMMANDEM_GROK_BIN", filepath.Join(t.TempDir(), "absent"))
	if c := Discover(context.Background(), ""); c.State != StateUnknown || len(c.Models) != 0 || c.Reason == "" {
		t.Fatalf("missing binary: %+v", c)
	}
	fakeGrok(t, "echo boom >&2; exit 3\n")
	if c := Discover(context.Background(), ""); c.State != StateUnknown || len(c.Models) != 0 {
		t.Fatalf("failing binary: %+v", c)
	}
}

func TestDiscoverUsesTheAccountHome(t *testing.T) {
	home := filepath.Join(t.TempDir(), "acct")
	if err := os.MkdirAll(home, 0o700); err != nil {
		t.Fatal(err)
	}
	fakeGrok(t, "printf 'Available models:\\n  * %s\\n' \"$(basename \"$GROK_HOME\")\"\n")
	c := Discover(context.Background(), home)
	if c.State != StateReady || len(c.Models) != 1 || c.Models[0] != "acct" {
		t.Fatalf("GROK_HOME did not follow the account: %+v", c)
	}
}
