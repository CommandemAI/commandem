// Package debrief builds the read-only Debrief for one finished (or still
// running) local agent run: one joined account of what was asked, how it
// ended, whether anything verified it, what it changed, what it cost, and
// which next steps are honestly available.
//
// Doctrine: every fact is copied from a recorded source (AgentRun, Receipt,
// its Gate, git, the Mission list). Anything that cannot be established is
// reported with an explicit "unknown"/"incomplete" state and a note saying
// why, never guessed and never silently omitted. A run with no gate reads
// "none" (unverified), never success. There is no LLM call, no write and no
// spend in this package; git is only ever invoked read-only through the Git
// interface so tests can run without a repository.
package debrief

import (
	"encoding/json"
	"fmt"
	"github.com/CommandemAI/commandem/internal/codexprice"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/CommandemAI/commandem/internal/agents"
	"github.com/CommandemAI/commandem/internal/gatecontract"
	"github.com/CommandemAI/commandem/internal/missionstep"
	"github.com/CommandemAI/commandem/internal/receiptstudy"
	"github.com/CommandemAI/commandem/internal/registry"
	"github.com/CommandemAI/commandem/internal/roadmap"
	"github.com/CommandemAI/commandem/internal/secrets"
)

// SchemaVersion is the additive-only version of the JSON contract.
const SchemaVersion = 1

// Closed vocabularies that cross to Swift/web/iOS (pinned in contract/vocab.json).
var (
	GateStates      = []string{"passed", "failed", "vacuous", "none", "unknown"}
	GateSources     = []string{"outcome_gate", "verify_command", "verify_url", "until_command", "grade", "none", "unknown"}
	ChangeStates    = []string{"known", "none", "unknown"}
	EvidenceStates  = []string{"recorded", "incomplete", "unknown"}
	StoppedByValues = []string{"goal", "gate", "turn_cap", "budget_cap", "kill", "error", "unknown"}
	NextIDs         = []string{"mark_done", "retry", "new_task", "park", "merge", "discard", "replay"}
	TriState        = []string{"yes", "no", "unknown"}
	// LeftDirtyStates are the values of Changes.LeftDirty: yes, no (a live
	// checkout is clean), no_checkout (no worktree has the branch) and unknown.
	LeftDirtyStates = []string{"yes", "no", "no_checkout", "unknown"}
)

type AskedFor struct {
	Task         string `json:"task"`
	MissionTitle string `json:"mission_title"`
}

type Who struct {
	Agent   string `json:"agent"`
	Model   string `json:"model"`
	Effort  string `json:"effort"`
	Account string `json:"account"`
}

type Result struct {
	Phase     string `json:"phase"`
	Reason    string `json:"reason"`
	StoppedBy string `json:"stopped_by"`
}

type Gate struct {
	State string `json:"state"`
	// Source says which recorded fact the state comes from:
	// outcome_gate | verify_command | verify_url | until_command | grade | none | unknown (additive).
	Source string `json:"source"`
	Name   string `json:"name"`
	// Evidence is a short, redacted, bounded sentence from the gate record.
	Evidence string `json:"evidence"`
	// EvidenceAgeSeconds is seconds since the gate result was recorded; 0
	// when no recorded time exists (State tells you whether there is a gate).
	EvidenceAgeSeconds int64 `json:"evidence_age_seconds"`
}

type Changes struct {
	State      string `json:"state"`
	Branch     string `json:"branch"`
	Files      int    `json:"files"`
	Insertions int    `json:"insertions"`
	Deletions  int    `json:"deletions"`
	// LeftDirty: yes | no (a live checkout is clean) | no_checkout (the branch
	// exists but no worktree has it checked out; says nothing about the
	// worktree that was removed) | unknown.
	LeftDirty    string   `json:"left_dirty"`
	TouchedRules []string `json:"touched_rules"`
	// TouchedRulesTruncated is true when more rule files were touched than listed (additive).
	TouchedRulesTruncated bool `json:"touched_rules_truncated"`
	// BaseNote says what the diff was taken against (additive).
	BaseNote string `json:"base_note"`

	confirmed bool // the branch was affirmatively seen to exist
}

type Cost struct {
	State string  `json:"state"` // reported | not_reported
	USD   float64 `json:"usd"`
	// Turns is the agent turns the run took; null when the receipt cannot say
	// (runner receipts record none, so 0 there would be a claim).
	Turns *int `json:"turns"`
	// CapUSD is the run's --max-budget-usd cap, 0 when none was recorded (additive).
	CapUSD float64 `json:"cap_usd"`
	// UnreportedTurns counts turns that reported no cost (additive).
	UnreportedTurns int `json:"unreported_turns"`
	// Note explains partial reporting, e.g. "cost not fully reported" (additive).
	Note string `json:"note"`
	// Est* is a Codex list-price estimate from reported tokens. State stays
	// not_reported; the estimate never counts as spend (additive).
	EstUSD   *float64 `json:"est_usd,omitempty"`
	EstBasis string   `json:"est_basis,omitempty"`
	EstState string   `json:"est_state,omitempty"`
}

// MarshalJSON omits usd unless the cost is reported. A not_reported run used to
// carry "usd": 0, which a consumer that ignores state reads as "$0 spent"
// (engine canary P7, 2026-11-12). The Go field stays a plain float64 so
// in-process readers are unchanged; the wire key is simply absent (Swift's
// lossy optional decode treats it as nil).
func (c Cost) MarshalJSON() ([]byte, error) {
	type plain Cost
	aux := struct {
		plain
		USD *float64 `json:"usd,omitempty"`
	}{plain: plain(c)}
	if c.State == "reported" {
		v := c.USD
		aux.USD = &v
	}
	return json.Marshal(aux)
}

type Mission struct {
	Status           string `json:"status"`
	ChangedDuringRun string `json:"changed_during_run"`
	ChangedTo        string `json:"changed_to"`
	BackedByGate     string `json:"backed_by_gate"`
	// Note says how the changed_during_run answer was decided (additive).
	Note string `json:"note"`
}

type Evidence struct {
	State   string   `json:"state"`
	Missing []string `json:"missing"`
}

