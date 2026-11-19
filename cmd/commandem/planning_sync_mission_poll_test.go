package main

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/collabsync"
	"github.com/CommandemAI/commandem/internal/planningsync"
	"github.com/CommandemAI/commandem/internal/planningsync/githubadapter"
	"github.com/CommandemAI/commandem/internal/registry"
)

func missionPollFixture(t *testing.T) (string, *collabsync.OperationsStore, registry.Mission, collabsync.CapabilityBinding, missionPollRequest) {
	t.Helper()
	dir, _ := missionPreviewFixture(t)
	manifest, err := registry.LoadManifest(dir)
	if err != nil {
		t.Fatal(err)
	}
	mission := manifest.Missions[0]
	binding := planningsync.Binding{ID: "poll-fixture", LocalProject: manifest.Name, RemoteContainer: "fixture/private",
		Connection: planningsync.ConnectionRef{Provider: githubadapter.Provider, Account: "fixture-login", Profile: "work"},
		Direction:  planningsync.DirectionBidirectional, Authority: planningsync.AuthorityLocalPrimary,
		RemoteObject: &planningsync.RemoteObjectRef{Source: planningsync.ObjectRef{Project: manifest.Name, Kind: planningsync.KindMission, ID: mission.Id}, RemoteKind: "issue", RemoteID: "42"},
		Mapping: planningsync.MappingProfile{Version: "poll-v1", Kinds: map[planningsync.ObjectKind]planningsync.KindMapping{
			planningsync.KindMission: {RemoteKind: "issue", ProjectionMode: planningsync.ProjectionObject,
				Fields:        map[planningsync.Field]string{planningsync.FieldTitle: "title", planningsync.FieldStatus: "state"},
				ValueMappings: map[planningsync.Field]map[string]string{planningsync.FieldStatus: {"now": "open", "next": "open", "later": "open", "done": "closed"}}},
		}}}
	raw, _ := json.Marshal(binding)
	raw = []byte(strings.TrimSuffix(string(raw), "}") + `,"legacy":{"sync_hash":"retained"},"future_extension":{"retain":"private-extension-canary"}}`)
	saved := collabsync.CapabilityBinding{ID: binding.ID, Capability: planningsync.RuntimeCapability, Provider: githubadapter.Provider,
		Account: binding.Connection.Account, Profile: binding.Connection.Profile, LocalProject: binding.LocalProject, RemoteContainer: binding.RemoteContainer,
		Direction: string(binding.Direction), Authority: string(binding.Authority), PushEnabled: true, PullEnabled: true,
		MappingVersion: binding.Mapping.Version, CapabilityRevision: "poll-fixture-v1", Credential: collabsync.CredentialReference{Profile: "work"}, Contract: raw}
	store := collabsync.NewOperationsStore(filepath.Join(os.Getenv("COMMANDEM_HOME"), "collaboration-operations.json"), nil)
	if err := store.SaveCapabilityBinding(saved); err != nil {
		t.Fatal(err)
	}
	state, _, err := collabsync.InspectOperationsState(store)
	if err != nil {
		t.Fatal(err)
	}
	return dir, store, mission, state.CapabilityBindings[0], missionPollRequest{SchemaVersion: 1, LocalProject: manifest.Name,
		BindingIDs: []string{binding.ID}, ExpectedGitHubLogin: "fixture-login"}
}

type missionOwnerExecutor struct {
	t                  *testing.T
	title, state, mode string
	onIssue            func()
	seen               []githubadapter.CLICommand
}

func (e *missionOwnerExecutor) Run(_ context.Context, command githubadapter.CLICommand) (githubadapter.CLICommandResult, error) {
	e.t.Helper()
	e.seen = append(e.seen, command)
	if len(command.Stdin) != 0 {
		e.t.Fatal("read verification received stdin")
	}
	if reflect.DeepEqual(command.Args, []string{"repo", "view", "--json", "nameWithOwner,url"}) {
		repo := "fixture/private"
		if e.mode == "owner-repository" {
			repo = "other/private"
		}
		host := "https://github.com/"
		if e.mode == "owner-host" {
			host = "https://example.invalid/"
		}
		raw, _ := json.Marshal(map[string]string{"nameWithOwner": repo, "url": host + repo})
		return githubadapter.CLICommandResult{Stdout: raw}, nil
	}
	if len(command.Args) != 8 || !reflect.DeepEqual(command.Args[:5], []string{"api", "--hostname", "github.com", "--method", "GET"}) || command.Args[6] != "--jq" {
		e.t.Fatalf("unexpected read or mutation: %+v", command)
	}
	var value any
	switch command.Args[5] {
	case "user":
		login := "fixture-login"
		if e.mode == "login" {
			login = "other-login"
		}
		return githubadapter.CLICommandResult{Stdout: []byte(login)}, nil
	case "repos/fixture/private":
		value = map[string]any{"full_name": "fixture/private", "private": true, "fork": false, "has_issues": true}
	case "repos/fixture/private/issues/42":
		if e.onIssue != nil {
			e.onIssue()
		}
		title := e.title
		if e.mode == "mismatch" {
			title = "Unaccepted remote title"
		}
		state := e.state
		if state == "" {
			state = "open"
		}
		value = map[string]any{"number": 42, "node_id": "I_owner_fixture", "url": "https://api.github.com/repos/fixture/private/issues/42", "title": title, "state": state, "updated_at": "2026-10-09T14:00:00Z", "is_pull_request": false}
	default:
		e.t.Fatalf("unexpected GET: %+v", command)
	}
	raw, _ := json.Marshal(value)
	return githubadapter.CLICommandResult{Stdout: raw}, nil
}

