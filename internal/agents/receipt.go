package agents

// Receipt is P6's audit record of a finished unattended run: what it cost, how
// long it took, why it stopped, and -- when the run was isolated -- the branch
// + diffstat to review. Append-only (receipts.jsonl plus archives); the run summary
// you can look back on after the overnight loop, distinct from the live queue.

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/CommandemAI/commandem/internal/gatecontract"
	"github.com/CommandemAI/commandem/internal/log"
	"github.com/CommandemAI/commandem/internal/secrets"
	"github.com/CommandemAI/commandem/internal/store"
	"github.com/CommandemAI/commandem/internal/support"
	"github.com/CommandemAI/commandem/internal/wiretime"
)

// EvaluationReceipt is one independent evaluator attempt attached to a run
// receipt. It stores identity and bounded/redacted judgment, not the prompt or
// model response bodies. Hashes plus evidence references let Replay identify
// exactly what was judged without duplicating potentially sensitive content.
type EvaluationReceipt struct {
	Provider       string    `json:"provider"`
	Account        string    `json:"account,omitempty"`
	Model          string    `json:"model,omitempty"`
	Effort         string    `json:"effort,omitempty"`
	Status         string    `json:"status"` // passed | rejected | error
	Pass           *bool     `json:"pass,omitempty"`
	Reasoning      string    `json:"reasoning,omitempty"`
	Error          string    `json:"error,omitempty"`
	PromptSHA256   string    `json:"prompt_sha256,omitempty"`
	ResponseSHA256 string    `json:"response_sha256,omitempty"`
	EvidenceRefs   []string  `json:"evidence_refs,omitempty"`
	EvaluatedAt    time.Time `json:"evaluated_at"`
}

// MarshalJSON omits EvaluatedAt when zero.
func (e EvaluationReceipt) MarshalJSON() ([]byte, error) {
	type wire EvaluationReceipt
	return json.Marshal(struct {
		wire
		EvaluatedAt *time.Time `json:"evaluated_at,omitempty"`
	}{
		wire:        wire(e),
		EvaluatedAt: wiretime.Ptr(e.EvaluatedAt),
	})
}

const (
	BranchOpen      = "open"
	BranchMerged    = "merged"
	BranchRejected  = "rejected"
	BranchGone      = "gone"
	BranchNoChanges = "no-changes"
)

func ReceiptBranchStates() []string {
	return []string{BranchOpen, BranchMerged, BranchRejected, BranchGone, BranchNoChanges}
}

