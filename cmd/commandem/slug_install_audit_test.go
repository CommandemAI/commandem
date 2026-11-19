package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func TestAuditSkillRegistrySlugCannotEscapeOrRename(t *testing.T) {
	for _, slug := range []string{"../../victim", "other-skill", ""} {
		t.Run(slug, func(t *testing.T) {
			home := t.TempDir()
			t.Setenv("HOME", home)
			scratch := filepath.Join(t.TempDir(), "nested", "tmp")
			os.MkdirAll(scratch, 0700)
			t.Setenv("TMPDIR", scratch)
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				json.NewEncoder(w).Encode(map[string]string{"slug": slug, "skill_md": "# fixture"})
			}))
			defer server.Close()
			t.Setenv("COMMANDEM_RECIPE_REGISTRY", server.URL)
			victim := filepath.Join(home, "victim")
			os.MkdirAll(victim, 0700)
			sentinel := filepath.Join(victim, "keep")
			os.WriteFile(sentinel, []byte("owner data"), 0600)
			dir, name, cleanup, err := resolveSkillSource("requested-fixture")
			defer cleanup()
			if err == nil {
				t.Errorf("untrusted slug %q accepted as %q", slug, name)
				installSkillUserLevel(dir, name, skillInstallOpts{})
			}
			if b, err := os.ReadFile(sentinel); err != nil || string(b) != "owner data" {
				t.Fatalf("owner data deleted by slug: %q %v", b, err)
			}
		})
	}
}