func TestMissionPollOwnerAcceptedStampAndNoWritePreview(t *testing.T) {
	dir, store, mission, _, request := missionPollFixture(t)
	executor := &missionOwnerExecutor{t: t, title: mission.Title}
	preview, err := previewSavedMissionPoll(context.Background(), store, request, executor)
	if err != nil || preview.Polled != 0 || !preview.Entries[0].BaselineNeeded || len(executor.seen) != 0 {
		t.Fatalf("legacy unknown baseline inferred or polled: %+v %v", preview, err)
	}
	if err := recordAcceptedRoadmapMissionStamps(context.Background(), dir, request.LocalProject, []registry.Mission{mission}, store, executor); err != nil {
		t.Fatal(err)
	}
	state, _, _ := collabsync.InspectOperationsState(store)
	var contract githubadapter.MissionReconciliationContract
	if json.Unmarshal(state.CapabilityBindings[0].Contract, &contract) != nil || contract.Stamp == nil || len(contract.Stamp.Fields) != 2 || contract.Stamp.NodeID != "I_owner_fixture" {
		t.Fatal("verified acceptance did not persist complete field stamp")
	}
	if !bytes.Contains(state.CapabilityBindings[0].Contract, []byte("private-extension-canary")) || !bytes.Contains(state.CapabilityBindings[0].Contract, []byte(`"sync_hash": "retained"`)) {
		t.Fatal("baseline capture dropped retained extensions")
	}
	before, _ := os.ReadFile(store.Path())
	manifestBefore, _ := os.ReadFile(filepath.Join(dir, registry.ManifestName))
	executor.mode, executor.seen = "mismatch", nil
	preview, err = previewSavedMissionPoll(context.Background(), store, request, executor)
	if err != nil || preview.Polled != 1 || preview.Entries[0].Fields[0].Disposition != githubadapter.FieldRemoteChanged || len(executor.seen) != 3 {
		t.Fatalf("read-only real-transport preview: %+v %v", preview, err)
	}
	raw, _ := json.Marshal(preview)
	if bytes.Contains(raw, []byte("Unaccepted remote title")) || bytes.Contains(raw, []byte("private-extension-canary")) {
		t.Fatal("diagnostic emitted private values")
	}
	after, _ := os.ReadFile(store.Path())
	manifestAfter, _ := os.ReadFile(filepath.Join(dir, registry.ManifestName))
	if !bytes.Equal(before, after) || !bytes.Equal(manifestBefore, manifestAfter) {
		t.Fatal("preview wrote or advanced a baseline")
	}
	request.BindingIDs = append(request.BindingIDs, "unprocessed-id")
	request.Limit = 1
	preview, err = previewSavedMissionPoll(context.Background(), store, request, executor)
	if err != nil || !preview.HasMore || preview.Polled != 1 {
		t.Fatalf("unprocessed suffix lost: %+v %v", preview, err)
	}
}

func TestMissionPollOwnerRefusesUnacceptedFieldsAndConcurrentSourceOrBindingChanges(t *testing.T) {
	for _, mode := range []string{"mismatch", "login", "owner-repository", "owner-host", "source-drift", "binding-drift", "failed-close"} {
		t.Run(mode, func(t *testing.T) {
			dir, store, mission, binding, request := missionPollFixture(t)
			executor := &missionOwnerExecutor{t: t, title: mission.Title, mode: mode}
			if mode == "failed-close" {
				mission.Status = "done"
				manifest, _ := registry.LoadManifest(dir)
				manifest.Missions[0].Status = "done"
				if err := registry.WriteMissions(dir, manifest.Missions); err != nil {
					t.Fatal(err)
				}
			}
			if mode == "source-drift" {
				executor.onIssue = func() {
					manifest, _ := registry.LoadManifest(dir)
					manifest.Missions[0].Title = "Concurrent local edit"
					if err := registry.WriteMissions(dir, manifest.Missions); err != nil {
						t.Fatal(err)
					}
				}
			}
			if mode == "binding-drift" {
				executor.onIssue = func() {
					binding.CapabilityRevision = "concurrent-capability"
					if err := store.SaveCapabilityBinding(binding); err != nil {
						t.Fatal(err)
					}
				}
			}
			before, _ := os.ReadFile(store.Path())
			err := recordAcceptedRoadmapMissionStamps(context.Background(), dir, request.LocalProject, []registry.Mission{mission}, store, executor)
			if err == nil {
				t.Fatal("unaccepted or concurrent evidence recorded a baseline")
			}
			state, _, _ := collabsync.InspectOperationsState(store)
			var contract githubadapter.MissionReconciliationContract
			_ = json.Unmarshal(state.CapabilityBindings[0].Contract, &contract)
			if contract.Stamp != nil {
				t.Fatal("failed accepted-sync verification advanced field stamp")
			}
			after, _ := os.ReadFile(store.Path())
			if mode != "binding-drift" && !bytes.Equal(before, after) {
				t.Fatal("failed capture mutated the store")
			}
		})
	}
}

