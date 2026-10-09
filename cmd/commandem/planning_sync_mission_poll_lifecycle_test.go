package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/collabsync"
	"github.com/CommandemAI/commandem/internal/planningsync/githubadapter"
	"github.com/CommandemAI/commandem/internal/planningsync/roadmapsource"
	"github.com/CommandemAI/commandem/internal/registry"
)

// Seed an already accepted fixture baseline without invoking a sync writer.
func missionLifecycleFixture(t *testing.T) (string, *collabsync.OperationsStore, missionPollRequest, registry.Mission) {
	t.Helper()
	dir, store, mission, binding, request := missionPollFixture(t)
	manifest, err := registry.LoadManifest(dir)
	if err != nil {
		t.Fatal(err)
	}
	projection, err := roadmapsource.ProjectMission(request.LocalProject, mission, manifest.Campaigns)
	if err != nil {
		t.Fatal(err)
	}
	var contract githubadapter.MissionReconciliationContract
	if err := json.Unmarshal(binding.Contract, &contract); err != nil {
		t.Fatal(err)
	}
	remote := githubadapter.IssueObservation{IssueReadRequest: githubadapter.IssueReadRequest{Connection: contract.Connection, Repository: contract.RemoteContainer, Object: *contract.RemoteObject},
		NodeID: "I_owner_fixture", Revision: "accepted-issue-revision", Title: mission.Title, State: "open"}
	stamp, err := githubadapter.NewMissionSyncStamp(contract.Binding, projection.Source, remote)
	if err != nil {
		t.Fatal(err)
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(binding.Contract, &fields); err != nil {
		t.Fatal(err)
	}
	fields["mission_sync_stamp"], err = json.Marshal(stamp)
	if err != nil {
		t.Fatal(err)
	}
	binding.Contract, err = json.Marshal(fields)
	if err != nil {
		t.Fatal(err)
	}
	binding.ContractDigest = ""
	if err := store.SaveCapabilityBinding(binding); err != nil {
		t.Fatal(err)
	}
	return dir, store, request, mission
}

type missionLifecycleExecutor struct {
	base      *missionOwnerExecutor
	mode      string
	cancel    context.CancelFunc
	delivered []string
}

func (e *missionLifecycleExecutor) Run(ctx context.Context, command githubadapter.CLICommand) (githubadapter.CLICommandResult, error) {
	result, err := e.base.Run(ctx, command)
	stage := "issue"
	if command.Args[5] == "user" {
		stage = "user"
	} else if command.Args[5] == "repos/fixture/private" {
		stage = "repository"
	}
	e.delivered = append(e.delivered, e.mode+":"+stage)
	if e.mode == "cancel-"+stage {
		e.cancel()
	}
	if stage == "repository" && e.mode == "repository-not-found" || stage == "issue" && (e.mode == "not-found" || e.mode == "gone") {
		return githubadapter.CLICommandResult{ExitCode: 1, Stdout: []byte("private-body-canary"), Stderr: []byte("private-provider-canary")}, nil
	}
	if stage != "issue" {
		return result, err
	}
	switch e.mode {
	case "process-failed", "network-failed", "auth-failed":
		return githubadapter.CLICommandResult{ExitCode: 7, Stderr: []byte(e.mode + " private-provider-canary")}, nil
	case "executor-error":
		return githubadapter.CLICommandResult{}, errors.New("private-transport-canary")
	case "cancel-error":
		return githubadapter.CLICommandResult{ExitCode: 7}, context.Canceled
	case "deadline-error":
		return githubadapter.CLICommandResult{ExitCode: 7}, context.DeadlineExceeded
	case "oversize-stdout":
		return githubadapter.CLICommandResult{ExitCode: 7, Stdout: bytes.Repeat([]byte("x"), (1<<20)+1)}, nil
	case "oversize-stderr", "oversize-success-stderr":
		result.Stderr = bytes.Repeat([]byte("x"), (1<<20)+1)
		if e.mode == "oversize-stderr" {
			result.ExitCode = 7
		}
		return result, nil
	}
	if e.mode == "malformed" {
		return githubadapter.CLICommandResult{Stdout: []byte(`{"title":`)}, nil
	}
	var issue map[string]any
	if err := json.Unmarshal(result.Stdout, &issue); err != nil {
		e.base.t.Fatal(err)
	}
	switch e.mode {
	case "closed":
		issue["state"] = "closed"
	case "retarget":
		issue["url"] = "https://api.github.com/repos/other/private/issues/42"
	case "node-retarget":
		issue["node_id"] = "I_other"
	case "missing-url":
		delete(issue, "url")
	case "archived":
		e.delivered = append(e.delivered, "synthetic-repository-archived:true")
	}
	result.Stdout, err = json.Marshal(issue)
	return result, err
}

func TestMissionPollSavedLifecycleRefusalsPreserveAcceptedState(t *testing.T) {
	for _, mode := range []string{"unchanged", "closed", "archived", "not-found", "gone", "repository-not-found", "process-failed", "network-failed", "auth-failed", "executor-error", "cancel-error", "deadline-error", "oversize-stdout", "oversize-stderr", "oversize-success-stderr", "malformed", "retarget", "node-retarget", "missing-url", "pre-cancelled", "cancel-user", "cancel-repository", "cancel-issue"} {
		t.Run(mode, func(t *testing.T) {
			dir, store, request, mission := missionLifecycleFixture(t)
			before, err := os.ReadFile(store.Path())
			if err != nil {
				t.Fatal(err)
			}
			manifestPath := filepath.Join(dir, registry.ManifestName)
			manifestBefore, _ := os.ReadFile(manifestPath)
			infoBefore, _ := os.Stat(store.Path())
			entriesBefore, _ := os.ReadDir(filepath.Dir(store.Path()))
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			if mode == "pre-cancelled" {
				cancel()
			}
			executor := &missionLifecycleExecutor{base: &missionOwnerExecutor{t: t, title: mission.Title}, mode: mode, cancel: cancel}
			preview, err := previewSavedMissionPoll(ctx, store, request, executor)
			positive := mode == "unchanged" || mode == "closed" || mode == "archived"
			if positive {
				if err != nil || preview.Polled != 1 || len(preview.Entries) != 1 {
					t.Fatalf("read refused: %+v %v", preview, err)
				}
				want := githubadapter.FieldUnchanged
				if mode == "closed" {
					want = githubadapter.FieldRemoteChanged
				}
				if preview.Entries[0].Fields[1].Disposition != want {
					t.Fatalf("status lifecycle: %+v", preview)
				}
			} else if err == nil || !reflect.DeepEqual(preview, githubadapter.MissionPollPreview{}) {
				t.Fatalf("lifecycle refusal admitted/partial: %+v %v", preview, err)
			}
			wantUnavailable := mode == "not-found" || mode == "gone" || mode == "process-failed" || mode == "network-failed" || mode == "auth-failed" || mode == "executor-error"
			if errors.Is(err, githubadapter.ErrMissionIssueReadUnavailable) != wantUnavailable {
				t.Fatalf("saved CLI reason: got %v want unavailable=%t", err, wantUnavailable)
			}
			if err != nil && strings.Contains(err.Error(), "canary") {
				t.Fatal("provider error leaked")
			}
			wantCalls := 3
			switch mode {
			case "pre-cancelled":
				wantCalls = 0
			case "cancel-user":
				wantCalls = 1
			case "cancel-repository", "repository-not-found":
				wantCalls = 2
			}
			if len(executor.base.seen) != wantCalls {
				t.Fatalf("continued or missing GET: %v", executor.delivered)
			}
			after, _ := os.ReadFile(store.Path())
			manifestAfter, _ := os.ReadFile(manifestPath)
			infoAfter, _ := os.Stat(store.Path())
			entriesAfter, _ := os.ReadDir(filepath.Dir(store.Path()))
			if !bytes.Equal(before, after) || !bytes.Equal(manifestBefore, manifestAfter) || infoBefore.Mode() != infoAfter.Mode() || !infoBefore.ModTime().Equal(infoAfter.ModTime()) || !reflect.DeepEqual(entriesBefore, entriesAfter) {
				t.Fatal("preview changed accepted state, manifest, modes, mtime or support inventory")
			}
			t.Logf("delivered=%v GETs=%d accepted=%t", executor.delivered, wantCalls, err == nil)
		})
	}
}
