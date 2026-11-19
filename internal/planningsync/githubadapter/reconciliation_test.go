package githubadapter

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/collabsync"
	"github.com/CommandemAI/commandem/internal/planningsync"
	"github.com/CommandemAI/commandem/internal/planningsync/roadmapsource"
	"github.com/CommandemAI/commandem/internal/registry"
)

type pollingFixtureReader struct {
	requests []IssueReadRequest
	read     func(context.Context, IssueReadRequest) (IssueObservation, error)
}

func (r *pollingFixtureReader) ReadIssue(ctx context.Context, request IssueReadRequest) (IssueObservation, error) {
	r.requests = append(r.requests, request)
	return r.read(ctx, request)
}

func pollingFixture(t *testing.T) (MissionPollTarget, IssueObservation, registry.Mission) {
	t.Helper()
	mission := registry.Mission{Id: "m-1234abcd", Title: "Baseline title", Status: "now", Issue: 42}
	source, err := roadmapsource.ProjectMission("Commandem", mission, nil)
	if err != nil {
		t.Fatal(err)
	}
	_, _, _, binding, _ := adapterFixtureParts(planningsync.KindMission, planningsync.ProjectionObject)
	mapping := binding.Mapping.Kinds[planningsync.KindMission]
	mapping.ValueMappings = map[planningsync.Field]map[string]string{
		planningsync.FieldStatus: {"now": "open", "next": "open", "done": "closed"},
	}
	binding.Mapping.Kinds[planningsync.KindMission] = mapping
	remote := IssueObservation{IssueReadRequest: issueReadIdentity(binding), NodeID: "I_fixture", Revision: "issue-rev-1", Title: mission.Title, State: "open"}
	stamp, err := NewMissionSyncStamp(binding, source.Source, remote)
	if err != nil {
		t.Fatal(err)
	}
	contract := MissionReconciliationContract{Binding: binding, Stamp: &stamp}
	return MissionPollTarget{Source: source.Source, Binding: collabsync.CapabilityBinding{
		ID: binding.ID, Capability: planningsync.RuntimeCapability, Provider: Provider,
		Account: binding.Connection.Account, Profile: binding.Connection.Profile, LocalProject: binding.LocalProject,
		RemoteContainer: binding.RemoteContainer, Direction: string(binding.Direction), Authority: string(binding.Authority),
		MappingVersion: binding.Mapping.Version, CapabilityRevision: "github-poll-fixture-v1", PullEnabled: true,
		Credential: collabsync.CredentialReference{Profile: binding.Connection.Profile}, Contract: mustJSON(t, contract),
	}}, remote, mission
}

func pollSingle(t *testing.T, target MissionPollTarget, remote IssueObservation) MissionReconciliation {
	t.Helper()
	reader := &pollingFixtureReader{read: func(_ context.Context, request IssueReadRequest) (IssueObservation, error) {
		if request != remote.IssueReadRequest {
			t.Fatalf("reader received wrong Account/Profile or Issue: %+v", request)
		}
		return remote, nil
	}}
	preview, err := PreviewMissionPoll(context.Background(), reader, []MissionPollTarget{target}, 1)
	if err != nil || len(preview.Entries) != 1 || preview.Polled != 1 || preview.HasMore || len(reader.requests) != 1 {
		t.Fatalf("preview=%+v reads=%d err=%v", preview, len(reader.requests), err)
	}
	return preview.Entries[0]
}

func TestMissionPollDetectsConcurrentTitleConflictNegativeControl(t *testing.T) {
	target, remote, mission := pollingFixture(t)
	mission.Title = "Local edited title"
	projection, err := roadmapsource.ProjectMission("Commandem", mission, nil)
	if err != nil {
		t.Fatal(err)
	}
	target.Source = projection.Source
	remote.Title, remote.Revision = "Remote edited title", "issue-rev-2"
	entry := pollSingle(t, target, remote)
	if !entry.HasConflicts || len(entry.Fields) != 2 || entry.Fields[0].Field != planningsync.FieldTitle || entry.Fields[0].Disposition != FieldConflict ||
		!entry.Fields[0].LocalChanged || !entry.Fields[0].RemoteChanged || entry.Fields[1].Disposition != FieldUnchanged {
		t.Fatalf("divergent title edits must conflict, with status unchanged: %+v", entry)
	}
	if entry.BaseRemote != "issue-rev-1" || entry.RemoteRevision != "issue-rev-2" || entry.LocalRevision != projection.Source.Revision || entry.BaseLocal == entry.LocalRevision {
		t.Fatalf("lost three-way revision evidence: %+v", entry)
	}
}

