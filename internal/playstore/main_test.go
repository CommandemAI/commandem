package playstore

import (
	"os"
	"testing"
)

// TestMain pins a private support dir so no test can resolve the real one.
func TestMain(m *testing.M) {
	d, err := os.MkdirTemp("", "playstore-test-")
	if err != nil {
		panic(err)
	}
	os.Setenv("COMMANDEM_SUPPORT_DIR", d)
	os.Setenv("COMMANDEM_HOME", d)
	code := m.Run()
	os.RemoveAll(d)
	os.Exit(code)
}
