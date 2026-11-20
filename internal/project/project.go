// Package project defines the shared cross-source view of a project.
// Sources (beacon, git, gh, ...) each contribute their own fields.
// Merging happens by working_dir.
package project

import (
	"encoding/json"
	"time"

	"github.com/CommandemAI/commandem/internal/wiretime"
)

// Project is the commandem-typed view of a project, populated by one or
// more sources keyed by working_dir. Beacon-side fields are populated
// by the beacon source. Augmentation sources (git, gh, ...) fill their
// respective pointer fields when they have something to add.
type Project struct {
	// --- beacon-sourced fields (top-level for legacy reasons; beacon
	// is the canonical project lister and these fields existed before
	// the multi-source extraction) ---
	Name       string `json:"name"`
	WorkingDir string `json:"working_dir"`
	// DirMissing is true when working_dir does not exist on disk -- the
	// project was moved or renamed (the usual `commandem doctor` culprit).
	// The app surfaces this as a "Locate..." repoint affordance; empty/false
	// for a healthy project (additive/omitempty).
	DirMissing     bool          `json:"dir_missing,omitempty"`
	IsPeriodic     bool          `json:"is_periodic"`
	CheckOK        *bool         `json:"check_ok"`
	CheckResults   []CheckResult `json:"check_results"`
	Error          string        `json:"error"`
	RunningPID     *int          `json:"running_pid"`
	RunningElapsed string        `json:"running_elapsed"`
	ProgressDone   *int          `json:"progress_done"`
	ProgressTotal  *int          `json:"progress_total"`
	LastCompletion string        `json:"last_completion"`
	// LastCompletionAt is when that run's log last changed (RFC3339), so a
	// finished run can age out of attention. Additive; empty when unknown.
	LastCompletionAt string `json:"last_completion_at,omitempty"`
	// LogGlob mirrors the manifest's log_glob (relative to working_dir).
	// `commandem log` falls back to this when LastCompletion is empty so
	// long-running projects can still tail their freshest log even
	// before the first completed run trips completion_marker.
	LogGlob string `json:"log_glob,omitempty"`

	// Tags are user-defined labels from commandem.toml (e.g. "work",
	// "backend", "client-A"). Used by --tag filtering on status, diff,
	// pull, time, digest, health.
	Tags []string `json:"tags,omitempty"`

	// UnlandedWorkbenches names the agents (e.g. "codex") whose workbench for
	// THIS project holds commits that are not on trunk -- work that needs the
	// user to land or resolve a conflict. Populated by snapshot.mergeWorkbench
	// State on the BASE project (a workbench is registered separately but its
	// row is hidden), so the one workbench state worth surfacing rides the
	// normal attention bucket (rules.workbenchNeedsLand) instead of a sidebar
	// badge. Empty in the common case; additive/omitempty on the wire.
	UnlandedWorkbenches []string `json:"unlanded_workbenches,omitempty"`

	// WorkbenchCount is the number of registered `commandem workbench new`
	// lanes for THIS base project (e.g. 3 if Base-codex, Base-claude-x and
	// Base-claude-y are all registered). Lanes are excluded from default
	// listings (Mission 800, 2026-10-14: 191 of 264 registered projects
	// were lanes on the owner's real registry -- pure noise in status/
	// stream/projects/web), so this is how a UI still shows "N workbenches"
	// for a base project without their own rows cluttering the list.
	// Populated by snapshot.mergeWorkbenchState alongside UnlandedWorkbenches;
	// 0/omitempty when the project has none.
	WorkbenchCount int `json:"workbench_count,omitempty"`
	// WorkbenchOf names the BASE project this project is a workbench LANE
	// for (e.g. "Commandem-claude-acctquick" -> "Commandem"), resolved via
	// workbench.BaseOf's longest-dash-prefix rule and stamped by
	// snapshot.mergeWorkbenchState. Empty for a non-workbench project, or an
	// orphan workbench whose base isn't registered (never silently
	// resolved to something else). Mirrors the relationship the Mac
	// sidebar already folds client-side (SidebarTree.swift); this field
	// lets a THIN client (the iOS app, any future JSON consumer) do the
	// same fold WITHOUT re-implementing the matching rule itself --
	// additive/omitempty on the wire.
	WorkbenchOf string `json:"workbench_of,omitempty"`

	// --- visual identity (internal/identity; additive 2026-07) ---
	// Shells render, the core resolves: precedence is IconImage (a
	// custom avatar under the support dir's icons/) > IconEmoji (the
	// manifest/registry icon_emoji field) > Monogram on IconColor (the
	// generated fallback every project gets). IconColor/Monogram are
	// deterministic from Name so every surface shows the same identity.
	IconEmoji string `json:"icon_emoji,omitempty"`
	IconImage string `json:"icon_image,omitempty"`
	IconColor string `json:"icon_color,omitempty"`
	Monogram  string `json:"monogram,omitempty"`

	// AgentCLI is the preferred coding-agent CLI for `commandem open` (P1):
	// the commandem.toml `agent` field (claude/codex/gemini/...). "" = the
	// default (claude). Lets the conductor route a different best-in-class
	// agent per project. (Distinct from Agent below, which is run-state.)
	AgentCLI string `json:"agent_cli,omitempty"`

	// TokenBudget is the configured rolling seven-day ceiling joined to the
	// latest tracked usage observation. It is nil when no budget is configured.
	// Scope/Partial keep the number honest when a provider archive does not
	// expose token usage.
	TokenBudget *TokenBudgetStatus `json:"token_budget,omitempty"`

	// Group is the name of the first-class group this project belongs to
	// (single-parent), materialized from the groups/ registry. "" when
	// ungrouped. Drives --group scoping and grouped display. Additive:
	// omitempty keeps the JSON unchanged when no groups are defined.
	Group string `json:"group,omitempty"`

	// LastAction / LastActionTime are the project's most recent PERFORMED
	// action, the freshest of its last git commit and last finished agent run,
	// formatted as a terse status ("committed <subject>" / "agent finished
	// <task>"). Backs the sidebar's status/notification line (recency + action)
	// and the Activity sort. Computed cheaply (reuses the fetched git commit +
	// one agent-store read; no new subprocess). Additive/omitempty.
	//
	// LastActionTime is a *time.Time (not a plain time.Time + omitempty) ON
	// PURPOSE: encoding/json's omitempty never fires for a struct-kind field
	// (see package wiretime), so a bare time.Time rendered the Go zero value
	// "0001-01-01T00:00:00Z" into `commandem status --json` whenever no
	// action had been recorded yet -- the reported drift ("739897d ago"
	// in the app). A custom Project.MarshalJSON would have been the usual
	// fix (see e.g. GitStatus below), but Project is anonymously EMBEDDED
	// in projectWithBucket (status.go) and privateDemoProject
	// (private_demo.go) to add bucket/urgency/suggest -- giving Project its
	// own MarshalJSON gets PROMOTED to those wrappers too, silently
	// dropping every field the wrapper adds (confirmed by a real test
	// failure before this was caught). A pointer field has no such hazard:
	// it is plain data, not a method, so it composes through embedding
	// exactly like every other field already does.
	LastAction     string     `json:"last_action,omitempty"`
	LastActionTime *time.Time `json:"last_action_time,omitempty"`
	// LastActionSummary is an on-device NL summary of LastAction (V2b), filled
	// lazily + cached; empty until summarized (the sidebar falls back to a
	// cleaned LastAction). Never spends cloud quota (free provider only).
	LastActionSummary string `json:"last_action_summary,omitempty"`

	// AgentActivity is the freshest write time seen across every NON-CLAUDE
	// agent session (codex, gemini) whose recorded cwd matches this project's
	// WorkingDir, independent of git/finished-run/claude.LastActivity above.
	//
	// Trigger (2026-10-13 owner report): Project7's sidebar showed "last action
	// 10 days ago" while a codex session for it was being actively written
	// THAT SAME DAY. Mechanism: unlike claude (which encodes cwd in its
	// session directory NAME, so claude.LastActivity is a cheap mtime scan of
	// a project-scoped dir), codex/gemini sessions carry cwd INSIDE the
	// file/alongside it and are not grouped per project on disk -- nothing
	// merged their activity into the snapshot at all. Populated by
	// mergeAgentActivity (internal/snapshot/agentactivity.go) via
	// codex.CwdActivity / gemini.CwdActivity, which cache each session file's
	// cwd by path (a file's cwd never changes after it's written, so a known
	// file costs one stat() per tick, never a re-read). Additive/omitempty;
	// nil when neither engine has a session for this project.
	//
	// *time.Time (not a plain time.Time + omitempty) for the SAME reason as
	// LastActionTime above: a zero time.Time slipped straight past the TOML
	// -> JSON encoder (omitempty never fires for a struct kind) and crossed
	// the wire as "0001-01-01T00:00:00Z" the moment TestZeroTimeNeverCrosses-
	// TheWire's full-suite sweep exercised an idle NewProject-shaped zero
	// value -- the exact drift class this whole guard exists to catch.
	AgentActivity *time.Time `json:"agent_activity,omitempty"`

	// --- augmentation source data (nil when unavailable) ---
	Git    *GitStatus    `json:"git,omitempty"`
	GH     *GHStatus     `json:"gh,omitempty"`
	Claude *ClaudeStatus `json:"claude,omitempty"`
	Agent  *AgentStatus  `json:"agent,omitempty"`

	// Monitor holds uptime monitoring state when the project has a
	// health_url configured. Populated by merging persisted monitor
	// state in fetchSnapshot; nil when monitoring is not configured.
	Monitor *MonitorInfo `json:"monitor,omitempty"`

	// Links holds the last link-check result when the project declares a
	// links_check_command. Populated by merging links.json; nil when no
	// link check is configured. Broken links elevate to attention.
	Links *LinksInfo `json:"links,omitempty"`

	// InstructionAlerts counts changes to an agent's instruction or memory
	// files that nobody has accepted yet and whose writer was an agent run, a
	// dependency install or a third-party commit in a fresh clone. Owner and
	// chat edits never raise it. Populated from internal/instructions.
	InstructionAlerts int `json:"instruction_alerts,omitempty"`

	// Vuln holds the last dependency-vulnerability scan summary. Populated
	// by merging vulnscan.json; nil until the project has been scanned
	// (`commandem vulns`). A critical/high finding elevates to attention
	// (modeled on Monitor, NOT on health -- see rules.vulnCritical).
	Vuln *VulnInfo `json:"vuln,omitempty"`

	// CodeScan holds the last code-CONTENT security pattern scan summary
	// (eval/exec injection, unsafe deserialization, shell injection, XSS
	// sinks, disabled TLS verification, weak crypto, hardcoded credentials).
	// Populated by merging codescan.json; nil until the project has been
	// scanned (`commandem codescan`). Distinct from Vuln (declared
	// dependencies) -- this is what the project's OWN code contains. A
	// critical/high finding elevates to attention (modeled on Vuln -- see
	// rules.codeScanHighSeverity).
	CodeScan *CodeScanInfo `json:"codescan,omitempty"`

	// VSCodeOpen: this project's working_dir is currently open as a
	// VS Code window (internal/sources/vscode). One input to
	// rules.Focus. omitempty keeps the snapshot/JSON unchanged when
	// false - additive and backward-compatible.
	VSCodeOpen bool `json:"vscode_open,omitempty"`

	// AttentionRules holds user-configurable attention triggers from
	// the [attention] table in commandem.toml. All fields optional; zero
	// values mean "disabled". These rules add to (never replace) the
	// built-in attention policy.
	AttentionRules AttentionRules `json:"attention_rules,omitempty"`

	// PendingApprovals is the number of interactive tool-approvals
	// (chat/agent "Allow bash?" gates) this project currently has awaiting
	// the user's Allow/Deny. Merged from the approvals registry during
	// snapshot assembly; a positive count elevates the project to attention
	// (the gate blocks progress until answered). Additive/omitempty: zero
	// leaves the JSON unchanged.
	PendingApprovals int `json:"pending_approvals,omitempty"`

	// BoardUnread is the number of unread cross-project message-board notes
	// addressed to this project (direct + broadcasts, excluding its own posts).
	// Merged from the board during snapshot assembly; drives the sidebar unread
	// badge. Additive/omitempty (board awareness is not an attention trigger --
	// a note never blocks work, unlike an approval).
	BoardUnread int `json:"board_unread,omitempty"`

	// Provider-neutral waiting observation; it does not certify proxy liveness.
	ChatWaitingInput bool   `json:"chat_waiting_input,omitempty"`
	ChatWaitingAgent string `json:"chat_waiting_agent,omitempty"`

	// AcknowledgedCount / AcknowledgedChecks name this periodic project's
	// currently-failing checks covered by a valid PER-CHECK acknowledge
	// (`commandem ack <pattern> --check <name>`, see CheckResult.
	// Acknowledged below) -- distinct from the whole-project ack, which
	// mutes everything and can't tell a known, triaged failure from a new
	// one on the same check. Stamped by cmd/commandem during attention
	// bucketing (never by internal/project or internal/rules, which stay
	// state-free); "acknowledged, not silent" -- the project can clear
	// attention for this reason while the dismissed check(s) stay named
	// here. Both additive/omitempty; nil/0 when nothing is acknowledged.
	AcknowledgedCount  int      `json:"acknowledged_count,omitempty"`
	AcknowledgedChecks []string `json:"acknowledged_checks,omitempty"`

	// AttentionExcluded is true when this project carries a tag configured in
	// the `attention_exclude_tags` preference (fleet-wide default
	// ["research-fixture"] when unset -- see internal/support.
	// AttentionExcludeTagsOrDefault -- with a per-project `[attention]
	// exclude_tags` manifest override, internal/registry.
	// AttentionExcludeTagsFor), so it never enters the attention bucket
	// regardless of what would otherwise qualify it (a failing check, a raw
	// traceback in Error, ...). Mirrors the Swift sidebar's complete hiding of
	// a research-fixture row (menubar/Sources/CommandemMenuBar/SidebarTree.
	// swift's fixtureTag/rowHidden) -- that hide is Swift-display-only and
	// never reached the Go attention policy, which is the gap this field
	// closes. Resolved once at snapshot assembly (internal/sources/
	// registrysrc.FetchWithConfigs), not inside internal/rules itself: rules
	// stays a pure read over already-merged project state, the same posture
	// AttentionRules above already takes. Additive/omitempty.
	AttentionExcluded bool `json:"attention_excluded,omitempty"`
	// AttentionExcludedTag names WHICH configured tag matched (the first hit,
	// by the effective exclude list's order), so the project's own status
	// annotation can state the reason instead of just going silent. Empty
	// unless AttentionExcluded.
	AttentionExcludedTag string `json:"attention_excluded_tag,omitempty"`
}