func TestMissionPollDiscriminatesFieldChangesAndConvergence(t *testing.T) {
	for _, test := range []struct {
		name, localTitle, remoteTitle, localStatus, remoteState string
		title, status                                           FieldDisposition
	}{
		{name: "unchanged", title: FieldUnchanged, status: FieldUnchanged},
		{name: "local only", localTitle: "Local title", title: FieldLocalChanged, status: FieldUnchanged},
		{name: "remote only", remoteTitle: "Remote title", title: FieldRemoteChanged, status: FieldUnchanged},
		{name: "independent fields", localTitle: "Local title", remoteState: "closed", title: FieldLocalChanged, status: FieldRemoteChanged},
		{name: "identical concurrent title", localTitle: "Same title", remoteTitle: "Same title", title: FieldConverged, status: FieldUnchanged},
		{name: "identical projected status", localStatus: "done", remoteState: "closed", title: FieldUnchanged, status: FieldConverged},
		{name: "status changed but projection differs", localStatus: "next", remoteState: "closed", title: FieldUnchanged, status: FieldConflict},
		{name: "local status distinction retained", localStatus: "next", title: FieldUnchanged, status: FieldLocalChanged},
	} {
		t.Run(test.name, func(t *testing.T) {
			target, remote, mission := pollingFixture(t)
			if test.localTitle != "" {
				mission.Title = test.localTitle
			}
			if test.localStatus != "" {
				mission.Status = test.localStatus
			}
			projection, err := roadmapsource.ProjectMission("Commandem", mission, nil)
			if err != nil {
				t.Fatal(err)
			}
			target.Source = projection.Source
			if test.remoteTitle != "" {
				remote.Title = test.remoteTitle
			}
			if test.remoteState != "" {
				remote.State = test.remoteState
			}
			// Revision changes alone do not create field changes.
			remote.Revision = "issue-rev-2"
			entry := pollSingle(t, target, remote)
			wantConflict := test.title == FieldConflict || test.status == FieldConflict
			if len(entry.Fields) != 2 || entry.Fields[0].Disposition != test.title || entry.Fields[1].Disposition != test.status || entry.HasConflicts != wantConflict {
				t.Fatalf("want title=%s status=%s conflict=%v, got %+v", test.title, test.status, wantConflict, entry)
			}
		})
	}
}

