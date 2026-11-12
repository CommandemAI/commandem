//go:build darwin || linux

package e2e

import (
	"os"
	"strings"
	"testing"
)

func TestPrivacyRecoveryInboxAfterAdd(t *testing.T) {
	c := newCLI(t)
	c.gitRepo("support-root-fixture") // Real add creates the ordinary support root.
	if err := os.Chmod(supportPath(c.home), 0o755); err != nil {
		t.Fatal(err)
	}
	out, stderr, code := c.run("inbox", "--no-prs")
	if code != 0 || strings.Contains(strings.ToLower(out+stderr), "unavailable") || !strings.Contains(out, "clear") {
		t.Fatalf("fresh add/inbox: exit=%d stdout=%q stderr=%q", code, out, stderr)
	}
}
