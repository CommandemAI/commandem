package agents

import (
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/sandbox"
)

func mcOutcomeIn(got mcOutcome, want []mcOutcome) bool {
	for _, w := range want {
		if got == w {
			return true
		}
	}
	return false
}

// TestProviderModeContract drives every offered (adapter, mode) through the
// scripted turn and checks every cell against the owner-decision table.
func TestProviderModeContract(t *testing.T) {
	offered := mcSwiftOffered(t)
	for _, adapter := range mcAdapters {
		t.Run(adapter, func(t *testing.T) {
			for _, mode := range mcModes {
				t.Run(mode, func(t *testing.T) {
					cells := map[mcStep]mcCell{}
					drive := false
					for _, step := range mcSteps {
						c := mcClassify(offered, adapter, mode, step)
						cells[step] = c
						drive = drive || c.Kind == mcAsserted || c.Kind == mcUndecided || c.Kind == mcKnownBugK
					}
					if !drive {
						return // not offered, or every step is a documented exception
					}
					obs := mcObserve(t, adapter, mode)
					for _, step := range mcSteps {
						if adapter == mcAntigravity && step == mcAccount && mode != mcPlan && !sandbox.Available() {
							t.Run(string(step), func(t *testing.T) {
								t.Skip("Antigravity account subprocess requires macOS seatbelt")
							})
							continue
						}
						c := cells[step]
						got, ok := obs[step]
						switch c.Kind {
						case mcAsserted:
							if !ok {
								t.Errorf("MODE_CONTRACT_NOT_DRIVEN %s/%s/%s: no engine observation for an asserted cell", adapter, mode, step)
							} else if !mcOutcomeIn(got.Outcome, c.Want) {
								t.Errorf("MODE_CONTRACT_VIOLATED %s/%s/%s: got %s, want %s (%s); source: %s", adapter, mode, step, got.Outcome, mcOutcomeText(c.Want), got.Detail, c.Rule.Source)
							}
						case mcUndecided:
							t.Logf("MODE_CONTRACT_UNDECIDED %s/%s/%s: today=%s (%s) question: %s", adapter, mode, step, got.Outcome, got.Detail, c.Reason)
						case mcKnownBugK:
							switch {
							case !ok:
								t.Errorf("MODE_CONTRACT_NOT_DRIVEN known bug %s: no engine observation", c.BugEntry.ID)
							case mcOutcomeIn(got.Outcome, c.Want):
								t.Errorf("MODE_CONTRACT_BUG_FIXED %s: %s/%s/%s now produces %s, which meets the contract; delete the knownBug entry", c.BugEntry.ID, adapter, mode, step, got.Outcome)
							case !mcOutcomeIn(got.Outcome, c.BugEntry.Bug):
								t.Errorf("MODE_CONTRACT_BUG_CHANGED %s: %s/%s/%s produces %s (%s), neither the expected outcome nor the recorded bug %v", c.BugEntry.ID, adapter, mode, step, got.Outcome, got.Detail, c.BugEntry.Bug)
							default:
								t.Logf("MODE_CONTRACT_KNOWN_BUG %s: %s/%s/%s still produces %s (%s)", c.BugEntry.ID, adapter, mode, step, got.Outcome, got.Detail)
							}
						}
						if ok && c.Kind != mcAsserted {
							_ = fmt.Sprint(strings.TrimSpace(got.Detail))
						}
					}
				})
			}
		})
	}
}

// TestModeContractOfferedModesMatchGo checks the Swift mode mapping the table
// reads against the Go admission code of the adapters that have one: a mode
// the app offers must be admitted, and Grok's non-offered modes must be refused.
func TestModeContractOfferedModesMatchGo(t *testing.T) {
	// This gate only constructs the command. Pin an executable fixture so
	// binary discovery never depends on a developer's Antigravity install.
	fakeAgy, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("COMMANDEM_ANTIGRAVITY_BIN", fakeAgy)

	offered := mcSwiftOffered(t)
	has := func(adapter, mode string) bool {
		for _, m := range offered[adapter] {
			if m == mode {
				return true
			}
		}
		return false
	}
	for _, mode := range mcModes {
		w := mcNewWorld(t, mode)
		opts := w.opts()
		opts.AgentHome = w.accountHome
		opts.approvalDecisions = make(chan decisionLine, 1)
		// Grok: default and Full only.
		grokErr := grokACPAdmission(opts)
		if has(mcGrok, mode) != (grokErr == nil) {
			t.Errorf("grok mode %s: the app offers it=%v but Go admission says %v", mode, has(mcGrok, mode), grokErr)
		}
		// Muse: an offered mode must be admitted (Go also admits Plan, which the app does not offer).
		opts.AgentHome = ""
		if err := museAdmission(opts, ""); has(mcMuse, mode) && err != nil {
			t.Errorf("muse mode %s is offered by the app but refused by Go admission: %v", mode, err)
		}
		// Antigravity: every contract mode is a native posture.
		if cmd := (&antigravityAgent{}).Command(t.Context(), w.root, "", "x", "", mode, ""); has(mcAntigravity, mode) != (cmd.Err == nil) {
			t.Errorf("antigravity mode %s: offered=%v but command error=%v", mode, has(mcAntigravity, mode), cmd.Err)
		}
	}
}

// TestModeContractMuseRefusesNamedAccount backs the Muse account exception:
// Muse has no named-account support and says so at admission, before any process.
func TestModeContractMuseRefusesNamedAccount(t *testing.T) {
	w := mcNewWorld(t, mcDefault)
	opts := w.opts()
	opts.approvalDecisions = make(chan decisionLine, 1)
	if err := museAdmission(opts, ""); err != nil {
		t.Fatalf("control: Muse must admit a plain default watched turn: %v", err)
	}
	opts.Account, opts.AgentHome = "named", w.accountHome
	err := museAdmission(opts, "")
	if err == nil || !strings.Contains(err.Error(), "named account") {
		t.Fatalf("Muse must refuse a named account at admission, got %v", err)
	}
}