func TestMissionPollPreservesDurableStampAndCallerState(t *testing.T) {
	target, remote, _ := pollingFixture(t)
	// Unknown legacy extension bytes survive because preview never serializes
	// a replacement binding contract.
	var extension map[string]json.RawMessage
	if err := json.Unmarshal(target.Binding.Contract, &extension); err != nil {
		t.Fatal(err)
	}
	extension["legacy"] = json.RawMessage(`{"sync_hash":"legacy-fingerprint","conflict_policy":"commandem_app_wins"}`)
	target.Binding.Contract = mustJSON(t, extension)
	store := collabsync.NewOperationsStore(filepath.Join(t.TempDir(), "operations.json"), adapterClock{now: time.Date(2026, 10, 9, 12, 0, 0, 0, time.UTC)})
	if _, err := store.ImportCapabilityBindingsExact(planningsync.RuntimeCapability, func([]collabsync.CapabilityBinding) ([]collabsync.CapabilityBinding, error) {
		return []collabsync.CapabilityBinding{target.Binding}, nil
	}); err != nil {
		t.Fatal(err)
	}
	state, _, err := collabsync.InspectOperationsState(store)
	if err != nil || len(state.CapabilityBindings) != 1 {
		t.Fatalf("durable binding read: %+v err=%v", state, err)
	}
	target.Binding = state.CapabilityBindings[0]
	before, err := os.ReadFile(store.Path())
	if err != nil {
		t.Fatal(err)
	}
	inputBefore := mustJSON(t, target)
	directoryBefore, err := os.ReadDir(filepath.Dir(store.Path()))
	if err != nil {
		t.Fatal(err)
	}
	remote.Title, remote.Revision = "Remote-only private title canary", "issue-rev-2"
	first := pollSingle(t, target, remote)
	second := pollSingle(t, target, remote)
	if !reflect.DeepEqual(first, second) || first.Fields[0].Disposition != FieldRemoteChanged {
		t.Fatalf("poll changed the accepted baseline: first=%+v second=%+v", first, second)
	}
	after, err := os.ReadFile(store.Path())
	if err != nil {
		t.Fatal(err)
	}
	directoryAfter, err := os.ReadDir(filepath.Dir(store.Path()))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(before, after) || !bytes.Equal(inputBefore, mustJSON(t, target)) || !reflect.DeepEqual(directoryBefore, directoryAfter) {
		t.Fatal("dry-run changed durable store bytes, directory entries or caller-owned input")
	}
	for _, canary := range []string{remote.Title, target.Source.Fields[planningsync.FieldTitle], "credential", "legacy-fingerprint"} {
		if strings.Contains(string(mustJSON(t, first)), canary) {
			t.Fatalf("preview disclosed content/credential canary %q", canary)
		}
	}
}

func TestMissionPollMissingLegacyBaselineIsExplicit(t *testing.T) {
	target, _, _ := pollingFixture(t)
	var contract MissionReconciliationContract
	if err := json.Unmarshal(target.Binding.Contract, &contract); err != nil {
		t.Fatal(err)
	}
	contract.Stamp = nil
	extension := map[string]any{}
	if err := json.Unmarshal(mustJSON(t, contract), &extension); err != nil {
		t.Fatal(err)
	}
	extension["legacy"] = map[string]string{"sync_hash": "present-but-not-field-evidence"}
	target.Binding.Contract = mustJSON(t, extension)
	reader := &pollingFixtureReader{read: func(context.Context, IssueReadRequest) (IssueObservation, error) {
		t.Fatal("missing baseline must not spend a remote read")
		return IssueObservation{}, nil
	}}
	preview, err := PreviewMissionPoll(context.Background(), reader, []MissionPollTarget{target}, 1)
	if err != nil || len(preview.Entries) != 1 || !preview.Entries[0].BaselineNeeded || len(preview.Entries[0].Fields) != 0 || preview.Polled != 0 || len(reader.requests) != 0 {
		t.Fatalf("legacy hash was mistaken for a field baseline: preview=%+v err=%v", preview, err)
	}
}

