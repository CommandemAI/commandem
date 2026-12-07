package debrief

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/agents"
)

// Run 1796611557-203afc99cd1b (demo, 2026-12-06): Review read "Verified by
// check" from the operation verdict while Debrief read the same receipt as
// "Unverified (unknown)" with incomplete evidence. Both must read one source.
func TestDebriefReadsOperationVerdictLikeReview(t *testing.T) {
	b, err := os.ReadFile("testdata/op_verified_receipt.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	var rc agents.Receipt
	if err := json.Unmarshal(b, &rc); err != nil {
		t.Fatal(err)
	}
	if rc.Kind != "op" || rc.OperationVerdict == nil || !rc.OperationVerdict.Verified() {
		t.Fatalf("test premise: seeded receipt is not a verified op receipt: %+v", rc.OperationVerdict)
	}
	now := time.Now()
	v := ReceiptVerdict(rc, now)
	d := Build(Inputs{Now: now, Receipt: &rc})
	if v.TrustLabel != "Verified by check" {
		t.Fatalf("test premise: Review verdict = %+v", v)
	}
	if d.Gate.State != v.GateState || d.Gate.Source != v.GateSource {
		t.Errorf("Debrief gate %s/%s disagrees with Review verdict %s/%s", d.Gate.State, d.Gate.Source, v.GateState, v.GateSource)
	}
	if d.Gate.State != "passed" || d.Gate.Source != "outcome_gate" {
		t.Errorf("Debrief gate = %+v, want passed by outcome_gate", d.Gate)
	}
	if d.Evidence.State == "incomplete" {
		for _, m := range d.Evidence.Missing {
			if strings.Contains(m, "gate") || strings.Contains(m, "check") {
				t.Errorf("gate evidence is recorded by the operation verdict, yet missing lists %q", m)
			}
		}
	}
	t.Logf("evidence=%s missing=%q gate=%+v", d.Evidence.State, d.Evidence.Missing, d.Gate)
}