func TestMissionPollStrictFlagsRefuseBeforeInputAndStartupMatcherIsScoped(t *testing.T) {
	for _, args := range [][]string{
		{"planning", "--preview-mission-poll=", "--dry-run", "--json"},
		{"planning", "--preview-mission-poll", "private-input-canary", "--json"},
		{"planning", "--preview-mission-poll", "private-input-canary", "--dry-run=false", "--json"},
		{"planning", "--preview-mission-poll", "private-input-canary", "--dry-run", "--json", "--save-binding="},
		{"collaboration", "--preview-mission-poll", "private-input-canary", "--dry-run", "--json"},
	} {
		code, out := execVerb(t, append([]string{"sync"}, args...)...)
		if code != 2 || strings.Contains(out, "private-input-canary") || strings.Contains(out, "unreadable") {
			t.Fatalf("late or unsafe refusal: %d %s", code, out)
		}
	}
	if missionPollRequested([]string{"tell", "Commandem", "--preview-mission-poll"}) ||
		!missionPollRequested([]string{"sync", "planning", "--preview-mission-poll="}) ||
		!missionPollRequested([]string{"--json", "sync", "planning", "--preview-mission-poll=-"}) {
		t.Fatal("startup mode matcher hijacked message text or skipped invalid inspection")
	}
}

func TestMissionPollSavedRequestRefusesInvalidIdentityOrBoundsBeforeTransport(t *testing.T) {
	_, store, mission, _, original := missionPollFixture(t)
	for _, mode := range []string{"schema", "limit", "account", "project", "duplicate", "absent"} {
		request := original
		switch mode {
		case "schema":
			request.SchemaVersion = 2
		case "limit":
			request.Limit = 101
		case "account":
			request.ExpectedGitHubLogin = "other-login"
		case "project":
			request.LocalProject = "fuzzy-project"
		case "duplicate":
			request.BindingIDs = []string{original.BindingIDs[0], original.BindingIDs[0]}
		default:
			request.BindingIDs = []string{"absent-binding"}
		}
		executor := &missionOwnerExecutor{t: t, title: mission.Title}
		if _, err := previewSavedMissionPoll(context.Background(), store, request, executor); err == nil || len(executor.seen) != 0 {
			t.Fatalf("%s reached transport or was accepted: %v", mode, err)
		}
	}
	before, _ := os.ReadFile(store.Path())
	state, _, _ := collabsync.InspectOperationsState(store)
	state.SchemaVersion++
	future, _ := json.Marshal(state)
	if err := os.WriteFile(store.Path(), future, 0600); err != nil {
		t.Fatal(err)
	}
	executor := &missionOwnerExecutor{t: t, title: mission.Title}
	if _, err := previewSavedMissionPoll(context.Background(), store, original, executor); err == nil || len(executor.seen) != 0 {
		t.Fatal("future store schema reached transport")
	}
	after, _ := os.ReadFile(store.Path())
	if !bytes.Equal(future, after) {
		t.Fatal("future-schema inspection quarantined or rewrote state")
	}
	if err := os.WriteFile(store.Path(), before, 0600); err != nil {
		t.Fatal(err)
	}
}

func TestMissionPollOwnerRefusesDuplicateOwnershipEvenWithUnmappedLegacyBinding(t *testing.T) {
	dir, store, mission, binding, request := missionPollFixture(t)
	var contract githubadapter.MissionReconciliationContract
	if err := json.Unmarshal(binding.Contract, &contract); err != nil {
		t.Fatal(err)
	}
	binding.ID, contract.ID = "other-owner", "other-owner"
	mapping := contract.Mapping.Kinds[planningsync.KindMission]
	mapping.Fields = nil
	contract.Mapping.Kinds[planningsync.KindMission] = mapping
	binding.Contract, _ = json.Marshal(contract)
	binding.ContractDigest = ""
	if err := store.SaveCapabilityBinding(binding); err != nil {
		t.Fatal(err)
	}
	before, _ := os.ReadFile(store.Path())
	executor := &missionOwnerExecutor{t: t, title: mission.Title}
	if err := recordAcceptedRoadmapMissionStamps(context.Background(), dir, request.LocalProject, []registry.Mission{mission}, store, executor); err == nil || len(executor.seen) != 0 {
		t.Fatal("ambiguous accepted owner reached transport or recorded a baseline")
	}
	after, _ := os.ReadFile(store.Path())
	if !bytes.Equal(before, after) {
		t.Fatal("ambiguous owner changed state")
	}
}