type TokenBudgetStatus struct {
	Limit          int64     `json:"limit"`
	Used           int64     `json:"used"`
	Percent        int       `json:"percent"`
	Window         string    `json:"window"`
	Scope          string    `json:"scope"`
	Partial        bool      `json:"partial"`
	UnreportedRuns int       `json:"unreported_runs,omitempty"`
	MeasuredAt     time.Time `json:"measured_at"`
}

// NOTE: deliberately NOT given a MarshalJSON that omits MeasuredAt when
// zero, unlike its siblings in this sweep.
// menubar/Sources/CommandemMenuBar/CommandemModel.swift's `TokenBudget.
// measuredAt` decodes it as a REQUIRED (non-optional) String with no
// lenient custom decoder. Omitting the key the one time this is actually
// unset (a budget configured with no usage observation yet -- the "Partial"
// case this type's own doc comment names) would fail that decode and drop
// the whole project row from the sidebar (CLAUDE.md's "one bad project
// drops one row" resilience), trading a cosmetic date bug for a worse,
// visible regression. Left as-is on purpose; see the Mission 800 task 1
// sweep notes. Fix forward by making the Swift property optional first.

// AttentionRules is the project-level view of custom attention config
// from commandem.toml. Populated from registry.AttentionConfig during
// project assembly; consumed by internal/rules.
type AttentionRules struct {
	StaleBranchDays     int    `json:"stale_branch_days,omitempty"`
	MaxUncommittedFiles int    `json:"max_uncommitted_files,omitempty"`
	RequireRecentCommit string `json:"require_recent_commit,omitempty"`
}