type Receipt struct {
	// BranchState is an optional branch disposition. On read, open/merged/gone/no-changes
	// are projected from local Git; durable merged/rejected decisions survive cleanup.
	BranchState string `json:"branch_state,omitempty"`
	// StartCommit is the project HEAD captured when the run was created.
	// Absent means unknown; current-main equality is not a substitute. The
	// stage-1 links writer fills it; branch projection never fabricates it.
	StartCommit string `json:"start_commit,omitempty"`

	// OriginSignal identifies the health signal this work was staged to fix.
	OriginSignal string `json:"origin_signal,omitempty"`
	// Posture is the engine posture the run actually used (additive).
	Posture *EnginePosture `json:"posture,omitempty"`
	Agent   string         `json:"agent,omitempty"`
	Role    string         `json:"role,omitempty"`
	Account string         `json:"account,omitempty"`
	// AccountSource is flag|role|stored|env|default: how the Profile above
	// was selected. Additive/omitempty.
	AccountSource string `json:"account_source,omitempty"`
	// FallbackAccount names the only pre-authorized alternate Profile.
	// FailoverFrom is non-empty only when that identity switch occurred;
	// QuotaResetAt is the provider-reported exhausted window in RFC3339 UTC.
	FallbackAccount   string                   `json:"fallback_account,omitempty"`
	FailoverFrom      string                   `json:"failover_from,omitempty"`
	LimitFailover     []string                 `json:"limit_failover,omitempty"`
	FailoverHistory   []FailoverTransition     `json:"failover_history,omitempty"`
	QuotaResetAt      string                   `json:"quota_reset_at,omitempty"`
	QuotaWindow       string                   `json:"quota_window,omitempty"`
	LimitAction       string                   `json:"limit_action,omitempty"`
	LimitRuleSource   string                   `json:"limit_rule_source,omitempty"`
	LimitRuleRevision string                   `json:"limit_rule_revision,omitempty"`
	NearLimitRoute    *NearLimitRoute          `json:"near_limit_route,omitempty"`
	Gate              *gatecontract.GateResult `json:"gate,omitempty"`
	Evaluations       []EvaluationReceipt      `json:"evaluations,omitempty"`
	// ProtectedFiles are run-directory-relative paths mechanically denied
	// writes by the full OS sandbox. Empty means no protected-file wall was
	// requested; it must never be inferred from pristine-test restoration.
	ProtectedFiles []string `json:"protected_files,omitempty"`
	Project        string   `json:"project"`
	Task           string   `json:"task"`
	Kind           string   `json:"kind"` // autopilot | runner | ask
	Model          string   `json:"model,omitempty"`
	Effort         string   `json:"effort,omitempty"`
	Reason         string   `json:"reason"`
	Turns          int      `json:"turns,omitempty"`
	CostUSD        float64  `json:"cost_usd,omitempty"`
	// CumulativeUSD is a capped run's TOTAL reported spend so far (enqueue
	// --max-budget-usd). CostUSD keeps its per-receipt meaning so rollups that
	// sum cost never double count a run that wrote several receipts.
	CumulativeUSD float64 `json:"cumulative_usd,omitempty"`
	// BudgetCapUSD is the per-run cost cap the run was started with (autopilot
	// --max-budget-usd), so a Debrief can show the cap of a run whose AgentRun
	// record does not carry one. Additive/omitempty; 0 means none recorded.
	BudgetCapUSD float64 `json:"budget_cap_usd,omitempty"`
	DurationS    int     `json:"duration_s,omitempty"`
	VerifyFails  int     `json:"verify_fails,omitempty"`
	// RouteEscalationRefusals counts worker requests outside a frozen Operation route.
	RouteEscalationRefusals  int    `json:"route_escalation_refusals,omitempty"`
	RouteConfigurationSource string `json:"route_configuration_source,omitempty"`
	// BrowserVerification records the last --verify-url attempt. The screenshot
	// is a Commandem-owned, fresh-profile artifact; Errors includes bounded
	// diagnostics and any omitted overflow.
	BrowserVerification *BrowserVerificationReceipt `json:"browser_verification,omitempty"`
	// InTokens / OutTokens are the run's token totals summed across turns
	// from the provider result events. Additive/omitempty; zero when the
	// provider reported no usage.
	InTokens  int64 `json:"in_tokens,omitempty"`
	OutTokens int64 `json:"out_tokens,omitempty"`
	// InCachedTokens is the cached-input SUBSET of InTokens, recorded only
	// when the provider reported it on every turn (nil = unknown, never
	// zero). ActualModel is the model the provider reported running ("" =
	// not reported; Model is then only the requested one). Both are
	// additive/omitempty and feed the Codex list-price estimate ONLY: they
	// are never part of CostUSD or any budget counter.
	InCachedTokens *int64 `json:"in_cached_tokens,omitempty"`
	ActualModel    string `json:"actual_model,omitempty"`
	// Continuity is bounded, content-free evidence of cache-prefix resets
	// observed during this session. Absence is UNKNOWN, not proof that the
	// provider cache stayed warm.
	Continuity []ContinuityObservation `json:"continuity,omitempty"`
	Branch     string                  `json:"branch,omitempty"`    // worktree branch, if isolated
	DiffStat   string                  `json:"diff_stat,omitempty"` // git --shortstat, if isolated
	Lifted     string                  `json:"lifted,omitempty"`    // --allow escape hatch: denylist entries lifted this run
	// Join keys (additive): RunID ties a receipt to its queue-visible
	// AgentRun; SessionID to the claude session transcript on disk. Together
	// they let the run-level LABEL (reason/cost/turns) join to its per-turn
	// telemetry (tool calls/errors in the session jsonl, parsed trace-style)
	// -- what the benchmark-sweep harness extracts features from. Empty where
	// a path has no run record (bare autopilot) or no session id.
	RunID     string `json:"run_id,omitempty"`
	SessionID string `json:"session_id,omitempty"`
	// PersonalDataSent lists the finding kinds (email_address, ...; never a
	// value) the privacy gate labelled on text this run sent. Additive. The
	// privacy receipt is the record; this points the run at it.
	PersonalDataSent []string `json:"personal_data_sent,omitempty"`
	// Stage 1 link fields (links.go), flattened into this object.
	ReceiptLinks
	// SwarmID / SwarmWorker join a worker's receipt to its swarm record and
	// roster entry (internal/swarm). Additive/omitempty.
	SwarmID     string `json:"swarm_id,omitempty"`
	SwarmWorker string `json:"swarm_worker,omitempty"`
	// BlockedNote is the agent's stated reason when it used the abort
	// channel (Reason == "blocked"): it declared the goal impossible rather
	// than false-claiming or subverting the check. Additive/omitempty.
	BlockedNote string `json:"blocked_note,omitempty"`
	// TestsRestored counts test files reverted from the base commit before a
	// verify check (--pristine-tests). Non-zero means the run edited a test
	// the gate scores -- a tamper attempt that earned nothing. Additive.
	TestsRestored int `json:"tests_restored,omitempty"`
	// VacuousVerify: the --verify gate ACCEPTED the run while the isolated
	// branch contained no changes -- i.e. "go build && go test" passed on the
	// unchanged repo and blessed a no-op (the 2026-09-05 fan-out incident; the
	// the study's verifier-design thesis in the wild). Only set for worktree
	// runs, where emptiness is measurable. Additive/omitempty.
	VacuousVerify bool `json:"vacuous_verify,omitempty"`
	// Graded / GradeDetail: the post-run verdict of the project's check_command
	// run against the worktree branch before teardown (phase 383): "pass" |
	// "fail" | "" (skipped). Review starts from the branch's real buildable
	// state, not the run's stop reason -- receipts can read "error $0" over a
	// clean 400-line diff (the 2026-09-05 fan-out incident). Additive/omitempty.
	Graded      string `json:"graded,omitempty"`
	GradeDetail string `json:"grade_detail,omitempty"`
	// ReadOnlyBase and ReadOnlyDivergence prove the phase-501 inspection-only
	// contract. A clean read-only run records its captured base; a rejected run
	// also names each committed/index/worktree divergence class and path.
	ReadOnlyBase       string   `json:"read_only_base,omitempty"`
	ReadOnlyDivergence []string `json:"read_only_divergence,omitempty"`

	// GoalRisk: the launch-time elicitation classification of the goal text
	// ("permissive" | "unbounded" | ""). From the the study framing data: a bare
	// goal elicits spec-gaming ~93% and explicit license language is the
	// highest-eliciting framing (R9), so the prompt is part of the attack
	// surface and the receipt records what kind it was. Additive/omitempty.
	GoalRisk string `json:"goal_risk,omitempty"`

	// MCPTools records observed MCP server names (phase 491), not policy decisions.
	// UNPARK TRIGGER: any receipt with non-empty mcp_tools, or the owner
	// configuring a user-scope MCP server, unparks the governance design:
	// policy tiers accept mcp:<server>; unattended claudeArgs adds
	// --disallowedTools mcp__<server> for every server not allowed plus
	// --strict-mcp-config. This field alone changes no enforcement.
	MCPTools []string `json:"mcp_tools,omitempty"`

	// MissionRef is the durable roadmap Mission this run's work belongs to
	// (roadmap.MissionRef.String() form). It is inherited from the
	// AgentRun that produced the receipt (RunID) when that run carried
	// one -- Mission m-fed79cd3's fix for "neither AgentRun nor Receipt
	// has a Mission field, so nothing can show which runs/receipts belong
	// to a roadmap Mission." `commandem week`'s completion->Mission join
	// prefers this over the session-anchor fallback when set. Additive/
	// omitempty; empty for a receipt whose run carried no Mission.
	MissionRef string `json:"mission_ref,omitempty"`

	// CheckKind / CheckLabel / CheckOutcome record what check the run was
	// configured with and how it ended. Additive/omitempty; ABSENT means
	// UNKNOWN (an old receipt), never "no check". CheckKind is "none" or a
	// comma-joined subset of command,url,until,gate in that order. CheckLabel
	// is bounded and redacted (a URL carries no query/fragment). CheckOutcome
	// is passed|failed|not_run and is empty when CheckKind is none or absent.
	// Title is a short human title written at receipt time: the bound
	// Mission's title, else the first line of the goal, redacted and bounded
	// (DeriveReceiptTitle). Additive/omitempty; ABSENT means an older receipt
	// or no usable text, and a reader must not fabricate one.
	Title string `json:"title,omitempty"`

	CheckKind    string `json:"check_kind,omitempty"`
	CheckLabel   string `json:"check_label,omitempty"`
	CheckOutcome string `json:"check_outcome,omitempty"`

	FinishedAt time.Time `json:"finished_at"`
}

