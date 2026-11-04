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
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/CommandemAI/commandem/internal/agents"
	"github.com/CommandemAI/commandem/internal/gatecontract"
	"github.com/CommandemAI/commandem/internal/registry"
	"github.com/CommandemAI/commandem/internal/roadmap"
	"github.com/CommandemAI/commandem/internal/secrets"
)

// SchemaVersion is the additive-only version of the JSON contract.
const SchemaVersion = 1

// Closed vocabularies that cross to Swift/web/iOS (pinned in contract/vocab.json).
var (
	GateStates      = []string{"passed", "failed", "vacuous", "none", "unknown"}
	GateSources     = []string{"outcome_gate", "verify_command", "grade", "none", "unknown"}
	ChangeStates    = []string{"known", "none", "unknown"}
	EvidenceStates  = []string{"recorded", "incomplete", "unknown"}
	StoppedByValues = []string{"goal", "gate", "turn_cap", "budget_cap", "kill", "error", "unknown"}
	NextIDs         = []string{"mark_done", "retry", "new_task", "park", "merge", "discard", "replay"}
	TriState        = []string{"yes", "no", "unknown"}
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
	// outcome_gate | verify_command | grade | none | unknown (additive).
	Source string `json:"source"`
	Name   string `json:"name"`
	// Evidence is a short, redacted, bounded sentence from the gate record.
	Evidence string `json:"evidence"`
	// EvidenceAgeSeconds is seconds since the gate result was recorded; 0
	// when no recorded time exists (State tells you whether there is a gate).
	EvidenceAgeSeconds int64 `json:"evidence_age_seconds"`
}

type Changes struct {
	State        string   `json:"state"`
	Branch       string   `json:"branch"`
	Files        int      `json:"files"`
	Insertions   int      `json:"insertions"`
	Deletions    int      `json:"deletions"`
	LeftDirty    string   `json:"left_dirty"`
	TouchedRules []string `json:"touched_rules"`
}

type Cost struct {
	State string  `json:"state"` // reported | not_reported
	USD   float64 `json:"usd"`
	Turns int     `json:"turns"`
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
}

