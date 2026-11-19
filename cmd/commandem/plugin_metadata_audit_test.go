package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"github.com/CommandemAI/commandem/internal/recipehub"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func TestAuditPluginInstallValidatesManifestAndScriptContract(t *testing.T) {
	for _, kind := range []string{"valid", "schema", "interpreter", "name", "version"} {
		t.Run(kind, func(t *testing.T) {
			t.Setenv("HOME", t.TempDir())
			roleFixture(t, "")
			script := "#!/bin/sh\nexit 0\n"
			sum := sha256.Sum256([]byte(script))
			m := recipehub.PluginManifest{Schema: 1, Name: "audit-fixture", Version: "1.0.0", Description: "owned fixture", Interpreter: "/bin/sh", Platforms: []string{"darwin"}}
			switch kind {
			case "schema":
				m.Schema = 999
			case "interpreter":
				m.Interpreter = "/bin/cat"
			case "name":
				m.Name = "other"
			case "version":
				m.Version = "2.0.0"
			}
			d := pluginDetail{Slug: "audit-fixture", Version: "1.0.0", Manifest: m, Script: script, SHA256: hex.EncodeToString(sum[:])}
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { _ = json.NewEncoder(w).Encode(d) }))
			defer server.Close()
			code, _, _ := roleVerb(t, "plugins", "install", "audit-fixture", "--registry", server.URL, "--yes")
			path := filepath.Join(pluginDir(), pluginPrefix+"audit-fixture")
			if kind == "valid" {
				if code != 0 {
					t.Fatalf("valid control refused: %d", code)
				}
				if _, err := os.Stat(path); err != nil {
					t.Fatal("valid control not materialized")
				}
				return
			}
			if code == 0 {
				t.Error("inconsistent or invalid install metadata accepted")
			}
			if _, err := os.Stat(path); !os.IsNotExist(err) {
				t.Error("invalid descriptor materialized an executable")
			}
		})
	}
}
