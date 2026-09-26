package experiment

import (
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

func TestHashResultSourcesDoesNotRequireCommandemRowSchema(t *testing.T) {
	root := t.TempDir()
	raw := []byte("{\"native_validator\":true}\n{\"score\":0.75}\n")
	if err := os.WriteFile(filepath.Join(root, "native.jsonl"), raw, 0o600); err != nil {
		t.Fatal(err)
	}
	sources, err := HashResultSources(root, "Project", Declaration{Results: []string{"native.jsonl"}})
	if err != nil {
		t.Fatal(err)
	}
	if len(sources) != 1 || sources[0].Project != "Project" || sources[0].Rows != 2 || sources[0].SHA256 != fmt.Sprintf("%x", sha256.Sum256(raw)) {
		t.Fatalf("sources = %+v", sources)
	}
}
