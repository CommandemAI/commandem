package githubadapter

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/planningsync"
	"github.com/CommandemAI/commandem/internal/planningsync/roadmapsource"
)

func closureWireDisposition(t *testing.T, entry MissionReconciliation) string {
	t.Helper()
	raw, err := json.Marshal(entry)
	if err != nil {
		t.Fatal(err)
	}
	var wire struct {
		Lifecycle string `json:"lifecycle_disposition"`
	}
	if err := json.Unmarshal(raw, &wire); err != nil {
		t.Fatal(err)
	}
	return wire.Lifecycle
}

func TestMissionPollClosureLabelsCurrentProjectionWithoutReplacingFields(t *testing.T) {
	for _, test := range []struct {
		name, localStatus, remoteState                string
		baselineClosed, nextMapsClosed, titleConflict bool
		wantLifecycle                                 string
		wantStatus                                    FieldDisposition
	}{
		{name: "open open", localStatus: "now", remoteState: "open", wantStatus: FieldUnchanged},
		{name: "local change still open", localStatus: "next", remoteState: "open", wantStatus: FieldLocalChanged},
		{name: "remote closed local open", localStatus: "now", remoteState: "closed", wantLifecycle: "remote_closed_local_open", wantStatus: FieldRemoteChanged},
		{name: "status conflict remains", localStatus: "next", remoteState: "closed", wantLifecycle: "remote_closed_local_open", wantStatus: FieldConflict},
		{name: "both projected closed", localStatus: "done", remoteState: "closed", wantStatus: FieldConverged},
		{name: "remote open local closed", localStatus: "done", remoteState: "open", wantStatus: FieldLocalChanged},
		{name: "closed baseline local reopened", baselineClosed: true, localStatus: "now", remoteState: "closed", wantLifecycle: "remote_closed_local_open", wantStatus: FieldLocalChanged},
		{name: "closed baseline still closed", baselineClosed: true, localStatus: "done", remoteState: "closed", wantStatus: FieldUnchanged},
		{name: "explicit next maps closed", nextMapsClosed: true, localStatus: "next", remoteState: "closed", wantStatus: FieldConverged},
		{name: "closed baseline both reopened", baselineClosed: true, localStatus: "now", remoteState: "open", wantStatus: FieldConverged},
		{name: "title conflict plus closure", titleConflict: true, localStatus: "now", remoteState: "closed", wantLifecycle: "remote_closed_local_open", wantStatus: FieldRemoteChanged},
	} {
		t.Run(test.name, func(t *testing.T) {
			target, remote, mission := pollingFixture(t)
			var contract MissionReconciliationContract
			if err := json.Unmarshal(target.Binding.Contract, &contract); err != nil {
				t.Fatal(err)
			}
			if test.nextMapsClosed {
				contract.Mapping.Kinds[planningsync.KindMission].ValueMappings[planningsync.FieldStatus]["next"] = "closed"
			}
			baselineMission, baselineRemote := mission, remote
			if test.baselineClosed {
				baselineMission.Status, baselineRemote.State = "done", "closed"
			}
			baselineSource, err := roadmapsource.ProjectMission("Commandem", baselineMission, nil)
			if err != nil {
				t.Fatal(err)
			}
			stamp, err := NewMissionSyncStamp(contract.Binding, baselineSource.Source, baselineRemote)
			if err != nil {
				t.Fatal(err)
			}
			contract.Stamp = &stamp
			target.Binding.Contract = mustJSON(t, contract)
			mission.Status, remote.State = test.localStatus, test.remoteState
			if test.titleConflict {
				mission.Title, remote.Title = "private-local-title-canary", "private-remote-title-canary"
			}
			current, err := roadmapsource.ProjectMission("Commandem", mission, nil)
			if err != nil {
				t.Fatal(err)
			}
			target.Source = current.Source
			before := mustJSON(t, target)
			entry := pollSingle(t, target, remote)
			if got := closureWireDisposition(t, entry); got != test.wantLifecycle {
				t.Fatalf("current closure label: got %q want %q; %+v", got, test.wantLifecycle, entry)
			}
			if entry.Fields[1].Disposition != test.wantStatus || entry.HasConflicts != (test.wantStatus == FieldConflict || test.titleConflict) {
				t.Fatalf("lifecycle replaced field/conflict evidence: %+v", entry)
			}
			if test.titleConflict && entry.Fields[0].Disposition != FieldConflict {
				t.Fatal("closure hid title conflict")
			}
			if !bytes.Equal(before, mustJSON(t, target)) {
				t.Fatal("closure mutated source, binding or stamp")
			}
			raw := mustJSON(t, entry)
			if strings.Contains(string(raw), "canary") {
				t.Fatal("closure diagnostic emitted field values")
			}
			if test.wantLifecycle == "" && bytes.Contains(raw, []byte(`"lifecycle_disposition"`)) {
				t.Fatal("unobserved closure field was not omitted")
			}
		})
	}
}

