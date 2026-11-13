package registry

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeManifestWithSchema(t *testing.T, schemaLine string) (dir string, before []byte) {
	t.Helper()
	dir = t.TempDir()
	body := "name = \"demo\"\nworking_dir = \".\"\n" + schemaLine + "\n# user comment\n"
	if err := os.WriteFile(filepath.Join(dir, ManifestName), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	before, _ = os.ReadFile(filepath.Join(dir, ManifestName))
	return dir, before
}

func TestManifestSchemaAbsentMeansVersionOne(t *testing.T) {
	if got := ManifestSchemaVersion([]byte("name = \"x\"\n")); got != 1 {
		t.Fatalf("absent manifest_schema = %d, want 1", got)
	}
	if got := ManifestSchemaVersion([]byte("manifest_schema = 1\nname = \"x\"\n")); got != 1 {
		t.Fatalf("manifest_schema = 1 read as %d", got)
	}
}

// A manifest stamped by a newer commandem must never be rewritten by this
// binary: the health seed and every manifest writer would otherwise write a
// layout this binary does not understand back over it (red-team 2026-11-12,
// health.go starter-roadmap seed against a migrated repo).
func TestNewerManifestSchemaRefusesEveryWriterAndKeepsBytes(t *testing.T) {
	dir, before := writeManifestWithSchema(t, "manifest_schema = 99")

	if err := WriteMissions(dir, []Mission{{Title: "Define the roadmap", Status: "now"}}); err == nil ||
		!strings.Contains(err.Error(), "manifest_schema") {
		t.Fatalf("WriteMissions on a newer manifest: err = %v, want a manifest_schema refusal", err)
	}
	if err := UpdateManifestFields(dir, func(f *ManifestFields) error {
		f.CheckCommand = "true"
		return nil
	}); err == nil || !strings.Contains(err.Error(), "manifest_schema") {
		t.Fatalf("UpdateManifestFields on a newer manifest: err = %v, want a manifest_schema refusal", err)
	}
	after, _ := os.ReadFile(filepath.Join(dir, ManifestName))
	if string(after) != string(before) {
		t.Fatalf("refused writes changed the file:\n%s", after)
	}

	// Reads still work (reads tolerate a future version; only write-back is guarded).
	if _, err := LoadManifest(dir); err != nil {
		t.Fatalf("LoadManifest of a newer manifest must still read: %v", err)
	}
}

func TestCurrentAndAbsentManifestSchemaStillWrite(t *testing.T) {
	for _, line := range []string{"", "manifest_schema = 1"} {
		dir, _ := writeManifestWithSchema(t, line)
		if err := WriteMissions(dir, []Mission{{Title: "m", Status: "now"}}); err != nil {
			t.Fatalf("schema line %q: write refused: %v", line, err)
		}
		raw, _ := os.ReadFile(filepath.Join(dir, ManifestName))
		if !strings.Contains(string(raw), "# user comment") {
			t.Fatalf("comment lost: %s", raw)
		}
	}
}
