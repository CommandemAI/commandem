package llm

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

func TestMain(m *testing.M) {
	tmp, err := os.MkdirTemp("", "commandem-llm-test-home-*")
	var physical string
	if err == nil {
		// Even fake CLI helpers take the production maintenance launch fence.
		// Use a private default HOME without masking per-test HOME fixtures.
		physical, err = filepath.EvalSymlinks(tmp)
	}
	if err == nil {
		err = os.Setenv("COMMANDEM_PRIVACY_RECEIPT_HOME", tmp)
	}
	if err == nil {
		err = os.Setenv("HOME", physical)
	}
	for _, key := range []string{"COMMANDEM_HOME", "POLARIS_HOME", "XDG_DATA_HOME"} {
		if err == nil {
			err = os.Unsetenv(key)
		}
	}
	if err != nil {
		if tmp != "" {
			_ = os.RemoveAll(tmp)
		}
		fmt.Fprintln(os.Stderr, "llm tests: private support isolation unavailable")
		os.Exit(1)
	}
	code := m.Run()
	if tmp != "" {
		_ = os.RemoveAll(tmp)
	}
	os.Exit(code)
}