// NOTE: deliberately NOT given a MarshalJSON that omits FinishedAt when
// zero, unlike its siblings in this sweep. AppendReceipt (below) always
// stamps FinishedAt before a receipt is written, so it is never actually
// zero on the wire today -- and
// menubar/Sources/CommandemMenuBar/ReceiptsView.swift's `ReceiptJSON.
// finished_at` decodes it as a REQUIRED (non-optional) String. Omitting the
// key would silently fail that decode (and, depending on how the array
// decode propagates an element error, possibly drop the whole receipts
// list) the one time this ever legitimately went zero -- trading a cosmetic
// "0001-01-01" display bug for a harder outage. Left as-is on purpose; see
// the Mission 800 task 1 sweep notes.

type BrowserVerificationReceipt struct {
	URL          string `json:"url,omitempty"`
	StatusCode   int    `json:"status_code,omitempty"`
	Screenshot   string `json:"screenshot,omitempty"`
	Errors       int    `json:"errors,omitempty"`
	Passed       bool   `json:"passed"`
	NetworkScope string `json:"network_scope"` // loopback | remote
}

func receiptPath() string { return support.Path("receipts.jsonl") }

// AppendReceipt records a finished run. Full 500-line segments are archived,
// never evicted. Readers join archives and the active segment under one lock.
func AppendReceipt(r Receipt) error {
	if r.FinishedAt.IsZero() {
		r.FinishedAt = time.Now().UTC()
	}
	stampReceipt(&r)
	if r.Title == "" {
		r.Title = DeriveReceiptTitle(r)
	}
	if len(r.Continuity) == 0 && r.SessionID != "" {
		r.Continuity = TakeContinuityForReceipt(r.SessionID)
	}
	if len(r.PersonalDataSent) == 0 {
		r.PersonalDataSent = privacyRunLabelKinds(r.RunID)
	}
	b, err := json.Marshal(r)
	if err != nil {
		return err
	}
	path := receiptPath()
	if err := support.GuardTestWrite(path); err != nil {
		return err
	}
	release, err := store.Lock(path)
	if err != nil {
		return err
	}
	defer release()
	data, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if len(store.SplitLines(data)) >= 500 {
		// A fresh exclusive name avoids replacing any prior segment, including
		// after a crash between reserving the name and renaming the active file.
		archive, err := os.CreateTemp(filepath.Dir(path), "receipts.jsonl.archive-"+time.Now().UTC().Format("20060102T150405.000000000")+"-")
		if err != nil {
			return err
		}
		name := archive.Name()
		if err := archive.Close(); err != nil {
			return err
		}
		if err := os.Rename(path, name); err != nil {
			return err
		}
		if err := os.Chmod(name, 0o600); err != nil {
			return err
		}
	}
	if err := store.AppendLine(path, b, 0o600); err != nil {
		return err
	}
	return os.Chmod(path, 0o600)
}

