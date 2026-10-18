package main

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/agentaccount"
	"github.com/CommandemAI/commandem/internal/claudebin"
)

func claudeCoreFixtureTree(t *testing.T, root, witness string) map[string]string {
	t.Helper()
	result := map[string]string{}
	if err := filepath.Walk(root, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		if path == witness {
			return nil
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		value := info.Mode().String()
		if info.Mode().IsRegular() {
			data, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			value += fmt.Sprintf(":%x", sha256.Sum256(data))
		} else if !info.IsDir() {
			return fmt.Errorf("unexpected nonregular fixture entry")
		}
		result[rel] = value
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	return result
}

func claudeCorePublicCall(t *testing.T, verb, body string) (int, string, string) {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("COMMANDEM_HOME", filepath.Join(home, "commandem"))
	t.Setenv("CLAUDE_CONFIG_DIR", "")
	t.Setenv("COMMANDEM_NO_STASH_GUARD", "")
	profile, err := agentaccount.Add("claude", "Work.1")
	if err != nil {
		t.Fatal(err)
	}
	witness, payload := filepath.Join(home, "delivery"), filepath.Join(home, "status.json")
	if err := os.WriteFile(payload, []byte(body), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("CLAUDE_CORE_FIXTURE_HOME", profile.Home)
	t.Setenv("CLAUDE_CORE_FIXTURE_WITNESS", witness)
	t.Setenv("CLAUDE_CORE_FIXTURE_PAYLOAD", payload)
	bin := filepath.Join(home, "fake-status")
	script := `#!/bin/sh
if [ "$#" != 3 ] || [ "$1" != auth ] || [ "$2" != status ] || [ "$3" != --json ]; then exit 78; fi
if [ "$CLAUDE_CONFIG_DIR" != "$CLAUDE_CORE_FIXTURE_HOME" ]; then exit 78; fi
printf 'exact-free-status-and-home\n' >> "$CLAUDE_CORE_FIXTURE_WITNESS"
/bin/cat "$CLAUDE_CORE_FIXTURE_PAYLOAD"
`
	if err := os.WriteFile(bin, []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("COMMANDEM_CLAUDE_BIN", bin)
	// Warm only the existing guarded environment in the private fixture. The
	// comparison measures persistent state, not idempotent guard write calls.
	_ = claudebin.CleanEnvAt(profile.Home)
	before := claudeCoreFixtureTree(t, home, witness)
	root := newRootCmd()
	cmd, _, err := root.Find([]string{verb})
	if err != nil || cmd == root {
		t.Fatal("INVALID public handler registration")
	}
	cmd.SetContext(context.Background())
	args := []string{"--agent", "claude", "status", "Work.1", "--json"}
	if verb == "model" {
		args = []string{"--agent", "claude", "--account", "Work.1", "--check-account", "--json"}
	}
	if err := cmd.ParseFlags(args); err != nil {
		t.Fatalf("INVALID public flags: %v", err)
	}
	out, err := os.CreateTemp(t.TempDir(), "stdout")
	if err != nil {
		t.Fatal(err)
	}
	defer out.Close()
	stderr, err := os.CreateTemp(t.TempDir(), "stderr")
	if err != nil {
		t.Fatal(err)
	}
	defer stderr.Close()
	oldOut, oldErr := os.Stdout, os.Stderr
	os.Stdout, os.Stderr = out, stderr
	defer func() { os.Stdout, os.Stderr = oldOut, oldErr }()
	var code int
	if verb == "account" {
		code = cmdAccount(cmd, cmd.Flags().Args())
	} else {
		code = cmdModel(cmd, cmd.Flags().Args())
	}
	read := func(file *os.File) string {
		t.Helper()
		if _, err := file.Seek(0, io.SeekStart); err != nil {
			t.Fatal(err)
		}
		data, err := io.ReadAll(file)
		if err != nil {
			t.Fatal(err)
		}
		return string(data)
	}
	stdout, errout := read(out), read(stderr)
	data, err := os.ReadFile(witness)
	if err != nil || string(data) != "exact-free-status-and-home\n" {
		t.Fatalf("INVALID exact public delivery: %q %v", data, err)
	}
	if after := claudeCoreFixtureTree(t, home, witness); !reflect.DeepEqual(before, after) {
		t.Fatal("INVALID public fixture tree changed")
	}
	for _, canary := range []string{"duplicate-core-secret", "private@example.invalid", home} {
		if strings.Contains(stdout+errout, canary) {
			t.Fatal("INVALID native canary escaped public projection")
		}
	}
	return code, stdout, errout
}

func TestClaudeStatusDuplicatePublicHandlersNeverClaimHealthy(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX pinned free-status executable")
	}
	for _, verb := range []string{"account", "model"} {
		for _, tc := range []struct {
			name, raw string
			healthy   bool
		}{
			{"duplicate_false_true", `{"loggedIn":false,"loggedIn":true}`, false},
			{"duplicate_alias", `{"LOGGEDIN":false,"loggedIn":true}`, false},
			{"duplicate_escaped", `{"loggedIn":false,"\u006coggedIn":true}`, false},
			{"healthy", `{"loggedIn":true}`, true},
			{"signed_out", `{"loggedIn":false}`, false},
			{"null_unknown", `{"loggedIn":null}`, false},
			{"future_nested", `{"loggedIn":true,"future":{"loggedIn":false,"loggedIn":true}}`, true},
		} {
			t.Run(verb+"/"+tc.name, func(t *testing.T) {
				body := strings.TrimSuffix(tc.raw, "}") + `,"subscriptionType":"pro","accessToken":"duplicate-core-secret","email":"private@example.invalid"}`
				code, out, stderr := claudeCorePublicCall(t, verb, body)
				if tc.healthy {
					var report map[string]any
					if err := json.Unmarshal([]byte(out), &report); err != nil || code != 0 || stderr != "" || report["logged_in"] != true || report["account"] != "Work.1" || report["billing_kind"] != "subscription" {
						t.Fatalf("INVALID healthy public opposite: code=%d JSON=%v", code, err)
					}
				} else if code != 1 || out != "" || !strings.Contains(stderr, "sign-in could not be confirmed") {
					t.Errorf("non-unique/unknown status became public success: code=%d stdout_bytes=%d", code, len(out))
				}
			})
		}
	}
}