func TestMissionPollBoundsReadsAndContext(t *testing.T) {
	base, observation, _ := pollingFixture(t)
	targets := make([]MissionPollTarget, MissionPollMaxLimit+1)
	for i := range targets {
		var contract MissionReconciliationContract
		if err := json.Unmarshal(base.Binding.Contract, &contract); err != nil {
			t.Fatal(err)
		}
		contract.ID = "poll-binding-" + strconv.Itoa(i)
		contract.RemoteObject.Source.ID = "m-" + strconv.Itoa(i)
		contract.RemoteObject.RemoteID = strconv.Itoa(i + 1)
		contract.Stamp.BindingID = contract.ID
		contract.Stamp.Target = issueReadIdentity(contract.Binding)
		targets[i] = base
		targets[i].Source.Ref = contract.RemoteObject.Source
		targets[i].Binding.ID = contract.ID
		targets[i].Binding.Contract = mustJSON(t, contract)
	}
	reader := &pollingFixtureReader{read: func(ctx context.Context, request IssueReadRequest) (IssueObservation, error) {
		deadline, ok := ctx.Deadline()
		if !ok || time.Until(deadline) > missionPollTimeout || ctx.Err() != nil {
			t.Fatal("read was not delivered with a bounded active context")
		}
		remote := observation
		remote.IssueReadRequest = request
		return remote, nil
	}}
	for _, limit := range []int{1, 0, MissionPollMaxLimit} {
		reader.requests = nil
		preview, err := PreviewMissionPoll(context.Background(), reader, targets, limit)
		want := limit
		if want == 0 {
			want = MissionPollDefaultLimit
		}
		if err != nil || preview.Polled != want || len(preview.Entries) != want || len(reader.requests) != want || !preview.HasMore {
			t.Fatalf("limit=%d preview=%+v requests=%d err=%v", limit, preview, len(reader.requests), err)
		}
	}
	for _, limit := range []int{-1, MissionPollMaxLimit + 1} {
		reader.requests = nil
		if _, err := PreviewMissionPoll(context.Background(), reader, targets, limit); err == nil || len(reader.requests) != 0 {
			t.Fatalf("invalid limit %d accepted: %v", limit, err)
		}
	}
	reader.requests = nil
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := PreviewMissionPoll(ctx, reader, []MissionPollTarget{base}, 1); !errors.Is(err, context.Canceled) || len(reader.requests) != 0 {
		t.Fatalf("canceled pass performed reads: %v", err)
	}
	reader.read = func(context.Context, IssueReadRequest) (IssueObservation, error) {
		cancel()
		return observation, nil
	}
	ctx, cancel = context.WithCancel(context.Background())
	defer cancel()
	if _, err := PreviewMissionPoll(ctx, reader, []MissionPollTarget{base}, 1); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancellation during read accepted: %v", err)
	}
	if _, err := PreviewMissionPoll(context.Background(), nil, nil, 1); err == nil {
		t.Fatal("missing reader accepted")
	}
	preview, err := PreviewMissionPoll(context.Background(), reader, nil, 1)
	if err != nil || preview.Entries == nil || len(preview.Entries) != 0 || preview.HasMore || preview.Polled != 0 {
		t.Fatalf("empty pass: %+v %v", preview, err)
	}
}

