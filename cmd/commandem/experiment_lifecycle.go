package main

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/BurntSushi/toml"
	"github.com/CommandemAI/commandem/internal/experiment"
	"github.com/CommandemAI/commandem/internal/registry"
)

// Keep the native flat Index intact. Lifecycle metadata is additive and never
// substituted for statistical suites or their required cell/metric fields.
type experimentListEnvelope struct {
	experiment.Index
	Experiments             []experiment.LifecycleRow         `json:"experiments"`
	ExperimentSummary       experiment.LifecycleSummary       `json:"experiment_summary"`
	ExperimentSourceErrors  []experiment.FleetManifestError   `json:"experiment_source_errors"`
	ExperimentAliases       []experiment.FleetRepositoryAlias `json:"experiment_repository_aliases"`
	LegacySourceUnavailable string                            `json:"legacy_source_unavailable,omitempty"`
}

// All lifecycle callers share manifest metadata collection. This never invokes
// scientific ingestion, provider availability or result-file readers.
func loadExperimentLifecycleLedger(extraManifest string) experiment.Ledger {
	refs := []experiment.ManifestRef{}
	sourceErrors := []experiment.FleetManifestError{}
	projects, err := registry.Load()
	if err != nil {
		sourceErrors = append(sourceErrors, experiment.FleetManifestError{Error: "project registry unavailable"})
	}
	for _, project := range projects {
		manifest := filepath.Join(project.WorkingDir, registry.ManifestName)
		info, err := os.Stat(manifest)
		if os.IsNotExist(err) {
			continue // Projects without a manifest have no authored declaration.
		}
		if err != nil || !info.Mode().IsRegular() {
			sourceErrors = append(sourceErrors, experiment.FleetManifestError{Project: project.Name, Path: manifest, Error: "experiment manifest unavailable or not regular"})
			continue
		}
		refs = append(refs, experiment.ManifestRef{Project: project.Name, Path: manifest})
	}
	if extraManifest != "" {
		absolute, err := filepath.Abs(extraManifest)
		if err != nil {
			sourceErrors = append(sourceErrors, experiment.FleetManifestError{Error: "cannot resolve local experiment manifest"})
		} else {
			name, nameErr := lifecycleManifestProjectName(absolute)
			if nameErr != nil {
				sourceErrors = append(sourceErrors, experiment.FleetManifestError{Path: absolute, Error: nameErr.Error()})
			} else {
				already, collision := false, false
				for _, ref := range refs {
					if sameLifecycleManifest(ref.Path, absolute) {
						already = true
						break
					}
					if ref.Project == name {
						collision = true
					}
				}
				if !already && collision {
					sourceErrors = append(sourceErrors, experiment.FleetManifestError{Project: name, Path: absolute, Error: "local project name is already registered elsewhere; ledger uses its registered source; preview local metadata with --show --manifest"})
				} else if !already {
					refs = append(refs, experiment.ManifestRef{Project: name, Path: absolute})
				}
			}
		}
	}
	ledger := experiment.CollectLifecycle(refs)
	ledger.SourceErrors = append(ledger.SourceErrors, sourceErrors...)
	sort.SliceStable(ledger.SourceErrors, func(i, j int) bool {
		a, b := ledger.SourceErrors[i], ledger.SourceErrors[j]
		if a.Project != b.Project {
			return a.Project < b.Project
		}
		return a.Path < b.Path
	})
	return ledger
}

func sameLifecycleManifest(left, right string) bool {
	a, ae := filepath.EvalSymlinks(left)
	b, be := filepath.EvalSymlinks(right)
	return ae == nil && be == nil && a == b
}

func lifecycleManifestProjectName(manifest string) (string, error) {
	info, err := os.Stat(manifest)
	if err != nil || !info.Mode().IsRegular() || info.Size() > experiment.MaxLifecycleManifestBytes {
		return "", fmt.Errorf("local experiment manifest unavailable, nonregular or oversized")
	}
	// Registry identity is authoritative for an already registered exact source.
	// A manifest header can lag a rename; listed refs must round-trip via --show.
	if projects, err := registry.Load(); err == nil {
		var names []string
		for _, project := range projects {
			if sameLifecycleManifest(registry.ManifestPath(project.WorkingDir), manifest) {
				names = append(names, project.Name)
			}
		}
		if len(names) > 0 {
			sort.Strings(names)
			return names[0], nil
		}
	}
	f, err := os.Open(manifest)
	if err != nil {
		return "", fmt.Errorf("local experiment manifest unavailable")
	}
	defer f.Close()
	opened, err := f.Stat()
	if err != nil || !opened.Mode().IsRegular() || opened.Size() > experiment.MaxLifecycleManifestBytes {
		return "", fmt.Errorf("local experiment manifest unavailable, nonregular or oversized")
	}
	data, err := io.ReadAll(io.LimitReader(f, experiment.MaxLifecycleManifestBytes+1))
	if err != nil || int64(len(data)) > experiment.MaxLifecycleManifestBytes {
		return "", fmt.Errorf("local experiment manifest unreadable or oversized")
	}
	var header struct {
		Name string `toml:"name"`
	}
	if _, err := toml.Decode(string(data), &header); err != nil {
		return "", fmt.Errorf("invalid local experiment manifest")
	}
	if strings.TrimSpace(header.Name) != "" {
		return header.Name, nil
	}
	return filepath.Base(filepath.Dir(manifest)), nil
}

