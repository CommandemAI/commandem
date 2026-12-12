package decisions

import (
	"os/exec"
	"strings"
	"testing"
)

const decisionsPkg = "github.com/CommandemAI/commandem/internal/decisions"

// TestPolicyPackagesDoNotImportDecisions is the hard boundary of
// the decision learning design note (internal): attention and safety policy are
// deterministic Go that no learned decision data feeds. Neither internal/rules
// nor internal/policy may import internal/decisions, directly or through any
// dependency.
func TestPolicyPackagesDoNotImportDecisions(t *testing.T) {
	for _, pkg := range []string{"internal/rules", "internal/policy"} {
		cmd := exec.Command("go", "list", "-deps", "-f", "{{.ImportPath}}", "github.com/CommandemAI/commandem/"+pkg)
		cmd.Dir = "../.."
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("go list %s: %v\n%s", pkg, err, out)
		}
		for _, dep := range strings.Fields(string(out)) {
			if dep == decisionsPkg {
				t.Errorf("%s depends on internal/decisions; policy must never read decision data", pkg)
			}
		}
	}
}