func TestMissionPollRefusesDriftBeforeAnyRead(t *testing.T) {
	for _, test := range []struct {
		name string
		edit func(*MissionPollTarget, *MissionReconciliationContract)
	}{
		{"envelope account", func(target *MissionPollTarget, _ *MissionReconciliationContract) { target.Binding.Account = "other" }},
		{"envelope Profile", func(target *MissionPollTarget, _ *MissionReconciliationContract) { target.Binding.Profile = "other" }},
		{"pull disabled", func(target *MissionPollTarget, _ *MissionReconciliationContract) { target.Binding.PullEnabled = false }},
		{"stamp account", func(_ *MissionPollTarget, contract *MissionReconciliationContract) {
			contract.Stamp.Target.Connection.Account = "other"
		}},
		{"stamp Profile", func(_ *MissionPollTarget, contract *MissionReconciliationContract) {
			contract.Stamp.Target.Connection.Profile = "other"
		}},
		{"stamp repository", func(_ *MissionPollTarget, contract *MissionReconciliationContract) {
			contract.Stamp.Target.Repository = "owner/fork"
		}},
		{"stamp Issue", func(_ *MissionPollTarget, contract *MissionReconciliationContract) {
			contract.Stamp.Target.Object.RemoteID = "99"
		}},
		{"stamp owner", func(_ *MissionPollTarget, contract *MissionReconciliationContract) {
			contract.Stamp.Target.Object.Source.ID = "m-other"
		}},
		{"stamp future schema", func(_ *MissionPollTarget, contract *MissionReconciliationContract) { contract.Stamp.SchemaVersion++ }},
		{"stamp field missing", func(_ *MissionPollTarget, contract *MissionReconciliationContract) {
			delete(contract.Stamp.Fields, planningsync.FieldTitle)
		}},
		{"stamp digest invalid", func(_ *MissionPollTarget, contract *MissionReconciliationContract) {
			contract.Stamp.Fields[planningsync.FieldTitle] = MissionFieldStamp{}
		}},
		{"mapping drift same version", func(_ *MissionPollTarget, contract *MissionReconciliationContract) {
			contract.Mapping.Kinds[planningsync.KindMission].ValueMappings[planningsync.FieldStatus]["next"] = "closed"
		}},
		{"local owner changed", func(target *MissionPollTarget, _ *MissionReconciliationContract) { target.Source.Ref.ID = "m-other" }},
		{"unsupported state", func(target *MissionPollTarget, _ *MissionReconciliationContract) {
			target.Source.Fields[planningsync.FieldStatus] = "unknown"
		}},
		{"local revision missing", func(target *MissionPollTarget, _ *MissionReconciliationContract) { target.Source.Revision = "" }},
	} {
		t.Run(test.name, func(t *testing.T) {
			target, _, _ := pollingFixture(t)
			var contract MissionReconciliationContract
			if err := json.Unmarshal(target.Binding.Contract, &contract); err != nil {
				t.Fatal(err)
			}
			test.edit(&target, &contract)
			target.Binding.Contract = mustJSON(t, contract)
			reader := &pollingFixtureReader{read: func(context.Context, IssueReadRequest) (IssueObservation, error) {
				t.Fatal("invalid selected batch reached the reader")
				return IssueObservation{}, nil
			}}
			// Put a healthy target first to prove validation is batch-wide.
			healthy, _, _ := pollingFixture(t)
			healthy.Binding.ID = "healthy-first"
			var healthyContract MissionReconciliationContract
			if err := json.Unmarshal(healthy.Binding.Contract, &healthyContract); err != nil {
				t.Fatal(err)
			}
			healthyContract.ID, healthyContract.Stamp.BindingID = "healthy-first", "healthy-first"
			healthyContract.RemoteObject.Source.ID = "m-11111111"
			healthyContract.RemoteObject.RemoteID = "43"
			healthyContract.Stamp.Target = issueReadIdentity(healthyContract.Binding)
			healthy.Source.Ref = healthyContract.RemoteObject.Source
			healthy.Binding.Contract = mustJSON(t, healthyContract)
			if _, err := PreviewMissionPoll(context.Background(), reader, []MissionPollTarget{healthy, target}, 2); err == nil || len(reader.requests) != 0 {
				t.Fatalf("invalid evidence accepted: err=%v reads=%d", err, len(reader.requests))
			}
		})
	}
}

func TestMissionPollRefusesResponseRetargetingAndContentfulErrors(t *testing.T) {
	for _, test := range []struct {
		name string
		edit func(*IssueObservation)
	}{
		{"Account", func(remote *IssueObservation) { remote.Connection.Account = "other" }},
		{"Profile", func(remote *IssueObservation) { remote.Connection.Profile = "other" }},
		{"repository", func(remote *IssueObservation) { remote.Repository = "owner/fork" }},
		{"Issue", func(remote *IssueObservation) { remote.Object.RemoteID = "99" }},
		{"node", func(remote *IssueObservation) { remote.NodeID = "I_other" }},
		{"PR", func(remote *IssueObservation) { remote.IsPullRequest = true }},
		{"missing revision", func(remote *IssueObservation) { remote.Revision = "" }},
		{"missing title", func(remote *IssueObservation) { remote.Title = "" }},
		{"missing state", func(remote *IssueObservation) { remote.State = "" }},
	} {
		t.Run(test.name, func(t *testing.T) {
			target, remote, _ := pollingFixture(t)
			test.edit(&remote)
			reader := &pollingFixtureReader{read: func(context.Context, IssueReadRequest) (IssueObservation, error) { return remote, nil }}
			preview, err := PreviewMissionPoll(context.Background(), reader, []MissionPollTarget{target}, 1)
			if err == nil || len(preview.Entries) != 0 {
				t.Fatalf("invalid response became a preview: %+v %v", preview, err)
			}
		})
	}
	target, _, _ := pollingFixture(t)
	reader := &pollingFixtureReader{read: func(context.Context, IssueReadRequest) (IssueObservation, error) {
		return IssueObservation{}, errors.New("private-title-canary token-canary")
	}}
	if _, err := PreviewMissionPoll(context.Background(), reader, []MissionPollTarget{target}, 1); err == nil || strings.Contains(err.Error(), "canary") {
		t.Fatalf("provider error escaped content-free boundary: %v", err)
	}
}

