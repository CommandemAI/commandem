package main

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/collabsync"
	"github.com/CommandemAI/commandem/internal/planningsync"
	"github.com/CommandemAI/commandem/internal/planningsync/githubadapter"
	"github.com/CommandemAI/commandem/internal/planningsync/roadmapsource"
	"github.com/CommandemAI/commandem/internal/registry"
)

func TestMissionPollSavedClosureUsesCurrentSourceAndExactReadEvidence(t *testing.T) {
	for _, test := range []struct {
		name, localStatus, mode string
		nextMapsClosed          bool
		wantLifecycle           string
		wantStatus              githubadapter.FieldDisposition
	}{
		{name: "open open", localStatus: "now", mode: "unchanged", wantStatus: githubadapter.FieldUnchanged},
		{name: "closure", localStatus: "now", mode: "closed", wantLifecycle: "remote_closed_local_open", wantStatus: githubadapter.FieldRemoteChanged},
		{name: "closure status conflict", localStatus: "next", mode: "closed", wantLifecycle: "remote_closed_local_open", wantStatus: githubadapter.FieldConflict},
		{name: "local completed", localStatus: "done", mode: "closed", wantStatus: githubadapter.FieldConverged},
		{name: "explicit mapping projects closed", localStatus: "next", mode: "closed", nextMapsClosed: true, wantStatus: githubadapter.FieldConverged},
	} {
		t.Run(test.name, func(t *testing.T) {
			dir, store, request, mission := missionLifecycleFixture(t)
			manifest, err := registry.LoadManifest(dir)
			if err != nil {
				t.Fatal(err)
			}
			if test.nextMapsClosed {
				state, _, err := collabsync.InspectOperationsState(store)
				if err != nil {
					t.Fatal(err)
				}
				binding := state.CapabilityBindings[0]
				var contract githubadapter.MissionReconciliationContract
				if err := json.Unmarshal(binding.Contract, &contract); err != nil {
					t.Fatal(err)
				}
				contract.Mapping.Kinds[planningsync.KindMission].ValueMappings[planningsync.FieldStatus]["next"] = "closed"
				// Regenerate the fixture's accepted stamp only for its changed mapping.
				projection, err := roadmapsource.ProjectMission(request.LocalProject, mission, manifest.Campaigns)
				if err != nil {
					t.Fatal(err)
				}
				remote := githubadapter.IssueObservation{IssueReadRequest: contract.Stamp.Target, NodeID: contract.Stamp.NodeID, Revision: contract.Stamp.RemoteRevision, Title: mission.Title, State: "open"}
				stamp, err := githubadapter.NewMissionSyncStamp(contract.Binding, projection.Source, remote)
				if err != nil {
					t.Fatal(err)
				}
				contract.Stamp = &stamp
				binding.Contract, err = json.Marshal(contract)
				if err != nil {
					t.Fatal(err)
				}
				binding.ContractDigest = ""
				if err := store.SaveCapabilityBinding(binding); err != nil {
					t.Fatal(err)
				}
			}
			manifest.Missions[0].Status = test.localStatus
			if err := registry.WriteMissions(dir, manifest.Missions); err != nil {
				t.Fatal(err)
			}
			before, err := os.ReadFile(store.Path())
			if err != nil {
				t.Fatal(err)
			}
			manifestBefore, err := os.ReadFile(filepath.Join(dir, registry.ManifestName))
			if err != nil {
				t.Fatal(err)
			}
			executor := &missionLifecycleExecutor{base: &missionOwnerExecutor{t: t, title: mission.Title}, mode: test.mode}
			preview, err := previewSavedMissionPoll(context.Background(), store, request, executor)
			if err != nil || preview.Polled != 1 || len(preview.Entries) != 1 || len(executor.base.seen) != 3 {
				t.Fatalf("saved closure read: %+v %v %v", preview, err, executor.delivered)
			}
			raw, err := json.Marshal(missionPollResponse{SchemaVersion: 1, Action: "preview_mission_poll", Preview: preview})
			if err != nil {
				t.Fatal(err)
			}
			var wire struct {
				Preview struct {
					Entries []struct {
						Lifecycle string `json:"lifecycle_disposition"`
					} `json:"entries"`
				} `json:"preview"`
			}
			if err := json.Unmarshal(raw, &wire); err != nil {
				t.Fatal(err)
			}
			if wire.Preview.Entries[0].Lifecycle != test.wantLifecycle || preview.Entries[0].Fields[1].Disposition != test.wantStatus {
				t.Fatalf("saved-source closure changed field semantics: %s", raw)
			}
			if preview.Entries[0].HasConflicts != (test.wantStatus == githubadapter.FieldConflict) {
				t.Fatal("closure changed conflict flag")
			}
			if strings.Contains(string(raw), mission.Title) || strings.Contains(string(raw), "private-extension-canary") {
				t.Fatal("closure emitted private field/extension")
			}
			after, _ := os.ReadFile(store.Path())
			manifestAfter, _ := os.ReadFile(filepath.Join(dir, registry.ManifestName))
			if !bytes.Equal(before, after) || !bytes.Equal(manifestBefore, manifestAfter) {
				t.Fatal("closure observation wrote source/status/stamp")
			}
			t.Logf("delivered=%v GETs=3 lifecycle=%q field=%s; source/stamp exact", executor.delivered, test.wantLifecycle, test.wantStatus)
		})
	}
}
