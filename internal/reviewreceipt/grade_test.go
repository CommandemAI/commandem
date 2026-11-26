package reviewreceipt

import (
	"encoding/json"
	"os"
	"testing"

	"github.com/CommandemAI/commandem/internal/readyreport"
	"github.com/CommandemAI/commandem/internal/verifier"
)

func TestGradeDoesNotUpgradeWeakEvidence(t *testing.T) {
	base, err := os.ReadFile("../readyreport/testdata/ready.v1.json")
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name, kind, command, wantQuality string
		observed, wantOutcome            verifier.Outcome
	}{
		{"behavioral check", "behavioral", "go test ./fixture", "behavioral_red", verifier.Verified, verifier.Verified},
		{"compile failure", "compile_only", "go test ./fixture", "compile_only_red", verifier.Verified, verifier.NotDiscriminating},
		{"no check", "none", "", "no_check", verifier.Verified, verifier.NoCheck},
		{"older READY missing metadata", "", "", "no_check", verifier.Verified, verifier.NoCheck},
		{"work failed", "behavioral", "go test ./fixture", "behavioral_red", verifier.Failed, verifier.Failed},
		{"unapproved check", "behavioral", "go test ./fixture", "behavioral_red", verifier.PassedUnapproved, verifier.PassedUnapproved},
		{"tampered compile check", "compile_only", "go test ./fixture", "compile_only_red", verifier.Tampered, verifier.Tampered},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var fields map[string]any
			if err := json.Unmarshal(base, &fields); err != nil {
				t.Fatal(err)
			}
			if tc.kind != "" {
				fields["red_kind"] = tc.kind
			}
			if tc.command != "" {
				fields["test_command"] = tc.command
			}
			data, err := json.Marshal(fields)
			if err != nil {
				t.Fatal(err)
			}
			report, err := readyreport.Parse(data)
			if err != nil {
				t.Fatal(err)
			}
			got := Assess(tc.observed, report)
			if string(got.CheckQuality) != tc.wantQuality || got.Outcome != tc.wantOutcome {
				t.Fatalf("grade = %+v, want %s / %s", got, tc.wantOutcome, tc.wantQuality)
			}
		})
	}
}
