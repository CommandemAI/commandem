package agentcli

import "testing"

func TestResolvePriority(t *testing.T) {
	cases := []struct {
		name      string
		flag      string
		toml      string
		want      string
		wantError bool
	}{
		{"empty -> default claude", "", "", "claude", false},
		{"flag wins", "codex", "", "codex", false},
		{"toml when no flag", "", "gemini", "gemini", false},
		{"flag beats toml", "codex", "gemini", "codex", false},
		{"toml when flag empty (whitespace)", "  ", "aider", "aider", false},
		{"case-insensitive", "CoDeX", "", "codex", false},
		{"unknown flag errors", "bogus", "", "", true},
		{"unknown toml errors", "", "nope", "", true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			a, err := Resolve(c.flag, c.toml)
			if (err != nil) != c.wantError {
				t.Fatalf("Resolve(%q,%q) err=%v, wantError=%v", c.flag, c.toml, err, c.wantError)
			}
			if !c.wantError && a.Name != c.want {
				t.Errorf("Resolve(%q,%q).Name = %q, want %q", c.flag, c.toml, a.Name, c.want)
			}
		})
	}
}

func TestResolveWithDefault(t *testing.T) {
	cases := []struct {
		name          string
		flag, toml    string
		globalDefault string
		want          string
		wantError     bool
	}{
		{"global used when flag+toml empty", "", "", "codex", "codex", false},
		{"toml beats global", "", "gemini", "codex", "gemini", false},
		{"flag beats global", "aider", "", "codex", "aider", false},
		{"flag beats toml AND global", "aider", "gemini", "codex", "aider", false},
		{"unknown GLOBAL falls back to built-in, no error", "", "", "bogus", DefaultAgent, false},
		{"empty everything -> built-in", "", "", "", DefaultAgent, false},
		// A typo the user JUST typed (flag/toml) must still fail loudly.
		{"unknown flag still errors despite valid global", "bogus", "", "codex", "", true},
		{"unknown toml still errors despite valid global", "", "nope", "codex", "", true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			a, err := ResolveWithDefault(c.flag, c.toml, c.globalDefault)
			if (err != nil) != c.wantError {
				t.Fatalf("ResolveWithDefault(%q,%q,%q) err=%v, wantError=%v",
					c.flag, c.toml, c.globalDefault, err, c.wantError)
			}
			if !c.wantError && a.Name != c.want {
				t.Errorf("ResolveWithDefault(%q,%q,%q).Name = %q, want %q",
					c.flag, c.toml, c.globalDefault, a.Name, c.want)
			}
		})
	}
}

func TestLookup(t *testing.T) {
	for _, name := range Names() {
		if _, ok := Lookup(name); !ok {
			t.Errorf("Lookup(%q) should succeed for a registered agent", name)
		}
	}
	if _, ok := Lookup("CLAUDE"); !ok {
		t.Error("Lookup should be case-insensitive")
	}
	if _, ok := Lookup("ghost"); ok {
		t.Error("Lookup of an unknown agent should fail")
	}
}

func TestDefaultIsRegistered(t *testing.T) {
	if _, ok := Lookup(DefaultAgent); !ok {
		t.Fatalf("DefaultAgent %q must be in the registry", DefaultAgent)
	}
}

func TestLaunchCommand(t *testing.T) {
	plain := Agent{Bin: "codex"}
	if got := plain.LaunchCommand(); got != "codex" {
		t.Errorf("LaunchCommand (no args) = %q, want codex", got)
	}
	withArgs := Agent{Bin: "aider", Args: []string{"--no-auto-commits"}}
	if got := withArgs.LaunchCommand(); got != "aider --no-auto-commits" {
		t.Errorf("LaunchCommand (args) = %q", got)
	}
}

func TestUnknownAgentErrorListsKnown(t *testing.T) {
	_, err := Resolve("xyz", "")
	if err == nil {
		t.Fatal("expected an error for an unknown agent")
	}
	// The message must name the valid options so a typo is self-correcting.
	for _, want := range []string{"claude", "codex", "gemini"} {
		if !contains(err.Error(), want) {
			t.Errorf("error %q should mention %q", err.Error(), want)
		}
	}
}

func contains(s, sub string) bool {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return true
		}
	}
	return false
}
