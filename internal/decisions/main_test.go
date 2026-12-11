package decisions

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

// TestMain gives every test a private HOME and support directory so none can
// read or write the owner's real state.
func TestMain(m *testing.M) {
	tmp, err := os.MkdirTemp("", "commandem-decisions-test-*")
	if err == nil {
		tmp, err = filepath.EvalSymlinks(tmp)
	}
	if err == nil {
		err = os.Setenv("HOME", tmp)
	}
	if err == nil {
		err = os.Setenv("COMMANDEM_SUPPORT_DIR", filepath.Join(tmp, "support"))
	}
	for _, k := range []string{"COMMANDEM_HOME", "POLARIS_HOME", "XDG_DATA_HOME", "COMMANDEM_PRIVACY_MODE",
		"COMMANDEM_CHAT_INCOGNITO", "COMMANDEM_INCOGNITO", "COMMANDEM_PLUGIN",
		"COMMANDEM_AGENT_RUN", "POLARIS_AGENT_RUN", "COMMANDEM_CHAT_AGENT", "COMMANDEM_CHAT_ADDRESS",
		"COMMANDEM_CHAT_PROJECT", "COMMANDEM_CHAT_PREFERENCE_KEY", "COMMANDEM_CHAT_ROLE"} {
		if err == nil {
			err = os.Unsetenv(k)
		}
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "decisions tests: private isolation unavailable:", err)
		os.Exit(1)
	}
	code := m.Run()
	_ = os.RemoveAll(tmp)
	os.Exit(code)
}