// MonitorInfo is the per-project uptime monitoring state surfaced in
// the status view. Populated from the persisted monitor.json state
// when the project declares a health_url. ConsecutiveDown is the
// count of consecutive failures; attention rules can key on it to
// promote a persistently-down service to the attention bucket.
//
// Environment names WHICH declared [[environment]] this status reflects
// (additive, omitempty -- a project with no declared environments never
// sets it, so its wire shape is unchanged from before environments
// existed). A project with SEVERAL environments still surfaces only ONE
// MonitorInfo today: the worst across its environments (any DOWN one
// wins, naming itself; ties/no-down fall back to the first configured),
// mirroring CheckProject's own "first failing check wins" aggregation one
// level up. See internal/snapshot's environmentMonitorInfo.
type MonitorInfo struct {
	URL             string `json:"url"`
	Status          string `json:"status"` // "up", "down", "unknown"
	Latency         int64  `json:"latency_ms,omitempty"`
	LastChecked     string `json:"last_checked,omitempty"`
	ConsecutiveDown int    `json:"consecutive_down,omitempty"`
	Environment     string `json:"environment,omitempty"`
}

// LinksInfo is the per-project link-check summary from links.json. A
// non-OK (and non-errored) result elevates the project to attention.
type LinksInfo struct {
	OK          bool   `json:"ok"`
	BrokenCount int    `json:"broken_count,omitempty"`
	LastChecked string `json:"last_checked,omitempty"`
	Errored     bool   `json:"errored,omitempty"` // the hook couldn't run (not a finding)
}

