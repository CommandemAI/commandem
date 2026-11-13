package privacygate

import (
	"sort"

	"github.com/Scarcrux/commandem/internal/privacy"
	"github.com/Scarcrux/commandem/internal/support"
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
	// Text the owner did not write (relayed, automatic, agent, unknown) and
	// every unattended request: logged by default, stricter only by opt-in.
	RowLogOnly    = "log_only_default"
	RowOtherAsk   = "other_ask"
	RowOtherBlock = "other_block"
)

// ownerRule resolves the effective owner-message rule for a project and where
// it came from: the owner's settings.toml (per-project, then global), else the
// default. A variable so tests can pin it.
var ownerRule = support.ReadOwnerMessagesRule

// otherRule is the same for text the owner did not write and for unattended
// requests (privacy_other_messages). Default label: log only.
var otherRule = support.ReadOtherMessagesRule

// personalFindings reports whether every finding is personal data or financial,
// wherever it came from (composed text, carried context). Configured patterns
// and anything else are the owner's explicit instructions and are not relaxed.
func personalFindings(findings []privacy.Finding) bool {
	if len(findings) == 0 {
		return false
	}
	for _, f := range findings {
		if f.Category != "personal_data" && f.Category != "financial" {
			return false
		}
	}
	return true
}

func hasPromptFinding(findings []privacy.Finding) bool {
	for _, f := range findings {
		if f.Path == "prompt" {
			return true
		}
	}
	return false
}

// ownerGoverned reports whether the owner-message rule applies: only to a
// finding in text the owner composed or sent, in a watched chat. This is the
// SECOND of two independent guards that keep an unattended request or an
// agent process off the owner rule. The first is ResolveAuthorship, which has
// already forced such a request's authorship to agent; this one refuses on the
// request's own flags even if a caller hands in an owner authorship. Each has
// its own test (TestGuard...), and each test fails when its guard is removed.
func ownerGoverned(author Authorship, unattended, agentProcess bool, findings []privacy.Finding) bool {
	return !unattended && !agentProcess && author.owner() && hasPromptFinding(findings)
}

var ruleRank = map[string]int{RuleLabel: 0, RuleAsk: 1, RuleBlock: 2}

// softFindings reports whether every finding is personal data or financial and
// came from the text the client composed (path "prompt"). Carried context
// (path "context") and workspace files can never be labelled as the owner's.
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
		if !isCovered(d) {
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

// applyOwnerContent is the ONLY place a reviewable decision is softened, and
// it softens one thing: a personal-data finding (require_ack, cause
// sensitive_findings).
//
// Owner decision 2026-11-13: "Log-only everywhere for personal data; refuse
// only credentials and projects I marked restricted". So by default such a
// finding is admitted with a label and a receipt for EVERY authorship, watched
// or unattended, in every mode. Two opt-in settings make it stricter: the
// owner rule for the owner's own text in a watched chat, the other rule for
// everything else (relayed, automatic, agent, unknown, carried context and all
// unattended requests). A request that mixes both takes the stricter rule.
//
// Everything else is returned untouched: credentials, posture and strict are
// blocks before this point; restricted context, configured patterns and
// declared categories keep their refusal.
func applyOwnerContent(req Request, mode privacy.Mode, res Result) Result {
	d := res.Decision
	author := ResolveAuthorship(req.Authorship, req.Unattended)
	if d.Decision != privacy.DecisionRequireAck || d.Cause != privacy.CauseSensitiveFindings {
		return res
	}
	d.Authorship = string(author)
	res.Decision = d
	if res.Scan.RestrictedContext || !personalFindings(res.Scan.Findings) {
		return res
	}
	watched := !req.Unattended && !AgentProcess()
	// A value the owner already acknowledged this session is covered, whoever
	// composed the text now (carried context included), so a moved or resent
	// finding does not prompt twice. Never for an unattended or agent process.
	if watched && (coveredFindings(res.Scan.Findings) || coveredAcrossSegments(res.Scan.Findings)) {
		d.Decision = privacy.DecisionAllow
		d.Labelled = true
		d.RuleID = RowCoveredValue
		d.RuleSource = SourceDefault
		d.Reason = "personal data already acknowledged this session; labelled, not blocked"
		res.Categories = findingKinds(res.Scan.Findings)
		res.Decision = d
		return res
	}
	// Which rule governs. The owner rule covers only findings in text the
	// owner composed or sent in a watched chat; anything else is "other".
	ownerClass := ownerGoverned(author, req.Unattended, AgentProcess(), res.Scan.Findings)
	otherClass := !ownerClass || !softFindings(res.Scan.Findings)
	rule, source, rows := "", "", [3]string{}
	if ownerClass {
		rule, source = ownerRule(res.Project)
		rows = [3]string{RowOwnerLabel, RowOwnerAsk, RowOwnerBlock}
	}
	if otherClass {
		r, s := otherRule(res.Project)
		if !ownerClass || ruleRank[r] > ruleRank[rule] {
			rule, source = r, s
			rows = [3]string{RowLogOnly, RowOtherAsk, RowOtherBlock}
		}
	}
	d.RuleSource = source
	res.Categories = findingKinds(res.Scan.Findings)
	switch rule {
	case RuleLabel:
		d.Decision = privacy.DecisionAllow
		d.Labelled = true
		d.RuleID = rows[0]
		d.InsertedContent = ownerClass && author == AuthorOwnerRelayed
		d.Reason = "personal data found; logged and labelled, not blocked"
	case RuleAsk:
		d.RuleID = rows[1]
	default:
		d.RuleID = rows[2]
	}
	res.Decision = d
	return res
}
