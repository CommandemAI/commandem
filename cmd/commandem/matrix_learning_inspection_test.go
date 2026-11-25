package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/matrixlearning"
	"github.com/CommandemAI/commandem/internal/matrixreserve"
	"github.com/CommandemAI/commandem/internal/registry"
)

func matrixCaptureInspectionRegistrations(t *testing.T, state string, configs []registry.ProjectConfig) {
	t.Helper()
	dir := filepath.Join(state, "projects")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	for i, cfg := range configs {
		body := fmt.Sprintf("name = %q\nworking_dir = %q\ntags = ['fixture']\n", cfg.Name, cfg.WorkingDir)
		if err := os.WriteFile(filepath.Join(dir, fmt.Sprintf("fixture-%d.toml", i)), []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
	}
}

// Snapshots include exact synthetic regular-file bytes, permissions, directory
// names, and link targets. They never follow a symlink.
func matrixCaptureInspectionSnapshot(t *testing.T, root string) map[string]string {
	t.Helper()
	result := map[string]string{}
	err := filepath.WalkDir(root, func(path string, entry os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		key, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		value := info.Mode().String()
		switch {
		case info.Mode().IsRegular():
			raw, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			value += ":" + matrixlearning.HashBytes(raw)
		case info.Mode()&os.ModeSymlink != 0:
			target, err := os.Readlink(path)
			if err != nil {
				return err
			}
			value += ":" + target
		}
		result[key] = value
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return result
}

func TestMatrixCaptureStatusPrivateGlobalSkipsRegistryAndCreatesNothing(t *testing.T) {
	if runtime.GOOS != "darwin" && runtime.GOOS != "linux" {
		t.Skip("descriptor-safe file adapter supports Darwin/Linux")
	}
	home := t.TempDir()
	state := filepath.Join(home, "state")
	t.Setenv("HOME", home)
	t.Setenv("COMMANDEM_HOME", state)
	t.Setenv("POLARIS_HOME", "")
	before := matrixCaptureInspectionSnapshot(t, home)
	report, err := buildMatrixCaptureStatus(nil)
	if err != nil {
		t.Fatal(err)
	}
	if report.SchemaVersion != 1 || report.Capture.CountScope != "capture_store_global" || !report.Capture.ObservationOnly ||
		report.Capture.Participation.Scope != "none" || report.Capture.Participation.State != "not_evaluated" ||
		report.Capture.Participation.Reason != "no_project_requested" || !report.Capture.Participation.RequiresExplicitProjectOptIn {
		t.Fatalf("global capture contract = %+v", report)
	}
	if after := matrixCaptureInspectionSnapshot(t, home); !reflect.DeepEqual(before, after) {
		t.Fatal("global missing-state inspection changed synthetic filesystem")
	}
	if err := os.Mkdir(state, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(home, "CANARY-missing-registry"), filepath.Join(state, "projects")); err != nil {
		t.Fatal(err)
	}
	report, err = buildMatrixCaptureStatus(nil)
	if err != nil || report.Capture.Participation.State != "not_evaluated" {
		t.Fatalf("unrequested registry affected inspection: %+v %v", report, err)
	}
}

func TestMatrixCaptureStatusPrivateExplicitCurrentGate(t *testing.T) {
	for _, tc := range []struct{ name, body, settings, state, reason string }{
		{"enabled", "[matrix]\nparticipate=true\n", "", "admitted", "current_project_configuration_admitted"},
		{"default_off", "name='CANARY-content'\n", "", "not_admitted", "recorder_not_explicitly_enabled"},
		{"explicit_off", "[matrix]\nparticipate=false\n", "", "not_admitted", "recorder_not_explicitly_enabled"},
		{"project_override_beats_global_exclude", "[matrix]\nparticipate=true\n", "[matrix]\nexclude=['Source']\n", "admitted", "current_project_configuration_admitted"},
		{"malformed", "[matrix]\nparticipate='CANARY-invalid'\n", "", "unavailable", "invalid_project_matrix"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			state, configs := matrixLearningParticipationFixture(t)
			matrixCaptureInspectionRegistrations(t, state, configs)
			matrixLearningParticipationWrite(t, filepath.Join(configs[0].WorkingDir, registry.ManifestName), tc.body)
			if tc.settings != "" {
				matrixLearningParticipationWrite(t, filepath.Join(state, "settings.toml"), tc.settings)
			}
			// An unrelated authoritative manifest is deliberately unreadable.
			path := filepath.Join(configs[3].WorkingDir, registry.ManifestName)
			if err := os.Remove(path); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(filepath.Join(state, "CANARY-unread-manifest"), path); err != nil {
				t.Fatal(err)
			}
			before := matrixCaptureInspectionSnapshot(t, filepath.Dir(configs[0].WorkingDir))
			report, err := buildMatrixCaptureStatus([]string{"sou"})
			if err != nil {
				t.Fatal(err)
			}
			p := report.Capture.Participation
			if p.Scope != "single_project" || p.State != tc.state || p.Reason != tc.reason || !p.RequiresExplicitProjectOptIn || report.Capture.CountScope != "capture_store_global" {
				t.Fatalf("current gate = %+v", report.Capture)
			}
			raw, err := json.Marshal(report)
			if err != nil || strings.Contains(string(raw), "CANARY") || strings.Contains(string(raw), configs[0].WorkingDir) {
				t.Fatal("inspection leaked rejected content or raw path")
			}
			if after := matrixCaptureInspectionSnapshot(t, filepath.Dir(configs[0].WorkingDir)); !reflect.DeepEqual(before, after) {
				t.Fatal("scoped capture inspection changed synthetic filesystem")
			}
		})
	}
}

func TestMatrixCaptureStatusPrivateHumanJSONInspectionParity(t *testing.T) {
	for _, state := range []string{"available", "incomplete", "refused"} {
		t.Run(state, func(t *testing.T) {
			report := matrixCaptureStatusReport{SchemaVersion: 1, Capture: matrixCaptureStatus{
				CountScope: "capture_store_global", ObservationOnly: true,
				Participation: matrixCaptureParticipation{Scope: "none", State: "not_evaluated", Reason: "no_project_requested", RequiresExplicitProjectOptIn: true},
				Store: matrixlearning.Inspection{State: state, Complete: state == "available", SnapshotConsistency: "best_effort",
					PreparedEnvelopes: 6, ReviewedEnvelopes: 7, DeliveredEnvelopes: 8,
					InvalidEntries: 2, UnsafeEntries: 3, PendingEntries: 4, OtherEntries: 9, QuarantineEntries: 5,
					ChargedEntries: 20, MaxStoreRecords: 256, MaxQuarantineRecords: 32,
					ObservedRegularBytes: 1234, MaxRecordBytes: 1048576, DecodedBytes: 789, DecodeBudgetBytes: 8388608},
			}}
			var human strings.Builder
			writeMatrixCaptureStatus(&human, report)
			for _, want := range []string{
				"Matrix capture: " + state + ".", "snapshot consistency=best_effort", "6 prepared, 7 reviewed, 8 delivered",
				"2 invalid, 3 unsafe, 4 pending, 9 other; 5 quarantined", "20/256 charged entries; 5/32 quarantine entries",
				"Observed regular bytes: 1234", "per-record cap: 1048576", "decoded: 789/8388608", "No aggregate-byte quota",
				"available does not mean healthy evidence", "not_evaluated (none; no_project_requested)",
			} {
				if !strings.Contains(human.String(), want) {
					t.Fatalf("human summary omitted %q: %s", want, human.String())
				}
			}
			if strings.Contains(human.String(), "()") {
				t.Fatal("empty categorical reason printed")
			}
			raw, err := json.Marshal(report)
			if err != nil {
				t.Fatal(err)
			}
			var decoded matrixCaptureStatusReport
			if err := json.Unmarshal(raw, &decoded); err != nil || !reflect.DeepEqual(decoded, report) {
				t.Fatalf("JSON omitted human inspection facts: %s %v", raw, err)
			}
			report.Capture.Store.Reason = "invalid_records"
			human.Reset()
			writeMatrixCaptureStatus(&human, report)
			if !strings.Contains(human.String(), " (invalid_records).") {
				t.Fatal("human summary omitted categorical reason")
			}
		})
	}
}

func TestMatrixCaptureStatusPrivateReservedAndInvalidInventory(t *testing.T) {
	t.Setenv(matrixreserve.EnvVar, "Keystone")
	state, configs := matrixLearningParticipationFixture(t)
	configs[0].Name = "Keystone"
	matrixCaptureInspectionRegistrations(t, state, configs)
	report, err := buildMatrixCaptureStatus([]string{"Keystone"})
	if err != nil || report.Capture.Participation.State != "not_admitted" || report.Capture.Participation.Reason != "project_excluded" {
		t.Fatalf("held-out current gate = %+v %v", report, err)
	}
	if err := os.WriteFile(filepath.Join(state, "projects", "invalid.toml"), []byte("CANARY-invalid='unterminated"), 0600); err != nil {
		t.Fatal(err)
	}
	report, err = buildMatrixCaptureStatus([]string{"Keystone"})
	if err != nil || report.Capture.Participation.State != "unavailable" || report.Capture.Participation.Reason != "invalid_inventory" {
		t.Fatalf("partial inventory was treated as complete: %+v %v", report, err)
	}
}

func TestMatrixCaptureStatusPrivateInvalidPatternsAreSanitized(t *testing.T) {
	state, configs := matrixLearningParticipationFixture(t)
	matrixCaptureInspectionRegistrations(t, state, configs)
	for _, args := range [][]string{{"CANARY-unmatched"}, {"CANARY", "extra"}, {" "}, {"e"}} {
		_, err := buildMatrixCaptureStatus(args)
		if err == nil || strings.Contains(err.Error(), "CANARY") || strings.Contains(err.Error(), state) {
			t.Fatalf("expected sanitized input failure, got %v", err)
		}
	}
}

func TestMatrixCaptureStatusPrivateRegistryUnsafeAndOversizedRefused(t *testing.T) {
	for _, kind := range []string{"symlink", "fifo", "oversized"} {
		t.Run(kind, func(t *testing.T) {
			state, configs := matrixLearningParticipationFixture(t)
			matrixCaptureInspectionRegistrations(t, state, configs)
			path := filepath.Join(state, "projects", "CANARY-unsafe.toml")
			switch kind {
			case "symlink":
				if err := os.Symlink(filepath.Join(state, "CANARY-target"), path); err != nil {
					t.Fatal(err)
				}
			case "fifo":
				tool, err := exec.LookPath("mkfifo")
				if err != nil {
					t.Skip("mkfifo is unavailable")
				}
				if err := exec.Command(tool, path).Run(); err != nil {
					t.Fatal(err)
				}
			case "oversized":
				if err := os.WriteFile(path, []byte(strings.Repeat(" ", matrixCaptureMaxRegistryFileBytes+1)), 0600); err != nil {
					t.Fatal(err)
				}
			}
			before := matrixCaptureInspectionSnapshot(t, state)
			report, err := buildMatrixCaptureStatus([]string{"Source"})
			if err != nil || report.Capture.Participation.State != "unavailable" || report.Capture.Participation.Reason != "invalid_inventory" {
				t.Fatalf("unsafe inventory was admitted: %+v %v", report, err)
			}
			raw, _ := json.Marshal(report)
			if strings.Contains(string(raw), "CANARY") || strings.Contains(string(raw), state) {
				t.Fatal("unsafe inventory exposed content or path")
			}
			if after := matrixCaptureInspectionSnapshot(t, state); !reflect.DeepEqual(before, after) {
				t.Fatal("refusal changed synthetic inventory")
			}
		})
	}
}

func TestMatrixCaptureStatusPrivateRegistryListingAndTotalByteBounds(t *testing.T) {
	if runtime.GOOS != "darwin" && runtime.GOOS != "linux" {
		t.Skip("descriptor-safe file adapter supports Darwin/Linux")
	}
	t.Run("listing", func(t *testing.T) {
		dir := t.TempDir()
		for i := 0; i < matrixLearningMaxProjects; i++ {
			if err := os.WriteFile(filepath.Join(dir, fmt.Sprintf("entry-%d", i)), nil, 0600); err != nil {
				t.Fatal(err)
			}
		}
		if _, err := matrixCaptureInspectionInventory(dir); err != nil {
			t.Fatal("exact listing bound refused", err)
		}
		if err := os.WriteFile(filepath.Join(dir, "overflow"), nil, 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := matrixCaptureInspectionInventory(dir); err == nil {
			t.Fatal("listing overflow was admitted")
		}
	})
	t.Run("total_bytes", func(t *testing.T) {
		dir := t.TempDir()
		for i := 0; i < matrixCaptureMaxRegistryBytes/matrixCaptureMaxRegistryFileBytes; i++ {
			body := fmt.Sprintf("name='Fixture%d'\nworking_dir='/synthetic'\n", i)
			body += strings.Repeat(" ", matrixCaptureMaxRegistryFileBytes-len(body))
			if err := os.WriteFile(filepath.Join(dir, fmt.Sprintf("entry-%d.toml", i)), []byte(body), 0600); err != nil {
				t.Fatal(err)
			}
		}
		if _, err := matrixCaptureInspectionInventory(dir); err != nil {
			t.Fatal("exact total byte bound refused", err)
		}
		if err := os.WriteFile(filepath.Join(dir, "overflow.toml"), []byte("name='Overflow'\nworking_dir='/synthetic'\n"), 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := matrixCaptureInspectionInventory(dir); err == nil {
			t.Fatal("total byte overflow was admitted")
		}
	})
}

func TestMatrixCaptureStatusPrivateReadsRetainedMetadataWithoutWrites(t *testing.T) {
	state, _ := matrixLearningParticipationFixture(t)
	hash := matrixlearning.HashBytes([]byte("synthetic"))
	op := matrixlearning.Opportunity{SchemaVersion: matrixlearning.SchemaVersion,
		Target: matrixlearning.TargetOpportunitySelectedDelivered, FeatureRevision: matrixlearning.ProductFeatureRevision,
		TransitionHash: hash, PlanHash: hash, PreviewHash: hash, SourceAnchorHash: hash, SourceRevisionHash: hash,
		DestinationRouteHash: hash, MatrixRevisionHash: hash, GraphRevisionHash: hash, ParticipationHash: hash,
		PreparedAt: time.Date(2026, 10, 23, 1, 2, 3, 0, time.UTC), PrivacyMode: "standard", Retention: "durable",
		Candidates: []matrixlearning.CandidateSnapshot{{CandidateHash: hash, IdentityHash: hash, SourceRevisionHash: hash,
			Rank: 1, CurrentSource: true, State: matrixlearning.CandidateEligible, Relation: matrixlearning.RelationSource,
			Features: matrixlearning.PairFeatures{SimilarityBasis: matrixlearning.SimilarityUnavailable}, ScoreProvenance: matrixlearning.ScoreUnavailable}}}
	event, err := matrixlearning.NewPreparedEvent(op)
	if err != nil {
		t.Fatal(err)
	}
	store := matrixlearning.Store{Root: filepath.Join(state, "matrix_learning_v1")}
	if err := store.Put(context.Background(), event); err != nil {
		t.Fatal(err)
	}
	before := matrixCaptureInspectionSnapshot(t, state)
	report, err := buildMatrixCaptureStatus(nil)
	if err != nil || report.Capture.Store.PreparedEnvelopes != 1 || report.Capture.Store.ReviewedEnvelopes != 0 || report.Capture.Store.DeliveredEnvelopes != 0 {
		t.Fatalf("retained envelope counts = %+v %v", report, err)
	}
	if after := matrixCaptureInspectionSnapshot(t, state); !reflect.DeepEqual(before, after) {
		t.Fatal("retained metadata inspection changed synthetic filesystem")
	}
}

func TestMatrixCaptureStatusPrivateLegacyInspectionDoesNotMigrate(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("legacy support migration is macOS-only")
	}
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("COMMANDEM_HOME", "")
	t.Setenv("POLARIS_HOME", "")
	base := filepath.Join(home, "Library", "Application Support")
	legacy := filepath.Join(base, "polaris")
	project := filepath.Join(home, "fixture")
	if err := os.MkdirAll(project, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(project, registry.ManifestName), []byte("[matrix]\nparticipate=true\n"), 0600); err != nil {
		t.Fatal(err)
	}
	matrixCaptureInspectionRegistrations(t, legacy, []registry.ProjectConfig{{Name: "Fixture", WorkingDir: project}})
	before := matrixCaptureInspectionSnapshot(t, home)
	report, err := buildMatrixCaptureStatus([]string{"Fixture"})
	if err != nil || report.Capture.Participation.State != "admitted" {
		t.Fatalf("legacy in-place inspection = %+v %v", report, err)
	}
	if after := matrixCaptureInspectionSnapshot(t, home); !reflect.DeepEqual(before, after) {
		t.Fatal("capture status moved or changed legacy support state")
	}
}