// VulnInfo is the per-project dependency-vulnerability summary from
// vulnscan.json, surfaced in the status view. Counts are the ACTIVE rollup
// (findings still present in the latest scan). A positive Critical or High
// count elevates the project to attention (rules.vulnCritical);
// Medium/Low/Unknown stay visible-but-quiet. ScannedAt carries scan
// freshness so staleness is visible, not implied.
type VulnInfo struct {
	Critical   int    `json:"critical,omitempty"`
	High       int    `json:"high,omitempty"`
	Medium     int    `json:"medium,omitempty"`
	Low        int    `json:"low,omitempty"`
	Unknown    int    `json:"unknown,omitempty"`
	Total      int    `json:"total,omitempty"`
	ScannedAt  string `json:"scanned_at,omitempty"`
	Skipped    bool   `json:"skipped,omitempty"`
	SkipReason string `json:"skip_reason,omitempty"`
}

// CodeScanInfo is the per-project code-content security pattern scan
// summary from codescan.json, surfaced in the status view. Counts are the
// FULL finding-set rollup (even when the detail list is truncated for
// storage -- see internal/codescan.BuildProjectScan). A positive Critical or
// High count elevates the project to attention (rules.codeScanHighSeverity);
// Medium/Low stay visible-but-quiet. ScannedAt carries scan freshness.
type CodeScanInfo struct {
	Critical   int    `json:"critical,omitempty"`
	High       int    `json:"high,omitempty"`
	Medium     int    `json:"medium,omitempty"`
	Low        int    `json:"low,omitempty"`
	Total      int    `json:"total,omitempty"`
	ScannedAt  string `json:"scanned_at,omitempty"`
	Skipped    bool   `json:"skipped,omitempty"`
	SkipReason string `json:"skip_reason,omitempty"`
}

