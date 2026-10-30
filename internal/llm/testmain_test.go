package llm

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestMain(m *testing.M) {
	// The finite prompt receiver must observe its owning test's exact roots;
	// ordinary tests still receive a fresh private default HOME below.
	if llmOwnedTestHelper(os.Args[1:], os.Getenv) {
		os.Exit(m.Run())
	}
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

func llmOwnedTestHelper(args []string, getenv func(string) string) bool {
	selector := ""
	seenSelector := false
	for _, arg := range args {
		if arg == "--" {
			break
		}
		if strings.HasPrefix(arg, "-test.run=") {
			if seenSelector {
				return false
			}
			seenSelector = true
			selector = strings.TrimPrefix(arg, "-test.run=")
		}
	}
	return selector == "^TestAuditPromptDeliveryHelper$" &&
		filepath.IsAbs(getenv("COMMANDEM_AUDIT_PROMPT_HELPER"))
}

func TestOwnedTestHelperSelectionPreservesOnlyPromptReceiver(t *testing.T) {
	for _, tc := range []struct {
		name   string
		args   []string
		marker string
		want   bool
	}{
		{"owned", []string{"-test.run=^TestAuditPromptDeliveryHelper$"}, filepath.Join(t.TempDir(), "receipt"), true},
		{"missing-marker", []string{"-test.run=^TestAuditPromptDeliveryHelper$"}, "", false},
		{"relative-marker", []string{"-test.run=^TestAuditPromptDeliveryHelper$"}, "receipt", false},
		{"broad-selector", []string{"-test.run=Test.*Helper"}, filepath.Join(t.TempDir(), "receipt"), false},
		{"ordinary-test", []string{"-test.run=^TestAuditLargeClaudePromptDeliveredExactlyOnce$"}, filepath.Join(t.TempDir(), "receipt"), false},
		{"duplicate-selector", []string{"-test.run=^TestAuditPromptDeliveryHelper$", "-test.run=^TestAuditPromptDeliveryHelper$"}, filepath.Join(t.TempDir(), "receipt"), false},
		{"argument-after-boundary", []string{"--", "-test.run=^TestAuditPromptDeliveryHelper$"}, filepath.Join(t.TempDir(), "receipt"), false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := llmOwnedTestHelper(tc.args, func(key string) string {
				if key == "COMMANDEM_AUDIT_PROMPT_HELPER" {
					return tc.marker
				}
				return ""
			}); got != tc.want {
				t.Fatalf("owned helper admission=%v, want %v", got, tc.want)
			}
		})
	}
}
