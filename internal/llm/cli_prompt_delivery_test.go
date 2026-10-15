package llm

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// This child is the pinned fake executable, not a provider. Its receipt binds
// actual delivered bytes without echoing the material into logs.
func TestAuditPromptDeliveryHelper(t *testing.T) {
	marker := os.Getenv("COMMANDEM_AUDIT_PROMPT_HELPER")
	if marker == "" {
		return
	}
	// Test-only complementary mode: the child consumes a witnessed prefix,
	// then closes stdin and exits successfully. A successful exit alone must
	// not let the parent claim that the remaining prompt was transported.
	if os.Getenv("COMMANDEM_AUDIT_PROMPT_PREFIX_ONLY") == "1" {
		prefix := make([]byte, 64)
		n, err := io.ReadFull(os.Stdin, prefix)
		if err != nil || n != 64 {
			os.Exit(83)
		}
		if err := os.Stdin.Close(); err != nil {
			os.Exit(84)
		}
		record := map[string]any{
			"mode":         "prefix-only",
			"stdin_bytes":  n,
			"stdin_sha256": fmt.Sprintf("%x", sha256.Sum256(prefix)),
		}
		raw, err := json.Marshal(record)
		if err != nil {
			os.Exit(85)
		}
		if err := os.WriteFile(marker, raw, 0600); err != nil {
			os.Exit(86)
		}
		fmt.Print("OK")
		os.Exit(0)
	}
	input, err := io.ReadAll(os.Stdin)
	if err != nil {
		os.Exit(81)
	}
	args := os.Args
	for i, arg := range args {
		if arg == "--" {
			args = args[i+1:]
			break
		}
	}
	total := 0
	hasSchema := false
	for _, arg := range args {
		total += len(arg)
		if arg == "--json-schema" {
			hasSchema = true
		}
	}
	record := map[string]any{
		"stdin_bytes":          len(input),
		"stdin_sha256":         fmt.Sprintf("%x", sha256.Sum256(input)),
		"argv_bytes":           total,
		"last_option_boundary": len(args) > 0 && args[len(args)-1] == "--",
		"has_schema":           hasSchema,
	}
	raw, _ := json.Marshal(record)
	if err := os.WriteFile(marker, raw, 0600); err != nil {
		os.Exit(82)
	}
	if hasSchema {
		fmt.Print("{\"ok\":true}")
	} else {
		fmt.Print("OK")
	}
	os.Exit(0)
}

func TestAuditLargeClaudePromptDeliveredExactlyOnce(t *testing.T) {
	for _, structured := range []bool{false, true} {
		name := "text"
		if structured {
			name = "structured"
		}
		t.Run(name, func(t *testing.T) {
			isolateHome(t)
			dir := t.TempDir()
			exe, err := os.Executable()
			if err != nil {
				t.Fatal(err)
			}
			quote := func(s string) string { return "'" + strings.ReplaceAll(s, "'", "'\\''") + "'" }
			fake := filepath.Join(dir, "claude")
			script := "#!/bin/sh\nexec " + quote(exe) + " -test.run='^TestAuditPromptDeliveryHelper$' -- \"$@\"\n"
			if err := os.WriteFile(fake, []byte(script), 0700); err != nil {
				t.Fatal(err)
			}
			marker := filepath.Join(dir, "delivered.json")
			t.Setenv("COMMANDEM_CLAUDE_BIN", fake)
			t.Setenv("COMMANDEM_AUDIT_PROMPT_HELPER", marker)
			t.Setenv("CLAUDE_CONFIG_DIR", filepath.Join(dir, "private-config"))
			// Same size as validation T1. Leading dashes must be input, not
			// options; the final witness must survive the actual transport.
			prompt := "---\n" + strings.Repeat("x", 1314482-4-len("\nLATE_HUNK")) + "\nLATE_HUNK"
			if len(prompt) != 1314482 {
				t.Fatal("fixture size mismatch")
			}
			var out string
			if structured {
				out, err = queryClaudeStructuredConfigured(prompt, 32,
					QueryOptions{Model: "claude-sonnet-5-5"},
					map[string]any{"type": "object"})
			} else {
				out, err = queryClaudeConfigured(prompt, 32,
					QueryOptions{Model: "claude-sonnet-5-5"})
			}
			if err != nil {
				_, markerErr := os.Stat(marker)
				t.Fatalf("actual large prompt delivery failed (child receipt exists=%t): %v", markerErr == nil, err)
			}
			want := "OK"
			if structured {
				want = "{\"ok\":true}"
			}
			if out != want {
				t.Errorf("fake output = %q, want %q", out, want)
			}
			raw, err := os.ReadFile(marker)
			if err != nil {
				t.Fatal(err)
			}
			var got map[string]any
			if err := json.Unmarshal(raw, &got); err != nil {
				t.Fatal(err)
			}
			if got["stdin_bytes"] != float64(len(prompt)) ||
				got["stdin_sha256"] != fmt.Sprintf("%x", sha256.Sum256([]byte(prompt))) {
				t.Errorf("actual input receipt does not preserve full prompt: %s", raw)
			}
			if got["argv_bytes"].(float64) > 1024 || got["last_option_boundary"] != true ||
				got["has_schema"] != structured {
				t.Errorf("flags-only option-boundary receipt = %s", raw)
			}
		})
	}
}

