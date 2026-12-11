package agents

import (
	"strings"
	"time"

	"github.com/CommandemAI/commandem/internal/secrets"
)

// Approval journal vocabulary (Mission m-9f0d252a unit U1). Every terminal
// approval decision writes one policy_audit.jsonl row that says WHY it went
// the way it did, not just what the decision was. The cause and resolution
// lists are wire vocabulary: contract/vocab.json approval_causes and
// approval_resolutions, asserted on both the Go and Swift sides.
const (
	CauseDenyRule            = "deny_rule"
	CauseAskRule             = "ask_rule"
	CauseAllowRule           = "allow_rule"
	CauseHardFloor           = "hard_floor"
	CausePolicyUnavailable   = "policy_unavailable"
	CauseSavedGrant          = "saved_grant"
	CauseSessionGrant        = "session_grant"
	CauseModeFull            = "mode_full"
	CauseModeAcceptEdits     = "mode_accept_edits"
	CauseModeDefault         = "mode_default"
	CauseModePlan            = "mode_plan"
	CauseUnclassifiableShell = "unclassifiable_shell"
	CauseGateControl         = "gate_control"
	CauseUnscopedTarget      = "unscoped_target"
	CauseUnknownTool         = "unknown_tool"
	CauseReadOnlyTool        = "read_only_tool"
	CauseMalformedRequest    = "malformed_request"
	CauseWorkspaceMismatch   = "workspace_mismatch"
	CauseOwnerGone           = "owner_gone"
	CauseUnknown             = "unknown"

	// Added by package FA-2. The Antigravity approve-all branch has
	// written the bare literal "approve_all" since it shipped; it is named here
	// so the vocabulary and the writer cannot drift again.
	CauseOutwardTool   = "outward_tool"   // git push, gh, curl, WebFetch allowed in Full auto
	CauseFloorLift     = "floor_lift"     // a floor entry the owner lifted in global policy
	CauseApproveAll    = "approve_all"    // session approve-all
	CauseCrossWorktree = "cross_worktree" // write verb refused or --primary used
	CauseWriteWindow   = "write_window"   // write-window lease check
	CausePolicyReset   = "policy_reset"   // policy reset verb
	CauseApprovalList  = "approval_list"  // a call on the approval list

	// Added by package YO-1.
	CauseYOLO           = "yolo"            // allowed under the YOLO toggle
	CauseYOLOPublishing = "yolo_publishing" // allowed under the publishing opt-in
	CausePublishing     = "publishing"      // publishing or going public, refused or asked
	// A shipped protected entry (approval:*, a floor class), not a rule the
	// owner wrote; it cards only in Ask mode or for ~/.ssh (2026-12-09).
	CauseBuiltinCheck = "builtin_check"

	ResolutionAuto            = "auto"
	ResolutionOwnerDecision   = "owner_decision"
	ResolutionTimeout         = "timeout"
	ResolutionChatEnded       = "chat_ended"
	ResolutionOwnerGone       = "owner_gone"
	ResolutionCancelled       = "cancelled"
	ResolutionProviderSettled = "provider_settled"

	// auditSchemaV is the journal row schema stamped in the optional "v".
	auditSchemaV = 2
	// auditPreviewMaxRunes bounds the journal preview after redaction.
	auditPreviewMaxRunes = 512
)

// AllApprovalCauses lists the cause vocabulary in declaration order. Pinned
// against contract/vocab.json's approval_causes.
func AllApprovalCauses() []string {
	return []string{
		CauseDenyRule, CauseAskRule, CauseAllowRule, CauseHardFloor,
		CausePolicyUnavailable, CauseSavedGrant, CauseSessionGrant,
		CauseModeFull, CauseModeAcceptEdits, CauseModeDefault, CauseModePlan,
		CauseUnclassifiableShell, CauseGateControl, CauseUnscopedTarget,
		CauseUnknownTool, CauseReadOnlyTool, CauseMalformedRequest,
		CauseWorkspaceMismatch, CauseOwnerGone, CauseUnknown,
		CauseOutwardTool, CauseFloorLift, CauseApproveAll, CauseCrossWorktree,
		CauseWriteWindow, CausePolicyReset, CauseApprovalList,
		CauseYOLO, CauseYOLOPublishing, CausePublishing, CauseBuiltinCheck,
	}
}

// AllApprovalResolutions lists the resolution vocabulary in declaration
// order. Pinned against contract/vocab.json's approval_resolutions.
func AllApprovalResolutions() []string {
	return []string{
		ResolutionAuto, ResolutionOwnerDecision, ResolutionTimeout,
		ResolutionChatEnded, ResolutionOwnerGone, ResolutionCancelled,
		ResolutionProviderSettled,
	}
}

// journalRow is what one gate branch tells the journal about a decision.
type journalRow struct {
	ID         string
	Agent      string
	Mode       string
	Project    string
	Tool       string
	Preview    string // raw; redacted and capped by writeApprovalJournal
	Kind       string // "" -> "gate"
	Decision   string
	Reason     string
	Cause      string
	Causes     []string
	Prompted   bool
	Resolution string
	Decider    string
	Eval       time.Duration
	Wait       time.Duration
	Incognito  bool

	Stage          string
	ApprovalSource string
	ApprovalReason string

	// Package FA-2: which entry decided the call, where it came from, and the
	// non-secret account. All optional.
	Rule       string
	RuleSource string
	Account    string

	// Engine card trace; see auditEntry.Branch.
	Branch string
	Detail string
	CmdSHA string
	CmdLen int
}

// redactAuditPreview masks secrets in the whole text first (so a cut can
// never split a token), then caps at auditPreviewMaxRunes. It reports
// whether the cap shortened the text.
func redactAuditPreview(s string) (string, bool) {
	s = strings.TrimSpace(strings.ReplaceAll(secrets.Apply(s), "\n", " "))
	rs := []rune(s)
	if len(rs) > auditPreviewMaxRunes {
		return string(rs[:auditPreviewMaxRunes]), true
	}
	return s, false
}

// writeApprovalJournal appends one presentation or decision row, best effort.
// Failure never alters a decision. An incognito session keeps
// only the args hash of the unredacted preview, as the rest of the audit does.
func writeApprovalJournal(j journalRow) {
	appendAudit(approvalJournalEntry(j))
}

func approvalJournalEntry(j journalRow) auditEntry {
	kind := j.Kind
	if kind == "" {
		kind = "gate"
	}
	prompted := j.Prompted
	e := auditEntry{
		Project: j.Project, Tool: j.Tool, Kind: kind, Decision: j.Decision, Reason: j.Reason,
		V: auditSchemaV, ID: j.ID, Agent: j.Agent, Mode: j.Mode,
		Cause: j.Cause, Causes: j.Causes, Prompted: &prompted,
		Resolution: j.Resolution, Decider: j.Decider,
		Stage: j.Stage, ApprovalSource: j.ApprovalSource, ApprovalReason: j.ApprovalReason,
		Rule: j.Rule, RuleSource: j.RuleSource, Account: j.Account,
		Branch: j.Branch, Detail: j.Detail, CmdSHA: j.CmdSHA, CmdLen: j.CmdLen,
		EvalMS: j.Eval.Milliseconds(), WaitMS: j.Wait.Milliseconds(),
	}
	if j.Incognito {
		if j.Preview != "" {
			e.ArgsHash = HashToolArgs(j.Preview)
		}
		e.Incognito = true
	} else if j.Preview != "" {
		e.Preview, e.PreviewCut = redactAuditPreview(j.Preview)
	}
	if e.Reason != "" {
		e.Reason, _ = redactAuditPreview(e.Reason)
	}
	return e
}
