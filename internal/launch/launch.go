// Package launch builds the preview contract behind `commandem launch`: one
// reviewable object that states, for a Mission, what a launch would be asked
// to do, what counts as done, which limits apply and WHAT ENFORCES each one,
// who would do it, and what past runs looked like.
//
// It is a front door, not a runtime. Nothing here starts an agent, writes
// state or spends quota; the verb in cmd/commandem delegates --execute to the
// existing enqueue or autopilot paths. Everything in this package is pure so
// it can be table-tested: the cmd layer gathers facts (Mission, gate catalog,
// role binding, receipts) and hands them in.
//
// Honesty rules the types encode:
//   - No predicted files, cost or success. History is labelled past runs.
//   - An absent gate is "no_gate" with plain text, never a success state.
//   - Every limit names the mechanism that enforces it, or says unknown.
//   - Free text (goal, note, tasks) is redacted and length-bounded.
package launch

import (
	"strings"
	"unicode/utf8"

	"github.com/CommandemAI/commandem/internal/secrets"
)

// SchemaVersion of the `launch` JSON object. Additive changes do not bump it.
const SchemaVersion = 1

// Via values: the two existing paths a launch can delegate to.
const (
	ViaEnqueue   = "enqueue"
	ViaAutopilot = "autopilot"
)

// Limit names.
const (
	LimitWrites   = "writes"
	LimitEgress   = "egress"
	LimitCommands = "commands"
	LimitTurns    = "turns"
	LimitBudget   = "budget"
)

// EnforcedBy values (contract/vocab.json launch_enforced_by).
const (
	KernelSandbox = "kernel_sandbox"
	AgentSandbox  = "agent_sandbox"
	DenyList      = "deny_list"
	RunCap        = "run_cap"
	None          = "none"
	Unknown       = "unknown"
)

// DoneMeans states (contract/vocab.json launch_done_states).
const (
	DoneGate   = "gate"
	DoneNoGate = "no_gate"
)

// History states (contract/vocab.json launch_history_states).
const (
	HistoryKnown = "known"
	HistoryNone  = "none"
	// HistoryUnknown: the receipts could not be read, which is not "no runs".
	HistoryUnknown = "unknown"
)

// Yes/no/unknown tri-state used by done_means.
const (
	Yes = "yes"
	No  = "no"
)

// HistoryLabel is the fixed caption that keeps history from reading as a
// forecast.
const HistoryLabel = "past runs, not a prediction"

// Bounds on free text so a preview (and the argv built from it) stays small.
const (
	MaxTitleRunes = 200
	MaxNoteRunes  = 2000
	MaxTasks      = 40
)

// Launch is the `launch` object. Field order is the wire order.
type Launch struct {
	SchemaVersion int       `json:"schema_version"`
	Revision      string    `json:"revision"`
	Project       string    `json:"project"`
	MissionRef    string    `json:"mission_ref"`
	Via           string    `json:"via"`
	Goal          Goal      `json:"goal"`
	DoneMeans     DoneMeans `json:"done_means"`
	Limits        []Limit   `json:"limits"`
	Who           Who       `json:"who"`
	// Policy is the effective fleet policy the claude deny list is built
	// from, so a lift or an added deny is visible rather than assumed away.
	Policy Policy `json:"policy"`
	// Launchable is false when --execute would be refused; BlockedReason says
	// why. A card must never promise a run that will not happen.
	Launchable    bool    `json:"launchable"`
	BlockedReason string  `json:"blocked_reason"`
	History       History `json:"history"`
	// Notes are caveats the preview owes the reader (a gate that will not be
	// bound, a check that would refuse the execute). Additive.
	Notes []string `json:"notes"`
	Argv  []string `json:"argv"`
}

// Goal is the Mission as the launch would hand it over.
type Goal struct {
	Title        string `json:"title"`
	Note         string `json:"note"`
	Tasks        []Task `json:"tasks"`
	TasksOmitted int    `json:"tasks_omitted"`
}

