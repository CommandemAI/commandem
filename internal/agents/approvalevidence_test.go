package agents

import "testing"

func TestApprovalEvidenceUsesBoundedCategoricalAttribution(t *testing.T) {
	for input, want := range map[string]string{
		"": "desktop_chat", "web_api": "web_api",
		"cli": "cli", "shared policy": "policy",
		"provider": "provider", "untrusted arbitrary prose": "other",
	} {
		if got := approvalDecisionSource(input); got != want {
			t.Errorf("approvalDecisionSource(%q)=%q want %q", input, got, want)
		}
	}
	if got := approvalActionClass("Bash"); got != "command" {
		t.Fatalf("Bash class=%q", got)
	}
	if got := approvalActionClass("Write"); got != "file_change" {
		t.Fatalf("Write class=%q", got)
	}
	if got := contentFreeToken("display label with spaces"); got != "" {
		t.Fatalf("free-form identity survived: %q", got)
	}
	if got := approvalProvider("api:person@example.com"); got != "api" {
		t.Fatalf("custom provider leaked profile identity: %q", got)
	}
}
