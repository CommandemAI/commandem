package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"

	"github.com/BurntSushi/toml"
	"github.com/CommandemAI/commandem/internal/match"
	"github.com/CommandemAI/commandem/internal/matrixlearning"
	"github.com/CommandemAI/commandem/internal/registry"
	"github.com/CommandemAI/commandem/internal/support"
)

type matrixCaptureStatusReport struct {
	SchemaVersion int                 `json:"schema_version"`
	Capture       matrixCaptureStatus `json:"capture"`
}

type matrixCaptureStatus struct {
	CountScope      string                     `json:"count_scope"`
	ObservationOnly bool                       `json:"observation_only"`
	Participation   matrixCaptureParticipation `json:"participation"`
	Store           matrixlearning.Inspection  `json:"store"`
}

type matrixCaptureParticipation struct {
	Scope                        string `json:"scope"`
	State                        string `json:"state"`
	Reason                       string `json:"reason"`
	RequiresExplicitProjectOptIn bool   `json:"requires_explicit_project_opt_in"`
}

func cmdMatrixCaptureStatus(args []string, jsonOut bool) int {
	report, err := buildMatrixCaptureStatus(args)
	if err != nil {
		fmt.Fprintln(os.Stderr, "commandem: capture status:", err)
		return 2
	}
	if jsonOut {
		return emitJSON(report)
	}
	writeMatrixCaptureStatus(os.Stdout, report)
	return 0
}

func writeMatrixCaptureStatus(w io.Writer, report matrixCaptureStatusReport) {
	capture := report.Capture
	fmt.Fprintf(w, "Matrix capture: %s", capture.Store.State)
	if capture.Store.Reason != "" {
		fmt.Fprintf(w, " (%s)", capture.Store.Reason)
	}
	fmt.Fprintln(w, ".")
	fmt.Fprintf(w, "Inspection complete=%v; snapshot consistency=%s.\n", capture.Store.Complete, capture.Store.SnapshotConsistency)
	fmt.Fprintf(w, "Observed global envelopes: %d prepared, %d reviewed, %d delivered.\n",
		capture.Store.PreparedEnvelopes, capture.Store.ReviewedEnvelopes, capture.Store.DeliveredEnvelopes)
	writeMatrixCaptureLinkIntegrity(w, capture.Store.LinkIntegrity)
	fmt.Fprintf(w, "Evidence entries: %d invalid, %d unsafe, %d pending, %d other; %d quarantined.\n",
		capture.Store.InvalidEntries, capture.Store.UnsafeEntries, capture.Store.PendingEntries, capture.Store.OtherEntries, capture.Store.QuarantineEntries)
	fmt.Fprintf(w, "Capacity: %d/%d charged entries; %d/%d quarantine entries.\n",
		capture.Store.ChargedEntries, capture.Store.MaxStoreRecords, capture.Store.QuarantineEntries, capture.Store.MaxQuarantineRecords)
	fmt.Fprintf(w, "Observed regular bytes: %d; per-record cap: %d bytes; decoded: %d/%d inspection-budget bytes. No aggregate-byte quota.\n",
		capture.Store.ObservedRegularBytes, capture.Store.MaxRecordBytes, capture.Store.DecodedBytes, capture.Store.DecodeBudgetBytes)
	fmt.Fprintf(w, "Recorder participation: %s (%s; %s).\n",
		capture.Participation.State, capture.Participation.Scope, capture.Participation.Reason)
	fmt.Fprintln(w, "Store state describes inspection access; available does not mean healthy evidence.")
	fmt.Fprintln(w, "Counts cover the global capture store; a project pattern checks only its current configuration gate.")
	fmt.Fprintln(w, "Observation metadata only. No exposure, usefulness, or training readiness assessment.")
	fmt.Fprintln(w, "Consistency describes retained record links, not authenticated delivery or training readiness.")
}

// The inspector owns relationship evaluation. A missing/invalid projection
// never becomes zero consistent links in the human presentation.
func writeMatrixCaptureLinkIntegrity(w io.Writer, links matrixlearning.InspectionLinks) {
	if links.State != "evaluated" || links.Reviewed == nil || links.Delivered == nil {
		reason := links.Reason
		if links.State == "evaluated" {
			reason = "link_counts_unavailable"
		}
		if reason == "" {
			reason = "link_evidence_unavailable"
		}
		fmt.Fprintf(w, "Link integrity: not_evaluated (%s).\n", reason)
		return
	}
	fmt.Fprintf(w, "Link integrity: evaluated; reviewed %d consistent, %d preparation unavailable, %d conflicting; delivered %d consistent, %d preparation unavailable, %d review unavailable, %d conflicting.\n",
		links.Reviewed.Consistent, links.Reviewed.PreparedUnavailable, links.Reviewed.Conflicting,
		links.Delivered.Consistent, links.Delivered.PreparedUnavailable, links.Delivered.ReviewUnavailable, links.Delivered.Conflicting)
}

func buildMatrixCaptureStatus(args []string) (matrixCaptureStatusReport, error) {
	if len(args) > 1 || len(args) == 1 && strings.TrimSpace(args[0]) == "" {
		return matrixCaptureStatusReport{}, errors.New("expected zero or one project pattern")
	}
	participation := matrixCaptureParticipation{
		Scope: "none", State: "not_evaluated", Reason: "no_project_requested",
		RequiresExplicitProjectOptIn: true,
	}
	if len(args) == 1 {
		var err error
		participation, err = inspectMatrixCaptureParticipation(args[0])
		if err != nil {
			return matrixCaptureStatusReport{}, err
		}
	}
	return matrixCaptureStatusReport{SchemaVersion: 1, Capture: matrixCaptureStatus{
		CountScope: "capture_store_global", ObservationOnly: true, Participation: participation,
		Store: (matrixlearning.Store{Root: support.InspectionPath("matrix_learning_v1")}).Inspect(context.Background()),
	}}, nil
}

