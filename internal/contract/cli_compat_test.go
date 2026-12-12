package contract

import (
	"testing"

	"github.com/CommandemAI/commandem/internal/clitracking"
)

func TestCLICompatEmbeddedManifestSeed(t *testing.T) {
	m, err := CLICompatDeclared()
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct{ name, version, want string }{
		{"codex", "0.167.0", CLISupported},
		{"codex", "0.177.3", CLISupported},
		{"claude", "2.1.322", CLISupported},
		{"claude", "2.1.346", CLINewer},
		{"codex", "0.150.0", CLIUnverified},
		{"nosuchcli", "1.0.0", CLIUnverified},
	} {
		if got, _ := m.Classify(c.name, c.version); got != c.want {
			t.Errorf("%s %s: %s, want %s", c.name, c.version, got, c.want)
		}
	}
	// Every registered CLI with a binary (except aider, not installed) is
	// declared, so none silently reads as unverified on the build that ships it.
	for _, target := range clitracking.Registry() {
		if target.Binary == "" || target.ID == "aider" {
			continue
		}
		if len(m.CLIs[target.ID].Verified) == 0 {
			t.Errorf("%s has no verified entry", target.ID)
		}
	}
}

func TestCLICompatRangeAndBroken(t *testing.T) {
	m, err := ParseCLICompat([]byte(`{"schema_version":1,"clis":{"x":{
	 "verified":[{"version":"1.0.0","through":"1.2.0","date":"d","evidence":"e"}],
	 "known_broken":[{"version":"1.1.0","reason":"r","date":"d","evidence":"e"}]}}}`))
	if err != nil {
		t.Fatal(err)
	}
	for v, want := range map[string]string{"1.0.5": CLISupported, "1.1.0": CLIKnownBroken, "1.3.0": CLINewer, "0.9.0": CLIUnverified} {
		if got, _ := m.Classify("x", v); got != want {
			t.Errorf("%s: %s, want %s", v, got, want)
		}
	}
}

func TestCLICompatRefusals(t *testing.T) {
	for name, doc := range map[string]string{
		"newer schema":     `{"schema_version":2,"clis":{}}`,
		"no evidence":      `{"schema_version":1,"clis":{"x":{"verified":[{"version":"1.0.0","date":"d"}]}}}`,
		"broken no reason": `{"schema_version":1,"clis":{"x":{"known_broken":[{"version":"1.0.0","date":"d","evidence":"e"}]}}}`,
		"bad version":      `{"schema_version":1,"clis":{"x":{"verified":[{"version":"zz","date":"d","evidence":"e"}]}}}`,
	} {
		if _, err := ParseCLICompat([]byte(doc)); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}
