package agentaccount

import (
	"os"
	"path/filepath"
	"testing"
)

type grokPrepR1Fixture struct{ root, home, support string }

func grokPrepR1New(t *testing.T) grokPrepR1Fixture {
	t.Helper()
	f := grokPrepR1Fixture{root: t.TempDir()}
	f.home, f.support = filepath.Join(f.root, "home"), filepath.Join(f.root, "support")
	for _, dir := range []string{f.home, f.support} {
		if err := os.MkdirAll(dir, 0700); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("HOME", f.home)
	t.Setenv("USERPROFILE", f.home)
	t.Setenv("COMMANDEM_HOME", f.support)
	t.Setenv("POLARIS_HOME", "")
	for _, key := range []string{"GROK_HOME", "CODEX_HOME", "CLAUDE_CONFIG_DIR", "GEMINI_CLI_HOME"} {
		t.Setenv(key, "")
		if err := os.Unsetenv(key); err != nil {
			t.Fatal(err)
		}
	}
	return f
}

func grokPrepR1PrivateDir(t *testing.T, path string) string {
	t.Helper()
	if err := os.MkdirAll(path, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(path, 0700); err != nil {
		t.Fatal(err)
	}
	return path
}
