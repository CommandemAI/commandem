package triage

import (
	"testing"

	"github.com/CommandemAI/commandem/internal/announce"
)

func TestClassifyAdmiralStatus(t *testing.T) {
	for _, provider := range []string{"claude", "codex", "antigravity"} {
		t.Run(provider, func(t *testing.T) {
			for _, tc := range []struct {
				name, body string
				kind       announce.Kind
				known, adm bool
				want       Delivery
			}{
				{"routine", "Push is running", announce.KindStatus, true, true, Batch},
				{"failure disguised as status", "Push failed.", announce.KindStatus, true, true, Immediate},
				{"main failure", "MAIN IS RED", announce.KindStatus, true, true, Immediate},
				{"refused land", "Land refused by gate", announce.KindStatus, true, true, Immediate},
				{"owner step", "[commandem owner step t-42]", announce.KindStatus, true, true, Immediate},
				{"security alert", "SECURITY: credentials exposed", announce.KindStatus, true, true, Immediate},
				{"declared failure", "Incident update", announce.KindFailure, true, true, Immediate},
				{"owner decision", "Pick this value", announce.KindDecision, true, true, Immediate},
				{"untagged", "Push is running", "", true, true, Immediate},
				{"unknown sender", "Push is running", announce.KindStatus, false, true, Immediate},
				{"unknown kind", "Push is running", announce.Kind("future"), true, true, Immediate},
				{"another target", "Push is running", announce.KindStatus, true, false, Immediate},
				{"empty status", " ", announce.KindStatus, true, true, Immediate},
			} {
				t.Run(tc.name, func(t *testing.T) {
					record := announce.Record{Kind: tc.kind, From: provider + "@fixture", Message: tc.body}
					if got := Classify(record, tc.known, tc.adm); got != tc.want {
						t.Fatalf("classification = %s, want %s", got, tc.want)
					}
				})
			}
		})
	}
}
