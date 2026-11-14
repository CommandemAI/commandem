package privacy

import (
	"testing"
)

func TestPrivacyAllCandidateQualification(t *testing.T) {
	// Reserved synthetic email domain and constructed, unissued-data fixtures.
	syntheticEmail := "fixture-recipient" + "@" + "candidate.example"
	exemptEmail := "noreply" + "@" + "candidate.example"
	// A Luhn-valid digit run in a card length is a finding with no issuer or
	// context requirement; only timestamps and ids are exempt (scan.go).
	syntheticCard := "4000000000000002"
	invalidCard := "4000000000000003"
	cases := []struct {
		name, text, kind string
		want             int
	}{
		{"email-positive", syntheticEmail, "email_address", 1},
		{"email-benign", exemptEmail, "email_address", 0},
		{"email-masked", exemptEmail + " then " + syntheticEmail, "email_address", 1},
		{"email-positive-first", syntheticEmail + " then " + exemptEmail, "email_address", 1},
		{"email-repeat-one-line", syntheticEmail + " then " + syntheticEmail, "email_address", 1},
		{"email-two-lines", syntheticEmail + "\n" + syntheticEmail, "email_address", 2},
		{"card-positive", syntheticCard, "payment_card", 1},
		{"card-benign", invalidCard, "payment_card", 0},
		{"card-masked", invalidCard + " then " + syntheticCard, "payment_card", 1},
		{"card-positive-first", syntheticCard + " then " + invalidCard, "payment_card", 1},
		{"card-repeat-one-line", syntheticCard + " then " + syntheticCard, "payment_card", 1},
		{"card-two-lines", syntheticCard + "\n" + syntheticCard, "payment_card", 2},
		{"empty", "ordinary bounded fixture text", "email_address", 0},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, err := ScanText(c.text, ProjectPolicy{})
			if err != nil {
				t.Fatalf("INVALID ScanText: %v", err)
			}
			count := 0
			for _, f := range got.Findings {
				if f.Kind == c.kind {
					count++
				}
			}
			t.Logf("kind=%s findings=%d want=%d", c.kind, count, c.want)
			if count != c.want {
				t.Errorf("kind=%s findings=%d want=%d", c.kind, count, c.want)
			}
		})
	}
}