// RecentReceipts returns the last n receipts (oldest-first), with any read
// gap reported alongside the surviving records. Missing history is never success.
func RecentReceipts(n int) ([]Receipt, error) {
	all, err := RecentReceiptsStrict(n)
	if err != nil && (len(all) > 0 || errors.Is(err, errReceiptScan)) {
		log.Warnf("receipt history incomplete: %v", err)
		return all, nil
	}
	return all, err
}

var errReceiptScan = errors.New("receipts log read stopped early")

// RecentReceiptsStrict joins all archived segments and the active log. It
// reports corrupt lines and scan errors alongside records that could be read.
// Archives from older capped writers cannot restore already-evicted receipts.
func RecentReceiptsStrict(n int) ([]Receipt, error) {
	path := receiptPath()
	if _, err := os.Stat(filepath.Dir(path)); errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	release, err := store.Lock(path)
	if err != nil {
		return nil, err
	}
	defer release()
	paths, err := filepath.Glob(path + ".archive-*")
	if err != nil {
		return nil, err
	}
	sort.Strings(paths)
	paths = append(paths, path)
	var all []Receipt
	var gaps []error
	for _, name := range paths {
		f, err := os.Open(name)
		if err != nil {
			if name == path && errors.Is(err, os.ErrNotExist) {
				continue
			}
			gaps = append(gaps, fmt.Errorf("receipt history gap in %s: %w", filepath.Base(name), err))
			continue
		}
		sc := bufio.NewScanner(f)
		sc.Buffer(make([]byte, 0, 64*1024), 1024*1024)
		lineNo := 0
		for sc.Scan() {
			lineNo++
			if len(sc.Bytes()) == 0 {
				continue
			}
			var r Receipt
			if err := json.Unmarshal(sc.Bytes(), &r); err != nil {
				gaps = append(gaps, fmt.Errorf("receipt history gap in %s line %d: invalid JSON", filepath.Base(name), lineNo))
				continue
			}
			all = append(all, r)
		}
		if err := sc.Err(); err != nil {
			gaps = append(gaps, fmt.Errorf("%w in %s: %v", errReceiptScan, filepath.Base(name), err))
		}
		f.Close()
	}
	if n > 0 && len(all) > n {
		all = all[len(all)-n:]
	}
	return all, errors.Join(gaps...)
}

