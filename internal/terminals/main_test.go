package terminals

import (
	"os"
	"path/filepath"
	"testing"
)

// TestMain gives every test in the package private support state, so a test
// that forgets to isolate itself cannot resolve the owner's directory (the
// support-path guard panics on that).
func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "terminals-test-")
	if err != nil {
		panic(err)
	}
	os.Setenv("HOME", dir)
	os.Setenv("COMMANDEM_HOME", filepath.Join(dir, "s"))
	os.Setenv("COMMANDEM_SUPPORT_DIR", filepath.Join(dir, "s"))
	code := m.Run()
	os.RemoveAll(dir)
	os.Exit(code)
}
