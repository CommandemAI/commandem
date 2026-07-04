package polarisignore

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLoad(t *testing.T) {
	t.Run("absent file returns nil", func(t *testing.T) {
		dir := t.TempDir()
		patterns, err := Load(dir)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if len(patterns) != 0 {
			t.Fatalf("want nil patterns, got %v", patterns)
		}
	})

	t.Run("blank lines and comments ignored", func(t *testing.T) {
		dir := t.TempDir()
		content := "# this is a comment\n\n.env\n# another comment\n*.pem\n"
		if err := os.WriteFile(filepath.Join(dir, ".polarisignore"), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
		patterns, err := Load(dir)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if len(patterns) != 2 || patterns[0] != ".env" || patterns[1] != "*.pem" {
			t.Fatalf("want [.env *.pem], got %v", patterns)
		}
	})
}

func TestMatchRel(t *testing.T) {
	tests := []struct {
		name     string
		patterns []string
		rel      string
		want     bool
	}{
		// basename patterns (no slash) match anywhere in the tree
		{"basename matches at root", []string{".env"}, ".env", true},
		{"basename matches nested", []string{".env"}, "config/.env", true},
		{"basename wildcard matches nested", []string{"*.pem"}, "certs/server.pem", true},
		{"basename no match", []string{".env"}, "config/settings.go", false},

		// root-anchored patterns (contain slash)
		{"anchored matches at exact path", []string{"secrets/key.pem"}, "secrets/key.pem", true},
		{"anchored does not match elsewhere", []string{"secrets/key.pem"}, "other/secrets/key.pem", false},
		{"anchored wildcard", []string{"config/*.toml"}, "config/secrets.toml", true},
		{"anchored wildcard no match in subdir", []string{"config/*.toml"}, "sub/config/secrets.toml", false},

		// nil / empty patterns never match
		{"nil patterns", nil, ".env", false},
		{"empty patterns", []string{}, "anything", false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := MatchRel(tc.patterns, tc.rel); got != tc.want {
				t.Errorf("MatchRel(%v, %q) = %v, want %v", tc.patterns, tc.rel, got, tc.want)
			}
		})
	}
}

func TestMatchAny(t *testing.T) {
	tests := []struct {
		name     string
		patterns []string
		text     string
		want     bool
	}{
		{"basename present in text", []string{".env"}, "the agent read .env and found keys", true},
		{"pattern basename present", []string{"config/secrets.toml"}, "reading secrets.toml now", true},
		{"no match", []string{".env", "*.pem"}, "refactored the auth middleware", false},
		{"nil patterns", nil, ".env credentials leaked", false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := MatchAny(tc.patterns, tc.text); got != tc.want {
				t.Errorf("MatchAny(%v, %q) = %v, want %v", tc.patterns, tc.text, got, tc.want)
			}
		})
	}
}
