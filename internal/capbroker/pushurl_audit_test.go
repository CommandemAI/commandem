package capbroker

import (
	"os/exec"
	"strings"
	"testing"
)

func TestAuditEffectsDiscloseActualPushDestination(t *testing.T) {
	dir := t.TempDir()
	for _, args := range [][]string{{"init", "--quiet", dir}, {"-C", dir, "remote", "add", "origin", "https://fetch.invalid/repo"}, {"-C", dir, "remote", "set-url", "--add", "--push", "origin", "https://push.invalid/repo"}, {"-C", dir, "remote", "set-url", "--add", "--push", "origin", "https://second.invalid/repo"}} {
		cmd := exec.Command("git", args...)
		cmd.Env = hardenedEnv()
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("read-only/local fixture setup: %v %s", err, out)
		}
	}
	// Git resolves URLs without connecting or invoking push.
	cmd := exec.Command("git", "-C", dir, "remote", "get-url", "--push", "--all", "origin")
	cmd.Env = hardenedEnv()
	out, err := cmd.Output()
	if err != nil {
		t.Fatal(err)
	}
	actual := strings.TrimSpace(string(out))
	if actual != "https://push.invalid/repo\nhttps://second.invalid/repo" {
		t.Fatal("pushurl fixture was not delivered")
	}
	effects := strings.Join(ResolveEffects(dir, "git push origin main"), "\n")
	for _, destination := range strings.Split(actual, "\n") {
		if !strings.Contains(effects, destination) {
			t.Error("approval effects omit a Git push destination")
		}
	}
}