func TestMissionPollClosureErrorsDiscardEarlierLabel(t *testing.T) {
	first, remote, _ := pollingFixture(t)
	var contract MissionReconciliationContract
	if err := json.Unmarshal(first.Binding.Contract, &contract); err != nil {
		t.Fatal(err)
	}
	contract.ID += "-second"
	contract.RemoteObject.Source.ID, contract.RemoteObject.RemoteID = "m-5678abcd", "43"
	contract.Stamp.BindingID, contract.Stamp.Target.Object = contract.ID, *contract.RemoteObject
	second := first
	second.Source.Ref, second.Binding.ID = contract.RemoteObject.Source, contract.ID
	second.Binding.Contract = mustJSON(t, contract)
	for _, mode := range []string{"404", "410", "arbitrary-deletion-text", "retarget", "node", "incomplete", "cancelled"} {
		t.Run(mode, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			reader := &pollingFixtureReader{read: func(ctx context.Context, request IssueReadRequest) (IssueObservation, error) {
				observation := remote
				observation.IssueReadRequest, observation.State = request, "closed"
				if request.Object.RemoteID == "42" {
					return observation, nil
				}
				switch mode {
				case "404", "410", "arbitrary-deletion-text":
					return IssueObservation{}, errors.New(mode + " deleted private-provider-canary")
				case "retarget":
					observation.Repository = "other/private"
				case "node":
					observation.NodeID = "I_other"
				case "incomplete":
					observation.Revision = ""
				case "cancelled":
					cancel()
				}
				return observation, nil
			}}
			before := mustJSON(t, []MissionPollTarget{first, second})
			preview, err := PreviewMissionPoll(ctx, reader, []MissionPollTarget{first, second}, 2)
			if err == nil || !reflect.DeepEqual(preview, MissionPollPreview{}) || len(reader.requests) != 2 {
				t.Fatalf("earlier closure survived uncertain/invalid later read: %+v %v", preview, err)
			}
			if strings.Contains(err.Error(), "canary") || strings.Contains(err.Error(), "deleted") {
				t.Fatal("provider deletion claim escaped the fixed error boundary")
			}
			if !bytes.Equal(before, mustJSON(t, []MissionPollTarget{first, second})) {
				t.Fatal("failed closure pass mutated targets")
			}
			t.Logf("delivered first exact closed Issue, then %s; no lifecycle/partial success", mode)
		})
	}
}

func TestMissionPollClosureMissingBaselineStaysUnknownWithoutRead(t *testing.T) {
	target, _, _ := pollingFixture(t)
	var contract MissionReconciliationContract
	if err := json.Unmarshal(target.Binding.Contract, &contract); err != nil {
		t.Fatal(err)
	}
	contract.Stamp = nil
	target.Binding.Contract = mustJSON(t, contract)
	reader := &pollingFixtureReader{read: func(context.Context, IssueReadRequest) (IssueObservation, error) {
		t.Fatal("missing baseline was read")
		return IssueObservation{}, nil
	}}
	preview, err := PreviewMissionPoll(context.Background(), reader, []MissionPollTarget{target}, 1)
	if err != nil || preview.Polled != 0 || len(preview.Entries) != 1 || !preview.Entries[0].BaselineNeeded || closureWireDisposition(t, preview.Entries[0]) != "" || len(reader.requests) != 0 {
		t.Fatalf("unknown baseline got a lifecycle verdict: %+v %v", preview, err)
	}
}
