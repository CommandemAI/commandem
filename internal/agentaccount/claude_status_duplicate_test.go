package agentaccount

import "testing"

func TestClaudeStatusDuplicateLoginAssertionIsUnknown(t *testing.T) {
	for _, tc := range []struct{ name, raw string }{
		{"false_then_true", `{"loggedIn":false,"loggedIn":true}`},
		{"true_then_false", `{"loggedIn":true,"loggedIn":false}`},
		{"null_then_true", `{"loggedIn":null,"loggedIn":true}`},
		{"true_then_null", `{"loggedIn":true,"loggedIn":null}`},
		{"repeated_true", `{"loggedIn":true,"loggedIn":true}`},
		{"repeated_false", `{"loggedIn":false,"loggedIn":false}`},
		{"canonical_then_alias", `{"loggedIn":true,"LoggedIn":false}`},
		{"alias_then_canonical", `{"LOGGEDIN":false,"loggedIn":true}`},
		{"escaped_duplicate", `{"loggedIn":false,"\u006coggedIn":true}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			status, valid := ParseClaudeStatus([]byte(tc.raw))
			if valid {
				t.Errorf("ambiguous repeated core was admitted: loggedIn=%v", status.LoggedIn)
			}
			if _, healthy := ClaudeStatus([]byte(tc.raw)); healthy {
				t.Error("ambiguous repeated core became healthy in legacy wrapper")
			}
		})
	}
}

func TestClaudeStatusUniqueLoginAndFutureObjectsRemainCompatible(t *testing.T) {
	for _, tc := range []struct {
		name, raw, kind string
		valid, signedIn bool
	}{
		{"healthy", `{"loggedIn":true,"subscriptionType":"pro"}`, "subscription", true, true},
		{"signed_out", `{"loggedIn":false}`, "unknown", true, false},
		{"single_case_alias", `{"LoggedIn":true}`, "unknown", true, true},
		{"single_escaped_key", `{"\u006coggedIn":true}`, "unknown", true, true},
		{"future_nested_duplicate", `{"loggedIn":true,"future":{"loggedIn":false,"loggedIn":true}}`, "unknown", true, true},
		{"unknown_top_level_duplicate", `{"loggedIn":true,"future":false,"future":true}`, "unknown", true, true},
		{"optional_wrong_type_independent", `{"loggedIn":true,"apiKeySource":42,"subscriptionType":"pro","orgName":[]}`, "subscription", true, true},
		{"null", `{"loggedIn":null}`, "", false, false},
		{"absent", `{}`, "", false, false},
		{"wrong_type", `{"loggedIn":"true"}`, "", false, false},
		{"future_not_core", `{"futureLoggedIn":true}`, "", false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			status, valid := ParseClaudeStatus([]byte(tc.raw))
			if valid != tc.valid || (valid && (status.LoggedIn != tc.signedIn || status.BillingKind != tc.kind)) {
				t.Errorf("core validity/status changed: valid=%v status=%+v", valid, status)
			}
			if _, healthy := ClaudeStatus([]byte(tc.raw)); healthy != (tc.valid && tc.signedIn) {
				t.Error("legacy wrapper confused valid signed-out with admitted healthy")
			}
		})
	}
}
