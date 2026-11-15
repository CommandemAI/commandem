package main

import (
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/policy"
)

const namedPolicyCapabilityNotice = "not enforceable as a named tool: named-tool rules are supported for WebFetch only; command-prefix matching still applies"

// This synchronous, nonparallel inspection uses the real policy command handler.
// Only a private owner policy and an owned output file are read or written.
func namedPolicyCapabilityCommand(t *testing.T, args []string, jsonOut bool) (int, string) {
	t.Helper()
	cmd, _, err := newRootCmd().Find([]string{"policy"})
	if err != nil {
		t.Fatal(err)
	}
	if jsonOut {
		if err := cmd.Flags().Set("json", "true"); err != nil {
			t.Fatal(err)
		}
	}
	out, err := os.CreateTemp(t.TempDir(), "policy-output-")
	if err != nil {
		t.Fatal(err)
	}
	defer out.Close()
	previous := os.Stdout
	os.Stdout = out
	defer func() { os.Stdout = previous }()
	code := cmdPolicy(cmd, args)
	os.Stdout = previous
	if _, err := out.Seek(0, io.SeekStart); err != nil {
		t.Fatal(err)
	}
	raw, err := io.ReadAll(io.LimitReader(out, 64*1024))
	if err != nil || len(raw) == 64*1024 {
		t.Fatalf("NAMED_POLICY_TEXT_INVALID: output receiving failed: %v", err)
	}
	return code, string(raw)
}

func namedPolicyCapabilityFixture(t *testing.T) {
	t.Helper()
	nativeExceptionOwnerPolicyFixture(t, `ask = ["Read", "Edit", "Glob", "Grep", "WebSearch", "MCP", "mcp__owned"]`)
	t.Setenv("COMMANDEM_SUPPORT_DIR", filepath.Join(os.Getenv("HOME"), "support"))
	t.Setenv("POLARIS_HOME", "")
}

func TestPolicyNamedToolCapabilityNoticeText(t *testing.T) {
	for _, action := range []string{"ls", "test"} {
		t.Run(action, func(t *testing.T) {
			namedPolicyCapabilityFixture(t)
			args := []string{action}
			if action == "test" {
				args = append(args, "Read fixture")
			}
			code, output := namedPolicyCapabilityCommand(t, args, false)
			if code != 0 {
				t.Fatalf("NAMED_POLICY_TEXT_INVALID: policy command refused: code=%d output=%s", code, output)
			}
			if !strings.Contains(output, namedPolicyCapabilityNotice) {
				t.Errorf("NAMED_POLICY_CAPABILITY_NOTICE_MISSING: %s", output)
			}
		})
	}
}

func TestPolicyNamedToolCapabilityNoticePreservesJSON(t *testing.T) {
	for _, action := range []string{"ls", "test"} {
		t.Run(action, func(t *testing.T) {
			namedPolicyCapabilityFixture(t)
			args, wantKeys := []string{action}, []string{"project", "global_path", "effective"}
			if action == "test" {
				args = append(args, "Read fixture")
				wantKeys = []string{"command", "project", "verdict", "unattended_verdict", "rule"}
			}
			code, output := namedPolicyCapabilityCommand(t, args, true)
			var got map[string]json.RawMessage
			if code != 0 || json.Unmarshal([]byte(output), &got) != nil {
				t.Fatalf("NAMED_POLICY_JSON_CHANGED: code=%d output=%s", code, output)
			}
			if len(got) != len(wantKeys) || strings.Contains(output, namedPolicyCapabilityNotice) {
				t.Errorf("NAMED_POLICY_JSON_CHANGED: %s", output)
			}
			for _, key := range wantKeys {
				if _, ok := got[key]; !ok {
					t.Errorf("NAMED_POLICY_JSON_CHANGED: missing field %s", key)
				}
			}
		})
	}
}

func TestPolicyNamedToolLikeEntriesStillMatchCommandPrefixes(t *testing.T) {
	for _, name := range []string{"Read", "Edit", "Glob", "Grep", "WebSearch", "MCP", "mcp__owned"} {
		t.Run(name, func(t *testing.T) {
			namedPolicyCapabilityFixture(t)
			code, output := namedPolicyCapabilityCommand(t, []string{"test", name + " fixture"}, true)
			var got struct {
				Verdict    string      `json:"verdict"`
				Unattended string      `json:"unattended_verdict"`
				Rule       policy.Rule `json:"rule"`
			}
			if code != 0 || json.Unmarshal([]byte(output), &got) != nil {
				t.Fatalf("NAMED_POLICY_PREFIX_INVALID: code=%d output=%s", code, output)
			}
			if got.Verdict != "ask" || got.Unattended != "deny" || got.Rule.Entry != policy.NormalizeEntry(name) {
				t.Errorf("NAMED_POLICY_PREFIX_CHANGED: %s", output)
			}
		})
	}
}
