package safegit_test

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// TestNoRawGitOnRunTrees keeps new raw exec.Command("git", ...) out of the
// packages that touch agent-written trees. Every git call there goes through
// safegit (or worktree.pgit, which applies the same overrides). The allowlist
// names each exception and why it is safe.
func TestNoRawGitOnRunTrees(t *testing.T) {
	root := filepath.Join("..", "..")
	scope := []string{
		"internal/agents", "internal/worktree", "internal/workbench", "internal/operationintegrate",
		"internal/readonlyrun", "internal/chatchecks", "internal/gatecontract",
		"cmd/commandem/agentq.go", "cmd/commandem/autopilot.go", "cmd/commandem/runner.go",
		"cmd/commandem/orchestrate.go", "cmd/commandem/evaluator_runtime.go", "cmd/commandem/op_lanetip.go",
		"cmd/commandem/op_integrate.go", "cmd/commandem/op_dispatch.go", "cmd/commandem/verbs.go",
	}
	allow := map[string]string{
		"internal/worktree/worktree.go": "pgit IS the hardened runner (overrides + recorded pins); git() runs only in the owner's repo to create or remove a worktree, never inside an agent-written tree",
	}
	re := regexp.MustCompile(`exec\.Command(Context)?\([^)]*"git"`)
	var bad []string
	check := func(path string) {
		if !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return
		}
		rel, _ := filepath.Rel(root, path)
		rel = filepath.ToSlash(rel)
		if _, ok := allow[rel]; ok {
			return
		}
		b, err := os.ReadFile(path)
		if err != nil {
			return
		}
		for i, line := range strings.Split(string(b), "\n") {
			if re.MatchString(line) {
				bad = append(bad, rel+":"+itoa(i+1)+": "+strings.TrimSpace(line))
			}
		}
	}
	for _, s := range scope {
		p := filepath.Join(root, s)
		st, err := os.Stat(p)
		if err != nil {
			t.Fatalf("scope entry %s: %v", s, err)
		}
		if !st.IsDir() {
			check(p)
			continue
		}
		_ = filepath.Walk(p, func(path string, info os.FileInfo, err error) error {
			if err == nil && !info.IsDir() {
				check(path)
			}
			return nil
		})
	}
	if len(bad) > 0 {
		t.Fatalf("raw exec.Command(\"git\") on a run tree; use safegit.Command (or add an allowlist entry with a reason):\n%s", strings.Join(bad, "\n"))
	}
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var b []byte
	for n > 0 {
		b = append([]byte{byte('0' + n%10)}, b...)
		n /= 10
	}
	return string(b)
}