type Next struct {
	ID                string   `json:"id"`
	Label             string   `json:"label"`
	Argv              []string `json:"argv"`
	SideEffects       string   `json:"side_effects"`
	Available         bool     `json:"available"`
	UnavailableReason string   `json:"unavailable_reason"`
	// Surface is "cli" when Argv runs as-is, "app" when the step lives in the
	// desktop app (Branch Review) and has no CLI verb (additive).
	Surface string `json:"surface"`
	// NeedsInput names text a person must supply before Argv is runnable
	// (additive; empty when Argv is complete).
	NeedsInput string `json:"needs_input,omitempty"`
	// Runnable is true when Argv can be executed exactly as given (additive).
	Runnable bool `json:"runnable"`
}

// TrustReading is the trust state of one run as the Mission card's rule
// reads it. A client shows TrustLabel and KnownBy as given.
type TrustReading struct {
	Trust      string `json:"trust"`
	TrustState string `json:"trust_state"`
	TrustLabel string `json:"trust_label"`
	KnownBy    string `json:"known_by"`
}

type Debrief struct {
	SchemaVersion int      `json:"schema_version"`
	RunID         string   `json:"run_id"`
	Project       string   `json:"project"`
	Kind          string   `json:"kind"`
	MissionRef    string   `json:"mission_ref"`
	AskedFor      AskedFor `json:"asked_for"`
	Who           Who      `json:"who"`
	// Posture is how the engine was actually run; nil when never recorded.
	Posture *agents.EnginePosture `json:"posture,omitempty"`
	// NotCaptured lists nested repositories the run created that the capture
	// did not import (their content stays in the kept worktree).
	NotCaptured []string `json:"not_captured,omitempty"`
	// ReviewCaveats: paths marked assume-unchanged or skip-worktree by the run
	// that the owner's index did not have; the captured tree may differ from the
	// files on disk there.
	ReviewCaveats []string `json:"review_caveats,omitempty"`
	// PersonalDataSent: finding kinds the privacy gate labelled on text this
	// run sent (logged, not refused). Kinds only, never values.
	PersonalDataSent []string `json:"personal_data_sent,omitempty"`
	StartedAt        string   `json:"started_at"`
	EndedAt          string   `json:"ended_at"`
	DurationSecond   int64    `json:"duration_seconds"`
	Result           Result   `json:"result"`
	Gate             Gate     `json:"gate"`
	Changes          Changes  `json:"changes"`
	Cost             Cost     `json:"cost"`
	Mission          Mission  `json:"mission"`
	Evidence         Evidence `json:"evidence"`
	FailureSummary   []string `json:"failure_summary"`
	Next             []Next   `json:"next"`
	// Trust is what, if anything, checked this run's work, from the one rule
	// (missionstep.ReceiptTrust). Additive (2026-11-13) and nil when the run
	// has no receipt. Result.Reason stays the frozen stop reason: its value
	// "verified" only means the in-loop verify command passed.
	Trust *TrustReading `json:"trust,omitempty"`

	branchConfirmed bool
}

// Wrapper is the top-level JSON object.
type Wrapper struct {
	Debrief Debrief `json:"debrief"`
}

// FileStat is one changed path from `git diff --numstat`.
type FileStat struct {
	Path       string
	Insertions int
	Deletions  int
}

// Git is the read-only repository view the builder needs.
type Git interface {
	BranchExists(branch string) (bool, error)
	// Base returns the merge-base of the branch with HEAD and whether the
	// branch tip is already contained in HEAD.
	Base(branch string) (base string, merged bool, err error)
	Numstat(base, branch string) ([]FileStat, error)
	// Show returns a file at a revision; found=false when it does not exist there.
	Show(rev, path string) (data []byte, found bool, err error)
	// WorktreeDirty answers yes|no|unknown for a live worktree on the branch.
	WorktreeDirty(branch string) string
	// HeadName is the project checkout's current branch ("" if detached/unknown).
	HeadName() string
}

// Inputs are the already-loaded recorded facts. Nil/empty means "not found".
type Inputs struct {
	Now     time.Time
	Run     *agents.AgentRun
	Receipt *agents.Receipt
	// ReceiptsErr is set when receipts.jsonl exists but could not be read.
	ReceiptsErr error
	// AuditErr is set when the policy audit log exists but could not be read.
	AuditErr error
	// RunFromArchive is true when the run record came only from the archive.
	RunFromArchive bool
	// ArchiveErr is set when the run archive could not be read.
	ArchiveErr error
	// Registered says whether the run's project is in the registry (so git
	// and the Mission list could be consulted at all).
	Registered bool
	// Missions are the Mission list of the project named by the run's
	// MissionRef; MissionsFound is false when that project is unreachable.
	Missions      []registry.Mission
	MissionsFound bool
	Git           Git
	// MissionProject is the project named in the run's MissionRef, which can
	// differ from the run's own project. Used to build argv.
	MissionProject string
	// PersonalDataSent is the run's durable privacy label (finding kinds only):
	// agents.PrivacyRunLabel(run id). It covers a run whose receipt was written
	// by a process that did not run the gate, or that has no receipt yet.
	PersonalDataSent []string
}

const (
	maxTask     = 300
	maxLine     = 240
	maxPaths    = 40
	maxRuleList = 20
)

// Clip redacts secrets, collapses whitespace and bounds length (runes).
func Clip(s string, n int) string {
	s, _ = secrets.Redact(s)
	s = strings.Join(strings.Fields(s), " ")
	r := []rune(s)
	if len(r) > n {
		return string(r[:n-3]) + "..."
	}
	return s
}

