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
	// The project's own classification decided (confidential or restricted
	// with a satisfied provider posture); neither message setting applies.
	SourceClassification = "project_classification"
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
	// A confidential or restricted project whose provider posture is
	// satisfied: the posture rule admitted the request, and personal data in
	// the text that was sent is labelled like anywhere else. The two message
	// settings do not apply there.
	RowPostureLabel = "posture_satisfied_label"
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

// sentPersonalFindings are the personal-data and financial findings in text
// that is sent to the provider: the composed text and carried context. A
// workspace file is scanned for a classified project but is not sent by this
// request, so it is never part of a label.
func sentPersonalFindings(findings []privacy.Finding) []privacy.Finding {
	var sent []privacy.Finding
	for _, f := range findings {
		if (f.Path == "prompt" || f.Path == "context") && (f.Category == "personal_data" || f.Category == "financial") {
			sent = append(sent, f)
		}
	}
	return sent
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
// One more thing is added, never removed: the label. In a confidential or
// restricted project whose provider posture is satisfied the posture rule has
// already admitted the request, and the two settings do not apply there; but
// personal data in the text that is sent is still named on the decision, the
// receipt and the chat label, like anywhere else (the disclosure invariant).
// It used to go out with finding counts only.
//
// Everything else is returned untouched: credentials, posture and strict are
// blocks before this point; restricted context, configured patterns and
// declared categories keep their refusal.
func applyOwnerContent(req Request, mode privacy.Mode, res Result) Result {
	d := res.Decision
	author := ResolveAuthorship(req.Authorship, req.Unattended)
	if d.Decision == privacy.DecisionAllow &&
		(d.Classification == privacy.ClassificationConfidential || d.Classification == privacy.ClassificationRestricted) {
		if sent := sentPersonalFindings(res.Scan.Findings); len(sent) > 0 {
			d.Labelled = true
			d.Authorship = string(author)
			d.RuleID = RowPostureLabel
			d.RuleSource = SourceClassification
			d.Reason = "project posture requirement satisfied; personal data logged and labelled, not blocked"
			res.Categories = findingKinds(sent)
			res.Decision = d
		}
		return res
	}
	if d.Decision != privacy.DecisionRequireAck || d.Cause != privacy.CauseSensitiveFindings {
		return res
	}
	d.Authorship = string(author)
	res.Decision = d
	if res.Scan.RestrictedContext || !personalFindings(res.Scan.Findings) {
		return res
	}
	watched := !req.Unattended && !AgentProcess()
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
		// A value the owner already acknowledged in THIS chat answers the
		// question, whoever composed the text now (carried context included),
		// so a moved or resent finding does not prompt twice. Looked up only
		// here: after the rule has resolved to ask, so it never beats block,
		// and never for an unattended request or an agent process.
		if watched && coveredFindings(chatScope(res), res.Scan.Findings) {
			d.Decision = privacy.DecisionAllow
			d.Labelled = true
			d.RuleID = RowCoveredValue
			d.RuleSource = SourceDefault
			d.Reason = "personal data already acknowledged in this chat; labelled, not blocked"
		}
	default:
		d.RuleID = rows[2]
	}
	res.Decision = d
	return res
}