type CheckResult struct {
	Name string `json:"name"`
	OK   bool   `json:"ok"`
	// Msg is the check's reported detail (matches internal/checks.Result.
	// Msg), usually the failure reason. Empty when the check_command's
	// per-check breakdown doesn't report one. Additive/omitempty.
	Msg string `json:"msg,omitempty"`
	// Acknowledged is true when this check is currently failing (OK is
	// false) but covered by a VALID per-check acknowledge: the same check
	// name, a failure message whose sha256 still matches what was acked,
	// and (if the ack set one) an expiry that hasn't passed. Stamped by
	// cmd/commandem (internal/project and internal/rules stay state-free)
	// during attention bucketing; rules.Bucket/Suggest skip an
	// acknowledged check's failure while a DIFFERENT, unacknowledged
	// failing check still raises attention -- the gap project-level ack
	// (rules.Hash, which folds only name:ok) can't close. Additive/
	// omitempty; always false for an OK check.
	Acknowledged bool `json:"acknowledged,omitempty"`
}

// GitStatus is the per-project view contributed by the git source.
type GitStatus struct {
	Branch    string    `json:"branch"`
	Dirty     bool      `json:"dirty"`
	Ahead     int       `json:"ahead"`
	Behind    int       `json:"behind"`
	FetchedAt time.Time `json:"fetched_at"`
	// LastCommitTime is the author timestamp of the most recent commit.
	// Used by custom attention rules (stale_branch_days,
	// require_recent_commit). Zero when git log fails or the repo has
	// no commits.
	LastCommitTime time.Time `json:"last_commit_time,omitempty"`
	// LastCommitSubject is the subject line of the most recent commit,
	// surfaced as the sidebar's "last action" status ("committed <subject>").
	// Empty when git log fails or the repo has no commits.
	LastCommitSubject string `json:"last_commit_subject,omitempty"`
	// DirtyFileCount is the number of uncommitted files (modified,
	// staged, untracked) when Dirty is true. Used by the
	// max_uncommitted_files custom attention rule. Zero when clean.
	DirtyFileCount int `json:"dirty_file_count,omitempty"`
}