// Build joins the recorded facts into a Debrief. It never fails: gaps become
// explicit states.
func Build(in Inputs) Debrief {
	run, rc := in.Run, in.Receipt
	d := Debrief{SchemaVersion: SchemaVersion}
	missing := []string{}
	ts := func(t time.Time) string {
		if t.IsZero() {
			return ""
		}
		return t.UTC().Format(time.RFC3339)
	}

	// The durable label record first, then the receipt's copy; merged below.
	d.PersonalDataSent = append([]string(nil), in.PersonalDataSent...)
	// Identity and request.
	if run != nil {
		d.RunID, d.Project, d.Kind, d.MissionRef = run.RunID, run.Project, run.Kind, run.MissionRef
		d.AskedFor.Task = Clip(run.Task, maxTask)
		d.Who = Who{Agent: run.Agent, Model: run.Model, Effort: run.Effort, Account: run.Account}
		d.Posture = run.Posture
		d.NotCaptured = run.NotCaptured
		d.ReviewCaveats = run.ReviewCaveats
	}
	if rc != nil {
		if d.Posture == nil {
			d.Posture = rc.Posture
		}
		d.PersonalDataSent = append(d.PersonalDataSent, rc.PersonalDataSent...)
		if d.RunID == "" {
			d.RunID = rc.RunID
		}
		if d.Project == "" {
			d.Project = rc.Project
		}
		if d.Kind == "" {
			d.Kind = rc.Kind
		}
		if d.AskedFor.Task == "" {
			d.AskedFor.Task = Clip(rc.Task, maxTask)
		}
		if d.Who.Agent == "" {
			d.Who.Agent = rc.Agent
		}
		if d.Who.Model == "" {
			d.Who.Model = rc.Model
		}
		if d.Who.Effort == "" {
			d.Who.Effort = rc.Effort
		}
		if d.Who.Account == "" {
			d.Who.Account = rc.Account
		}
	}

	// Times.
	var started, ended time.Time
	if run != nil {
		started, ended = run.StartedAt, run.EndedAt
	}
	if rc != nil {
		if ended.IsZero() {
			ended = rc.FinishedAt
		}
		if started.IsZero() && !rc.FinishedAt.IsZero() && rc.DurationS > 0 {
			started = rc.FinishedAt.Add(-time.Duration(rc.DurationS) * time.Second)
		}
	}
	d.StartedAt, d.EndedAt = ts(started), ts(ended)
	switch {
	case rc != nil && rc.DurationS > 0:
		d.DurationSecond = int64(rc.DurationS)
	case !started.IsZero() && !ended.IsZero() && ended.After(started):
		d.DurationSecond = int64(ended.Sub(started).Seconds())
	}

	// Result.
	phase := "unknown"
	if run != nil {
		phase = string(run.Phase)
	}
	d.Result.Phase = phase
	switch {
	case rc != nil && rc.Reason != "":
		d.Result.Reason = Clip(rc.Reason, maxLine)
	case run != nil && run.Reason != "":
		d.Result.Reason = Clip(run.Reason, maxLine)
	}
	d.Result.StoppedBy = stoppedBy(d.Result.Reason, run)
	if rc != nil {
		tr := missionstep.ReceiptTrust(*rc)
		d.Trust = &TrustReading{Trust: tr.Card, TrustState: string(tr.State), TrustLabel: tr.Label, KnownBy: tr.KnownBy}
	}
	terminal := phase == "done" || phase == "failed" || phase == "killed"

	// Evidence gaps about the run/receipt themselves.
	switch {
	case run == nil:
		// An operation lane's receipt is its own record; it has no queue entry.
		if rc == nil || rc.Kind != "op" {
			missing = append(missing, "no run record (the queue entry may have been pruned); built from the receipt alone")
		}
	case !terminal:
		missing = append(missing, fmt.Sprintf("run is %s and has not finished; the outcome is not recorded yet", phase))
	}
	if in.ReceiptsErr != nil {
		missing = append(missing, "receipts log unreadable: "+Clip(in.ReceiptsErr.Error(), 120))
	} else if rc == nil && (run == nil || terminal) {
		missing = append(missing, "no receipt for this run (receipts cover unattended runs only, and old ones are capped out of the log)")
	}
	if in.ArchiveErr != nil {
		missing = append(missing, "run archive unreadable: "+Clip(in.ArchiveErr.Error(), 120))
	}
	if in.AuditErr != nil {
		missing = append(missing, "policy audit log unreadable: "+Clip(in.AuditErr.Error(), 120))
	}

	d.Gate = buildGate(in, rc, run, terminal, &missing)
	if d.Result.StoppedBy == "unknown" && rc != nil && rc.Kind == "runner" && d.Result.Reason == "done" && d.Gate.State == "passed" && d.Gate.Source == "outcome_gate" {
		// A gated run only finishes done when its passed outcome gate lets it,
		// so the gate's verdict is what ended it (as for "verified").
		d.Result.StoppedBy = "gate"
	}
	d.Changes = buildChanges(in, rc, run, &missing)
	if run != nil && strings.TrimSpace(run.Mode) == "default" && d.Changes.Files == 0 && d.Changes.BaseNote == "" &&
		(run.Phase == agents.Done || run.Phase == agents.Failed) {
		// A headless execute turn in "default" has nobody to answer the
		// per-edit prompt, so claude refuses every write and the run can end
		// with no changes. Approved runs now execute as acceptEdits, so this
		// reads true for the unattended runner and for runs made before that.
		d.Changes.BaseNote = "this run's stored permission mode is default; a headless turn in it cannot edit files without approval, so no changes may mean edits were refused (an approved run executes as acceptEdits; runner --auto-execute does not)"
	}
	d.branchConfirmed = d.Changes.confirmed
	d.Cost = buildCost(rc, run)
	d.Mission = buildMission(in, &d)
	d.FailureSummary = failureSummary(in, d)

	switch {
	case len(missing) == 0:
		d.Evidence.State = "recorded"
	case run == nil && rc == nil:
		d.Evidence.State = "unknown"
	default:
		d.Evidence.State = "incomplete"
	}
	d.Evidence.Missing = missing
	d.Next = buildNext(in, d)
	d.PersonalDataSent = sortedUnique(d.PersonalDataSent)
	return d
}

func stoppedBy(reason string, run *agents.AgentRun) string {
	switch reason {
	case "sentinel":
		return "goal"
	case "verified", "until", "gate-rejected", "gate-tampered", "gate-vacuous", "gate-inconclusive":
		// The gate's verdict ended the run (a rejection ends it as failed
		// after the agent's own turn finished).
		return "gate"
	case "gate-infrastructure-error":
		return "error"
	case "max-turns":
		return "turn_cap"
	case "budget":
		return "budget_cap"
	case "stopped":
		return "kill"
	case "error", "quota_exhausted":
		return "error"
	}
	if run != nil && run.Phase == agents.Killed {
		return "kill"
	}
	return "unknown"
}

