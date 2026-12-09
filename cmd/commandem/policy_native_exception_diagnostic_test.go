package main

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/policy"
)

func nativeExceptionOwnerPolicyFixture(t *testing.T, owner string) {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("COMMANDEM_HOME", filepath.Join(home, "support"))
	t.Setenv("COMMANDEM_NO_DOTENV", "1")
	t.Setenv("COMMANDEM_AGENT_RUN", "")
	t.Setenv("COMMANDEM_PLUGIN", "")
	policy.UnpinGlobal()
	t.Cleanup(policy.UnpinGlobal)
	path := policy.GlobalPath()
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(owner+"\n"), 0600); err != nil {
		t.Fatal(err)
	}
}

// Global stdout is owned only by this nonparallel synchronous unit test.
// The private reader joins through EOF, with a fixed byte and receiving bound.
func captureNativeExceptionPolicyTest(t *testing.T, command string, jsonOut bool) (int, string) {
	t.Helper()
	reader, writer, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	previous := os.Stdout
	os.Stdout = writer
	defer func() { os.Stdout = previous; _ = writer.Close(); _ = reader.Close() }()
	type readResult struct {
		raw []byte
		err error
	}
	done := make(chan readResult, 1)
	go func() { raw, err := io.ReadAll(io.LimitReader(reader, 64*1024)); done <- readResult{raw, err} }()
	code := policyTest(command, "", "", jsonOut, "", true)
	_ = writer.Close()
	os.Stdout = previous
	select {
	case got := <-done:
		if got.err != nil {
			t.Fatal(got.err)
		}
		if len(got.raw) == 64*1024 {
			t.Fatal("INSTRUMENT_INVALID: controlled output hit its byte bound")
		}
		return code, string(got.raw)
	case <-time.After(2 * time.Second):
		_ = reader.Close()
		select {
		case <-done:
		case <-time.After(2 * time.Second):
			t.Error("INSTRUMENT_INVALID: owned stdout reader did not join after closure")
		}
		t.Fatal("INSTRUMENT_INVALID: controlled stdout did not reach EOF")
		return 0, ""
	}
}

func TestPolicyTestUnqualifiedOwnerExceptionNamesRepair(t *testing.T) {
	for _, child := range []string{"make release*", "make release'quoted'"} {
		t.Run(child, func(t *testing.T) {
			nativeExceptionOwnerPolicyFixture(t, fmt.Sprintf("deny = [\"make\"]\nallow = [%q]", child))
			want := fmt.Sprintf("Owner policy needs repair: owner Allow %q narrows owner Deny %q using syntax not qualified for native enforcement; use supported literal Bash prefixes.", child, "make")
			for _, jsonOut := range []bool{true, false} {
				code, output := captureNativeExceptionPolicyTest(t, child, jsonOut)
				if code != 0 {
					t.Fatalf("policy inspection failed: %d %s", code, output)
				}
				if jsonOut {
					var got struct {
						Verdict    string      `json:"verdict"`
						Unattended string      `json:"unattended_verdict"`
						Reason     string      `json:"reason"`
						Rule       policy.Rule `json:"rule"`
					}
					if err := json.Unmarshal([]byte(output), &got); err != nil {
						t.Fatal(err)
					}
					if got.Verdict != "ask" || got.Unattended != "deny" || got.Reason != want || got.Rule.Entry != policy.NormalizeEntry(child) {
						t.Errorf("UNQUALIFIED_OWNER_CLI_REPAIR_MISSING: verdict=%q unattended=%q reason=%q rule=%q", got.Verdict, got.Unattended, got.Reason, got.Rule.Entry)
					}
				} else if !strings.HasPrefix(output, "ASK   ") || !strings.Contains(output, want) {
					t.Errorf("UNQUALIFIED_OWNER_TEXT_REPAIR_MISSING: %s", output)
				}
			}
		})
	}
}

func TestPolicyTestQualifiedOwnerExceptionKeepsExistingJSONShape(t *testing.T) {
	nativeExceptionOwnerPolicyFixture(t, "deny = [\"make\"]\nallow = [\"make release\"]")
	code, output := captureNativeExceptionPolicyTest(t, "make release target", true)
	var got map[string]json.RawMessage
	if code != 0 {
		t.Fatalf("qualified policy inspection failed: %d %s", code, output)
	}
	if err := json.Unmarshal([]byte(output), &got); err != nil {
		t.Fatal(err)
	}
	if len(got) != 5 || string(got["verdict"]) != `"allow"` || string(got["unattended_verdict"]) != `"allow"` {
		t.Errorf("qualified Allow changed existing payload or gained an invented repair reason: %s", output)
	}
	for _, key := range []string{"command", "project", "verdict", "unattended_verdict", "rule"} {
		if _, ok := got[key]; !ok {
			t.Errorf("existing JSON field missing: %s", key)
		}
	}
}
