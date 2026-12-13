package e2e

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Release blocker: the nightly's Swift step ran `make swift-test-full`, which
// the Makefile host guard refuses (exit 2), so every full suite recorded fail
// and last_green never moved. The step must run through the Tart VM batch.
// The fixture Makefile carries the same parse-time guard as the real one.
const guardedSwiftMakefile = `ifneq ($(COMMANDEM_IN_VM),1)
ifneq ($(COMMANDEM_ALLOW_HOST_SWIFT_BATCH),1)
ifneq ($(filter swift-test-full,$(MAKECMDGOALS)),)
$(error commandem: REFUSED on the host)
endif
endif
endif
test:
	@echo ok
swift-test-full:
	@touch host-swift-ran
swift-test-batch-vm:
	@touch vm-swift-ran
	@if [ "$$FAKE_VM_UNAVAILABLE" = 1 ]; then echo "commandem: VM gate refused"; exit 75; fi
`

func nightlyLog(t *testing.T, home string) string {
	logs, _ := filepath.Glob(filepath.Join(home, "logs", "*"))
	var all string
	for _, l := range logs {
		b, _ := os.ReadFile(l)
		all += string(b)
	}
	return all
}

func TestNightlySwiftStepRunsThroughVMBatchNotHostGuard(t *testing.T) {
	skipUnlessDarwin(t, "the nightly Swift step and Tart VM batch")
	home, work, support, _, env := nightlyFixture(t, guardedSwiftMakefile)
	out, code := runNightly(t, work, env)
	all := nightlyLog(t, home)
	if code != 0 || !strings.Contains(all, "nightly-swift: result=pass ") {
		t.Fatalf("the Swift step must pass via the VM batch (code %d):\n%s\n%s", code, out, all)
	}
	if !strings.Contains(all, "nightly-swift: running make swift-test-batch-vm") || strings.Contains(all, "swift-test-full") {
		t.Fatalf("the step must run the VM batch, never the host swift-test-full:\n%s", all)
	}
	if st, _ := os.ReadFile(filepath.Join(support, "nightly-swift.json")); !strings.Contains(string(st), `"last_green"`) {
		t.Fatalf("a real pass must record last_green:\n%s", st)
	}
}

func TestNightlySwiftStepUnavailableVMNeverPasses(t *testing.T) {
	skipUnlessDarwin(t, "the nightly Swift step and Tart VM batch")
	home, work, support, _, env := nightlyFixture(t, guardedSwiftMakefile)
	out, code := runNightly(t, work, append([]string{"FAKE_VM_UNAVAILABLE=1"}, env...))
	all := nightlyLog(t, home)
	if code == 0 || !strings.Contains(all, "nightly-swift: result=fail ") || strings.Contains(all, "nightly-swift: result=pass ") {
		t.Fatalf("an unavailable VM must fail the Swift step (code %d):\n%s\n%s", code, out, all)
	}
	if st, _ := os.ReadFile(filepath.Join(support, "nightly-swift.json")); strings.Contains(string(st), "last_green") {
		t.Fatalf("an unavailable VM must not record last_green:\n%s", st)
	}
}