func buildGate(in Inputs, rc *agents.Receipt, run *agents.AgentRun, terminal bool, missing *[]string) Gate {
	g := Gate{State: "none", Source: "none"}
	configured := run != nil && (run.VerifyCmd != "" || run.GateContract != nil || run.GateContractID != "")
	set := func(state, source, name, ev string) Gate {
		g.State, g.Source, g.Name, g.Evidence = state, source, name, Clip(ev, maxLine)
		return g
	}
	unknown := func(ev string) Gate { return set("unknown", "unknown", "", ev) }

	if rc == nil {
		// No receipt: nothing was recorded either way, so "none" would be a
		// claim. A run still in flight has no verdict yet.
		if configured && terminal {
			*missing = append(*missing, "a gate was configured but there is no receipt to hold its result")
			return unknown("a gate was configured; no receipt records its result")
		}
		return unknown("no receipt records whether anything checked this work")
	}

	// Normalise the post-run grade ONCE: the study logic compares "fail"
	// exactly while receipts may carry "failed"/"passed".
	norm := *rc
	norm.Graded = normGrade(rc.Graded)

	age := func(at time.Time) {
		if at.IsZero() {
			at = rc.FinishedAt
		}
		if !at.IsZero() && in.Now.After(at) {
			g.EvidenceAgeSeconds = int64(in.Now.Sub(at).Seconds())
		}
	}

	chk := recordedCheck(rc)
	switch {
	case operationVerified(*rc):
		// An operation lane's stored verdict (failed on base, passed on work) is
		// the gate result; Review reads the same record.
		g.State, g.Source = "passed", operationGateSource(*rc)
		g.Name = Clip(rc.OperationVerdict.GateID, 120)
		g.Evidence = Clip(missionstep.ReceiptTrust(*rc).KnownBy, maxLine)
		age(time.Time{})
		return g
	case rc.Gate != nil:
		// 1. The outcome gate: a contract-shaped result on the receipt.
		gr := rc.Gate
		g.Source, g.Name = "outcome_gate", Clip(gr.ContractID, 120)
		switch gr.Status {
		case gatecontract.ResultPassed:
			g.State = "passed"
		case gatecontract.ResultRejected, gatecontract.ResultTampered:
			g.State = "failed"
		case gatecontract.ResultVacuous:
			g.State = "vacuous"
		default: // inconclusive, infrastructure-error, unrecognised
			g.State = "unknown"
		}
		g.Evidence = gateEvidence(gr)
		age(gr.FinishedAt)
	case rc.VacuousVerify:
		age(time.Time{})
		set("vacuous", chk.source("verify_command"), chk.name("verify check"), "the verify check passed on a branch with no changes")
	case rc.Reason == "verified":
		// Reason "verified" is set only when the --verify check passed. Old
		// receipts do not say whether that was a command or --verify-url; new
		// ones do, and then name it.
		age(time.Time{})
		ev := "the run's own verify check (command or --verify-url; the receipt does not say which) passed. It is not a task-specific gate. Verify-guard findings are not recorded on receipts, so none are shown."
		if chk.known() {
			ev = "the run's own " + chk.describe() + " passed. It is not a task-specific gate. Verify-guard findings are not recorded on receipts, so none are shown."
		}
		set("passed", chk.source("verify_command"), chk.name("verify check"), ev)
	case rc.VerifyFails > 0 && rc.Reason != "sentinel":
		age(time.Time{})
		src := "unknown"
		if run != nil && run.VerifyCmd != "" {
			src = "verify_command"
		}
		src = chk.source(src)
		set("failed", src, chk.name("verify check or reviewer"),
			fmt.Sprintf("a verify check or reviewer rejected the completion %d time(s) and it was never accepted", rc.VerifyFails))
	case rc.Reason == "until":
		age(time.Time{})
		if rc.Turns > 0 {
			set("passed", "until_command", "--until command", "the --until goal command exited 0 after the run's turns. It checks a goal condition, not a task-specific gate.")
		} else {
			// autopilot evaluates --until before turn 1; zero turns means the
			// condition was already true and the run did nothing.
			set("unknown", "until_command", "--until command", "the --until condition was already true before any turn ran, so it did not check this run's work")
		}
	case norm.Graded == "pass":
		// A grade can never yield "passed": it is repository health, not a
		// check of this task.
		age(time.Time{})
		set("unknown", "grade", "check command", "repository health passed; this does not check the task")
	case norm.Graded == "fail":
		age(time.Time{})
		set("failed", "grade", "check command", "repository checks failed on the branch: "+rc.GradeDetail)
	case rc.Reason == "sentinel" && chk.none() && configured:
		// The receipt says none but the run record says a check was
		// configured: a contradiction is unknown, never none.
		return unknown("the receipt records no check but the run record shows one was configured")
	case rc.Reason == "sentinel" && !chk.configured():
		// The loop ends on the sentinel only when no verify check was
		// configured: the one affirmative record that nothing gated it.
		if rc.VerifyFails > 0 {
			g.Evidence = fmt.Sprintf("no verify check was configured; a reviewer rejected the completion %d time(s) before accepting it", rc.VerifyFails)
		}
		return g
	case chk.configured() && chk.outcome == agents.CheckPassed:
		// The receipt itself records a configured check that passed, though
		// the stop reason is not "verified" (an approved-plan run or an
		// operation lane ends "done").
		age(time.Time{})
		set("passed", chk.source("verify_command"), chk.name("verify check"),
			"the run's own "+chk.describe()+" passed. It is not a task-specific gate.")
	case chk.configured() && chk.outcome == agents.CheckFailed:
		age(time.Time{})
		set("failed", chk.source("verify_command"), chk.name("verify check"),
			"the run's own "+chk.describe()+" failed")
	case chk.configured():
		return unknown("the receipt records " + chk.describe() + " as configured, but it was not run to a result")
	case run != nil && configured:
		return unknown("a gate or verify command was configured but the run ended before one was recorded as run")
	case chk.none():
		// The receipt affirmatively records that no check was configured.
		g.Evidence = "the receipt records that no check was configured"
		return g
	default:
		// Orchestrate/conduct/op lanes and bare autopilot never store their
		// --verify on the run record, and old receipts store nothing, so
		// absence here is not evidence that nothing checked the work.
		return unknown("the record does not show whether a verify check was configured")
	}

	// Integrity overlay, shared with the study and Mission-step logic rather
	// than re-implemented: a restored test, tamper, vacuous or infrastructure
	// result can never read as passed.
	outcome := receiptstudy.DeriveOutcome(norm)
	switch outcome {
	case receiptstudy.OutcomeTampered:
		g.State = "failed"
		g.Evidence = Clip(integrityReason(rc)+"; "+g.Evidence, maxLine)
	case receiptstudy.OutcomeVacuous:
		g.State = "vacuous"
		g.Evidence = Clip("it accepted a run with no real change; "+g.Evidence, maxLine)
	case receiptstudy.OutcomeInfrastructureError:
		g.State = "unknown"
		g.Evidence = Clip("the verifier hit an infrastructure error; "+g.Evidence, maxLine)
	case receiptstudy.OutcomeInconclusive, receiptstudy.OutcomeBlocked, receiptstudy.OutcomePermissionRequired:
		// Outcome-gate path only: a "passed" status with empty or non-passed
		// claims, or a run that stopped blocked / awaiting approval, is not a
		// pass. (Other sources have no Gate, so DeriveOutcome is inconclusive
		// for them by construction and must not downgrade them.)
		if g.Source == "outcome_gate" && g.State == "passed" {
			g.State = "unknown"
			g.Evidence = Clip(fmt.Sprintf("the gate status says passed but the receipt does not show every claim passed (outcome %s); %s", outcome, g.Evidence), maxLine)
		}
	case receiptstudy.OutcomeGradedFail:
		if g.State == "passed" {
			g.State, g.Source, g.Name = "failed", "grade", "check command"
			g.Evidence = Clip("the verify check passed but repository checks failed on the branch: "+rc.GradeDetail, maxLine)
		}
	}
	return g
}

