package announce

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// Regression control: the named insert/claim can survive a crash before the
// deferred terminal write. A terminal named record resolves that old episode;
// it must not suppress a later independently observed rejection for 14 days.
func TestAutoResumeReconcilesTerminalNamedBeforeNextEpisode(t *testing.T) {
	cases := []struct {
		name       string
		named      Outcome
		want       DeferredOutcome
		newAllowed bool
	}{
		{"stored-remains-active", OutcomeStored, DeferredPending, false},
		{"uncertain-resolves-without-replay", OutcomeUncertain, DeferredReleased, true},
		{"delivered-resolves", OutcomeDelivered, DeferredReleased, true},
		{"cancelled-resolves", OutcomeCancelled, DeferredCancelled, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			spec, created := autoFixture(t)
			old := autoStage(t, spec, created)
			now := spec.Binding.ResetAt.Add(time.Minute)
			named := NamedRecord{SchemaVersion: AutoResumeSchemaVersion, ID: old.ID, Name: old.Name, Project: old.Project, PreferenceKey: old.PreferenceKey,
				Message: old.Message, CreatedAt: now, ExpiresAt: now.Add(NamedTTL), Outcome: tc.named, AutoResume: old.AutoResume}
			if tc.named != OutcomeStored {
				named.Message = ""
				named.ResolvedAt = &now
				if tc.named == OutcomeUncertain || tc.named == OutcomeDelivered {
					named.RecipientAddress = spec.Binding.OwnerAddress
				}
			}
			if err := ValidateNamedRecord(named); err != nil {
				t.Fatal(err)
			}
			namedPath := filepath.Join(NamedDir(), old.ID+".json")
			before := putNamedJSON(t, namedPath, named)
			next := spec
			next.Binding.Episode = "episode-after-terminal"
			next.Binding.RejectedAt = now
			next.Binding.ResetAt = now.Add(time.Hour)
			staged, err := StageAutoResume(next, "next step: synthetic subsequent rejection", now)
			if tc.newAllowed && err != nil {
				t.Fatalf("terminal named %s still wedges old deferred episode: %v", tc.named, err)
			}
			if !tc.newAllowed && err == nil {
				t.Fatal("stored named control admitted a second active episode")
			}
			if tc.newAllowed && staged.ID == old.ID {
				t.Fatal("new rejection reused old episode ID")
			}
			records, err := ListDeferred()
			if err != nil {
				t.Fatal(err)
			}
			found := false
			for _, record := range records {
				if record.ID == old.ID {
					found = true
					if record.Outcome != tc.want {
						t.Fatalf("old outcome=%s, want %s", record.Outcome, tc.want)
					}
					if tc.newAllowed && (record.Message != "" || len(record.Options) != 0 || record.ResolvedAt == nil || record.ReleaseReason == "") {
						t.Fatal("old episode not reconciled body-free")
					}
					if !sameAutoBinding(record.AutoResume, old.AutoResume) {
						t.Fatal("reconciliation changed captured evidence")
					}
				}
			}
			if !found {
				t.Fatal("reconciliation erased old audit record")
			}
			after, err := os.ReadFile(namedPath)
			if err != nil {
				t.Fatal(err)
			}
			if string(before) != string(after) {
				t.Fatal("reconciliation rewrote the named claim/outcome")
			}
			if tc.newAllowed {
				neverRead := func(context.Context, string, string) (GateObservation, error) {
					t.Fatal("resolved old episode invoked usage reader")
					return GateObservation{}, nil
				}
				check, err := ReleaseAutoResume(context.Background(), old.ID, spec, neverRead, now)
				if err != nil || check.Ready {
					t.Fatalf("resolved old ID became actionable: %+v/%v", check, err)
				}
			}
		})
	}
}

func TestAutoResumeReconciliationRefusesMismatchedNamedEvidence(t *testing.T) {
	spec, created := autoFixture(t)
	old := autoStage(t, spec, created)
	now := spec.Binding.ResetAt.Add(time.Minute)
	wrong := *old.AutoResume
	wrong.SessionID = "different-native-session"
	named := NamedRecord{SchemaVersion: AutoResumeSchemaVersion, ID: old.ID, Name: old.Name, Project: old.Project, PreferenceKey: old.PreferenceKey,
		CreatedAt: now, ExpiresAt: now.Add(NamedTTL), Outcome: OutcomeDelivered, ResolvedAt: &now, RecipientAddress: spec.Binding.OwnerAddress, AutoResume: &wrong}
	if err := ValidateNamedRecord(named); err != nil {
		t.Fatal(err)
	}
	putNamedJSON(t, filepath.Join(NamedDir(), old.ID+".json"), named)
	before, err := os.ReadFile(filepath.Join(DeferredDir(), old.ID+".json"))
	if err != nil {
		t.Fatal(err)
	}
	next := spec
	next.Binding.Episode = "episode-after-conflict"
	next.Binding.RejectedAt = now
	next.Binding.ResetAt = now.Add(time.Hour)
	if _, err := StageAutoResume(next, "", now); err == nil {
		t.Fatal("mismatched terminal evidence resolved old episode")
	}
	after, err := os.ReadFile(filepath.Join(DeferredDir(), old.ID+".json"))
	if err != nil {
		t.Fatal(err)
	}
	if string(before) != string(after) {
		t.Fatal("conflicting evidence changed deferred audit/payload")
	}
}