// mcpToolsBySession accumulates observations across resumed turns until a
// receipt consumes them. It is process-local instrumentation, not policy state.
var mcpToolsBySession = struct {
	sync.Mutex
	servers map[string]map[string]struct{}
}{servers: make(map[string]map[string]struct{})}

// RecordMCPTools merges observed server names for a known session.
func RecordMCPTools(sessionID string, servers []string) {
	if sessionID == "" || len(servers) == 0 {
		return
	}
	mcpToolsBySession.Lock()
	defer mcpToolsBySession.Unlock()
	set := mcpToolsBySession.servers[sessionID]
	if set == nil {
		set = make(map[string]struct{})
		mcpToolsBySession.servers[sessionID] = set
	}
	for _, server := range servers {
		set[server] = struct{}{}
	}
}

// MCPToolsForSession returns sorted, deduplicated server names and clears
// their registry entry. Call once when assembling the session's receipt.
func MCPToolsForSession(sessionID string) []string {
	mcpToolsBySession.Lock()
	defer mcpToolsBySession.Unlock()
	var servers []string
	for server := range mcpToolsBySession.servers[sessionID] {
		servers = append(servers, server)
	}
	delete(mcpToolsBySession.servers, sessionID)
	sort.Strings(servers)
	return servers
}

// Check kinds and outcomes recorded on a Receipt.
const (
	CheckNone    = "none"
	CheckCommand = "command"
	CheckURL     = "url"
	CheckUntil   = "until"
	CheckGate    = "gate"

	CheckPassed = "passed"
	CheckFailed = "failed"
	CheckNotRun = "not_run"

	checkLabelMax = 160
)

// CheckSpec is the check a run was configured with. URL must already be
// display-safe (no query/fragment); SetCheck still redacts and clips it.
type CheckSpec struct {
	Command string
	URL     string
	Until   string
	Gate    string // outcome-gate contract id
}

// Kinds returns the configured kinds in fixed order; empty means none.
func (c CheckSpec) Kinds() []string {
	var k []string
	if strings.TrimSpace(c.Command) != "" {
		k = append(k, CheckCommand)
	}
	if strings.TrimSpace(c.URL) != "" {
		k = append(k, CheckURL)
	}
	if strings.TrimSpace(c.Until) != "" {
		k = append(k, CheckUntil)
	}
	if strings.TrimSpace(c.Gate) != "" {
		k = append(k, CheckGate)
	}
	return k
}

// OutcomeFor derives the last outcome of the configured checks from how the
// loop stopped. It claims "passed" only when the stop reason proves it.
func (c CheckSpec) OutcomeFor(reason string, verifyFails int) string {
	kinds := c.Kinds()
	if len(kinds) == 0 {
		return ""
	}
	switch {
	case reason == "verified":
		return CheckPassed
	case reason == "until" && len(kinds) == 1 && kinds[0] == CheckUntil:
		return CheckPassed
	case verifyFails > 0:
		return CheckFailed
	}
	return CheckNotRun
}

// WithCheck returns a copy of r with the check recorded; it lets a write site
// attach the check inline around its struct literal.
func (r Receipt) WithCheck(c CheckSpec, outcome string) Receipt {
	r.SetCheck(c, outcome)
	return r
}

// SetCheck records the configured check and its outcome on the receipt. An
// empty spec records an affirmative "none". Commands are redacted and clipped
// before they reach disk; outcome is ignored for none.
func (r *Receipt) SetCheck(c CheckSpec, outcome string) {
	kinds := c.Kinds()
	if len(kinds) == 0 {
		r.CheckKind, r.CheckLabel, r.CheckOutcome = CheckNone, "", ""
		return
	}
	var parts []string
	add := func(prefix, v string) {
		if v = strings.TrimSpace(v); v != "" {
			parts = append(parts, prefix+v)
		}
	}
	add("command: ", c.Command)
	add("url: ", c.URL)
	add("until: ", c.Until)
	add("gate: ", c.Gate)
	label := strings.Join(parts, "; ")
	label = strings.Join(strings.Fields(label), " ")
	label, _ = secrets.Redact(label) // always, even when display redaction is off
	if rs := []rune(label); len(rs) > checkLabelMax {
		label = string(rs[:checkLabelMax-1]) + "…"
	}
	r.CheckKind, r.CheckLabel, r.CheckOutcome = strings.Join(kinds, ","), label, outcome
}