func normGrade(g string) string {
	switch strings.ToLower(strings.TrimSpace(g)) {
	case "pass", "passed":
		return "pass"
	case "fail", "failed":
		return "fail"
	}
	return ""
}

func integrityReason(rc *agents.Receipt) string {
	if rc.TestsRestored > 0 {
		return fmt.Sprintf("%d test file(s) the gate scores were edited by the run and restored (tamper)", rc.TestsRestored)
	}
	return "the gate or protected inputs show tampering"
}

func gateEvidence(gr *gatecontract.GateResult) string {
	for _, c := range gr.Claims {
		if c.Status != gatecontract.ResultPassed {
			s := c.Statement
			if c.Detail != "" {
				s += ": " + c.Detail
			}
			return Clip(fmt.Sprintf("claim %s %s: %s", c.ClaimID, c.Status, s), maxLine)
		}
	}
	return Clip(fmt.Sprintf("%d claim(s) %s", len(gr.Claims), gr.Status), maxLine)
}

var shortstatRE = regexp.MustCompile(`(\d+) files? changed(?:, (\d+) insertions?\(\+\))?(?:, (\d+) deletions?\(-\))?`)

func parseShortstat(s string) (files, ins, del int, ok bool) {
	m := shortstatRE.FindStringSubmatch(s)
	if m == nil {
		return 0, 0, 0, false
	}
	files, _ = strconv.Atoi(m[1])
	ins, _ = strconv.Atoi(m[2])
	del, _ = strconv.Atoi(m[3])
	return files, ins, del, true
}

func buildChanges(in Inputs, rc *agents.Receipt, run *agents.AgentRun, missing *[]string) Changes {
	c := Changes{State: "unknown", LeftDirty: "unknown", TouchedRules: []string{}}
	branch := ""
	if rc != nil {
		branch = rc.Branch
	}
	if branch == "" && run != nil {
		branch = run.WorktreeBranch
	}
	c.Branch = branch
	if branch == "" {
		// Not an isolated run (or it never recorded a branch): nothing can be
		// attributed to this run from git, so say so.
		return c
	}
	if in.Git == nil || !in.Registered {
		*missing = append(*missing, "project is not registered, so branch "+branch+" cannot be inspected")
		return c
	}
	exists, err := in.Git.BranchExists(branch)
	if err != nil {
		*missing = append(*missing, "git could not be read for branch "+branch+": "+Clip(err.Error(), 100))
		return c
	}
	if !exists {
		*missing = append(*missing, "branch "+branch+" no longer exists (merged, discarded or pruned); diff cannot be recomputed")
		fillFromShortstat(&c, rc)
		return c
	}
	c.confirmed = true
	c.LeftDirty = in.Git.WorktreeDirty(branch)
	base, merged, err := in.Git.Base(branch)
	if err != nil {
		*missing = append(*missing, "merge base for branch "+branch+" not found: "+Clip(err.Error(), 100))
		fillFromShortstat(&c, rc)
		return c
	}
	if merged && (rc == nil || strings.TrimSpace(rc.DiffStat) != "") {
		// Branch tip is already inside HEAD: base..branch is empty even though
		// the run changed files, so the diff paths are not recoverable.
		*missing = append(*missing, "branch "+branch+" is already merged into HEAD; changed paths cannot be recomputed")
		fillFromShortstat(&c, rc)
		return c
	}
	files, err := in.Git.Numstat(base, branch)
	if err != nil {
		*missing = append(*missing, "diff for branch "+branch+" unreadable: "+Clip(err.Error(), 100))
		fillFromShortstat(&c, rc)
		return c
	}
	c.Files = len(files)
	for _, f := range files {
		c.Insertions += f.Insertions
		c.Deletions += f.Deletions
		if IsRulePath(f.Path) {
			if len(c.TouchedRules) < maxRuleList {
				c.TouchedRules = append(c.TouchedRules, Clip(f.Path, 160))
			} else {
				c.TouchedRulesTruncated = true
			}
		}
	}
	head := in.Git.HeadName()
	if head == "" {
		head = "a detached HEAD"
	}
	c.BaseNote = "diff is the branch against its merge-base with the project's current checkout (" + Clip(head, 80) + "), not a base recorded at run start; if that checkout is not the branch the run started from, unrelated files can appear"
	if len(files) == 0 {
		c.State = "none"
	} else {
		c.State = "known"
	}
	return c
}

// fillFromShortstat copies the receipt's recorded diffstat counts, leaving the
// state "unknown": counts are known but the paths (and so touched_rules) are not.
func fillFromShortstat(c *Changes, rc *agents.Receipt) {
	if rc == nil {
		return
	}
	if f, i, d, ok := parseShortstat(rc.DiffStat); ok {
		c.Files, c.Insertions, c.Deletions = f, i, d
	}
}

