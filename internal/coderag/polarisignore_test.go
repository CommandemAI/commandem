package coderag

import (
	"context"
	"testing"
)

// TestGatherRespectsPolaris_ignore confirms that files matching .commandemignore
// patterns are excluded from the coderag index while unignored files remain.
// Uses .toml and .json (both in codeExts) to exercise the commandemignore gate
// distinctly from the extension filter.
func TestGatherRespectsPolaris_ignore(t *testing.T) {
	dir := t.TempDir()
	gitInit(t, dir)

	write(t, dir, "main.go", "package main\nfunc main() {}\n")
	write(t, dir, "secrets.toml", "api_key = \"sk-abc123\"\ndb_password = \"hunter2\"\n")
	write(t, dir, "credentials.json", "{\"token\": \"secret\"}")
	write(t, dir, ".polarisignore", "# sensitive files\nsecrets.toml\ncredentials.json\n")
	gitAdd(t, dir)

	_, st, err := Search(context.Background(), "test", dir, "main function", 10, nil, false)
	if err != nil {
		t.Fatalf("Search: %v", err)
	}

	// Only main.go should be indexed; secrets.toml and credentials.json must be absent.
	if st.Files != 1 {
		t.Errorf("indexed %d file(s), want 1 (only main.go); .polarisignore must gate the other two", st.Files)
	}
}
