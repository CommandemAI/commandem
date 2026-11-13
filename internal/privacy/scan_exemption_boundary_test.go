package privacy

import "testing"

// Each exemption in scan.go names one false-positive class. These rows sit on
// both sides of every boundary so a broader exemption fails here by name.
func TestDetectorExemptionBoundaries(t *testing.T) {
	for _, tc := range []struct {
		text, kind string
		want       bool
	}{
		// internal mail domains are real mailboxes; an ssh target is not
		{"ask jane.doe@acme.corp", "email_address", true},
		{"From: sam@hq.local", "email_address", true},
		{"cc lee@mail.internal", "email_address", true},
		{"nina@office.home signed off", "email_address", true},
		{"omar@mail.office.lan", "email_address", true},
		{"ssh deploy@db01.internal", "email_address", false},
		{"rsync -av ./out ubuntu@staging.lan:/var/www/", "email_address", false},
		// a colon after an address is a remote only with a path and a transport shape
		{"jane@acme.com:2026/11/13", "email_address", true},
		{"jane@acme.com:https://example.org/a", "email_address", true},
		{"jane@acme.com:8080/health", "email_address", true},
		{"jane@acme.com:docs/plan.md", "email_address", true},
		{"git@github.com:org/repo.git", "email_address", false},
		{"git@github.com:org/repo", "email_address", false},
		{"scp ./file pi@raspberrypi.local:~/", "email_address", false},
		// only scale, version and digest names are assets
		{"jane.doe@gmail.com.json", "email_address", true},
		{"backup-jane.doe@gmail.com.log", "email_address", true},
		{"jane.doe@gmail.com.png", "email_address", true},
		{"icon@2x.png", "email_address", false},
		{"Icon@3x.png", "email_address", false},
		{"nginx@sha256.beef", "email_address", false},
		// no issuer list and no context word: Elo, Hipercard, RuPay, Troy
		{"6362970000457013", "payment_card", true},
		{"6062826786276634", "payment_card", true},
		{"8171999927660000", "payment_card", true},
		{"8249000000000004", "payment_card", true},
		{"9792030394440796", "payment_card", true},
		// timestamps and ids only
		{"finished at 1732267302775", "payment_card", false},
		{"tweet_id: 1535829886802208568", "payment_card", false},
		{"card_id: 4242424242424242", "payment_card", true},
		{"visa ending, ts=4242424242424242", "payment_card", true},
		{"4242 4242 4242 4242", "payment_card", true},
	} {
		res, err := ScanText(tc.text, ProjectPolicy{})
		if err != nil {
			t.Fatal(err)
		}
		got := false
		for _, f := range res.Findings {
			got = got || f.Kind == tc.kind
		}
		if got != tc.want {
			t.Errorf("%q: %s detected=%v, want %v", tc.text, tc.kind, got, tc.want)
		}
	}
}
