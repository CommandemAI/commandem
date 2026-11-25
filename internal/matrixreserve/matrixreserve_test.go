package matrixreserve

import (
	"os"
	"path/filepath"
	"testing"
)

func TestNameComesFromEnvironmentThenSupportFile(t *testing.T) {
	home := t.TempDir()
	t.Setenv("COMMANDEM_HOME", home)
	t.Setenv("COMMANDEM_SUPPORT_DIR", home)
	t.Setenv(EnvVar, "")
	if got := Name(); got != "" {
		t.Fatalf("unconfigured name = %q, want empty", got)
	}
	if err := os.WriteFile(filepath.Join(home, FileName), []byte("  Keystone \nignored\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := Name(); got != "Keystone" {
		t.Fatalf("file name = %q, want Keystone", got)
	}
	t.Setenv(EnvVar, "Lantern")
	if got := Name(); got != "Lantern" {
		t.Fatalf("environment must win, got %q", got)
	}
	t.Setenv(EnvVar, "bad\x01name")
	if got := Name(); got != "Keystone" {
		t.Fatalf("an invalid environment value must fall through, got %q", got)
	}
}

func TestMatchComparesTheFinalComponentCaseInsensitively(t *testing.T) {
	for project, want := range map[string]bool{
		"Keystone": true, "kEyStOnE": true, "/fixture/Keystone/": true, `C:\fixture\keystone\`: true,
		"/Keystone/fixture": false, "Keystone-next": false, "": false,
	} {
		if got := Match("Keystone", project); got != want {
			t.Errorf("Match(Keystone, %q) = %v, want %v", project, got, want)
		}
	}
	if Match("", "Keystone") || Match("", "") {
		t.Error("an empty reserved name must match nothing")
	}
}