// Task is one Mission checklist item. Status is pending|done|ask|skip.
type Task struct {
	Title  string `json:"title"`
	Status string `json:"status"`
}

// DoneMeans says what, if anything, will check that the work is complete.
type DoneMeans struct {
	State       string `json:"state"`
	Gate        string `json:"gate"`
	Reviewed    string `json:"reviewed"`
	Preflighted string `json:"preflighted"`
	Plain       string `json:"plain"`
}

// Limit is one bound on the run and the mechanism that enforces it.
type Limit struct {
	Name       string `json:"name"`
	Value      string `json:"value"`
	EnforcedBy string `json:"enforced_by"`
	Note       string `json:"note"`
}

// Who is the agent identity the launch would use and where it came from.
type Who struct {
	Agent   string `json:"agent"`
	Model   string `json:"model"`
	Effort  string `json:"effort"`
	Account string `json:"account"`
	Source  string `json:"source"`
	// FallbackAgents are agents limits.failover could switch the run to
	// mid-flight; their limits differ from the primary's.
	FallbackAgents []string `json:"fallback_agents"`
	// FailoverLinks are ALL limits.failover links (agent:, account:, model:)
	// in order. An account link changes who is billed; a model link changes
	// the model. Shown and hashed so a change invalidates a preview.
	FailoverLinks []string `json:"failover_links"`
}

// Policy is the effective fleet policy as it bears on a claude run.
// Lifted entries are default-floor commands the policy PERMITS; Added are
// extra commands it denies (ask is folded into deny for an unattended run).
type Policy struct {
	Lifted       []string `json:"lifted"`
	Added        []string `json:"added"`
	RefusedLifts []string `json:"refused_lifts"`
	FloorMode    string   `json:"floor_mode"`
}

// History summarises earlier receipts. It is a record, never a forecast.
// Passed/Failed are judged only by recorded evidence; Unchecked counts runs
// that ended without a verifying result either way. CostRangeUSD is null when
// no run reported a cost (unknown is not zero).
type History struct {
	State            string    `json:"state"`
	Scope            string    `json:"scope"`
	Runs             int       `json:"runs"`
	Passed           int       `json:"passed"`
	Failed           int       `json:"failed"`
	Unchecked        int       `json:"unchecked"`
	CostRangeUSD     []float64 `json:"cost_range_usd"`
	CostReportedRuns int       `json:"cost_reported_runs"`
	// EstCostRangeUSD is a Codex list-price estimate over runs that reported
	// tokens but no cost (additive; display only, never a cap input).
	EstCostRangeUSD []float64 `json:"est_cost_range_usd,omitempty"`
	EstCostRuns     int       `json:"est_cost_runs,omitempty"`
	Label           string    `json:"label"`
}

// Clean redacts likely secrets, drops control characters other than newline
// and tab, drops bidirectional-override and zero-width characters (they can
// make text read differently from what it is), trims, and bounds the result to
// max runes. A cut is marked visibly with "... [truncated]". Redaction is
// unconditional here: a launch preview is built to be shown and pasted, so the
// COMMANDEM_NO_REDACT display opt-out does not apply.
func Clean(s string, max int) string {
	s, _ = secrets.Redact(s)
	s = strings.Map(func(r rune) rune {
		switch {
		case r == '\n' || r == '\t':
			return r
		case r < 0x20 || r == 0x7f:
			return -1
		case r >= 0x200b && r <= 0x200f, r >= 0x202a && r <= 0x202e,
			r >= 0x2060 && r <= 0x2064, r >= 0x2066 && r <= 0x2069, r == 0xfeff:
			return -1
		}
		return r
	}, s)
	s = strings.TrimSpace(s)
	if max > 0 && utf8.RuneCountInString(s) > max {
		runes := []rune(s)
		s = strings.TrimSpace(string(runes[:max])) + TruncatedMark
	}
	return s
}

// TruncatedMark ends any text Clean had to cut.
const TruncatedMark = "... [truncated]"