func TestMissionStampRequiresAcceptedMatchingProjection(t *testing.T) {
	target, remote, _ := pollingFixture(t)
	var contract MissionReconciliationContract
	if err := json.Unmarshal(target.Binding.Contract, &contract); err != nil {
		t.Fatal(err)
	}
	remote.Title = "Unsynced remote edit"
	if _, err := NewMissionSyncStamp(contract.Binding, target.Source, remote); err == nil {
		t.Fatal("unaccepted divergent fields created a field baseline")
	}
	remote.Title = target.Source.Fields[planningsync.FieldTitle]
	remote.State = "closed"
	if _, err := NewMissionSyncStamp(contract.Binding, target.Source, remote); err == nil {
		t.Fatal("unaccepted divergent status created a field baseline")
	}
}

func TestMissionPollRefusesDuplicateOwnership(t *testing.T) {
	for _, kind := range []string{"binding", "source", "remote across accounts"} {
		t.Run(kind, func(t *testing.T) {
			first, _, _ := pollingFixture(t)
			second, _, _ := pollingFixture(t)
			var contract MissionReconciliationContract
			if err := json.Unmarshal(second.Binding.Contract, &contract); err != nil {
				t.Fatal(err)
			}
			if kind != "binding" {
				second.Binding.ID, contract.ID, contract.Stamp.BindingID = "second", "second", "second"
			}
			if kind != "remote across accounts" {
				contract.RemoteObject.RemoteID = "43"
			} else {
				contract.RemoteObject.Source.ID = "m-11111111"
				second.Source.Ref = contract.RemoteObject.Source
				contract.Connection.Account = "other-account"
				second.Binding.Account = contract.Connection.Account
			}
			contract.Stamp.Target = issueReadIdentity(contract.Binding)
			second.Binding.Contract = mustJSON(t, contract)
			reader := &pollingFixtureReader{read: func(context.Context, IssueReadRequest) (IssueObservation, error) {
				t.Fatal("duplicate ownership reached reader")
				return IssueObservation{}, nil
			}}
			if _, err := PreviewMissionPoll(context.Background(), reader, []MissionPollTarget{first, second}, 2); err == nil || !strings.Contains(err.Error(), "duplicate") {
				t.Fatalf("duplicate %s accepted: %v", kind, err)
			}
		})
	}
}

func TestMissionPollDeclaresDeferredAuthoredFields(t *testing.T) {
	target, remote, mission := pollingFixture(t)
	mission.Note = "Private description canary"
	mission.Due = "2026-10-10"
	mission.Campaign = "Fixture campaign"
	mission.DependsOn = []string{"Other@m-11111111"}
	projection, err := roadmapsource.ProjectMission("Commandem", mission, []registry.Campaign{{Id: "c-1234abcd", Title: mission.Campaign}})
	if err != nil {
		t.Fatal(err)
	}
	target.Source = projection.Source
	entry := pollSingle(t, target, remote)
	want := []planningsync.Field{planningsync.FieldDependencies, planningsync.FieldDescription, planningsync.FieldDue, planningsync.FieldParent}
	if !reflect.DeepEqual(entry.DeferredFields, want) || entry.HasConflicts || entry.Fields[0].Disposition != FieldUnchanged || entry.Fields[1].Disposition != FieldUnchanged {
		t.Fatalf("deferred field edit became a compared field or disappeared: %+v", entry)
	}
	if strings.Contains(string(mustJSON(t, entry)), mission.Note) {
		t.Fatal("deferred field content escaped preview")
	}
}
