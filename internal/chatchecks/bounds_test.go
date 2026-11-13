package chatchecks

import (
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/gatecontract"
)

func gateWithTimeouts(secs ...int) gatecontract.GateContract {
	var checks []gatecontract.GateCheck
	for i, s := range secs {
		checks = append(checks, gatecontract.GateCheck{ID: string(rune('a' + i)), TimeoutSeconds: s})
	}
	return gatecontract.GateContract{Claims: []gatecontract.CompletionClaim{{ID: "c", Checks: checks}}}
}

// V3: the arm bound is 10 minutes by default (main had no overall bound) and
// grows with the contract's own per-check timeouts.
func TestArmBoundsDefaultAndHonourContractTimeouts(t *testing.T) {
	if got := armBounds(gateWithTimeouts(20)).ArmTimeout; got != 10*time.Minute {
		t.Fatalf("default arm bound = %s, want 10m", got)
	}
	if got := armBounds(gateWithTimeouts()).ArmTimeout; got != 10*time.Minute {
		t.Fatalf("no checks: %s", got)
	}
	b := armBounds(gateWithTimeouts(600, 600, 300))
	if b.ArmTimeout != 25*time.Minute+time.Minute {
		t.Fatalf("contract timeouts not honoured: %s", b.ArmTimeout)
	}
	if b.Wall < 2*b.ArmTimeout {
		t.Fatalf("wall %s cannot hold two arms of %s", b.Wall, b.ArmTimeout)
	}
}
