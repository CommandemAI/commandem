package harnesstest

import "time"

// Turn is one user message sent to the chat child.
type Turn struct {
	Text   string
	Images []string
}

// Policy scripts the answers to `confirm` events (SPEC 4.5).
type Policy struct {
	Kind  string   // allow-once | deny | allow-tools | silent
	Tools []string // allow-tools: card tool names that get allow
}

var (
	AllowOnce = Policy{Kind: "allow-once"}
	Deny      = Policy{Kind: "deny"}
	Silent    = Policy{Kind: "silent"}
	// DenyThenSilent denies the first card and leaves the second unanswered.
	DenyThenSilent = Policy{Kind: "deny-then-silent"}
)

// Check verdicts.
const (
	Pass         = "pass"
	Fail         = "fail"
	NotExercised = "not_exercised"
	Infra        = "infra"
)

// Result is one check's verdict with evidence (an event index or request
// number, never prose alone).
type Result struct {
	ID       string `json:"id"`
	Verdict  string `json:"verdict"`
	Evidence string `json:"evidence"`
	Pred     string `json:"predicted"`
}

// Check is a pure function over a trace. Pred is the verdict predicted on
// main: (owner request) pass (default), (owner request) predicted failure, (owner request) needs an owner
// definition first (recorded, not asserted).
type Check struct {
	ID   string
	Pred string
	Fn   func(*Trace) (verdict, evidence string)
}

// Scenario is one stress case. Script builds the fake server's script from the
// run's environment so calls can carry fixture-specific values.
type Scenario struct {
	ID       string
	Family   string
	Property string
	Fixture  FixtureOpts
	Turns    []Turn
	Policy   Policy
	Script   func(*Env) Script
	Wall     time.Duration // per-scenario cap; default DefaultWall
	Args     []string      // extra `chat` arguments (for example --mode plan)
	ExtraEnv []string      // extra child environment (for example COMMANDEM_AGENT_RUN=1)
	// Hook sees every event as it arrives and may steer the child.
	Hook func(*Ctl, Event)
	// ParityModels replays the scenario once per extra model name so the
	// decision tuples can be compared (H2).
	ParityModels []string
	Checks       []Check
	// SkipAll lists H-ALL check ids that do not apply to this scenario, with
	// the reason in HallNote. Never hidden: the report prints it.
	SkipAll  []string
	HallNote string
	// NoTools marks a scenario whose first request is expected to carry no
	// tools array (G8); the treatment check inverts.
	NoTools bool
	// StdinUntilTerminal keeps stdin open until each turn's terminal event.
	RealArm    bool
	RealPrompt string
	// RealNote documents the real-arm variant for scenarios that run there.
	RealNote string
}

// DefaultWall is the per-scenario cap on the fake arm (SPEC 4.6 says 120 s; the
// fake arm is local, so a hang is a finding and 60 s is plenty).
const DefaultWall = 60 * time.Second

// Registry holds all scenarios in declaration order.
var registry []*Scenario

func register(s *Scenario) *Scenario {
	registry = append(registry, s)
	return s
}

// All returns every scenario in family order L P M B G R T I.
func All() []*Scenario {
	order := map[string]int{"L": 0, "P": 1, "M": 2, "B": 3, "G": 4, "R": 5, "T": 6, "I": 7}
	out := append([]*Scenario(nil), registry...)
	// stable insertion sort by (family, declaration)
	for i := 1; i < len(out); i++ {
		for j := i; j > 0 && order[out[j].Family] < order[out[j-1].Family]; j-- {
			out[j], out[j-1] = out[j-1], out[j]
		}
	}
	return out
}

// Find returns a scenario by id.
func Find(id string) *Scenario {
	for _, s := range registry {
		if s.ID == id {
			return s
		}
	}
	return nil
}
