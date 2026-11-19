package privacy

import "testing"

// 2026-09-25 mission 559: a queued task's approved plan quoted this repo's
// own commit trailer convention ("Co-Authored-By: ... <noreply@anthropic.com>")
// and the local scan flagged it as personal_data/email_address, so the
// privacy gate refused to launch an unattended run over its own approved
// plan text. Neither a bot's noreply address nor a synthetic test/example
// address is an individual's personal data.
func TestNonPersonalEmailRecognizesNoReplySenders(t *testing.T) {
	for _, addr := range []string{
		"noreply@anthropic.com",
		"no-reply@anthropic.com",
		"NoReply@Example.org", // case-insensitive
		"donotreply@service.io",
		"do-not-reply@service.io",
		"12345+scarcrux@users.noreply.github.com", // GitHub's own convention
	} {
		if !nonPersonalEmail(addr) {
			t.Errorf("nonPersonalEmail(%q) = false, want true (automated sender)", addr)
		}
	}
}

func TestNonPersonalEmailRecognizesReservedTestDomains(t *testing.T) {
	for _, addr := range []string{
		"t@t.example.com",
		"a@example.com",
		"a@example.org",
		"a@example.net",
		"student@example.edu",
		"user@mail.example.com", // a subdomain of a reserved domain
		"x@test",
		"x@localhost",
		"x@my.invalid",
	} {
		if !nonPersonalEmail(addr) {
			t.Errorf("nonPersonalEmail(%q) = false, want true (reserved test domain)", addr)
		}
	}
}

func TestNonPersonalEmailStillFlagsRealAddresses(t *testing.T) {
	for _, addr := range []string{
		"jane.doe@gmail.com",
		"jane.doe@icloud.com",
		"employee@acmecorp.com",
		"reply-to-me@example.com.evil.com", // a reserved domain used as a SUFFIX of an unrelated one -- must not exempt
	} {
		if nonPersonalEmail(addr) {
			t.Errorf("nonPersonalEmail(%q) = true, want false (a real address)", addr)
		}
	}
}

// The exemption must reach the actual finding, not just the pure function.
func TestScanTextExemptsNoReplyAndTestAddresses(t *testing.T) {
	result := ScanResult{Counts: map[string]int{}}
	scanText(&result, "Co-Authored-By: Claude <noreply@anthropic.com>\ncontact jane.doe@gmail.com for help\nfixture: t@example.com\n", "f.md", nil)
	if result.Counts["personal_data"] != 1 {
		t.Fatalf("counts = %+v, want exactly 1 (only the real address)", result.Counts)
	}
	for _, f := range result.Findings {
		if f.Line == 1 || f.Line == 3 {
			t.Fatalf("finding on an exempt line: %+v", f)
		}
	}
}
