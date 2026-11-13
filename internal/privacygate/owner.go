package privacygate

import (
	"sort"

	"github.com/CommandemAI/commandem/internal/privacy"
	"github.com/CommandemAI/commandem/internal/support"
)

// The owner-message rule (contract/vocab.json privacy_owner_messages_rules).
const (
	RuleLabel = "label" // owner-written personal data is admitted with a content-free label
	RuleAsk   = "ask"   // the owner acknowledges once per matched value
	RuleBlock = "block" // today's behaviour: refused, not answerable over the chat protocol
)

// Rule sources (contract/vocab.json privacy_rule_sources).
const (
	SourceDefault = "default"
	SourceGlobal  = "global_setting"
	SourceProject = "project_setting"
)

// Decision row ids recorded on receipts, labels and previews.
const (
	RowOwnerLabel   = "owner_label"
	RowOwnerAsk     = "owner_ask"
	RowOwnerBlock   = "owner_block"
	RowCoveredValue = "covered_value"
)

// ownerRule resolves the effective owner-message rule for a project and where
// it came from: the owner's settings.toml (per-project, then global), else the
// default. A variable so tests can pin it.
var ownerRule = support.ReadOwnerMessagesRule

// softFindings reports whether every finding is personal data or financial and
// came from the text the client composed (path "prompt"). Carried context
// (path (owner request)) and workspace files can never be labelled as the owner's.
func softFindings(findings []privacy.Finding) bool {
	if len(findings) == 0 {
		return false
	}
	for _, f := range findings {
		if f.Path != "prompt" || (f.Category != "personal_data" && f.Category != "financial") {
			return false
		}
	}
	return true
}

// coveredAcrossSegments is coveredFindings for text that mixes composed and
// carried segments: covered values may come from either (path prompt|context).
func coveredAcrossSegments(findings []privacy.Finding) bool {
	if len(findings) == 0 {
		return false
	}
	for _, f := range findings {
		if f.Path != "prompt" && f.Path != "context" {
			return false
		}
		if f.Category != "personal_data" && f.Category != "financial" {
			return false
		}
	}
	digests, all := findingDigests(findings)
	if !all {
		return false
	}
	acks.mu.Lock()
	defer acks.mu.Unlock()
	for _, d := range digests {
		if !acks.covered[d] {
			return false
		}
	}
	return true
}

func findingKinds(findings []privacy.Finding) []string {
	seen := map[string]bool{}
	var kinds []string
	for _, f := range findings {
		if !seen[f.Kind] {
			seen[f.Kind] = true
			kinds = append(kinds, f.Kind)
		}
	}
	sort.Strings(kinds)
	return kinds
}

// applyOwnerContent is the ONLY place authorship can soften a decision, and it
// softens one thing: a reviewable personal-data finding (require_ack, cause
// sensitive_findings) in the text the owner themselves wrote or inserted.
// Everything else is returned untouched: credentials and posture and strict are
// blocks before this point; unattended and agent-process requests never reach
// the label path under ANY setting; carried context, workspace findings,
// operator patterns and declared categories keep today's refusal.
func applyOwnerContent(req Request, mode privacy.Mode, res Result) Result {
	d := res.Decision
	author := ResolveAuthorship(req.Authorship, req.Unattended)
	if d.Decision != privacy.DecisionRequireAck || d.Cause != privacy.CauseSensitiveFindings {
		return res
	}
	d.Authorship = string(author)
	res.Decision = d
	if req.Unattended || AgentProcess() || res.Scan.RestrictedContext {
		return res
	}
	// A value the owner already acknowledged this session is covered, whoever
	// composed the text now (carried context included), so a moved or resent
	// finding does not prompt twice.
	if coveredFindings(res.Scan.Findings) || coveredAcrossSegments(res.Scan.Findings) {
		d.Decision = privacy.DecisionAllow
		d.Labelled = true
		d.RuleID = RowCoveredValue
		d.RuleSource = SourceDefault
		d.Reason = "personal data already acknowledged this session; labelled, not blocked"
		res.Categories = findingKinds(res.Scan.Findings)
		res.Decision = d
		return res
	}
	if !softFindings(res.Scan.Findings) || !author.owner() || mode != privacy.ModeStandard {
		return res
	}
	rule, source := ownerRule(res.Project)
	d.RuleSource = source
	res.Categories = findingKinds(res.Scan.Findings)
	switch rule {
	case RuleLabel:
		d.Decision = privacy.DecisionAllow
		d.Labelled = true
		d.RuleID = RowOwnerLabel
		d.InsertedContent = author == AuthorOwnerRelayed
		d.Reason = "owner-written message carries personal data; labelled, not blocked"
	case RuleAsk:
		d.RuleID = RowOwnerAsk
	default:
		d.RuleID = RowOwnerBlock
	}
	res.Decision = d
	return res
}