// MarshalJSON omits FetchedAt/LastCommitTime when zero -- LastCommitTime in
// particular is the "git.last_commit_time" half of the reported drift (a
// repo with no commits, or a `git log` failure, left it at the Go zero
// value, which rendered as a real-looking ancient timestamp downstream).
func (g GitStatus) MarshalJSON() ([]byte, error) {
	type wire GitStatus
	return json.Marshal(struct {
		wire
		FetchedAt      *time.Time `json:"fetched_at,omitempty"`
		LastCommitTime *time.Time `json:"last_commit_time,omitempty"`
	}{
		wire:           wire(g),
		FetchedAt:      wiretime.Ptr(g.FetchedAt),
		LastCommitTime: wiretime.Ptr(g.LastCommitTime),
	})
}

// ClaudeStatus is the per-project view contributed by the claude
// source: a cheap STAT-ONLY summary (SessionCount = number of
// transcript files; LastActivity = newest transcript's mtime). It
// deliberately does NOT parse transcripts — titles / per-session
// listing / transcript viewing live behind `commandem sessions`, so
// `commandem status`'s fan-out stays sub-second.
type ClaudeStatus struct {
	SessionCount int       `json:"session_count"`
	LastActivity time.Time `json:"last_activity"`
	// WaitingInput is true when a live `commandem chat` session has
	// finished Claude's turn and is waiting for the user to type.
	// Populated from agents.State.WaitingInput during snapshot merge.
	WaitingInput bool `json:"waiting_input,omitempty"`

	// The next four are stall-detection inputs, all additive/omitempty
	// (contract-resilience: additive-only, no SchemaVersion bump). They are
	// stamped during the snapshot merge (internal/sources/commandem) only for
	// the bounded set of recently-quiet projects that could be stalled, so the
	// stat-only Fetch hot path is untouched. Consumed by rules.stalledSession.

	// WaitingSince is the exact instant a chat proxy finished Claude's turn and
	// began waiting for the user (agents.State.UpdatedAt when WaitingInput).
	// Keyed on instead of LastActivity (file mtime) for the owned-wait case, so
	// an unrelated write to the transcript can't reset the wait clock.
	WaitingSince time.Time `json:"waiting_since,omitempty"`
	// LastRole is who spoke last in the newest transcript ("user"|"assistant").
	// Distinguishes "agent finished, waiting on you" from "you spoke, agent
	// went silent". Empty when not parsed (fresh/abandoned/not a candidate).
	LastRole string `json:"last_role,omitempty"`
	// LastTurnAt is the timestamp of that last turn (parsed from the
	// transcript, not file mtime).
	LastTurnAt time.Time `json:"last_turn_at,omitempty"`
	// LastModel is the most recent assistant model id in the newest
	// transcript's tail (e.g. "claude-opus-4-8"). Tiers the idle threshold: a
	// fast model that goes silent is suspicious sooner than a deep one.
	LastModel string `json:"last_model,omitempty"`
	// OwnedSession is the claude session id commandem can resume to nudge this
	// project's CURRENT (newest) session -- set only when the chat proxy's last
	// session id equals the newest transcript on disk. Empty for an external
	// (raw-claude/IDE) session, which is adopt/open only (the honest capability
	// boundary). This is the single ownership signal for rules.Suggest, the
	// `stalled` verb, and `nudge`.
	OwnedSession string `json:"owned_session,omitempty"`
	// LastAssistantTail is the CLIPPED tail (<= continuation.Tail's window) of
	// the agent's newest reply, stamped only for a project inside the stall
	// band whose agent spoke last. It is the one input the stat-only snapshot
	// cannot derive: rules.SessionState needs to know whether the agent's
	// parting words were a question, an options fence, or an ordinary
	// mid-task statement. Empty when not stamped -- and an empty tail is
	// treated as "unknown", never as evidence, so an unstamped project can
	// never be flagged idle_after_reply.
	LastAssistantTail string `json:"last_assistant_tail,omitempty"`
	// StandingGoal is the last REAL human message in the session (tool
	// results and auto-continue markers skipped), stamped alongside the tail.
	// A session with no standing goal has nothing to continue TOWARD, so it
	// is parked rather than idle_after_reply.
	StandingGoal string `json:"standing_goal,omitempty"`
	// EndedEarly is true when the newest assistant turn stopped before a
	// final reply: a token limit, a refusal, an API error, or a tool call
	// that never got its result. Computed in Go from a bounded transcript
	// tail, stamped alongside the tail; additive. rules.asksOwner counts it
	// as the agent needing you.
	EndedEarly bool `json:"ended_early,omitempty"`
}

