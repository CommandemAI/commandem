package announce

import (
	"context"
	"testing"
	"time"
)

func TestAutoResumeCancelledContextCannotAuthorizeReadyOrRelease(t *testing.T) {
	for _, operation := range []string{"check", "release"} {
		for _, when := range []string{"before-reader", "reader-returns-valid-after-cancel"} {
			t.Run(operation+"/"+when, func(t *testing.T) {
				spec, created := autoFixture(t)
				record := autoStage(t, spec, created)
				now := spec.Binding.ResetAt.Add(time.Minute)
				ctx, cancel := context.WithCancel(context.Background())
				defer cancel()
				calls := 0
				if when == "before-reader" {
					cancel()
				}
				reader := func(context.Context, string, string) (GateObservation, error) {
					calls++
					cancel()
					// An account implementation can race cancellation and return a usable
					// snapshot with nil error. The core must honor ctx.Err independently.
					return GateObservation{Agent: spec.Binding.Agent, Account: "default", ObservedAt: now, Windows: []GateWindow{{UsedPercent: 10}}}, nil
				}
				var check AutoResumeCheck
				var err error
				if operation == "check" {
					check, err = CheckAutoResume(ctx, record.ID, spec, reader, now)
				} else {
					check, err = ReleaseAutoResume(ctx, record.ID, spec, reader, now)
				}
				if err == nil && check.Ready {
					t.Fatal("cancelled context authorized a ready result")
				}
				if when == "before-reader" && calls != 0 {
					t.Fatalf("cancelled context invoked reader %d times", calls)
				}
				if when != "before-reader" && calls != 1 {
					t.Fatalf("reader cancellation treatment not delivered: calls=%d", calls)
				}
				named, listErr := ListNamed()
				if listErr != nil || len(named) != 0 {
					t.Fatalf("cancelled admission wrote named record: %+v/%v", named, listErr)
				}
				deferred, listErr := ListDeferred()
				if listErr != nil || len(deferred) != 1 || deferred[0].Outcome != DeferredPending {
					t.Fatalf("cancelled check/release altered lifecycle: %+v/%v", deferred, listErr)
				}
			})
		}
	}
}

func TestAutoResumeExpiryPassClearsBodyWithoutUsageReadOrRelease(t *testing.T) {
	spec, created := autoFixture(t)
	record := autoStage(t, spec, created)
	now := record.ExpiresAt.Add(time.Second)
	neverRead := func(context.Context, string, string) (GateObservation, error) {
		t.Fatal("auto expiry invoked usage reader")
		return GateObservation{}, nil
	}
	// Viewing expiry must remain read-only.
	statuses, err := DeferredStatuses(context.Background(), neverRead, now)
	if err != nil || len(statuses) != 1 || statuses[0].Outcome != DeferredExpired {
		t.Fatalf("expiry projection: %+v/%v", statuses, err)
	}
	before, err := ListDeferred()
	if err != nil || before[0].Message == "" || before[0].Outcome != DeferredPending {
		t.Fatal("read-only projection mutated expiry")
	}
	report, err := ReleaseDeferred(context.Background(), neverRead, now)
	if err != nil || report.Checked != 1 || report.Expired != 1 || report.Released != 0 {
		t.Fatalf("auto expiry not finalized: %+v/%v", report, err)
	}
	after, err := ListDeferred()
	if err != nil || len(after) != 1 || after[0].Outcome != DeferredExpired || after[0].Message != "" || len(after[0].Options) != 0 || after[0].ResolvedAt == nil {
		t.Fatalf("expiry retained payload: %+v/%v", after, err)
	}
	if !sameAutoBinding(after[0].AutoResume, record.AutoResume) {
		t.Fatal("expiry lost binding audit")
	}
	named, err := ListNamed()
	if err != nil || len(named) != 0 {
		t.Fatalf("expired auto entered named store: %+v/%v", named, err)
	}
}
