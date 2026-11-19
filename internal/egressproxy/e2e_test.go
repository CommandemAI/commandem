package egressproxy_test

// End-to-end proof that the sandbox + proxy compose into by-construction egress
// isolation. Gated (needs network + macOS sandbox-exec + curl), so it is not in
// the hermetic suite: run with COMMANDEM_EGRESS_E2E=1 on macOS.
import (
	"os"
	"os/exec"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/egressproxy"
	"github.com/CommandemAI/commandem/internal/sandbox"
)

func TestEgressIsolationEndToEnd(t *testing.T) {
	if os.Getenv("COMMANDEM_EGRESS_E2E") != "1" {
		t.Skip("set COMMANDEM_EGRESS_E2E=1 (needs network + macOS sandbox-exec + curl)")
	}
	if !sandbox.Available() {
		t.Skip("sandbox-exec unavailable")
	}
	p, err := egressproxy.New([]string{"example.com", ".example.com"})
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	sbName, _, _ := sandbox.WrapLoopbackOnly("true", nil)
	prof := sandbox.LoopbackOnlyProfile

	run := func(extra ...string) (string, error) {
		args := append([]string{"-p", prof, "/usr/bin/curl", "-s", "-m", "8", "-o", "/dev/null", "-w", "%{http_code}"}, extra...)
		out, err := exec.Command(sbName, args...).CombinedOutput()
		return strings.TrimSpace(string(out)), err
	}

	// (1) allowed host THROUGH the proxy -> tunnel opens (any http code = reached).
	if code, _ := run("-x", "http://"+p.Addr(), "https://example.com/"); code == "000" || code == "" {
		t.Errorf("allowed host via proxy should connect, got code=%q", code)
	}
	// (2) denied host THROUGH the proxy -> proxy 403s the CONNECT -> curl fails.
	if code, _ := run("-x", "http://"+p.Addr(), "https://github.com/"); code != "000" {
		t.Errorf("denied host via proxy should be refused, got code=%q", code)
	}
	// (3) direct (bypass proxy) to ANY host -> sandbox blocks at the kernel.
	if code, _ := run("--noproxy", "*", "https://example.com/"); code != "000" {
		t.Errorf("direct egress should be sandbox-blocked, got code=%q", code)
	}
	if p.DeniedCount() < 1 {
		t.Errorf("proxy should have recorded the denied github.com CONNECT")
	}
}
