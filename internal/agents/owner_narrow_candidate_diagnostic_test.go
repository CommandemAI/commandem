package agents

import (
	"testing"

	"github.com/CommandemAI/commandem/internal/policy"
)

// Only production's existing one-wrapper/segment expansion is used. None of
// these command strings is executed, and no new shell grammar is assumed.
func TestOwnerNarrowExceptionRecognizedCandidatesRequireRepair(t *testing.T) {
	for _, tc := range []struct {
		name, inner, command string
	}{
		{"one_sh_wrapper", "make release*", "sh -c 'make release*'"},
		{"late_and_segment", "make release*", "echo synthetic-ok && make release*"},
		{"literal_quote_in_one_wrapper", "make release'quoted'", "sh -c \"make release'quoted'\""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if !ownerRuleHas(codexDenyCandidates(tc.command), tc.inner) {
				t.Fatal("INSTRUMENT_INVALID: existing production expansion did not recognize the literal inner candidate")
			}
			f := ownerNarrowFixture(t, tc.inner)
			ownerNarrowObserve(t, f, tc.command, "ask", ownerNarrowExpectedReason(tc.inner))
		})
	}
}

func TestOwnerAskRecognizedWrapperRequiresRealCard(t *testing.T) {
	for _, tc := range []struct {
		name, owner, repository, source string
	}{
		{"owner", `ask = ["curl"]`, "", "global"},
		{"repository", "", `ask = ["curl"]`, "project"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			inner := "curl https://owner-rule.invalid/resource"
			command := "sh -c '" + inner + "'"
			if !ownerRuleHas(codexDenyCandidates(command), inner) {
				t.Fatal("INSTRUMENT_INVALID: existing production expansion did not recognize curl wrapper")
			}
			f := newOwnerRuleGateFixture(t, tc.owner, tc.repository, AutonomyGuardedWeb, false)
			if verdict, rule := explicitPolicyView(f.effective).Test(inner); verdict != "ask" || rule.Source != tc.source {
				t.Fatalf("INSTRUMENT_INVALID: actual inner Ask/source absent: verdict=%s rule=%+v want_source=%s", verdict, rule, tc.source)
			}
			if tc.source == "global" && !ownerRuleHas(f.global.Ask, "curl") || tc.source == "project" && !ownerRuleHas(f.project.Ask, "curl") {
				t.Fatal("INSTRUMENT_INVALID: actual policy file did not deliver the requested Ask")
			}
			// The ordinary Ask note is the rule's FriendlyName, not a
			// fabricated narrow-exception repair reason. Candidate expansion
			// must preserve both owner authority and repository intersection.
			ownerNarrowObserve(t, f, command, "ask", "curl")
		})
	}
}

func TestOwnerRecognizedCandidatesPreserveResolvedOpposites(t *testing.T) {
	for _, tc := range []struct {
		name, owner, inner, command, want string
	}{
		{"owner_deny_wrapper", "deny = [\"make\"]\nallow = [\"make release*\"]", "make debug", "sh -c 'make debug && make release*'", "deny"},
		{"qualified_inner_allow_over_broader_ask", "ask = [\"make\"]\nallow = [\"make release\"]", "make release target", "sh -c 'make release target'", "allow"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if !ownerRuleHas(codexDenyCandidates(tc.command), tc.inner) {
				t.Fatal("INSTRUMENT_INVALID: existing expansion did not recognize the healthy inner candidate")
			}
			f := newOwnerRuleGateFixture(t, tc.owner, "", AutonomyGuardedWeb, false)
			verdict, rule := f.effective.Test(tc.inner)
			if tc.want == "allow" && (verdict != "allow" || rule.Source != "global" || rule.Entry != policy.NormalizeEntry("make release")) {
				t.Fatalf("INSTRUMENT_INVALID: qualified narrower owner Allow was not effective: %s/%+v", verdict, rule)
			}
			if tc.want == "deny" && (verdict != "deny" || rule.Source != "global") {
				t.Fatalf("INSTRUMENT_INVALID: actual owner Deny was not effective: %s/%+v", verdict, rule)
			}
			ownerNarrowObserve(t, f, tc.command, tc.want, "")
		})
	}
}
