package e2e

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// Commandem's own license claims must say Apache-2.0, never MIT. The script
// scans only self-claims; third-party notices keep their own licenses.
func TestSelfLicenseClaimsSayApache(t *testing.T) {
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	script := filepath.Join(root, "scripts", "check_self_license.sh")
	if _, err := os.Stat(script); err != nil {
		t.Fatal(err)
	}
	out, err := exec.Command("sh", script, root).CombinedOutput()
	if err != nil {
		t.Fatalf("self-license check failed: %v\n%s", err, out)
	}
}
