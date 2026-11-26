package e2e

import (
	"encoding/json"
	"strings"
	"testing"
)

// TestOwnerStepsSyncDryRunOnFreshMachine: the audit-shaped --sync verb is a dry
// run by default and reports an empty, well-formed result with nothing to record.
func TestOwnerStepsSyncDryRunOnFreshMachine(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	out, stderr, code := c.run("owner-steps", "--sync", "--json")
	if code != 0 {
		t.Fatalf("exit %d: %s", code, stderr)
	}
	var got struct {
		Sync    []json.RawMessage `json:"sync"`
		Count   int               `json:"count"`
		Applied bool              `json:"applied"`
	}
	if err := json.Unmarshal([]byte(out), &got); err != nil {
		t.Fatalf("stdout not JSON: %v\n%s", err, out)
	}
	if got.Count != 0 || got.Applied || got.Sync == nil {
		t.Fatalf("fresh machine sync: %s", out)
	}
}

// TestOwnerStepsApplyNeedsSync: --apply alone is a usage error, with clean stdout.
func TestOwnerStepsApplyNeedsSync(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	out, stderr, code := c.run("owner-steps", "--apply")
	if code != 2 || out != "" || !strings.HasPrefix(stderr, "commandem: ") {
		t.Fatalf("want exit 2, empty stdout, commandem: error; got %d %q %q", code, out, stderr)
	}
}
