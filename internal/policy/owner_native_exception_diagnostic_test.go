package policy

import "testing"

// Existing API: these are literal strings passed to policy, never shell input.
// Expected semantic RED on 002: every unqualified winning child is Allow.
func TestOwnerUnqualifiedNativeExceptionRequiresRepairAsk(t *testing.T) {
	for _, tc := range []struct{ name, child string }{
		{"comma", "make release,extra"},
		{"colon", "make release:extra"},
		{"equals", "make release=extra"},
		{"star_literal", "make release*"},
		{"quote_literal", "make release'quoted'"},
		{"unicode", "make releaseé"},
		{"at", "make release@extra"},
		{"backslash", "make release\\extra"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			eff := EffectiveMerge(Policy{Deny: []string{"make"}, Allow: []string{tc.child}}, Policy{})
			verdict, rule := eff.Test(tc.child)
			if verdict != "ask" || rule.Source != "global" || rule.Entry != NormalizeEntry(tc.child) {
				t.Errorf("OWNER_NATIVE_EXCEPTION_REPAIR_ASK: got %s/%s/%q; unqualified winning owner exception must require repair/interactive review", verdict, rule.Source, rule.Entry)
			}
		})
	}
}

func TestOwnerNativeExceptionRepairKeepsLiteralBoundaries(t *testing.T) {
	for _, tc := range []struct {
		name, deny, ask, allow, projectDeny, projectAsk, command, want, wantSource string
	}{
		{name: "qualified_child", deny: "make", allow: "make release", command: "make release target", want: "allow"},
		{name: "unsupported_unconflicted_allow_unchanged", allow: "make release,extra", command: "make release,extra", want: "allow"},
		{name: "star_is_not_parsed_as_wildcard", deny: "make", allow: "make release*", command: "make releaseXYZ", want: "deny"},
		{name: "equal_deny_still_wins", deny: "make release", allow: "make release", command: "make release", want: "deny"},
		{name: "repository_deny_intersects_repair_ask", deny: "make", allow: "make release,extra", projectDeny: "make", command: "make release,extra", want: "deny"},
		{name: "repository_ask_remains_ask", deny: "make", allow: "make release,extra", projectAsk: "make", command: "make release,extra", want: "ask", wantSource: "project"},
		{name: "qualified_owner_ask_specificity_unchanged", ask: "make", allow: "make release", command: "make release target", want: "allow"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			owner, project := Policy{}, Policy{}
			if tc.deny != "" {
				owner.Deny = []string{tc.deny}
			}
			if tc.ask != "" {
				owner.Ask = []string{tc.ask}
			}
			if tc.allow != "" {
				owner.Allow = []string{tc.allow}
			}
			if tc.projectDeny != "" {
				project.Deny = []string{tc.projectDeny}
			}
			if tc.projectAsk != "" {
				project.Ask = []string{tc.projectAsk}
			}
			eff := EffectiveMerge(owner, project)
			if verdict, rule := eff.Test(tc.command); verdict != tc.want || tc.wantSource != "" && rule.Source != tc.wantSource {
				t.Errorf("literal/scope opposite got %s/%s, want %s/%s", verdict, rule.Source, tc.want, tc.wantSource)
			}
		})
	}
}

func TestOwnerUnsupportedWinningChildIsNotHiddenByQualifiedSibling(t *testing.T) {
	eff := EffectiveMerge(Policy{Deny: []string{"make"}, Allow: []string{"make release", "make release *"}}, Policy{})
	if verdict, rule := eff.Test("make release *"); verdict != "ask" || rule.Entry != NormalizeEntry("make release *") {
		t.Errorf("WINNING_UNSUPPORTED_CHILD_WAS_HIDDEN: got %s/%q; a supported sibling must not silently permit the actual winning unsupported exception", verdict, rule.Entry)
	}
	if verdict, _ := eff.Test("make release target"); verdict != "allow" {
		t.Errorf("qualified sibling itself stopped allowing: %s", verdict)
	}
}