type Debrief struct {
	SchemaVersion  int      `json:"schema_version"`
	RunID          string   `json:"run_id"`
	Project        string   `json:"project"`
	Kind           string   `json:"kind"`
	MissionRef     string   `json:"mission_ref"`
	AskedFor       AskedFor `json:"asked_for"`
	Who            Who      `json:"who"`
	StartedAt      string   `json:"started_at"`
	EndedAt        string   `json:"ended_at"`
	DurationSecond int64    `json:"duration_seconds"`
	Result         Result   `json:"result"`
	Gate           Gate     `json:"gate"`
	Changes        Changes  `json:"changes"`
	Cost           Cost     `json:"cost"`
	Mission        Mission  `json:"mission"`
	Evidence       Evidence `json:"evidence"`
	FailureSummary []string `json:"failure_summary"`
	Next           []Next   `json:"next"`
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

	// Identity and request.
	if run != nil {
		d.RunID, d.Project, d.Kind, d.MissionRef = run.RunID, run.Project, run.Kind, run.MissionRef
		d.AskedFor.Task = Clip(run.Task, maxTask)
		d.Who = Who{Agent: run.Agent, Model: run.Model, Effort: run.Effort, Account: run.Account}
	}
	if rc != nil {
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
	terminal := phase == "done" || phase == "failed" || phase == "killed"

	// Evidence gaps about the run/receipt themselves.
	switch {
	case run == nil:
		missing = append(missing, "no run record (the queue entry may have been pruned); built from the receipt alone")
	case !terminal:
		missing = append(missing, fmt.Sprintf("run is %s and has not finished; the outcome is not recorded yet", phase))
	}
	if in.ReceiptsErr != nil {
		missing = append(missing, "receipts log unreadable: "+Clip(in.ReceiptsErr.Error(), 120))
	} else if rc == nil && (run == nil || terminal) {
		missing = append(missing, "no receipt for this run (receipts cover unattended runs only, and old ones are capped out of the log)")
	}
	if in.AuditErr != nil {
		missing = append(missing, "policy audit log unreadable: "+Clip(in.AuditErr.Error(), 120))
	}

	d.Gate = buildGate(in, rc, run, terminal, &missing)
	d.Changes = buildChanges(in, rc, run, &missing)
	d.Cost = Cost{State: "not_reported"}
	if rc != nil {
		d.Cost.Turns = rc.Turns
		if rc.CostUSD > 0 {
			d.Cost.State, d.Cost.USD = "reported", rc.CostUSD
		}
	}
	d.Mission = buildMission(in, d.Gate.State, d.Gate.Source == "outcome_gate" || d.Gate.Source == "verify_command", &d)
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
	return d
}

func stoppedBy(reason string, run *agents.AgentRun) string {
	switch reason {
	case "sentinel":
		return "goal"
	case "verified", "until":
		return "gate"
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

	// 1. The outcome gate: a contract-shaped result on the receipt.
	if rc != nil && rc.Gate != nil {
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
		at := gr.FinishedAt
		if at.IsZero() {
			at = rc.FinishedAt
		}
		if !at.IsZero() && in.Now.After(at) {
			g.EvidenceAgeSeconds = int64(in.Now.Sub(at).Seconds())
		}
		return g
	}

	if rc == nil {
		if configured && terminal {
			*missing = append(*missing, "a gate was configured but there is no receipt to hold its result")
			return set("unknown", "unknown", "", "a gate was configured; no receipt records its result")
		}
		if run == nil {
			return set("unknown", "unknown", "", "")
		}
		if !configured && terminal {
			return g // run record shows nothing was configured
		}
		return g
	}

	age := func() {
		if !rc.FinishedAt.IsZero() && in.Now.After(rc.FinishedAt) {
			g.EvidenceAgeSeconds = int64(in.Now.Sub(rc.FinishedAt).Seconds())
		}
	}
	// 2. Receipts written before outcome gates existed. Facts the autopilot
	// loop records: Reason "verified" is set ONLY when the --verify command
	// passed; "sentinel" is set ONLY when no verify command was configured;
	// VerifyFails counts verify (or reviewer) rejections; "until" means the
	// --until goal command passed.
	switch {
	case rc.VacuousVerify:
		age()
		return set("vacuous", "verify_command", "verify command", "the verify command passed on a branch with no changes")
	case rc.Reason == "verified":
		age()
		return set("passed", "verify_command", "verify command", "the run ended because the verify command passed")
	case rc.VerifyFails > 0:
		age()
		return set("failed", "verify_command", "verify command",
			fmt.Sprintf("the verify check rejected the run %d time(s) and it never passed (the count can include reviewer rejections)", rc.VerifyFails))
	case rc.Reason == "until":
		age()
		return set("passed", "verify_command", "--until command", "the run ended because the --until goal command passed")
	}
	// 3. The post-run check_command grade of the branch (repository health,
	// not a deliverable gate; never backs a Mission).
	switch strings.ToLower(rc.Graded) {
	case "pass", "passed":
		age()
		return set("passed", "grade", "check command", "repository checks passed on the branch (repo health, not a check of this task's deliverable)")
	case "fail", "failed":
		age()
		return set("failed", "grade", "check command", "repository checks failed on the branch: "+rc.GradeDetail)
	}
	// 4. Nothing recorded as checking the work. Say none only when that is
	// established; otherwise unknown.
	switch {
	case rc.Reason == "sentinel":
		return g // the loop only ends this way with no verify command set
	case run == nil:
		return set("unknown", "unknown", "", "the run's settings are gone, so whether a verify command was configured cannot be told")
	case configured:
		return set("unknown", "unknown", "", "a gate or verify command was configured but the run ended before one was recorded as run")
	}
	return g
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
		if IsRulePath(f.Path) && len(c.TouchedRules) < maxRuleList {
			c.TouchedRules = append(c.TouchedRules, Clip(f.Path, 160))
		}
	}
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
	p = strings.TrimPrefix(strings.ReplaceAll(p, "\\", "/"), "./")
	base := p
	if i := strings.LastIndex(p, "/"); i >= 0 {
		base = p[i+1:]
	}
	switch base {
	case "commandem.toml", "policy.toml", ".pre-commit-config.yaml":
		return true
	}
	for _, pre := range []string{
		".commandem/", ".claude/settings", ".claude/hooks/", ".codex/config.toml", ".codex/hooks",
		".gemini/settings", ".githooks/", ".husky/", "scripts/git-hooks/", ".git/hooks/",
	} {
		if strings.HasPrefix(p, pre) || strings.Contains(p, "/"+pre) {
			return true
		}
	}
	return false
}

func buildMission(in Inputs, gateState string, gateBacks bool, d *Debrief) Mission {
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
				m.BackedByGate = "no"
				if gateState == "passed" && gateBacks {
					m.BackedByGate = "yes"
				}
			}
		}
	} else {
		notes = append(notes, "status changes are not timestamped; a roadmap edit made outside the run's own branch cannot be detected")
	}
	m.Note = strings.Join(notes, "; ")
	return m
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

	setStatus := func(id, label, status, effects string) Next {
		n := Next{ID: id, Label: label, SideEffects: effects, Surface: "cli", Argv: []string{}}
		switch {
		case d.MissionRef == "":
			n.UnavailableReason = "run is not linked to a Mission"
		case !resolved:
			n.UnavailableReason = "the Mission cannot be resolved"
		case mi.Status == status:
			n.UnavailableReason = "Mission is already " + status
		default:
			n.Available = true
			n.Argv = []string{"commandem", "roadmap", mproj, "--set", strconv.Itoa(idx + 1), "--status", status}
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
		SideEffects: "Stages a NEW queued run copying this run's task and settings. Nothing starts until the runner. The brief cannot be changed."}
	switch {
	case run == nil:
		retry.UnavailableReason = "no run record to copy"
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

	nt := Next{ID: "new_task", Label: "Stage a new task with a tighter brief", Surface: "cli",
		SideEffects: "Stages a queued run for the project; nothing starts until the runner.", NeedsInput: "task"}
	if d.Project == "" {
		nt.Argv = []string{}
		nt.UnavailableReason = "run has no recorded project"
	} else {
		nt.Available = true
		nt.Argv = []string{"commandem", "enqueue", d.Project, "<new task text>"}
		if d.MissionRef != "" && resolved {
			nt.Argv = append(nt.Argv, "--mission", d.MissionRef)
		}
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
		case d.Result.Phase != "done" && id == "merge":
			n.UnavailableReason = "only a finished run's branch is offered for merge"
		default:
			n.Available = true
		}
		next = append(next, n)
	}

	rp := Next{ID: "replay", Label: "Replay what happened", Surface: "cli", SideEffects: "Read-only.", Argv: []string{"commandem", "replay", d.RunID}, Available: d.RunID != ""}
	next = append(next, rp)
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
