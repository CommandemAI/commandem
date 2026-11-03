package main

// POST-TREATMENT ONLY: references the proposed publisher/admission types.
// Must never be selected or materialized into the untreated fixed-five baseline.
import (
	"bytes"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/agents"
	"github.com/CommandemAI/commandem/internal/operation"
)

func TestOpPublicationAdmissionIdempotenceAndConflictSafety(t *testing.T) {
	// Existing helper creates an authorized private real Store record and two
	// gate/route-bound lanes, but never starts a provider.
	op := opPublicationTwoLaneFixture(t)
	store := operation.Open()
	expected := op.Stages[0].Lanes[0]
	foreignID := op.Stages[0].Lanes[1].ID
	started := time.Date(2026, 11, 3, 12, 0, 0, 0, time.UTC)
	admitted := fleetRunAdmission{
		RunID: "synthetic-admitted-left", Project: expected.Project,
		MissionRef: expected.MissionRef, Phase: agents.Executing, StartedAt: started,
	}
	// Give the sibling its own distinct durable evidence before publication.
	if err := store.Update(op.ID, func(saved *operation.Operation) error {
		foreign := &saved.Stages[0].Lanes[1]
		foreign.State, foreign.RunID = operation.LaneDispatched, "synthetic-foreign-run"
		foreign.Reason, foreign.Branch = "synthetic-preserved", "synthetic/foreign"
		saved.Stages[0].Integration = &operation.Integration{
			Status: "pending", Order: []string{foreignID}, Notes: []string{"synthetic existing integration evidence"},
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	before, err := store.Load(op.ID)
	if err != nil {
		t.Fatal(err)
	}
	if err := opPublishAdmittedRun(op.ID, 0, expected, admitted); err != nil {
		t.Fatalf("VALID_ADMISSION_REFUSED: %v", err)
	}
	after, err := store.Load(op.ID)
	if err != nil {
		t.Fatal(err)
	}
	stage := after.Stages[0]
	if len(stage.Lanes) != 2 || stage.Lanes[0].ID != expected.ID || stage.Lanes[0].RunID != admitted.RunID || stage.Lanes[0].State != operation.LaneDispatched || stage.DispatchedAt == nil || !stage.DispatchedAt.Equal(started) {
		t.Fatal("VALID_ADMISSION_NOT_ACTUALLY_STORED")
	}
	if !reflect.DeepEqual(before.Stages[0].Lanes[1], after.Stages[0].Lanes[1]) || !reflect.DeepEqual(before.Stages[0].Integration, after.Stages[0].Integration) || !reflect.DeepEqual(before.Events, after.Events) {
		t.Fatal("VALID_ADMISSION_ALTERED_FOREIGN_EVIDENCE")
	}
	// Simulate newer owner control intent in the actual store. Retry/refusal
	// must retain these bytes; this does not promise new mid-stage kill policy.
	controlAt := started.Add(time.Second)
	if err := store.Update(op.ID, func(saved *operation.Operation) error {
		saved.PausedAt, saved.StopRequested, saved.KillRequested = &controlAt, &controlAt, &controlAt
		saved.AppendEvent(operation.Event{At: controlAt, Kind: operation.EventPaused, Detail: "synthetic owner intent", Actor: "owner"})
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	record := filepath.Join(operation.DefaultDir(), op.ID+".json")
	readExact := func(t *testing.T) []byte {
		t.Helper()
		b, err := os.ReadFile(record)
		if err != nil {
			t.Fatal(err)
		}
		info, err := os.Stat(record)
		if err != nil || info.Mode().Perm() != 0600 {
			t.Fatal("INVALID_PRIVATE_RECORD_MODE")
		}
		return b
	}
	baseline := readExact(t)
	if err := opPublishAdmittedRun(op.ID, 0, expected, admitted); err != nil {
		t.Fatalf("EXACT_DUPLICATE_NOT_IDEMPOTENT: %v", err)
	}
	if !bytes.Equal(baseline, readExact(t)) {
		t.Fatal("EXACT_DUPLICATE_CHANGED_SAVED_OPERATION")
	}
	// Two adversarial inputs express behavior, not every implementation branch:
	// replacing a bound RunID, and retargeting an admission onto the sibling.
	cases := []struct {
		name string
		lane operation.Lane
		run  fleetRunAdmission
	}{
		{name: "replace-existing-run", lane: expected, run: func() fleetRunAdmission { other := admitted; other.RunID = "synthetic-conflicting-run"; return other }()},
		{name: "retarget-to-foreign-lane", lane: func() operation.Lane { other := expected; other.ID = foreignID; return other }(), run: admitted},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if err := opPublishAdmittedRun(op.ID, 0, tc.lane, tc.run); err == nil {
				t.Error("CONFLICTING_ADMISSION_NOT_REFUSED")
			}
			if !bytes.Equal(baseline, readExact(t)) {
				t.Fatal("CONFLICTING_ADMISSION_CHANGED_OPERATION_OR_FOREIGN_CONTROL_BYTES")
			}
		})
	}
	final, err := store.Load(op.ID)
	if err != nil {
		t.Fatal(err)
	}
	if final.Stages[0].Lanes[0].RunID != admitted.RunID || final.Stages[0].Lanes[1].RunID != "synthetic-foreign-run" || final.PausedAt == nil || final.StopRequested == nil || final.KillRequested == nil {
		t.Fatal("ADMISSION_BINDING_OR_OWNER_INTENT_LOST")
	}
	queue, err := agents.LoadStore()
	if err != nil || len(queue.ListRuns()) != 0 {
		t.Fatal("INVALID_DIRECT_PUBLISHER_TEST_SPAWNED_RUN")
	}
}
