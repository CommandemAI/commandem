package main

import (
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/brief"
)

// The --enable help once listed only the four core modules while bundled
// workflow modules (modules_extra.go) were already toggleable. Every module
// id the config reports must be named in the flag help.
func TestOnboardEnableHelpNamesEveryModule(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	_, out := execVerb(t, "onboard", "--help")
	for _, s := range brief.LoadModuleConfig().States() {
		if !strings.Contains(out, s.ID) {
			t.Errorf("onboard --help does not mention module %q", s.ID)
		}
	}
}
