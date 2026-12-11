package agents

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/policy"
)

func traceSupport(t *testing.T, policyBody string) string {
	t.Helper()
	support := t.TempDir()
	t.Setenv("HOME", t.TempDir())
	t.Setenv("COMMANDEM_SUPPORT_DIR", support)
	t.Setenv("COMMANDEM_HOME", support)
	if policyBody != "" {
		if err := os.WriteFile(filepath.Join(support, "policy.toml"), []byte(policyBody), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return support
}

// distinctLabels reports a duplicate in a list of branch labels; the distinctness
// check below must be able to fail (it is run on a planted duplicate).
func distinctLabels(labels []string) error {
	seen := map[string]bool{}
	for _, l := range labels {
		if seen[l] {
			return fmt.Errorf("duplicate branch label %q", l)
		}
		seen[l] = true
	}
	return nil
}

func TestCodexCardBranchLabelsAreDistinctAndTheGuardDeclinesEach(t *testing.T) {
	traceSupport(t, "ask = [\"make release\"]\n")
	work := t.TempDir()
	eff := policy.EffectiveFor(work)
	full := ChatOpts{Mode: "bypassPermissions", Autonomy: AutonomyFull, WorkingDir: work}
	guarded := ChatOpts{Mode: "bypassPermissions", Autonomy: AutonomyGuarded, WorkingDir: work}
	ssh := filepath.Join(os.Getenv("HOME"), ".ssh", "authorized_keys")
	cases := []struct {
		name, want, cmd string
		opts            ChatOpts
		native, stale   bool
		child           string
		guardDeclines   bool // the guard itself declines this shape
	}{
		{"child ask", codexBranchChildAsk, "ls", full, false, false, "a rule", false},
		{"stale grant", codexBranchSavedGrantStale, "ls", full, false, true, "", false},
		{"native expansion, sandbox not lifted", codexBranchNativeExpansion, "ls", full, true, false, "", true},
		{"policy ask", codexBranchPolicyAsk, "make release now", full, false, false, "", true},
		{"policy ask plus widening, lift irrelevant", codexBranchPolicyAsk, "make release now", full, true, false, "", true},
		{"narrower tier", codexBranchNotFull, "python3 x.py", guarded, false, false, "", true},
		{"named stop", codexBranchNamedStop, "printf x > " + ssh, full, false, false, "", true},
		{"unlifted floor", codexBranchUnliftedFloor, "claude -p x", full, false, false, "", true},
	}
	var labels []string
	for _, c := range cases {
		got, _ := codexCardBranch(eff, c.opts, "Bash", c.cmd, c.native, c.stale, c.child, nil)
		if got != c.want {
			t.Errorf("%s: branch = %q, want %q", c.name, got, c.want)
		}
		if c.guardDeclines {
			actions, _ := policy.GrantCommand(work, work, c.cmd)
			if codexGuardedAllowsWithPolicy(eff, c.opts, "Bash", c.cmd, actions, c.native) {
				t.Errorf("%s: the guard allows this request, so a card for it needs another explanation", c.name)
			}
		}
		if !strings.Contains(c.name, "plus widening") {
			labels = append(labels, got)
		}
	}
	if err := distinctLabels(labels); err != nil {
		t.Error(err)
	}
	if distinctLabels(append(append([]string{}, labels...), labels[0])) == nil {
		t.Fatal("the distinctness check cannot fail on a planted duplicate")
	}
}

func TestCodexCardLabelOrderWithTheLiftOn(t *testing.T) {
	traceSupport(t, "ask = [\"make release\"]\n[claude_sandbox]\nmode = \"off\"\n")
	work := t.TempDir()
	eff := policy.EffectiveFor(work)
	full := ChatOpts{Mode: "bypassPermissions", Autonomy: AutonomyFull, WorkingDir: work}
	if _, lifted := codexSandboxLift(work, false); !lifted {
		t.Fatal("fixture: the sandbox lift is not on")
	}
	for _, c := range []struct{ name, cmd, want string }{
		{"ask beats widening", "make release now", codexBranchPolicyAsk},
		{"floor beats widening", "claude -p x", codexBranchUnliftedFloor},
	} {
		got, _ := codexCardBranch(eff, full, "Bash", c.cmd, true, false, "", nil)
		if got != c.want {
			t.Errorf("%s: branch = %q, want %q", c.name, got, c.want)
		}
		actions, _ := policy.GrantCommand(work, work, c.cmd)
		if codexGuardedAllowsWithPolicy(eff, full, "Bash", c.cmd, actions, true) {
			t.Errorf("%s: the guard allowed a widening that an ask or floor entry covers", c.name)
		}
	}
	// With the lift on and nothing else matching, the guard accepts a
	// widening: no card, so no label to explain.
	actions, _ := policy.GrantCommand(work, work, "ls")
	if !codexGuardedAllowsWithPolicy(eff, full, "Bash", "ls", actions, true) {
		t.Error("fixture: a plain widening under the lift should be accepted")
	}
}

func TestEngineCardDigestOmitsEmptyAndIsSalted(t *testing.T) {
	traceSupport(t, "")
	if sha, n := commandDigest(""); sha != "" || n != 0 {
		t.Errorf("empty command digest = %q,%d; want none", sha, n)
	}
	a, _ := commandDigest("ls -la")
	if len(a) != 16 {
		t.Fatalf("digest = %q", a)
	}
	if again, _ := commandDigest("ls -la"); again != a {
		t.Errorf("digest is not stable within an install: %q vs %q", a, again)
	}
	plain, _ := commandDigestUnsalted("ls -la")
	if a == plain {
		t.Errorf("digest equals the unsalted sha256 prefix, so a guess confirms it")
	}
	traceSupport(t, "") // a second install
	if b, _ := commandDigest("ls -la"); b == a {
		t.Errorf("two installs produced the same digest: %q", a)
	}
}

func TestEngineCardTraceEvictsOldestNotEverything(t *testing.T) {
	for i := 0; i < engineCardTraceCap+1; i++ {
		noteEngineCardTrace(fmt.Sprintf("evict-%d", i), engineCardTrace{Branch: "b"})
	}
	if _, ok := takeEngineCardTrace("evict-1"); !ok {
		t.Error("a recent trace was dropped; eviction must remove only the oldest")
	}
	if _, ok := takeEngineCardTrace("evict-0"); ok {
		t.Error("the oldest trace should have been evicted")
	}
	if _, ok := takeEngineCardTrace(fmt.Sprintf("evict-%d", engineCardTraceCap)); !ok {
		t.Error("the newest trace is missing")
	}
}
