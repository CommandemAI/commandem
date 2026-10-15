package experiment

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// These controls deliberately use only the pre-lifecycle APIs and literal TOML.
// They can compile before Declaration grows lifecycle fields.
func TestLifecycleOnlyListExclusion(t *testing.T) {
	root := t.TempDir()
	manifest := lifecycleFilterManifest(t, root, `[[experiment]]
name = "scientific"
metric = "pass"
arms = ["a", "b"]
results = []
[[experiment]]
name = "documentary"
lifecycle_only = true
status = "done"
results_paths = ["not-a-statistical-input.md"]
`)
	got, err := List(manifest, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Suites) != 1 || got.Suites[0].Name != "scientific" {
		t.Fatalf("lifecycle-only declaration entered statistical List: suites=%d", len(got.Suites))
	}
}

func TestLifecycleOnlyFleetExclusion(t *testing.T) {
	root := t.TempDir()
	manifest := lifecycleFilterManifest(t, root, `[[experiment]]
name = "scientific"
metric = "pass"
arms = ["a", "b"]
results = []
[[experiment]]
name = "documentary"
lifecycle_only = true
status = "done"
`)
	got, err := CollectFleet([]ManifestRef{{Project: "fixture", Path: manifest}})
	if err != nil {
		t.Fatal(err)
	}
	if len(got.ManifestErrors) != 0 || len(got.Conflicts) != 0 {
		t.Fatalf("healthy fixture failed before suite selection: %+v", got)
	}
	if len(got.Suites) != 1 || got.Suites[0].Name != "scientific" {
		t.Fatalf("lifecycle-only declaration entered statistical fleet: suites=%d", len(got.Suites))
	}
}

func TestLifecycleOnlyListStillRejectsDuplicateNames(t *testing.T) {
	manifest := lifecycleFilterManifest(t, t.TempDir(), lifecycleDuplicateFixture)
	if _, err := List(manifest, nil); err == nil || !strings.Contains(err.Error(), "duplicate") {
		t.Fatalf("duplicate across declaration kinds was not rejected: %v", err)
	}
}

func TestLifecycleOnlyFleetStillRejectsDuplicateNames(t *testing.T) {
	manifest := lifecycleFilterManifest(t, t.TempDir(), lifecycleDuplicateFixture)
	if _, err := CollectFleet([]ManifestRef{{Project: "fixture", Path: manifest}}); err == nil || !strings.Contains(err.Error(), "duplicate") {
		t.Fatalf("duplicate across declaration kinds was not rejected: %v", err)
	}
}

const lifecycleDuplicateFixture = `[[experiment]]
name = "same"
metric = "pass"
arms = ["a", "b"]
results = []
[[experiment]]
name = "same"
lifecycle_only = true
status = "draft"
`

func lifecycleFilterManifest(t *testing.T, root, data string) string {
	t.Helper()
	manifest := filepath.Join(root, "commandem.toml")
	if err := os.WriteFile(manifest, []byte(data), 0o600); err != nil {
		t.Fatal(err)
	}
	return manifest
}
