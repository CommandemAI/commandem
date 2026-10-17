package agentaccount

import (
	"encoding/json"
	"strings"
)

// ClaudeStatusEvidence is the shared, selected-field native auth projection.
// It carries no email, organization id, credentials or raw CLI output.
type ClaudeStatusEvidence struct {
	LoggedIn    bool
	Method      string
	Plan        string
	BillingKind string
	OrgName     string
}

// ClaudeStatus preserves the established core-auth refusal and independently
// decodes optional metadata. Native command exit status is checked by callers.
func ClaudeStatus(output []byte) (ClaudeStatusEvidence, bool) {
	status, valid := ParseClaudeStatus(output)
	return status, valid && status.LoggedIn
}

// ParseClaudeStatus also distinguishes an explicit signed-out status from an
// unparseable core response for read-only inventory consumers.
func ParseClaudeStatus(output []byte) (ClaudeStatusEvidence, bool) {
	var status struct {
		LoggedIn         *bool           `json:"loggedIn"`
		AuthMethod       string          `json:"authMethod"`
		APIKeySource     json.RawMessage `json:"apiKeySource"`
		SubscriptionType string          `json:"subscriptionType"`
		OrgName          json.RawMessage `json:"orgName"`
	}
	if json.Unmarshal(output, &status) != nil || status.LoggedIn == nil {
		return ClaudeStatusEvidence{}, false
	}
	var source, org string
	_ = json.Unmarshal(status.APIKeySource, &source)
	_ = json.Unmarshal(status.OrgName, &org)
	return ClaudeStatusEvidence{LoggedIn: *status.LoggedIn, Method: status.AuthMethod, Plan: status.SubscriptionType,
		BillingKind: ClaudeBillingKind(status.SubscriptionType, source), OrgName: ClaudeShareableOrgName(org)}, true
}

func (s ClaudeStatusEvidence) Report(account string) map[string]any {
	report := map[string]any{"agent": "claude", "logged_in": s.LoggedIn, "method": s.Method, "plan": s.Plan, "billing_kind": s.BillingKind}
	if account != "" {
		report["account"] = account
	}
	if s.OrgName != "" {
		report["org_name"] = s.OrgName
	}
	return report
}

// ClaudeBillingKind gives API credentials precedence over a subscription.
func ClaudeBillingKind(subscriptionType, apiKeySource string) string {
	if source := strings.TrimSpace(apiKeySource); source != "" && !strings.EqualFold(source, "none") {
		return "api_credits"
	}
	if strings.TrimSpace(subscriptionType) != "" {
		return "subscription"
	}
	return "unknown"
}

// ClaudeShareableOrgName omits personal-org shapes and email-bearing names.
func ClaudeShareableOrgName(name string) string {
	name = strings.TrimSpace(name)
	if strings.Contains(name, "@") {
		return ""
	}
	lower := strings.ToLower(strings.ReplaceAll(name, "’", "'"))
	if strings.HasSuffix(lower, "'s organization") || strings.HasSuffix(lower, "'s individual org") {
		return ""
	}
	return name
}
