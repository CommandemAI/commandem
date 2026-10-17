package setupstate

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"
	"time"
)

func TestSetupStatusProcess(t *testing.T) {
	mode := os.Getenv("COMMANDEM_SETUP_HELPER_MODE")
	if mode == "" {
		return
	}
	if path := os.Getenv("COMMANDEM_SETUP_HELPER_STARTED"); path != "" {
		if err := os.WriteFile(path, []byte("delivered"), 0600); err != nil {
			os.Exit(97)
		}
	}
	switch mode {
	case "healthy":
		fmt.Print(`{"loggedIn":true,"authMethod":"oauth_token","subscriptionType":"max","email":"private@example.invalid","accessToken":"sk-ant-PRIVATE"}`)
	case "signedout":
		fmt.Print(`{"loggedIn":false}`)
		os.Exit(1)
	case "invalid":
		fmt.Print(`{"loggedIn":"true","email":"private@example.invalid"}`)
	case "overflow":
		fmt.Print(strings.Repeat("x", maxProbeOutput+1))
	case "stderr":
		fmt.Fprint(os.Stderr, "sk-ant-PRIVATE private@example.invalid")
		os.Exit(1)
	case "slow":
		for {
			time.Sleep(time.Hour)
		}
	}
	os.Exit(0)
}
func setupHelperCommand(mode, path string) func(context.Context, AgentProfile) *exec.Cmd {
	return func(ctx context.Context, p AgentProfile) *exec.Cmd {
		command := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestSetupStatusProcess$")
		command.Env = append(os.Environ(), "COMMANDEM_SETUP_HELPER_MODE="+mode, "COMMANDEM_SETUP_HELPER_STARTED="+path)
		return command
	}
}
func TestSetupProbeNativeResultsAndTimeout(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("COMMANDEM_HOME", filepath.Join(home, "support"))
	for _, tc := range []struct {
		mode, reason string
		known, value bool
	}{
		{"healthy", "", true, true}, {"signedout", "", true, false}, {"invalid", "probe_output_invalid", false, false},
		{"overflow", "probe_output_invalid", false, false}, {"stderr", "probe_failed", false, false}, {"slow", "probe_timeout", false, false},
	} {
		t.Run(tc.mode, func(t *testing.T) {
			marker := filepath.Join(t.TempDir(), "started")
			var child *exec.Cmd
			factory := setupHelperCommand(tc.mode, marker)
			runner := ProbeRunner{Command: func(ctx context.Context, p AgentProfile) *exec.Cmd { child = factory(ctx, p); return child }}
			got := runner.Probe(context.Background(), testSetupProfile("claude", "work"))
			if _, err := os.Stat(marker); err != nil {
				t.Fatal("instrument invalid: fake child never received treatment")
			}
			if child.ProcessState == nil {
				t.Fatal("child was not waited")
			}
			if (got.LoggedIn != nil) != tc.known {
				t.Fatalf("known=%v reason=%s", got.LoggedIn != nil, got.Reason)
			}
			if tc.known && *got.LoggedIn != tc.value {
				t.Fatal("sign-in assertion changed")
			}
			if !tc.known && got.Reason != tc.reason {
				t.Fatalf("reason=%s", got.Reason)
			}
			data, _ := json.Marshal(got)
			if strings.Contains(string(data), "sk-ant") || strings.Contains(string(data), "private@example.invalid") {
				t.Fatal("native output escaped")
			}
		})
	}
}
func TestSetupNativeCommandExactProfileAndReadOnly(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX fake status executable; helper-process and pure controls remain platform-independent")
	}
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("COMMANDEM_HOME", filepath.Join(home, "support"))
	t.Setenv("COMMANDEM_NO_STASH_GUARD", "")
	bin := filepath.Join(home, "fake-status")
	marker := filepath.Join(home, "delivered")
	script := `#!/bin/sh
printf '%s\n' "$@" "$CLAUDE_CONFIG_DIR" "$CODEX_HOME" > "$SETUP_DELIVERY"
case "$1" in auth) printf '{"loggedIn":true,"subscriptionType":"max"}' ;; login) printf 'Logged in using ChatGPT\n' ;; *) exit 89 ;; esac
`
	if err := os.WriteFile(bin, []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("COMMANDEM_CLAUDE_BIN", bin)
	t.Setenv("COMMANDEM_CODEX_BIN", bin)
	t.Setenv("SETUP_DELIVERY", marker)
	before := setupTreeDigest777(t, home, marker)
	for _, agent := range []string{"claude", "codex"} {
		p := testSetupProfile(agent, "work")
		p.Profile.Home = filepath.Join(home, agent, "work")
		got := (ProbeRunner{}).Probe(context.Background(), p)
		if got.LoggedIn == nil || !*got.LoggedIn {
			t.Fatalf("%s status failed: %s", agent, got.Reason)
		}
		delivery, err := os.ReadFile(marker)
		if err != nil {
			t.Fatal(err)
		}
		expected := "auth\nstatus\n--json\n"
		if agent == "codex" {
			expected = "login\nstatus\n"
		}
		if !strings.HasPrefix(string(delivery), expected) || !strings.Contains(string(delivery), p.Profile.Home) {
			t.Fatal("exact argv/profile environment not delivered")
		}
	}
	if after := setupTreeDigest777(t, home, marker); !reflect.DeepEqual(before, after) {
		t.Fatal("status changed input/support tree outside declared delivery marker")
	}
	if _, err := os.Stat(filepath.Join(home, "support")); !os.IsNotExist(err) {
		t.Fatal("read-only status wrote support state (including stashguard shims)")
	}
}
func TestSetupGeminiConfigOnlyNoProcess(t *testing.T) {
	home := t.TempDir()
	if err := os.MkdirAll(filepath.Join(home, ".gemini"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, ".gemini", "settings.json"), []byte(`{"selectedAuthType":"oauth-personal"}`), 0600); err != nil {
		t.Fatal(err)
	}
	p := testSetupProfile("gemini", "work")
	p.Profile.Home = home
	called := false
	runner := ProbeRunner{Command: func(context.Context, AgentProfile) *exec.Cmd { called = true; return nil }}
	got := runner.Probe(context.Background(), p)
	if called || got.LoggedIn != nil || got.Configured == nil || !*got.Configured || got.Reason != "profile_configured" {
		t.Fatal("configuration became authentication or launched Gemini")
	}
}

func setupTreeDigest777(t *testing.T, root, delivery string) map[string]string {
	t.Helper()
	result := map[string]string{}
	err := filepath.WalkDir(root, func(path string, entry os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if path == delivery {
			return nil
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		key, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		value := fmt.Sprintf("%o", info.Mode())
		if info.Mode().IsRegular() {
			data, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			value += fmt.Sprintf(":%x", sha256.Sum256(data))
		}
		if info.Mode()&os.ModeSymlink != 0 {
			target, err := os.Readlink(path)
			if err != nil {
				return err
			}
			value += ":" + target
		}
		result[key] = value
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return result
}
