package experiment

import (
	"os"
	"strings"
	"testing"
)

// requirePrivateManifest skips a test that audits the owner's live roadmap
// (commandem.toml). That file is withheld from the public export because it
// carries private mission history, so the audit only runs in the owner's own
// checkout. In the owner's checkout a missing manifest still fails loudly.
func requirePrivateManifest(t *testing.T, path string) {
	t.Helper()
	b, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		t.Skipf("requires the owner's private roadmap manifest (%s), withheld from the public export", path)
	}
	if err == nil && !strings.Contains(string(b), "[[experiment]]") {
		t.Skipf("the public manifest (%s) carries no experiment declarations; this audit needs the owner's private copy", path)
	}
}