// An explicit --manifest selects this exact metadata source, just as explicit
// show does. Global repository alias/collision policy must not replace it.
func loadExplicitExperimentLifecycleLedger(manifest string) (experiment.Ledger, error) {
	project, err := lifecycleManifestProjectName(manifest)
	if err != nil {
		return experiment.Ledger{}, err
	}
	rows, err := experiment.ReadLifecycle(manifest, project)
	if err != nil {
		return experiment.Ledger{}, err
	}
	return experiment.Ledger{
		Experiments:       rows,
		SourceErrors:      []experiment.FleetManifestError{},
		RepositoryAliases: []experiment.FleetRepositoryAlias{},
		Summary:           experiment.SummarizeLifecycle(rows),
	}, nil
}

func experimentLifecycleShow(manifest string, explicit bool, selector string, asJSON bool) int {
	var ledger experiment.Ledger
	if explicit {
		name, err := lifecycleManifestProjectName(manifest)
		if err != nil {
			fmt.Fprintln(os.Stderr, "commandem:", err)
			return 1
		}
		rows, err := experiment.ReadLifecycle(manifest, name)
		if err != nil {
			fmt.Fprintln(os.Stderr, "commandem:", err)
			return 1
		}
		ledger.Experiments = rows
	} else {
		extra := ""
		if info, err := os.Stat(manifest); err == nil && info.Mode().IsRegular() {
			extra = manifest
		}
		ledger = loadExperimentLifecycleLedger(extra)
	}
	matches := []experiment.LifecycleRow{}
	for _, row := range ledger.Experiments {
		if row.Ref == selector {
			matches = append(matches, row)
		}
	}
	// Exact qualified refs take precedence over another project's literal name.
	if len(matches) == 0 {
		for _, row := range ledger.Experiments {
			if row.Name == selector {
				matches = append(matches, row)
			}
		}
	}
	if len(matches) != 1 {
		if len(matches) > 1 {
			fmt.Fprintln(os.Stderr, "commandem: ambiguous experiment name; use exact Project::name")
		} else {
			fmt.Fprintln(os.Stderr, "commandem: experiment not found in available declaration metadata")
		}
		return 1
	}
	if asJSON {
		return emitJSON(struct {
			SchemaVersion int                             `json:"schema_version"`
			Experiment    experiment.LifecycleRow         `json:"experiment"`
			SourceErrors  []experiment.FleetManifestError `json:"source_errors,omitempty"`
		}{1, matches[0], ledger.SourceErrors})
	}
	printLifecycleRows(matches)
	row := matches[0]
	fmt.Printf("Headline: %s\nPreregistration: %s\nResults: %s\nModels (declared): %s\n",
		lifecycleText(row.Headline), lifecycleText(row.PreregPath), lifecycleText(strings.Join(row.ResultsPaths, ", ")),
		lifecycleText(strings.Join(row.Models, ", ")))
	for _, finding := range row.Findings {
		fmt.Printf("Finding %s: %s\n", finding.Code, finding.Message)
	}
	return 0
}

func printLifecycleRows(rows []experiment.LifecycleRow) {
	fmt.Println("Experiment lifecycle (recorded metadata; findings do not launch or block runs)")
	if len(rows) == 0 {
		fmt.Println("No experiment declarations in the available sources.")
	}
	for _, row := range rows {
		spend := lifecycleMoneyText(row.SpendUSD)
		if row.SpendUSD != nil {
			spend += " " + lifecycleText(row.SpendSource)
		}
		fmt.Printf("%s  %s  spend %s / cap %s  next: %s\n", row.Ref,
			lifecycleText(row.Status), spend, lifecycleMoneyText(row.CapUSD), row.NextStep)
	}
}

func lifecycleText(value string) string {
	if strings.TrimSpace(value) == "" {
		return "unknown"
	}
	return value
}

func lifecycleMoneyText(value *float64) string {
	if value == nil {
		return "unknown"
	}
	return fmt.Sprintf("$%.2f", *value)
}

func emptyLegacyExperimentIndex() experiment.Index {
	return experiment.Index{SchemaVersion: experiment.IndexSchemaVersion, GeneratedAt: time.Now().UTC(), Suites: []experiment.Suite{}}
}
