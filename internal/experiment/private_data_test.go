package experiment

import (
	"os"
	"testing"
)

// requirePrivateManifest skips a test that audits the owner's live roadmap
// (commandem.toml). That file is withheld from the public export because it
// carries private mission history, so the audit only runs in the owner's own
// checkout. In the owner's checkout a missing manifest still fails loudly.
func requirePrivateManifest(t *testing.T, path string) {
	t.Helper()
	if _, err := os.Stat(path); os.IsNotExist(err) {
		t.Skipf("requires the owner's private roadmap manifest (%s), withheld from the public export", path)
	}
}
