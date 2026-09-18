package codexaccount

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestNamedAccountsIsolateHomesWithoutCredentialsInRegistry(t *testing.T) {
	root := t.TempDir()
	t.Setenv("COMMANDEM_HOME", root)
	t.Setenv("CODEX_HOME", filepath.Join(root, "inherited"))

	p, err := Add("second-5x")
	if err != nil {
		t.Fatal(err)
	}
	if p.Home == filepath.Join(root, "inherited") || !p.Managed {
		t.Fatalf("managed profile not isolated: %+v", p)
	}
	config, err := os.ReadFile(filepath.Join(p.Home, "config.toml"))
	if err != nil || !strings.Contains(string(config), `cli_auth_credentials_store = "file"`) {
		t.Fatalf("managed file credential boundary missing: %v %q", err, config)
	}
	profiles, err := List()
	if err != nil || len(profiles) != 2 || profiles[0].Name != DefaultName || profiles[1].Name != "second-5x" {
		t.Fatalf("profiles=%+v err=%v", profiles, err)
	}
	raw, err := os.ReadFile(filepath.Join(root, "codex_accounts.json"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), "token") || strings.Contains(string(raw), "auth.json") {
		t.Fatalf("registry crossed credential boundary: %s", raw)
	}
	if info, _ := os.Stat(filepath.Join(root, "codex_accounts.json")); info.Mode().Perm() != 0600 {
		t.Fatalf("registry mode=%o", info.Mode().Perm())
	}

	if err := Remove("second-5x"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(p.Home); err != nil {
		t.Fatalf("remove deleted credential home: %v", err)
	}
}

func TestAccountNamesFailClosed(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	for _, name := range []string{"default", "DEFAULT", "../escape", "two words", ""} {
		if _, err := Add(name); err == nil {
			t.Fatalf("Add(%q) should fail", name)
		}
	}
	if _, err := Resolve("missing"); err == nil {
		t.Fatal("missing account should fail")
	}
}

func TestAccountNamesAreCaseInsensitive(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	if _, err := Add("Work"); err != nil {
		t.Fatal(err)
	}
	if _, err := Add("work"); err == nil {
		t.Fatal("case-only duplicate should fail")
	}
	p, err := Resolve("WORK")
	if err != nil || p.Name != "Work" {
		t.Fatalf("case-insensitive resolve=%+v err=%v", p, err)
	}
	if err := Remove("wOrK"); err != nil {
		t.Fatal(err)
	}
}