// This explicit inspection reads current configuration only. It does not
// admit an observation, bypass the request retention floor, or establish the
// eligibility of other projects involved in a future transition. Opaque store
// records cannot be attributed to this project pattern.
func inspectMatrixCaptureParticipation(pattern string) (matrixCaptureParticipation, error) {
	result := matrixCaptureParticipation{Scope: "single_project", State: "unavailable",
		Reason: "registry_unavailable", RequiresExplicitProjectOptIn: true}
	root := support.InspectionPath("projects")
	if root == "" {
		return result, nil
	}
	configs, err := matrixCaptureInspectionInventory(root)
	if err != nil {
		result.Reason = "invalid_inventory"
		return result, nil
	}
	names := make([]string, len(configs))
	for i, cfg := range configs {
		names[i] = cfg.Name
	}
	index, err := match.Match(pattern, names)
	if err != nil {
		var ambiguous *match.AmbiguousError
		if errors.As(err, &ambiguous) {
			return result, errors.New("project pattern is ambiguous")
		}
		return result, errors.New("project pattern did not match a registration")
	}
	_, included, err := matrixLearningParticipation(configs, []string{configs[index].Name})
	if err != nil {
		var refusal *matrixLearningParticipationError
		if errors.As(err, &refusal) {
			result.Reason = refusal.Cause
			if refusal.Cause == "recorder_not_explicitly_enabled" || refusal.Cause == "project_excluded" {
				result.State = "not_admitted"
			}
		} else {
			result.Reason = "participation_unavailable"
		}
		return result, nil
	}
	if !included[configs[index].Name] {
		result.Reason = "participation_unavailable"
		return result, nil
	}
	result.State, result.Reason = "admitted", "current_project_configuration_admitted"
	return result, nil
}

const (
	matrixCaptureMaxRegistryFileBytes = 1 << 20
	matrixCaptureMaxRegistryBytes     = 8 << 20
)

// Only the explicitly requested inspection reads registrations. Keep this
// inventory separate from registry.Load/Dir (which may migrate state) and the
// unbounded general registry decoder. No authoritative repository manifests
// are read here. Final-file NOFOLLOW and directory identity checks do not
// certify arbitrary ancestors or hostile concurrent namespace changes.
func matrixCaptureInspectionInventory(dir string) (configs []registry.ProjectConfig, resultErr error) {
	refuse := func() ([]registry.ProjectConfig, error) {
		return nil, errors.New("capture inventory unavailable")
	}
	if runtime.GOOS != "darwin" && runtime.GOOS != "linux" {
		return refuse()
	}
	before, err := os.Lstat(dir)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil || !before.IsDir() || before.Mode()&os.ModeSymlink != 0 {
		return refuse()
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return refuse()
	}
	defer func() {
		if root.Close() != nil {
			configs, resultErr = refuse()
		}
	}()
	after, err := root.Stat(".")
	if err != nil || !os.SameFile(before, after) {
		return refuse()
	}
	file, err := root.Open(".")
	if err != nil {
		return refuse()
	}
	defer func() {
		if file.Close() != nil {
			configs, resultErr = refuse()
		}
	}()
	entries, err := file.ReadDir(matrixLearningMaxProjects + 1)
	if err != nil && err != io.EOF || len(entries) > matrixLearningMaxProjects {
		return refuse()
	}
	sort.Slice(entries, func(i, j int) bool { return entries[i].Name() < entries[j].Name() })
	remaining := matrixCaptureMaxRegistryBytes
	seen := map[string]bool{}
	configs = []registry.ProjectConfig{}
	for _, entry := range entries {
		if entry.IsDir() || filepath.Ext(entry.Name()) != ".toml" {
			continue
		}
		limit := min(matrixCaptureMaxRegistryFileBytes, remaining)
		if limit <= 0 {
			return refuse()
		}
		raw, err := readClisCapabilityFile(filepath.Join(dir, entry.Name()), limit)
		if err != nil {
			return refuse()
		}
		remaining -= len(raw)
		var parsed struct {
			Name       string   `toml:"name"`
			WorkingDir string   `toml:"working_dir"`
			Tags       []string `toml:"tags"`
		}
		if _, err := toml.Decode(string(raw), &parsed); err != nil || !matrixLearningIdentity(parsed.Name) || seen[strings.ToLower(parsed.Name)] || len(parsed.Tags) > 128 {
			return refuse()
		}
		workingDir := support.ExpandHome(parsed.WorkingDir)
		if !filepath.IsAbs(workingDir) {
			return refuse()
		}
		for _, tag := range parsed.Tags {
			if !matrixLearningIdentity(tag) {
				return refuse()
			}
		}
		seen[strings.ToLower(parsed.Name)] = true
		configs = append(configs, registry.ProjectConfig{Name: parsed.Name, WorkingDir: filepath.Clean(workingDir), Tags: parsed.Tags})
	}
	current, err := os.Lstat(dir)
	if err != nil || !os.SameFile(before, current) {
		return refuse()
	}
	sort.Slice(configs, func(i, j int) bool { return configs[i].Name < configs[j].Name })
	return configs, nil
}
