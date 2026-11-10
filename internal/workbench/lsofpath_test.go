package workbench

import (
	"os"
	"testing"
)

// A minimal PATH without /usr/sbin must still find macOS's lsof, or automatic
// prune refuses everywhere (seen in the push gate on 2026-11-10).
func TestLsofPathFallsBackWhenPATHOmitsSbin(t *testing.T) {
	if _, err := os.Stat("/usr/sbin/lsof"); err != nil {
		t.Skip("no /usr/sbin/lsof on this platform")
	}
	t.Setenv("PATH", t.TempDir())
	p, err := lsofPath()
	if err != nil || p != "/usr/sbin/lsof" {
		t.Fatalf("lsofPath() = %q, %v; want /usr/sbin/lsof", p, err)
	}
}