func TestAuditClaudePartialStdinSuccessIsRefused(t *testing.T) {
	isolateHome(t)
	dir := t.TempDir()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	quote := func(s string) string { return "'" + strings.ReplaceAll(s, "'", "'\\''") + "'" }
	fake := filepath.Join(dir, "claude")
	script := "#!/bin/sh\nexec " + quote(exe) + " -test.run='^TestAuditPromptDeliveryHelper$' -- \"$@\"\n"
	if err := os.WriteFile(fake, []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	marker := filepath.Join(dir, "prefix-delivered.json")
	t.Setenv("COMMANDEM_CLAUDE_BIN", fake)
	t.Setenv("COMMANDEM_AUDIT_PROMPT_HELPER", marker)
	t.Setenv("COMMANDEM_AUDIT_PROMPT_PREFIX_ONLY", "1")
	t.Setenv("COMMANDEM_LLM_CLI_TIMEOUT", "10s")
	t.Setenv("CLAUDE_CONFIG_DIR", filepath.Join(dir, "private-config"))

	prompt := "---\n" + strings.Repeat("x", 1314482-4-len("\nLATE_HUNK")) + "\nLATE_HUNK"
	if len(prompt) != 1314482 {
		t.Fatal("instrument_invalid: fixture size mismatch")
	}
	out, queryErr := queryClaudeConfigured(prompt, 32, QueryOptions{Model: "claude-sonnet-5-5"})
	raw, err := os.ReadFile(marker)
	if err != nil {
		t.Fatal("instrument_invalid: prefix child receipt missing")
	}
	var receipt struct {
		Mode   string `json:"mode"`
		Bytes  int    `json:"stdin_bytes"`
		SHA256 string `json:"stdin_sha256"`
	}
	if err := json.Unmarshal(raw, &receipt); err != nil {
		t.Fatal("instrument_invalid: prefix child receipt malformed")
	}
	expectedPrefixHash := fmt.Sprintf("%x", sha256.Sum256([]byte(prompt[:64])))
	if receipt.Mode != "prefix-only" || receipt.Bytes != 64 || receipt.SHA256 != expectedPrefixHash {
		t.Fatal("instrument_invalid: child did not witness the exact 64-byte input prefix")
	}
	// Receipt is validated before grading. A different nonzero diagnostic is
	// already a refusal, so it cannot convict the silent-success hypothesis.
	if queryErr != nil && !strings.Contains(queryErr.Error(), "claude input transport incomplete") {
		t.Fatalf("instrument_invalid: partial-input refusal has a different diagnostic: %v", queryErr)
	}
	if queryErr == nil {
		t.Error("intended_partial_input_failure: successful child exit accepted an incomplete prompt")
	}
	if out != "" {
		t.Errorf("intended_partial_input_failure: partial input returned %d output bytes; want empty output", len(out))
	}
}
