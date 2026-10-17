package agentaccount

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestClaudeStatusSharedProjection(t *testing.T) {
	for _, tc := range []struct {
		name, input, kind, org string
		valid                  bool
	}{
		{"api first", `{"loggedIn":true,"subscriptionType":"max","apiKeySource":"environment","orgName":"Example Team","email":"private@example.invalid"}`, "api_credits", "Example Team", true},
		{"subscription", `{"loggedIn":true,"subscriptionType":"max","apiKeySource":"none"}`, "subscription", "", true},
		{"optional malformed", `{"loggedIn":true,"apiKeySource":{},"orgName":123}`, "unknown", "", true},
		{"personal org", `{"loggedIn":true,"orgName":"User's Individual Org"}`, "unknown", "", true},
		{"signed out", `{"loggedIn":false}`, "", "", false},
		{"missing", `{}`, "", "", false},
		{"wrong core", `{"loggedIn":"true"}`, "", "", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, ok := ClaudeStatus([]byte(tc.input))
			if ok != tc.valid {
				t.Fatalf("valid=%v", ok)
			}
			if !ok {
				return
			}
			if got.BillingKind != tc.kind || got.OrgName != tc.org {
				t.Fatalf("projection=%+v", got)
			}
			data, _ := json.Marshal(got.Report("work"))
			if strings.Contains(string(data), "private@example.invalid") {
				t.Fatal("email escaped")
			}
		})
	}
}

func TestClaudeStatusExplicitSignedOutReport(t *testing.T) {
	status, valid := ParseClaudeStatus([]byte(`{"loggedIn":false}`))
	if !valid || status.LoggedIn {
		t.Fatal("explicit signed-out core lost")
	}
	if status.Report("work")["logged_in"] != false {
		t.Fatal("signed-out projection became signed-in")
	}
	if _, admitted := ClaudeStatus([]byte(`{"loggedIn":false}`)); admitted {
		t.Fatal("legacy admission wrapper changed")
	}
}
