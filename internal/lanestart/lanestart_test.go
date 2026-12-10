package lanestart

import "testing"

func req(k ...Kind) []Request {
	var r []Request
	for _, x := range k {
		r = append(r, Request{Kind: x})
	}
	return r
}

func TestDecide(t *testing.T) {
	auto := []Kind{AdmiralBootstrap, PlannedRecovery, CrashRecovery, NamedNoteColdStart, PaneMount}
	_ = auto
	cases := []struct {
		name   string
		in     Input
		action Action
		reason string
		cont   bool
		card   bool
	}{
		// never_started
		{"never owner", Input{State: NeverStarted, Requests: req(OwnerAction)}, ActionStart, ReasonOwnerAction, false, false},
		{"never mount", Input{State: NeverStarted, Requests: req(PaneMount)}, ActionStart, ReasonPaneMount, false, false},
		{"never bootstrap", Input{State: NeverStarted, Requests: req(AdmiralBootstrap)}, ActionStart, ReasonAdmiralBootstrap, false, false},
		{"never planned", Input{State: NeverStarted, Requests: req(PlannedRecovery)}, ActionSkip, ReasonNeverStartedNoAuto, false, false},
		{"never crash", Input{State: NeverStarted, Requests: req(CrashRecovery)}, ActionSkip, ReasonNeverStartedNoAuto, false, false},
		{"never note", Input{State: NeverStarted, Requests: req(NamedNoteColdStart)}, ActionSkip, ReasonNeverStartedNoAuto, false, false},
		// idle
		{"idle owner", Input{State: Idle, Requests: req(OwnerAction)}, ActionStart, ReasonOwnerAction, false, false},
		{"idle crash in window", Input{State: Idle, Requests: req(CrashRecovery)}, ActionStart, ReasonCrashRecovery, false, false},
		{"idle planned in window", Input{State: Idle, Requests: req(PlannedRecovery)}, ActionStart, ReasonPlannedRecovery, false, false},
		{"idle note in window", Input{State: Idle, Requests: req(NamedNoteColdStart)}, ActionStart, ReasonNamedNote, false, false},
		{"idle mount outside window", Input{State: Idle, IdleOutsideWindow: true, Requests: req(PaneMount)}, ActionStart, ReasonPaneMount, false, false},
		{"idle crash outside window", Input{State: Idle, IdleOutsideWindow: true, Requests: req(CrashRecovery)}, ActionSkip, ReasonIdleLazy, false, false},
		{"idle owner outside window", Input{State: Idle, IdleOutsideWindow: true, Requests: req(OwnerAction)}, ActionStart, ReasonOwnerAction, false, false},
		// mid_turn
		{"mid crash", Input{State: MidTurn, Requests: req(CrashRecovery)}, ActionStart, ReasonCrashRecovery, true, false},
		{"mid planned", Input{State: MidTurn, Requests: req(PlannedRecovery)}, ActionStart, ReasonPlannedRecovery, true, false},
		{"mid already continued", Input{State: MidTurn, ContinuedThisEpisode: true, Requests: req(CrashRecovery)}, ActionStart, ReasonCrashRecovery, false, false},
		{"mid mount", Input{State: MidTurn, Requests: req(PaneMount)}, ActionStart, ReasonPaneMount, true, false},
		{"mid owner", Input{State: MidTurn, Requests: req(OwnerAction)}, ActionStart, ReasonOwnerAction, true, false},
		// awaiting_decision
		{"await crash", Input{State: AwaitingDecision, Requests: req(CrashRecovery)}, ActionStart, ReasonCrashRecovery, false, true},
		{"await mount", Input{State: AwaitingDecision, Requests: req(PaneMount)}, ActionStart, ReasonPaneMount, false, true},
		{"await owner", Input{State: AwaitingDecision, Requests: req(OwnerAction)}, ActionStart, ReasonOwnerAction, false, true},
		// quota_held
		{"quota crash", Input{State: QuotaHeld, Requests: req(CrashRecovery)}, ActionWait, ReasonQuotaTimer, false, false},
		{"quota mount", Input{State: QuotaHeld, Requests: req(PaneMount)}, ActionWait, ReasonQuotaTimer, false, false},
		{"quota note", Input{State: QuotaHeld, Requests: req(NamedNoteColdStart)}, ActionWait, ReasonQuotaTimer, false, false},
		{"quota owner", Input{State: QuotaHeld, Requests: req(OwnerAction)}, ActionStart, ReasonOwnerAction, false, false},
		// stopped, private
		{"stopped crash", Input{State: Stopped, Requests: req(CrashRecovery)}, ActionSkip, ReasonStateNever, false, false},
		{"stopped mount", Input{State: Stopped, Requests: req(PaneMount)}, ActionSkip, ReasonStateNever, false, false},
		{"stopped bootstrap", Input{State: Stopped, Requests: req(AdmiralBootstrap)}, ActionSkip, ReasonStateNever, false, false},
		{"stopped owner reopen", Input{State: Stopped, Requests: req(OwnerAction)}, ActionStart, ReasonOwnerAction, false, false},
		{"private crash", Input{State: Private, Requests: req(CrashRecovery)}, ActionSkip, ReasonStateNever, false, false},
		{"private note", Input{State: Private, Requests: req(NamedNoteColdStart)}, ActionSkip, ReasonStateNever, false, false},
		{"private owner", Input{State: Private, Requests: req(OwnerAction)}, ActionStart, ReasonOwnerAction, false, false},
		// precedence among several requests
		{"owner beats mount", Input{State: Idle, Requests: req(PaneMount, OwnerAction)}, ActionStart, ReasonOwnerAction, false, false},
		{"crash beats note", Input{State: Idle, Requests: req(NamedNoteColdStart, CrashRecovery)}, ActionStart, ReasonCrashRecovery, false, false},
		{"planned beats crash", Input{State: MidTurn, Requests: req(CrashRecovery, PlannedRecovery)}, ActionStart, ReasonPlannedRecovery, true, false},
		{"no requests", Input{State: Idle}, ActionSkip, ReasonNoRequest, false, false},
		{"unknown state", Input{State: "bogus", Requests: req(OwnerAction)}, ActionSkip, ReasonUnknownState, false, false},
		// in flight: merge, promote, wait
		{"merge equal", Input{State: MidTurn, InFlight: true, InFlightKind: CrashRecovery, Requests: req(CrashRecovery)}, ActionMerge, ReasonMergeIntoPending, true, false},
		{"merge lower", Input{State: Idle, InFlight: true, InFlightKind: PlannedRecovery, Requests: req(NamedNoteColdStart)}, ActionMerge, ReasonMergeIntoPending, false, false},
		{"promote higher", Input{State: Idle, InFlight: true, InFlightKind: CrashRecovery, Requests: req(OwnerAction)}, ActionPromote, ReasonPromotePending, false, false},
		{"promote planned over note", Input{State: Idle, InFlight: true, InFlightKind: NamedNoteColdStart, Requests: req(PlannedRecovery)}, ActionPromote, ReasonPromotePending, false, false},
		{"mount waits on in flight", Input{State: Idle, InFlight: true, InFlightKind: CrashRecovery, Requests: req(PaneMount)}, ActionWait, ReasonLaunchDecisionPending, false, false},
		{"skip still skips in flight", Input{State: Stopped, InFlight: true, InFlightKind: OwnerAction, Requests: req(CrashRecovery)}, ActionSkip, ReasonStateNever, false, false},
		{"in flight ignores cap", Input{State: Idle, InFlight: true, InFlightKind: CrashRecovery, ActiveStarts: 3, Requests: req(OwnerAction)}, ActionPromote, ReasonPromotePending, false, false},
		// cap
		{"cap below", Input{State: Idle, ActiveStarts: 2, Requests: req(CrashRecovery)}, ActionStart, ReasonCrashRecovery, false, false},
		{"cap reached auto", Input{State: Idle, ActiveStarts: 3, Requests: req(CrashRecovery)}, ActionWait, ReasonStartCap, false, false},
		{"cap reached mount", Input{State: MidTurn, ActiveStarts: 4, Requests: req(PaneMount)}, ActionWait, ReasonStartCap, false, false},
		{"cap reached owner bypasses", Input{State: Idle, ActiveStarts: 3, Requests: req(OwnerAction)}, ActionStart, ReasonOwnerAction, false, false},
		{"cap reached state skip wins", Input{State: Stopped, ActiveStarts: 3, Requests: req(CrashRecovery)}, ActionSkip, ReasonStateNever, false, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			d := Decide(c.in)
			if d.Action != c.action || d.Reason != c.reason || d.Continue != c.cont || d.ShowCard != c.card {
				t.Fatalf("got %+v, want action=%s reason=%s continue=%v card=%v", d, c.action, c.reason, c.cont, c.card)
			}
		})
	}
}

func TestPrecedenceOrder(t *testing.T) {
	order := []Kind{OwnerAction, AdmiralBootstrap, PlannedRecovery, CrashRecovery, NamedNoteColdStart, PaneMount}
	for i := 0; i < len(order)-1; i++ {
		if !order[i].Outranks(order[i+1]) || order[i+1].Outranks(order[i]) {
			t.Fatalf("%s must outrank %s", order[i], order[i+1])
		}
	}
	if MaxConcurrentStarts != 3 {
		t.Fatalf("cap = %d, want 3", MaxConcurrentStarts)
	}
}
