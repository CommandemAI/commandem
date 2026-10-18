package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/setupstate"
)

// This is Go projection-to-declaration parity, not Swift producer parity or a
// permissions_report.json decoder. The report below is explicitly in-memory.
func projectedPermissionVocabulary(t *testing.T) []string {
	t.Helper()
	states := []setupstate.PermissionState{
		setupstate.PermissionNotNeeded, setupstate.PermissionPromptOnUse,
		setupstate.PermissionNeedsGrant, setupstate.PermissionAwaitingUser,
		setupstate.PermissionGranted, setupstate.PermissionStale,
		setupstate.PermissionNeedsRelaunch, setupstate.PermissionDenied,
		setupstate.PermissionTimedOut, setupstate.PermissionUnknown,
	}
	got := make([]string, 0, len(states))
	for _, state := range states {
		id, observation := setupstate.ScreenRecording, state
		if state == setupstate.PermissionNotNeeded {
			id, observation = setupstate.FullDiskAccess, setupstate.PermissionGranted
		}
		item := projectPermissionVocabularyItem(t, id, observation)
		if item.State != state {
			t.Fatalf("real projection for %s = %s, want %s", id, item.State, state)
		}
		got = append(got, string(item.State))
	}
	return got
}

func projectPermissionVocabularyItem(t *testing.T, id setupstate.PermissionID, state setupstate.PermissionState) setupstate.PermissionItem {
	t.Helper()
	now := time.Date(2026, 10, 17, 12, 0, 0, 0, time.UTC)
	context := setupstate.PermissionContext{
		Now: now, AppLaunchedAt: now.Add(-time.Hour), SupportedSchemaVersion: 1,
		ExpectedAppBuild: "fixture-build", ExpectedBundleID: "test.permission-vocabulary",
	}
	report := &setupstate.PermissionReport{
		SchemaVersion: 1, WrittenAt: now, AppBuild: context.ExpectedAppBuild,
		BundleID: context.ExpectedBundleID,
		Observations: map[setupstate.PermissionID]setupstate.PermissionObservation{
			id: {State: state, DetectedVia: "fixture", CheckedAt: now},
		},
	}
	projection := setupstate.ProjectPermissions(report, context)
	if !projection.ReportFresh {
		t.Fatalf("synthetic current report refused: %s", projection.ReportReason)
	}
	for _, item := range projection.Items {
		if item.ID == id {
			return item
		}
	}
	t.Fatalf("catalog item %s missing", id)
	return setupstate.PermissionItem{}
}

func permissionVocabularyDifference(projected, declared []string) error {
	actual, canonical := slices.Clone(projected), slices.Clone(declared)
	slices.Sort(actual)
	slices.Sort(canonical)
	if !slices.Equal(actual, canonical) {
		return fmt.Errorf("permission_states: actual Go projection %v differs from canonical declaration %v", actual, canonical)
	}
	return nil
}

func TestSetupPermissionVocabularyMatchesContract(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("..", "..", "contract", "vocab.json"))
	if err != nil {
		t.Fatal(err)
	}
	var declaration struct {
		PermissionStates []string `json:"permission_states"`
	}
	if err := json.Unmarshal(data, &declaration); err != nil {
		t.Fatal(err)
	}
	if err := permissionVocabularyDifference(projectedPermissionVocabulary(t), declaration.PermissionStates); err != nil {
		t.Error(err)
	}
}

func TestSetupPermissionVocabularyInstrument(t *testing.T) {
	actual := projectedPermissionVocabulary(t)
	for _, name := range []string{"exact", "omitted", "renamed", "duplicate", "extra"} {
		t.Run(name, func(t *testing.T) {
			declaration := slices.Clone(actual)
			i := slices.Index(declaration, string(setupstate.PermissionNeedsRelaunch))
			if i < 0 {
				t.Fatal("control requires actual needs_relaunch projection")
			}
			switch name {
			case "omitted":
				declaration = slices.Delete(declaration, i, i+1)
			case "renamed":
				declaration[i] = "relaunch_needed"
			case "duplicate":
				declaration = append(declaration, declaration[i])
			case "extra":
				declaration = append(declaration, "fixture_undeclared")
			}
			err := permissionVocabularyDifference(actual, declaration)
			if (err == nil) != (name == "exact") {
				t.Fatalf("%s comparison verdict: %v", name, err)
			}
		})
	}
}

func TestSetupPermissionVocabularyPolicyOpposites(t *testing.T) {
	for _, tc := range []struct {
		name        string
		id          setupstate.PermissionID
		observation setupstate.PermissionState
		want        setupstate.PermissionState
	}{
		{"app_cannot_claim_not_needed", setupstate.ScreenRecording, setupstate.PermissionNotNeeded, setupstate.PermissionUnknown},
		{"unknown_observation", setupstate.ScreenRecording, "fixture_undeclared", setupstate.PermissionUnknown},
		{"full_disk_policy", setupstate.FullDiskAccess, setupstate.PermissionGranted, setupstate.PermissionNotNeeded},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if item := projectPermissionVocabularyItem(t, tc.id, tc.observation); item.State != tc.want {
				t.Fatalf("%s = %s, want %s", tc.id, item.State, tc.want)
			}
		})
	}
}
