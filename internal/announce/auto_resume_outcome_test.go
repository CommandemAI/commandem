package announce

import (
	"context"
	"path/filepath"
	"testing"
	"time"
)

func TestAutoResumeCheckProjectsLifecycleOutcomeWithoutUsageReader(t *testing.T) {
	for _, state := range []string{"pending", "stored", "uncertain", "delivered", "cancelled", "expired"} {
		t.Run(state, func(t *testing.T) {
			spec, created := autoFixture(t)
			record := autoStage(t, spec, created)
			now := spec.Binding.ResetAt.Add(time.Minute)
			switch state {
			case "stored", "uncertain", "delivered":
				if _, err := ReleaseAutoResume(context.Background(), record.ID, spec, autoReader(t, spec, now), now); err != nil {
					t.Fatal(err)
				}
				if state != "stored" {
					named, err := ListNamed()
					if err != nil {
						t.Fatal(err)
					}
					n := named[0]
					n.Outcome = Outcome(state)
					n.Message = ""
					n.Options = nil
					n.ResolvedAt = &now
					n.RecipientAddress = spec.Binding.OwnerAddress
					if err := ValidateNamedRecord(n); err != nil {
						t.Fatal(err)
					}
					putNamedJSON(t, filepath.Join(NamedDir(), n.ID+".json"), n)
				}
			case "cancelled":
				if err := CancelAutoResume(record.ID, spec, now); err != nil {
					t.Fatal(err)
				}
			case "expired":
				now = record.ExpiresAt
			}
			// Closed lifecycle must remain visible when telemetry cannot be read. It
			// is the explicit signal native uses to clear a completed pending card.
			check, err := CheckAutoResume(context.Background(), record.ID, spec, nil, now)
			if err != nil || check.Ready || check.Outcome != state {
				t.Fatalf("state=%s check=%+v err=%v", state, check, err)
			}
		})
	}
}
