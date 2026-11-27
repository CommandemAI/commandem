package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/credentialroute"
	"github.com/CommandemAI/commandem/internal/provider"
	"github.com/CommandemAI/commandem/internal/registry"
)

func TestFleetJSONReportsGeminiKeyPresence(t *testing.T) {
	const canary = "gemini-fixture-never-emit"
	keys := []string{"GEMINI_API_KEY", "GOOGLE_AI_STUDIO_API_KEY", "GEMINI_ENTERPRISE_AGENT_PLATFORM_API_KEY"}
	for _, supplied := range append([]string{""}, keys...) {
		name := supplied
		if name == "" {
			name = "absent"
		}
		t.Run(name, func(t *testing.T) {
			fleetCachedTestEnv(t)
			for _, key := range keys {
				t.Setenv(key, "")
			}
			if supplied != "" {
				t.Setenv(supplied, canary)
			}
			code, out := execVerb(t, "usage", "--fleet", "--cached", "--json")
			if code != 0 || strings.Contains(out, canary) {
				t.Fatalf("unsafe or unsuccessful usage response (exit %d)", code)
			}
			var report struct {
				GeminiKeyConfigured *bool `json:"gemini_key_configured"`
			}
			if err := json.Unmarshal([]byte(out), &report); err != nil {
				t.Fatal(err)
			}
			if report.GeminiKeyConfigured == nil || *report.GeminiKeyConfigured != (supplied != "") {
				t.Fatalf("expected explicit gemini_key_configured=%t", supplied != "")
			}
		})
	}
}

func TestFleetJSONReportsGeminiRouteConfiguration(t *testing.T) {
	for _, test := range []struct {
		name, target, agent string
		expired             bool
		want                bool
	}{
		{"active grant", "GEMINI_API_KEY", "gemini", false, true},
		{"wrong destination", "UNRELATED_API_KEY", "gemini", false, false},
		{"wrong agent", "GEMINI_API_KEY", "claude", false, false},
		{"expired grant", "GEMINI_API_KEY", "gemini", true, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			fleetCachedTestEnv(t)
			for _, key := range []string{"GEMINI_API_KEY", "GOOGLE_AI_STUDIO_API_KEY", "GEMINI_ENTERPRISE_AGENT_PLATFORM_API_KEY"} {
				t.Setenv(key, "")
			}
			const ref = "op://fixture-vault/fixture-item/password"
			root := t.TempDir()
			routes := credentialroute.Default()
			if err := routes.Add("custom-route", ref); err != nil {
				t.Fatal(err)
			}
			grant := credentialroute.GrantSpec{Project: "Fixture", Root: root, Agents: []string{test.agent}}
			if test.expired {
				routes.Now = func() time.Time { return time.Now().Add(-2 * time.Hour) }
				grant.ExpiresAt = time.Now().Add(-time.Hour)
			}
			if err := routes.GrantWith("custom-route", grant, true); err != nil {
				t.Fatal(err)
			}
			if err := os.MkdirAll(registry.Dir(), 0700); err != nil {
				t.Fatal(err)
			}
			config := fmt.Sprintf("name = %q\nworking_dir = %q\n[credentials]\nenv = [%q]\n", "Fixture", root, test.target+"=custom-route")
			if err := os.WriteFile(filepath.Join(registry.Dir(), "fixture.toml"), []byte(config), 0600); err != nil {
				t.Fatal(err)
			}
			code, out := execVerb(t, "usage", "--fleet", "--cached", "--json")
			if code != 0 || strings.Contains(out, ref) || strings.Contains(out, "custom-route") {
				t.Fatalf("unsafe or unsuccessful route response (exit %d)", code)
			}
			var report struct {
				GeminiKeyConfigured *bool `json:"gemini_key_configured"`
			}
			if err := json.Unmarshal([]byte(out), &report); err != nil {
				t.Fatal(err)
			}
			if report.GeminiKeyConfigured == nil || *report.GeminiKeyConfigured != test.want {
				t.Fatalf("expected gemini_key_configured=%t", test.want)
			}
			if _, err := os.Stat(filepath.Join(routes.Root, "access")); !os.IsNotExist(err) {
				t.Fatalf("configuration polling used the credential-read path: %v", err)
			}
		})
	}
}

func TestFleetJSONChecksGeminiKeychainMetadataOnly(t *testing.T) {
	fleetCachedTestEnv(t)
	for _, key := range geminiKeyEnv {
		t.Setenv(key, "")
	}
	const item = "gemini-fixture-item"
	if err := provider.Save(provider.Profile{
		Name: "fixture", Family: "gemini", BaseURL: "https://example.invalid",
		CredentialRef: "keychain:" + item,
	}); err != nil {
		t.Fatal(err)
	}
	original := geminiKeychainItemPresent
	t.Cleanup(func() { geminiKeychainItemPresent = original })
	for _, present := range []bool{false, true} {
		probes := 0
		geminiKeychainItemPresent = func(_ context.Context, query string) bool {
			probes++
			if query != item {
				t.Fatalf("looked up unexpected account metadata")
			}
			return present
		}
		code, out := execVerb(t, "usage", "--fleet", "--cached", "--json")
		if code != 0 || strings.Contains(out, item) || probes != 1 {
			t.Fatalf("unexpected response or metadata lookup count: exit %d, %d probes", code, probes)
		}
		var report struct {
			GeminiKeyConfigured *bool `json:"gemini_key_configured"`
		}
		if err := json.Unmarshal([]byte(out), &report); err != nil {
			t.Fatal(err)
		}
		if report.GeminiKeyConfigured == nil || *report.GeminiKeyConfigured != present {
			t.Fatalf("expected gemini_key_configured=%t", present)
		}
	}
}
