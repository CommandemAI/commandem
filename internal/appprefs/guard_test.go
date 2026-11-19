package appprefs

import "testing"

// Under `go test` the real menubar domain must be refused: CFPreferences
// ignores HOME, so a private HOME does not protect the owner's preferences.
func TestRealDomainRefusedUnderTest(t *testing.T) {
	t.Setenv("COMMANDEM_APPPREFS_DOMAIN", "")
	t.Setenv("COMMANDEM_APPPREFS_ALLOW_REAL", "")
	if _, ok := domain(); ok {
		t.Fatal("the real defaults domain must be refused under test")
	}
	if writeDefault("commandem.homeHidden", "x") {
		t.Fatal("writeDefault reached the real domain")
	}
	if _, ok := readDefault("commandem.pinnedProjects"); ok {
		t.Fatal("readDefault reached the real domain")
	}
	if got := RenameProject("a", "b"); got != nil {
		t.Fatalf("RenameProject touched the real domain: %v", got)
	}
}

func TestOverrideDomainAllowed(t *testing.T) {
	t.Setenv("COMMANDEM_APPPREFS_DOMAIN", "com.scarcrux.commandem.test-throwaway")
	if d, ok := domain(); !ok || d != "com.scarcrux.commandem.test-throwaway" {
		t.Fatalf("override domain should be allowed, got %q %v", d, ok)
	}
}
