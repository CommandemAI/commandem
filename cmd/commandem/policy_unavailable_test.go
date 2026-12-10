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

func captureStdoutOf(t *testing.T, fn func() int) (string, int) {
	t.Helper()
	old := os.Stdout
	r, w, _ := os.Pipe()
	os.Stdout = w
	code := fn()
	w.Close()
	os.Stdout = old
	b, _ := io.ReadAll(r)
	return string(b), code
}

// A corrupt owner policy must not blank the listing: the shipped rules still
// read out and the unavailable source names its reason.
func TestPolicyListReadsOutWhenOwnerRulesUnavailable(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	t.Setenv("COMMANDEM_AGENT_RUN", "")
	t.Setenv("COMMANDEM_PLUGIN", "")
	policy.UnpinGlobal()
	t.Cleanup(policy.UnpinGlobal)
	if err := os.MkdirAll(filepath.Dir(policy.GlobalPath()), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(policy.GlobalPath(), []byte("allow = [\"unterminated\n"), 0600); err != nil {
		t.Fatal(err)
	}
	out, code := captureStdoutOf(t, func() int { return policyList(t.TempDir(), "", false) })
	if code != 0 || !strings.Contains(out, "UNAVAILABLE  owner rules") || !strings.Contains(out, "invalid TOML") || !strings.Contains(out, "Default-floor entries") {
		t.Fatalf("code=%d out=%q", code, out)
	}
	out, code = captureStdoutOf(t, func() int { return policyList(t.TempDir(), "", true) })
	var got struct {
		Effective struct {
			Unavailable []struct{ Source, Reason string }
		}
	}
	if err := json.Unmarshal([]byte(out), &got); err != nil || code != 0 || len(got.Effective.Unavailable) != 1 || got.Effective.Unavailable[0].Source != "owner" || got.Effective.Unavailable[0].Reason == "" {
		t.Fatalf("code=%d err=%v out=%q", code, err, out)
	}
}
