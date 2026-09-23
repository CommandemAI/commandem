package llm

import (
	"os"
	"testing"
)

func TestMain(m *testing.M) {
	tmp, err := os.MkdirTemp("", "commandem-llm-test-home-*")
	if err == nil {
		os.Setenv("COMMANDEM_PRIVACY_RECEIPT_HOME", tmp)
	}
	code := m.Run()
	if tmp != "" {
		_ = os.RemoveAll(tmp)
	}
	os.Exit(code)
}