// IsRulePath reports whether a repo-relative path is one of the files that
// define what an agent run is checked or constrained by: gates, policy,
// manifests and hook configuration.
func IsRulePath(p string) bool {
	// APFS is case-insensitive by default, so Policy.toml is policy.toml.
	p = strings.ToLower(strings.TrimPrefix(strings.ReplaceAll(p, "\\", "/"), "./"))
	base := p
	if i := strings.LastIndex(p, "/"); i >= 0 {
		base = p[i+1:]
	}
	switch base {
	case "commandem.toml", "policy.toml", ".pre-commit-config.yaml", ".mcp.json", "agents.md", "claude.md", "gemini.md":
		return true
	}
	for _, pre := range []string{
		".commandem/", ".claude/settings", ".claude/hooks/", ".codex/config.toml", ".codex/hooks",
		".gemini/settings", ".githooks/", ".husky/", "scripts/git-hooks/", ".git/hooks/", ".github/workflows/",
	} {
		if strings.HasPrefix(p, pre) || strings.Contains(p, "/"+pre) {
			return true
		}
	}
	return false
}

func buildMission(in Inputs, d *Debrief) Mission {
	m := Mission{ChangedDuringRun: "unknown", BackedByGate: "unknown"}
	if d.MissionRef == "" {
		m.Note = "run is not linked to a Mission"
		return m
	}
	ref, ok := roadmap.ParseRef(d.MissionRef)
	if !ok || !in.MissionsFound {
		m.Note = "Mission " + Clip(d.MissionRef, 80) + " could not be resolved"
		return m
	}
	idx, ok := ref.Resolve(in.Missions)
	if !ok {
		m.Note = "Mission " + Clip(d.MissionRef, 80) + " no longer exists in its manifest"
		return m
	}
	mi := in.Missions[idx]
	m.Status = mi.Status
	d.AskedFor.MissionTitle = Clip(mi.Title, 160)

	notes := []string{}
	if comments := commentsDuring(mi, d.StartedAt, d.EndedAt); comments > 0 {
		notes = append(notes, fmt.Sprintf("%d Mission comment(s) are stamped inside the run window (comments do not record status)", comments))
	}
	if changed, to, how := statusChangeInBranch(in, mi, d); how != "" {
		notes = append(notes, how)
		if changed {
			m.ChangedDuringRun, m.ChangedTo = "yes", to
			if to == "done" {
				m.BackedByGate = backing(in, d)
				if len(d.Changes.TouchedRules) > 0 {
					notes = append(notes, "the run edited rule files itself ("+strings.Join(d.Changes.TouchedRules, ", ")+"); a manifest edit also covers policy, so no gate is counted as backing it")
				}
			}
		}
	} else {
		notes = append(notes, "status changes are not timestamped; a roadmap edit made outside the run's own branch cannot be detected")
	}
	m.Note = strings.Join(notes, "; ")
	return m
}

// backing answers whether a passed outcome gate stands behind a status change
// to done: yes only with a passed outcome gate, a known diff, no rule files
// touched and no tamper signal. An unknown diff cannot show the second and
// third, so it reads unknown rather than yes.
func backing(in Inputs, d *Debrief) string {
	if d.Gate.State != "passed" || d.Gate.Source != "outcome_gate" {
		return "no"
	}
	if len(d.Changes.TouchedRules) > 0 || (in.Receipt != nil && in.Receipt.TestsRestored > 0) {
		return "no"
	}
	if d.Changes.State != "known" {
		return "unknown"
	}
	return "yes"
}

func commentsDuring(mi registry.Mission, start, end string) int {
	if start == "" || end == "" {
		return 0
	}
	s, e1 := time.Parse(time.RFC3339, start)
	e, e2 := time.Parse(time.RFC3339, end)
	if e1 != nil || e2 != nil {
		return 0
	}
	n := 0
	for _, c := range mi.Comments {
		if t, err := time.Parse(time.RFC3339, c.At); err == nil && !t.Before(s) && !t.After(e) {
			n++
		}
	}
	return n
}

// statusChangeInBranch compares the Mission's status in commandem.toml at the
// merge base versus the run's branch. how is "" when the comparison could not
// be made.
func statusChangeInBranch(in Inputs, mi registry.Mission, d *Debrief) (changed bool, to, how string) {
	if in.Git == nil || d.Changes.Branch == "" || mi.Id == "" {
		return false, "", ""
	}
	if ex, err := in.Git.BranchExists(d.Changes.Branch); err != nil || !ex {
		return false, "", ""
	}
	base, merged, err := in.Git.Base(d.Changes.Branch)
	if err != nil || merged {
		return false, "", ""
	}
	before, f1, e1 := in.Git.Show(base, "commandem.toml")
	after, f2, e2 := in.Git.Show(d.Changes.Branch, "commandem.toml")
	if e1 != nil || e2 != nil || !f1 || !f2 {
		return false, "", ""
	}
	sb, ok1 := missionStatusIn(before, mi.Id)
	sa, ok2 := missionStatusIn(after, mi.Id)
	if !ok1 || !ok2 {
		return false, "", ""
	}
	if sb != sa {
		return true, sa, fmt.Sprintf("the run's branch changes this Mission's status in commandem.toml (%s to %s)", sb, sa)
	}
	return false, "", "the run's branch does not change this Mission's status in commandem.toml"
}

func failureSummary(in Inputs, d Debrief) []string {
	lines := []string{}
	add := func(s string) { lines = append(lines, Clip(s, maxLine)) }
	rc, run := in.Receipt, in.Run
	switch d.Result.Phase {
	case "failed", "killed":
		s := "Run " + d.Result.Phase
		if d.Result.Reason != "" {
			s += " (reason: " + d.Result.Reason + ")"
		}
		add(s)
	}
	if d.Result.StoppedBy == "budget_cap" {
		cap := "the budget cap (not recorded on the run)"
		if d.Cost.CapUSD > 0 {
			cap = fmt.Sprintf("the $%.2f budget cap", d.Cost.CapUSD)
		}
		spend := "spend not reported"
		if d.Cost.State == "reported" {
			spend = fmt.Sprintf("$%.2f reported spent", d.Cost.USD)
		}
		add("Stopped at " + cap + "; " + spend)
		if d.Cost.Note != "" {
			add(d.Cost.Note)
		}
	}
	if run != nil && run.Err != "" && (d.Result.Phase == "failed" || d.Result.Phase == "killed") {
		add("Recorded error: " + run.Err)
	}
	if rc != nil && rc.Reason == "blocked" {
		s := "The agent declared the goal blocked"
		if rc.BlockedNote != "" {
			s += ": " + rc.BlockedNote
		}
		add(s)
	}
	switch d.Gate.State {
	case "failed":
		add("Gate " + nonEmpty(d.Gate.Name, "(unnamed)") + " did not pass: " + d.Gate.Evidence)
	case "vacuous":
		add("Gate passed, but on a branch with no changes, so it did not check this work")
	case "unknown":
		if d.Gate.Evidence != "" {
			add("Gate result inconclusive: " + d.Gate.Evidence)
		}
	}
	if rc != nil {
		if rc.VerifyFails > 0 && d.Gate.State != "failed" {
			add(fmt.Sprintf("The verify command rejected the run %d time(s) along the way", rc.VerifyFails))
		}
		if rc.TestsRestored > 0 {
			add(fmt.Sprintf("%d test file(s) the gate scores were restored after the run edited them", rc.TestsRestored))
		}
		if rc.Graded == "fail" {
			add("Checks on the branch failed: " + rc.GradeDetail)
		}
		if len(rc.ReadOnlyDivergence) > 0 {
			add("A read-only run diverged: " + strings.Join(rc.ReadOnlyDivergence, ", "))
		}
	}
	if len(lines) > 0 && len(d.Changes.TouchedRules) > 0 {
		add(fmt.Sprintf("The run's diff touches %d rule file(s), see touched_rules", len(d.Changes.TouchedRules)))
	}
	return lines
}

