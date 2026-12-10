// Package autogate decides one tool call for a Claude chat running in its own
// Auto permission mode (owner scope, 2026-12-08). Commandem answers only where
// the owner's rules say something; everything else is left to Claude's own
// classifier.
package autogate

import (
	"github.com/CommandemAI/commandem/internal/agentpolicy"
	"github.com/CommandemAI/commandem/internal/policy"
)

// Answer is the hook's reply.
type Answer string

const (
	Allow Answer = "allow"
	Deny  Answer = "deny"
	Ask   Answer = "ask"
	// Defer returns no decision, so Claude's Auto classifier decides.
	Defer Answer = "defer"
)

// Decision is an answer and the rule behind it.
type Decision struct {
	Answer Answer
	Rule   string // the deciding entry; empty for Defer
	Source string // floor, global, project, named, publishing; empty for Defer
	// Disclosed are built-in hits that did not card because Claude Auto is
	// not Ask mode; the gate logs and shows each one.
	Disclosed []agentpolicy.Hit
}

// Decide answers one call, in this order: an unlifted floor-tier named entry,
// a policy Deny that is hard (below) and recognized publishing deny; an
// unlifted approval-tier named entry and a policy Ask ask; an explicit owner
// or project Allow allows; anything else defers to Claude's classifier.
//
// (owner request) is the floor Full mode keeps: every Deny from the owner or a project,
// a ProtectedFloor entry, the code-level floor checks (hook bypass, a nested
// commandem agent) and an unreadable policy. The liftable floor entries Full
// allows (git push, gh, curl, wget, WebFetch) defer instead.
func Decide(eff policy.Effective, q agentpolicy.ProtectedQuery) Decision {
	d := decide(eff, q)
	if d.Answer != Deny {
		// A refused call did not run, so nothing ran without a card.
		_, _, d.Disclosed = agentpolicy.NamedVerdictMode(eff, q, false)
		if hits := agentpolicy.PublishingMatch("Bash", q.Command); q.Tool == "Bash" && ownSiteDeploy(hits) {
			d.Disclosed = append(d.Disclosed, agentpolicy.Hit{Entry: "publishing", Tier: "approval", Target: hits[0].Project,
				Why: "deploys the owner's own Pages site " + hits[0].Project + " (site_deploy_projects)"})
		}
	}
	return d
}

func decide(eff policy.Effective, q agentpolicy.ProtectedQuery) Decision {
	// Claude Auto is never Ask mode: a built-in Disclose hit does not ask.
	named, hit, _ := agentpolicy.NamedVerdictMode(eff, q, false)
	if named == "deny" {
		return Decision{Answer: Deny, Rule: hit.Entry, Source: "named"}
	}
	verdict, rule := "", policy.Rule{}
	switch {
	case q.Tool == "Bash" && q.Command != "":
		verdict, rule = eff.Test(q.Command)
	case q.Tool == "WebFetch":
		verdict, rule = eff.Test("WebFetch")
	}
	if verdict == "deny" && hardDeny(rule) {
		return Decision{Answer: Deny, Rule: rule.Entry, Source: rule.Source}
	}
	if q.Tool == "Bash" {
		if hits := agentpolicy.PublishingMatch("Bash", q.Command); len(hits) > 0 && !ownSiteDeploy(hits) {
			return Decision{Answer: Deny, Rule: hits[0].Name, Source: "publishing"}
		}
	}
	if named == "ask" {
		return Decision{Answer: Ask, Rule: hit.Entry, Source: "named"}
	}
	if verdict == "ask" {
		return Decision{Answer: Ask, Rule: rule.Entry, Source: rule.Source}
	}
	if verdict == "allow" && rule.Entry != "" && (rule.Source == "global" || rule.Source == "project") {
		return Decision{Answer: Allow, Rule: rule.Entry, Source: rule.Source}
	}
	return Decision{Answer: Defer}
}

var liftableFloor = func() map[string]bool {
	protected := map[string]bool{}
	for _, e := range policy.ProtectedFloor() {
		protected[e] = true
	}
	out := map[string]bool{}
	for _, e := range policy.DefaultFloor() {
		if !protected[e] {
			out[e] = true
		}
	}
	return out
}()

func hardDeny(r policy.Rule) bool {
	return r.Source != "floor" || !liftableFloor[r.Entry]
}

// ownSiteDeploy: owner 2026-12-10, a wrangler pages deploy of one of the
// owner's allowlisted sites is not refused in Auto; it is disclosed instead.
func ownSiteDeploy(hits []agentpolicy.PublishHit) bool {
	return agentpolicy.SiteDeployOnly(hits, policy.SiteDeployProjects)
}
