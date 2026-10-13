//go:build darwin

package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/launchd"
	"github.com/CommandemAI/commandem/internal/support"
)

// TestSlackInstall_PlistCarriesNoWebhookURL drives the real `slack --install`
// verb against a fake HOME and a fake launchctl, then reads the plist it
// wrote. Before the fix the plist's ProgramArguments held
// `--webhook-url <URL>` in a 0644 file; now it must hold only
// `--webhook-file <0600 path>`.
func TestSlackInstall_PlistCarriesNoWebhookURL(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("COMMANDEM_HOME", filepath.Join(home, "support"))
	t.Setenv("COMMANDEM_SLACK_WEBHOOK_URL", "")
	bin := t.TempDir()
	if err := os.WriteFile(filepath.Join(bin, "launchctl"), []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+":"+os.Getenv("PATH"))

	const url = "https://hooks.example/services/T000/B000/SECRETTOKEN"
	code, out := execVerb(t, "slack", "--install", "--webhook-url", url)
	if code != 0 {
		t.Fatalf("slack --install exit %d: %s", code, out)
	}
	if strings.Contains(out, "SECRETTOKEN") {
		t.Errorf("install output echoes the webhook URL: %s", out)
	}
	plistPath, err := launchd.SlackPlistPath()
	if err != nil {
		t.Fatal(err)
	}
	plist, err := os.ReadFile(plistPath)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(plist), "SECRETTOKEN") || strings.Contains(string(plist), "hooks.example") {
		t.Fatalf("plist contains the webhook URL:\n%s", plist)
	}
	secret := support.SlackWebhookSecretPath()
	if !strings.Contains(string(plist), "<string>--webhook-file</string>") ||
		!strings.Contains(string(plist), "<string>"+secret+"</string>") {
		t.Fatalf("plist does not pass --webhook-file %s:\n%s", secret, plist)
	}
	fi, err := os.Stat(secret)
	if err != nil {
		t.Fatal(err)
	}
	if fi.Mode().Perm() != 0o600 {
		t.Errorf("secret file mode = %v, want 0600", fi.Mode().Perm())
	}
}