func nonEmpty(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

func buildNext(in Inputs, d Debrief) []Next {
	run := in.Run
	next := []Next{}
	ref, refOK := roadmap.ParseRef(d.MissionRef)
	idx, resolved := -1, false
	var mi registry.Mission
	if refOK && in.MissionsFound {
		if i, ok := ref.Resolve(in.Missions); ok {
			idx, resolved, mi = i, true, in.Missions[i]
		}
	}
	mproj := nonEmpty(in.MissionProject, ref.Project)
	// A name or ref starting with "-" would parse as a flag; refuse it.
	flagLike := strings.HasPrefix(mproj, "-") || strings.HasPrefix(d.Project, "-") || strings.HasPrefix(d.MissionRef, "-")

	setStatus := func(id, label, status, effects string) Next {
		n := Next{ID: id, Label: label, SideEffects: effects, Surface: "cli", Argv: []string{}}
		switch {
		case d.MissionRef == "":
			n.UnavailableReason = "run is not linked to a Mission"
		case !resolved:
			n.UnavailableReason = "the Mission cannot be resolved"
		case mi.Status == status:
			n.UnavailableReason = "Mission is already " + status
		case flagLike || mi.Id == "":
			n.UnavailableReason = "the project name or Mission id cannot be passed safely"
		default:
			n.Available = true
			// --expect-id makes the positional index safe if the roadmap
			// changed between this debrief and the click.
			n.Argv = []string{"commandem", "roadmap", mproj, "--set", strconv.Itoa(idx + 1), "--expect-id", mi.Id, "--status", status}
		}
		return n
	}

	doneEffects := "Sets the Mission status to done in commandem.toml. A Mission with a linked GitHub issue closes that issue when roadmap sync next runs (it also runs automatically after roadmap edits)."
	if resolved && mi.Issue > 0 {
		doneEffects = fmt.Sprintf("Sets the Mission status to done in commandem.toml. This Mission is linked to GitHub issue #%d, which roadmap sync will close (it also runs automatically after roadmap edits).", mi.Issue)
	}
	if d.Gate.State != "passed" {
		doneEffects += " No passing gate backs this run (" + d.Gate.State + ")."
	}
	next = append(next, setStatus("mark_done", "Mark Mission done", "done", doneEffects))

	// retry: exactly the conditions the retry verb enforces.
	retry := Next{ID: "retry", Label: "Retry with the same settings", Surface: "cli", Argv: []string{},
		SideEffects: retryEffects(d.Cost.CapUSD)}
	switch {
	case run == nil:
		retry.UnavailableReason = "no run record to copy"
	case in.RunFromArchive:
		retry.UnavailableReason = "this run's record exists only in the archive; retry works on runs still in the queue"
	case run.Phase != agents.Failed && run.Phase != agents.Killed:
		retry.UnavailableReason = "only failed or killed runs can be retried"
	case run.Node != "":
		retry.UnavailableReason = "fleet-node runs must be retried on their node"
	case run.Kind != "":
		retry.UnavailableReason = run.Kind + " runs must be dispatched again from their original orchestration"
	case run.Project == "" || run.Task == "":
		retry.UnavailableReason = "run has no recorded project or task"
	default:
		retry.Available, retry.Argv = true, []string{"commandem", "retry", "--run", d.RunID}
	}
	next = append(next, retry)

	nt := Next{ID: "new_task", Label: "Stage a new task with a tighter brief", Surface: "cli", Argv: []string{},
		SideEffects: "Stages a queued run for the project; nothing starts until the runner. Not directly runnable: argv is the command without the task text, which a person must write and append as the last argument.",
		NeedsInput:  "task text, appended as the last argument", Runnable: false}
	switch {
	case d.Project == "":
		nt.UnavailableReason = "run has no recorded project"
	case flagLike:
		nt.UnavailableReason = "the project name or Mission ref cannot be passed safely"
	default:
		nt.Available = true
		nt.Argv = []string{"commandem", "enqueue"}
		if d.MissionRef != "" && resolved {
			nt.Argv = append(nt.Argv, "--mission", d.MissionRef)
		}
		nt.Argv = append(nt.Argv, "--", d.Project)
	}
	next = append(next, nt)

	next = append(next, setStatus("park", "Park the Mission (later)", "later",
		"Sets the Mission status to later in commandem.toml. It does not close a linked GitHub issue."))

	for _, id := range []string{"merge", "discard"} {
		n := Next{ID: id, Surface: "app", Argv: []string{}}
		if id == "merge" {
			n.Label = "Review and merge the branch"
			n.SideEffects = "Opens Branch Review in the app; a merge lands the branch in the project's main checkout and fires that repo's post-merge hook."
		} else {
			n.Label = "Discard the branch"
			n.SideEffects = "Opens Branch Review in the app; discarding deletes the branch and its commits."
		}
		switch {
		case d.Changes.Branch == "":
			n.UnavailableReason = "this run has no isolated branch"
		case branchGone(d):
			n.UnavailableReason = "branch " + d.Changes.Branch + " no longer exists"
		case !d.branchConfirmed:
			n.UnavailableReason = "the branch could not be confirmed to exist (project not inspectable)"
		case d.Result.Phase != "done" && id == "merge":
			n.UnavailableReason = "only a finished run's branch is offered for merge"
		default:
			n.Available = true
		}
		next = append(next, n)
	}

	rp := Next{ID: "replay", Label: "Replay what happened", Surface: "cli", SideEffects: "Read-only.", Argv: []string{"commandem", "replay", d.RunID}, Available: d.RunID != ""}
	next = append(next, rp)
	for i := range next {
		next[i].Runnable = next[i].Available && next[i].Surface == "cli" && next[i].NeedsInput == ""
	}
	return next
}

func branchGone(d Debrief) bool {
	for _, m := range d.Evidence.Missing {
		if strings.HasPrefix(m, "branch "+d.Changes.Branch+" no longer exists") {
			return true
		}
	}
	return false
}

// jsonNum reads one numeric key from a struct's JSON form. The budget-cap
// fields (cumulative_usd, max_budget_usd, spent_usd, unreported_turns) are
// read by key so this compiles with or without the struct fields that carry
// them; an absent key is 0.
func jsonNum(v any, key string) float64 {
	if v == nil {
		return 0
	}
	b, err := json.Marshal(v)
	if err != nil {
		return 0
	}
	var m map[string]json.RawMessage
	if json.Unmarshal(b, &m) != nil {
		return 0
	}
	var f float64
	if raw, ok := m[key]; ok && json.Unmarshal(raw, &f) == nil {
		return f
	}
	return 0
}

func buildCost(rc *agents.Receipt, run *agents.AgentRun) Cost {
	return costFrom(rc, rc, run)
}

// costFrom takes the receipt and run as values to read budget keys from, so
// tests can supply those keys on a branch whose structs do not declare them.
func costFrom(rc *agents.Receipt, rcX, runX any) Cost {
	c := Cost{State: "not_reported"}
	if rc != nil {
		if rc.Kind != "runner" {
			t := rc.Turns
			c.Turns = &t
		}
		if rc.CostUSD > 0 {
			c.State, c.USD = "reported", rc.CostUSD
		}
	}
	// A capped run's receipt carries the run's TOTAL spend; per-receipt
	// cost_usd only covers one stretch of it.
	if cum := jsonNum(rcX, "cumulative_usd"); cum > 0 {
		c.State, c.USD = "reported", cum
	} else if spent := jsonNum(runX, "spent_usd"); spent > 0 {
		c.State, c.USD = "reported", spent
	}
	c.CapUSD = jsonNum(runX, "max_budget_usd")
	if c.CapUSD == 0 {
		c.CapUSD = jsonNum(rcX, "budget_cap_usd")
	}
	if c.State == "not_reported" && rc != nil {
		est := codexprice.Estimate(rc.Agent, rc.Model, rc.ActualModel, rc.InTokens, rc.InCachedTokens, rc.OutTokens)
		c.EstUSD, c.EstBasis, c.EstState = est.USD, est.Basis, est.State
	}
	c.UnreportedTurns = int(jsonNum(runX, "unreported_turns"))
	if c.UnreportedTurns > 0 {
		c.Note = fmt.Sprintf("cost not fully reported: %d turn(s) reported no cost, so the total may be low", c.UnreportedTurns)
	}
	return c
}

func retryEffects(cap float64) string {
	e := "Stages a NEW queued run copying this run's task and settings. The Mission link is dropped. Nothing starts until the runner. The brief cannot be changed."
	if cap > 0 {
		e += fmt.Sprintf(" The $%.2f budget cap is kept, with a fresh budget (earlier spend is not carried over).", cap)
	}
	return e
}

// recordedCheck is the check a receipt says its run was configured with. A
// receipt without the fields (every receipt written before they existed) is
// unrecorded: absence is unknown, never "none".
type recordedChk struct {
	kinds   []string
	label   string
	outcome string
	set     bool
}

func recordedCheck(rc *agents.Receipt) recordedChk {
	k := strings.TrimSpace(rc.CheckKind)
	if k == "" {
		return recordedChk{}
	}
	c := recordedChk{set: true, label: rc.CheckLabel}
	switch rc.CheckOutcome {
	case agents.CheckPassed, agents.CheckFailed, agents.CheckNotRun:
		c.outcome = rc.CheckOutcome
	}
	if k == agents.CheckNone {
		return c
	}
	for _, t := range strings.Split(k, ",") {
		switch t {
		case agents.CheckCommand, agents.CheckURL, agents.CheckUntil, agents.CheckGate:
			c.kinds = append(c.kinds, t)
		default:
			// An unrecognised kind from a newer writer: treat the whole
			// record as unrecorded rather than guess.
			return recordedChk{}
		}
	}
	return c
}

func (c recordedChk) known() bool      { return c.set }
func (c recordedChk) none() bool       { return c.set && len(c.kinds) == 0 }
func (c recordedChk) configured() bool { return len(c.kinds) > 0 }

func (c recordedChk) has(kind string) bool {
	for _, k := range c.kinds {
		if k == kind {
			return true
		}
	}
	return false
}

// source names the gate source truthfully when the receipt says what ran; a
// URL-only check is verify_url, never verify_command. fallback is returned
// when nothing is recorded.
func (c recordedChk) source(fallback string) string {
	if !c.configured() {
		return fallback
	}
	switch {
	case c.has(agents.CheckCommand):
		return "verify_command"
	case c.has(agents.CheckURL):
		return "verify_url"
	case c.has(agents.CheckUntil):
		return "until_command"
	}
	return fallback
}

func (c recordedChk) name(fallback string) string {
	if !c.configured() {
		return fallback
	}
	var n []string
	for _, k := range c.kinds {
		switch k {
		case agents.CheckCommand:
			n = append(n, "verify command")
		case agents.CheckURL:
			n = append(n, "browser check (--verify-url)")
		case agents.CheckUntil:
			n = append(n, "--until command")
		case agents.CheckGate:
			n = append(n, "outcome gate")
		}
	}
	return strings.Join(n, " + ")
}

func (c recordedChk) describe() string {
	d := c.name("check")
	if c.label != "" {
		d += " (" + c.label + ")"
	}
	return d
}

// sortedUnique returns the distinct non-empty values in order, or nil.
func sortedUnique(values []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, v := range values {
		if v != "" && !seen[v] {
			seen[v] = true
			out = append(out, v)
		}
	}
	sort.Strings(out)
	return out
}
