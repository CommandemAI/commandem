package main

// Structural drift guards for the contract.* types added for the web
// client's P2 work (docs/design-web-client.md) that are MIRRORS rather
// than true relocations -- i.e. the source type lives in a package
// contract deliberately does not import (see each contract type's own doc
// comment for why). Reuses jsonFields, the exact reflection helper
// contract_chatevent_test.go already established for
// TestChatEventMirrorsAgentsType, so a rename/retype/remove on either side
// of any of these pairs fails here instead of silently drifting.
import (
	"reflect"
	"testing"

	"github.com/CommandemAI/commandem/internal/agents"
	"github.com/CommandemAI/commandem/internal/contract"
	"github.com/CommandemAI/commandem/internal/fleet"
	"github.com/CommandemAI/commandem/internal/missionstep"
	"github.com/CommandemAI/commandem/internal/roadmap"
)

// assertBidirectionalJSONParity is the two-way check TestChatEventMirrorsAgentsType
// already performs inline; factored out here so it can run once per pair
// without duplicating the loop body four times.
func assertBidirectionalJSONParity(t *testing.T, aName string, a reflect.Type, bName string, b reflect.Type) {
	t.Helper()
	aFields := jsonFields(a)
	bFields := jsonFields(b)
	for name, af := range aFields {
		bf, ok := bFields[name]
		if !ok {
			t.Errorf("%s field %s (json %q) has no %s counterpart", aName, af.goName, name, bName)
			continue
		}
		if af.tag != bf.tag {
			t.Errorf("json tag for %q: %s.%s has %q, %s.%s has %q", name, aName, af.goName, af.tag, bName, bf.goName, bf.tag)
		}
		if af.kind != bf.kind {
			t.Errorf("kind for %q: %s.%s is %s, %s.%s is %s", name, aName, af.goName, af.kind, bName, bf.goName, bf.kind)
		}
	}
	for name, bf := range bFields {
		if _, ok := aFields[name]; !ok {
			t.Errorf("%s field %s (json %q) has no %s counterpart -- it describes a shape %s doesn't have", bName, bf.goName, name, aName, aName)
		}
	}
}

func TestReadinessMirrorsFleetType(t *testing.T) {
	assertBidirectionalJSONParity(t,
		"fleet.Readiness", reflect.TypeOf(fleet.Readiness{}),
		"contract.Readiness", reflect.TypeOf(contract.Readiness{}))
}

func TestRoadmapTypesMirrorRoadmapPackage(t *testing.T) {
	t.Run("RoadmapProject/RollupRow", func(t *testing.T) {
		assertBidirectionalJSONParity(t,
			"roadmap.RollupRow", reflect.TypeOf(roadmap.RollupRow{}),
			"contract.RoadmapProject", reflect.TypeOf(contract.RoadmapProject{}))
	})
	t.Run("RoadmapMission/MissionCard", func(t *testing.T) {
		assertBidirectionalJSONParity(t,
			"roadmap.MissionCard", reflect.TypeOf(roadmap.MissionCard{}),
			"contract.RoadmapMission", reflect.TypeOf(contract.RoadmapMission{}))
	})
	t.Run("RoadmapTheaterProgress/TheaterRollupRow", func(t *testing.T) {
		assertBidirectionalJSONParity(t,
			"roadmap.TheaterRollupRow", reflect.TypeOf(roadmap.TheaterRollupRow{}),
			"contract.RoadmapTheaterProgress", reflect.TypeOf(contract.RoadmapTheaterProgress{}))
	})
}

// TestReceiptSummaryFieldsExistOnRealReceipt is ONE-DIRECTIONAL by design
// (see contract.ReceiptSummary's doc comment: it is a documented SUBSET of
// agents.Receipt, not a full mirror) -- every field this package claims
// must really exist, with the same JSON tag and kind, on the real
// agents.Receipt, so a rename there is still caught. The reverse direction
// is deliberately NOT asserted: agents.Receipt has many fields this
// summary intentionally omits.
func TestReceiptSummaryFieldsExistOnRealReceipt(t *testing.T) {
	summaryFields := jsonFields(reflect.TypeOf(contract.ReceiptSummary{}))
	receiptFields := jsonFields(reflect.TypeOf(agents.Receipt{}))
	for name, sf := range summaryFields {
		rf, ok := receiptFields[name]
		if !ok {
			t.Errorf("contract.ReceiptSummary field %s (json %q) has no agents.Receipt counterpart -- it describes a field agents.Receipt doesn't have", sf.goName, name)
			continue
		}
		if sf.tag != rf.tag {
			t.Errorf("json tag for %q: contract.ReceiptSummary.%s has %q, agents.Receipt.%s has %q", name, sf.goName, sf.tag, rf.goName, rf.tag)
		}
		if sf.kind != rf.kind {
			t.Errorf("kind for %q: contract.ReceiptSummary.%s is %s, agents.Receipt.%s is %s", name, sf.goName, sf.kind, rf.goName, rf.kind)
		}
	}
}

// TestMissionStepFieldsExistOnRealResult is ONE-DIRECTIONAL by design
// (see contract.MissionStep's doc comment: it is a documented SUBSET of
// missionstep.Result, deliberately omitting GateResult -- a hover/context-
// menu-only payload per the progressive-disclosure render doctrine, not
// one a mobile client renders always-visible). Every field this package
// claims must really exist, with the same JSON tag and kind, on the real
// missionstep.Result, so a rename there is still caught.
func TestMissionStepFieldsExistOnRealResult(t *testing.T) {
	wireFields := jsonFields(reflect.TypeOf(contract.MissionStep{}))
	realFields := jsonFields(reflect.TypeOf(missionstep.Result{}))
	for name, wf := range wireFields {
		rf, ok := realFields[name]
		if !ok {
			t.Errorf("contract.MissionStep field %s (json %q) has no missionstep.Result counterpart -- it describes a field missionstep.Result doesn't have", wf.goName, name)
			continue
		}
		if wf.tag != rf.tag {
			t.Errorf("json tag for %q: contract.MissionStep.%s has %q, missionstep.Result.%s has %q", name, wf.goName, wf.tag, rf.goName, rf.tag)
		}
		if wf.kind != rf.kind {
			t.Errorf("kind for %q: contract.MissionStep.%s is %s, missionstep.Result.%s is %s", name, wf.goName, wf.kind, rf.goName, rf.kind)
		}
	}
}
