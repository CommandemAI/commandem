package agents

const (
	approvalSourceGate     = "gate"
	approvalSourceEngine   = "engine"
	approvalSourceOverride = "override"
	approvalStagePresented = "presented"
)

// approvalCard records the known source, never a label inferred from raw
// command text. A producer with verified worktree scope may set cross_worktree.
func approvalCard(card ChatEvent, source, reason string) ChatEvent {
	card.ApprovalSource = source
	card.ApprovalReason, _ = redactAuditPreview(reason)
	return card
}

func journalPresentedApproval(card ChatEvent, j journalRow) ChatEvent {
	j.ID, j.Tool = card.ConfirmID, card.Tool
	j.Stage, j.Decision, j.Prompted = approvalStagePresented, "pending", true
	j.ApprovalSource, j.ApprovalReason = card.ApprovalSource, card.ApprovalReason
	if j.Reason == "" {
		// The pending row's reason column must say why the card exists; it
		// was empty, so a reader scanning reason saw an unexplained ask.
		j.Reason = card.ApprovalReason
	}
	writeApprovalJournal(j)
	card.approvalPresented = true
	return card
}

func policyPromptReason(note string, incognito bool) string {
	if note == "" || incognito {
		return "An explicit policy rule asks for your approval."
	}
	return "An explicit policy rule asks for your approval: " + note
}

// builtinPromptReason names a shipped protected entry as a built-in check, so
// the audit never calls it a rule the owner set.
func builtinPromptReason(note string, incognito bool) string {
	if note == "" || incognito {
		return "A built-in check asks for your approval."
	}
	return "A built-in check asks for your approval: " + note
}

// The live preview remains unchanged. Use the full recognized command or
// path for the audit so redaction happens before any preview truncation.
func hookApprovalAuditPreview(p hookPayload) string {
	return firstNonEmpty(bashCommand(p.ToolName, p.ToolInput), toolFilePath(p.ToolName, p.ToolInput))
}

func claudeApprovalProvenance(g *permGate, card ChatEvent, policyUnavailable, inactiveGrant, narrowException bool) (ChatEvent, string) {
	switch {
	case card.Floor:
		return approvalCard(card, approvalSourceOverride, "This tool matches the hard guardrail floor and needs your explicit override."), CauseHardFloor
	case policyUnavailable:
		return approvalCard(card, approvalSourceGate, "The gate could not read a policy source, so this call requires your approval."), CausePolicyUnavailable
	case inactiveGrant:
		return approvalCard(card, approvalSourceGate, "The previous permission cannot cover this call; the gate needs a fresh decision."), CauseSavedGrant
	case narrowException:
		return approvalCard(card, approvalSourceGate, "The gate could not verify the narrow exception for this command; review this call once."), CauseAskRule
	case card.PolicyAsk && card.approvalBuiltin:
		return approvalCard(card, approvalSourceGate, builtinPromptReason(card.PolicyAskNote, g.incognito)), CauseBuiltinCheck
	case card.PolicyAsk:
		return approvalCard(card, approvalSourceGate, policyPromptReason(card.PolicyAskNote, g.incognito)), CauseAskRule
	case card.Elevated:
		return approvalCard(card, approvalSourceGate, "This outward or elevated tool requires your approval."), CauseUnknown
	case g.autoApproveDefault:
		return approvalCard(card, approvalSourceGate, "The current Commandem approval mode asks you to review this tool."), CauseModeAcceptEdits
	default:
		return approvalCard(card, approvalSourceGate, "The current Commandem approval mode asks you to review this tool."), CauseModeDefault
	}
}

func antigravityApprovalProvenance(card ChatEvent, cause string, incognito bool) ChatEvent {
	var reason string
	switch cause {
	case CauseAskRule:
		reason = policyPromptReason(card.PolicyAskNote, incognito)
	case CauseGateControl:
		reason = "Antigravity's protected gate check flagged this call as possible configuration or launch control."
	case CauseSavedGrant:
		reason = "The previous permission cannot cover this call; the gate needs a fresh decision."
	case CauseUnclassifiableShell:
		reason = "The gate could not classify this shell command safely and asks you to review it once."
	case CauseUnscopedTarget:
		reason = "The gate could not verify a file target within the workspace and asks you to review it once."
	case CauseUnknownTool:
		reason = "The gate does not recognize this tool's effects and asks you to review it once."
	default:
		reason = "Antigravity's current approval mode asks you to review this tool."
	}
	return approvalCard(card, approvalSourceGate, reason)
}

// Engine confirmations reach here once, at live publication. The hook gates
// already record and label their own cards before they reach this emitter.
func observeEngineApprovalCard(card ChatEvent, opts ChatOpts, agent string) ChatEvent {
	if card.approvalPresented {
		return card
	}
	source, reason, cause, kind := approvalSourceEngine, "The engine requested your permission to run this tool.", CauseUnknown, "gate"
	switch {
	case card.Floor:
		source, reason, cause, kind = approvalSourceOverride, "This tool matches the hard guardrail floor and needs your explicit override.", CauseHardFloor, "override"
	case card.approvalPolicyCause != "":
		source, cause, kind = approvalSourceGate, card.approvalPolicyCause, "ask"
		switch cause {
		case CauseAskRule:
			reason = policyPromptReason(firstNonEmpty(card.approvalPolicyNote, card.PolicyAskNote), opts.Incognito)
		case CausePolicyUnavailable:
			reason = "The gate could not read a policy source, so this call requires your approval."
		case CauseSavedGrant:
			reason = "The previous permission cannot cover this call; the gate needs a fresh decision."
		default:
			reason = "Commandem's policy gate asks you to review this tool."
		}
	case card.Elicitation != nil:
		reason = "The engine needs your response to a tool form before it can continue."
	}
	card = approvalCard(card, source, reason)
	preview := firstNonEmpty(card.approvalAuditInput, card.ToolInput)
	card.approvalAuditInput, card.approvalPolicyNote = "", ""
	row := journalRow{
		Project: opts.Project, Agent: agent, Mode: opts.Mode, Kind: kind, Cause: cause,
		Preview: preview, Incognito: opts.Incognito,
	}
	if tr, ok := takeEngineCardTrace(card.ConfirmID); ok {
		row.Branch, row.Detail, row.CmdSHA, row.CmdLen = tr.Branch, tr.Detail, tr.CmdSHA, tr.CmdLen
	}
	return journalPresentedApproval(card, row)
}
