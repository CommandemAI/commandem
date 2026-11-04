package launch

import "fmt"

// GateFacts is what the cmd layer learned about the Mission's gate WITHOUT
// running any of its controls. Found is false when no gate attaches to the
// Mission; LoadError is non-empty when the catalog (or the selection) could
// not be read, which is reported as unknown rather than as "no gate".
type GateFacts struct {
	Found     bool
	LoadError string
	ID        string
	Title     string
	Reviewed  bool
	Readiness string // gatecontract.Readiness string: preflighted|stale|...
	// Bound is true when the chosen delegate will actually carry the gate
	// (enqueue --gate with a preflighted gate). Autopilot never runs Gates.
	Bound bool
	// BindBlocked is non-empty when the delegate would refuse to carry an
	// otherwise ready gate; it is the reason, shown verbatim.
	BindBlocked string
	// Via names the delegate, for the sentence explaining why a gate is not
	// bound.
	Via string
}

// Done states what will check completion. A Mission with no bound check
// is "no_gate" in plain words; the absence is never rendered as success.
func Done(g GateFacts) DoneMeans {
	if g.LoadError != "" {
		return DoneMeans{State: DoneNoGate, Reviewed: "unknown", Preflighted: "unknown",
			Plain: "The gate catalog could not be read (" + Clean(g.LoadError, 300) + "), so nothing will check this."}
	}
	if !g.Found {
		return DoneMeans{State: DoneNoGate, Reviewed: No, Preflighted: No,
			Plain: "No gate is attached to this Mission: nothing will check this."}
	}
	reviewed := No
	if g.Reviewed {
		reviewed = Yes
	}
	preflighted := No
	if g.Readiness == "preflighted" {
		preflighted = Yes
	}
	name := g.ID
	if g.Title != "" {
		name = fmt.Sprintf("%s (%s)", g.ID, Clean(g.Title, MaxTitleRunes))
	}
	d := DoneMeans{Gate: g.ID, Reviewed: reviewed, Preflighted: preflighted}
	switch {
	case g.Bound:
		d.State = DoneGate
		d.Plain = fmt.Sprintf("Gate %s will check the result. Its file records it as reviewed and preflighted (not re-verified here), and it is frozen at its current revision when queued.", name)
	case g.Readiness == "preflighted" && g.BindBlocked != "":
		d.State = DoneNoGate
		d.Plain = fmt.Sprintf("Gate %s is ready, but it cannot be bound to this run (%s): nothing will check this.", name, Clean(g.BindBlocked, 300))
	case g.Readiness != "preflighted":
		d.State = DoneNoGate
		d.Plain = fmt.Sprintf("Gate %s is attached but is %s. It will not be bound to this run: nothing will check this until it is reviewed and preflighted.", name, g.Readiness)
	default:
		d.State = DoneNoGate
		d.Plain = fmt.Sprintf("Gate %s is ready, but `%s` does not run Gates, so nothing will check this. Use --via enqueue to bind it.", name, g.Via)
	}
	return d
}