// MarshalJSON omits LastActivity/WaitingSince/LastTurnAt when zero (no
// sessions yet, or the project isn't a stall candidate so those stamps
// were never filled) rather than rendering the Go zero sentinel.
func (c ClaudeStatus) MarshalJSON() ([]byte, error) {
	type wire ClaudeStatus
	return json.Marshal(struct {
		wire
		LastActivity *time.Time `json:"last_activity,omitempty"`
		WaitingSince *time.Time `json:"waiting_since,omitempty"`
		LastTurnAt   *time.Time `json:"last_turn_at,omitempty"`
	}{
		wire:         wire(c),
		LastActivity: wiretime.Ptr(c.LastActivity),
		WaitingSince: wiretime.Ptr(c.WaitingSince),
		LastTurnAt:   wiretime.Ptr(c.LastTurnAt),
	})
}

// AgentStatus is the per-project view of a phase-15b headless Claude
// agent task. Phase is a plain string ("planned"|"executed"|"failed")
// so this leaf type needn't import internal/agents. A "planned" task
// is awaiting `commandem approve` — actionable, so it elevates the
// project to the attention bucket.
type AgentStatus struct {
	Task      string    `json:"task"`
	Phase     string    `json:"phase"`
	UpdatedAt time.Time `json:"updated_at"`
	// RunID is set when this status comes from a runtime AgentRun
	// (phase 15b), enabling `commandem approve --run <id>` from the
	// menubar. Empty for the legacy synchronous `ask` State path.
	RunID string `json:"run_id,omitempty"`
}

// MarshalJSON omits UpdatedAt when zero.
func (a AgentStatus) MarshalJSON() ([]byte, error) {
	type wire AgentStatus
	return json.Marshal(struct {
		wire
		UpdatedAt *time.Time `json:"updated_at,omitempty"`
	}{
		wire:      wire(a),
		UpdatedAt: wiretime.Ptr(a.UpdatedAt),
	})
}

// GHStatus is the per-project view contributed by the gh (GitHub) source.
// OpenPRs counts open PRs in the repo (any author); MyOpenPRs counts PRs
// authored by the current user; AwaitingMyReview counts PRs where the
// current user is requested as a reviewer.
type GHStatus struct {
	OpenPRs          int       `json:"open_prs"`
	MyOpenPRs        int       `json:"my_open_prs"`
	AwaitingMyReview int       `json:"awaiting_my_review"`
	FetchedAt        time.Time `json:"fetched_at"`
}

// MarshalJSON omits FetchedAt when zero.
func (g GHStatus) MarshalJSON() ([]byte, error) {
	type wire GHStatus
	return json.Marshal(struct {
		wire
		FetchedAt *time.Time `json:"fetched_at,omitempty"`
	}{
		wire:      wire(g),
		FetchedAt: wiretime.Ptr(g.FetchedAt),
	})
}
