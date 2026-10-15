package experiment

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/BurntSushi/toml"
)

// ManifestRef names one registered project's experiment manifest. Project is
// provenance, not presentation: it namespaces experimental units so equal IDs
// in two repositories cannot be mistaken for repeated observations.
type ManifestRef struct {
	Project string `json:"project"`
	Path    string `json:"path"`
}

type FleetConflict struct {
	Name     string   `json:"name"`
	Projects []string `json:"projects"`
	Reason   string   `json:"reason"`
}

type FleetManifestError struct {
	Project string `json:"project"`
	Path    string `json:"path"`
	Error   string `json:"error"`
}

type FleetRepositoryAlias struct {
	Project   string `json:"project"`
	Canonical string `json:"canonical_project"`
}

type FleetSuite struct {
	Name            string                   `json:"name"`
	Metric          string                   `json:"metric"`
	Arms            []string                 `json:"arms"`
	Paired          bool                     `json:"paired,omitempty"`
	UnitKind        string                   `json:"unit_kind"`
	Projects        []string                 `json:"projects"`
	Report          *Report                  `json:"report,omitempty"`
	ReportError     string                   `json:"report_error,omitempty"`
	Reproducibility []ProjectReproducibility `json:"reproducibility"`
	Cells           []FleetCell              `json:"cells"`
	EvidenceError   string                   `json:"evidence_error,omitempty"`
	Sources         []Source                 `json:"source_hashes"`
}

type FleetCell struct {
	Project string `json:"project"`
	Cell
}

type ProjectReproducibility struct {
	Project string                `json:"project"`
	Report  ReproducibilityReport `json:"report"`
}

type FleetIndex struct {
	SchemaVersion     int                    `json:"schema_version"`
	GeneratedAt       time.Time              `json:"generated_at"`
	Suites            []FleetSuite           `json:"suites"`
	Conflicts         []FleetConflict        `json:"conflicts"`
	ManifestErrors    []FleetManifestError   `json:"manifest_errors"`
	RepositoryAliases []FleetRepositoryAlias `json:"repository_aliases"`
}

type declaredAt struct {
	ref ManifestRef
	dec Declaration
}

// CollectFleet reads experiment declarations across registered repositories
// and pools only declarations whose experimental contract matches. A conflict
// is data, not a partial report: the entire same-name group is refused so an
// incompatible project can never disappear into an apparently larger sample.
func CollectFleet(refs []ManifestRef) (FleetIndex, error) {
	index := FleetIndex{SchemaVersion: IndexSchemaVersion, GeneratedAt: time.Now().UTC(),
		Suites: []FleetSuite{}, Conflicts: []FleetConflict{}, ManifestErrors: []FleetManifestError{}, RepositoryAliases: []FleetRepositoryAlias{}}
	groups := map[string][]declaredAt{}
	seenProjects := map[string]bool{}
	seenRepositories := map[string]string{}
	refs = append([]ManifestRef{}, refs...)
	sort.Slice(refs, func(i, j int) bool {
		iLinked := isLinkedWorktree(filepath.Dir(refs[i].Path))
		jLinked := isLinkedWorktree(filepath.Dir(refs[j].Path))
		if iLinked != jLinked {
			return !iLinked
		}
		return refs[i].Project < refs[j].Project
	})
	for _, ref := range refs {
		if ref.Project == "" || seenProjects[ref.Project] {
			return FleetIndex{}, fmt.Errorf("empty or duplicate project name %q", ref.Project)
		}
		seenProjects[ref.Project] = true
		repository, err := repositoryIdentity(filepath.Dir(ref.Path))
		if err != nil {
			index.ManifestErrors = append(index.ManifestErrors, FleetManifestError{Project: ref.Project, Path: ref.Path, Error: "resolve repository identity: " + err.Error()})
			continue
		}
		if canonical, exists := seenRepositories[repository]; exists {
			index.RepositoryAliases = append(index.RepositoryAliases, FleetRepositoryAlias{Project: ref.Project, Canonical: canonical})
			continue
		}
		seenRepositories[repository] = ref.Project
		var config struct {
			Experiments []Declaration `toml:"experiment"`
		}
		if _, err := toml.DecodeFile(ref.Path, &config); err != nil {
			index.ManifestErrors = append(index.ManifestErrors, FleetManifestError{Project: ref.Project, Path: ref.Path, Error: err.Error()})
			continue
		}
		seen := map[string]bool{}
		for _, dec := range config.Experiments {
			if dec.Name == "" || seen[dec.Name] {
				return FleetIndex{}, fmt.Errorf("%s: empty or duplicate experiment name %q", ref.Project, dec.Name)
			}
			seen[dec.Name] = true
			if dec.LifecycleOnly {
				continue
			}
			groups[dec.Name] = append(groups[dec.Name], declaredAt{ref: ref, dec: dec})
		}
	}
	sort.Slice(index.ManifestErrors, func(i, j int) bool { return index.ManifestErrors[i].Project < index.ManifestErrors[j].Project })

	names := make([]string, 0, len(groups))
	for name := range groups {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		group := groups[name]
		sort.Slice(group, func(i, j int) bool { return group[i].ref.Project < group[j].ref.Project })
		projects := groupProjects(group)
		if reason := incompatibleReason(group); reason != "" {
			index.Conflicts = append(index.Conflicts, FleetConflict{Name: name, Projects: projects, Reason: reason})
			continue
		}
		base := group[0].dec
		suite := FleetSuite{Name: name, Metric: base.Metric, Arms: append([]string{}, base.Arms...),
			Paired: base.Paired, UnitKind: effectiveUnitKind(base), Projects: projects, Reproducibility: []ProjectReproducibility{}, Cells: []FleetCell{}, Sources: []Source{}}
		for _, item := range group {
			suite.Reproducibility = append(suite.Reproducibility, ProjectReproducibility{
				Project: item.ref.Project,
				Report:  CheckReproducibility(filepath.Dir(item.ref.Path), item.dec),
			})
			cells, _, _, cellErr := indexCells(filepath.Dir(item.ref.Path), item.dec, nil)
			if cellErr != nil && suite.EvidenceError == "" {
				suite.EvidenceError = item.ref.Project + ": " + cellErr.Error()
			}
			for _, cell := range cells {
				suite.Cells = append(suite.Cells, FleetCell{Project: item.ref.Project, Cell: cell})
			}
			sources, sourceErr := HashResultSources(filepath.Dir(item.ref.Path), item.ref.Project, item.dec)
			if sourceErr != nil && suite.EvidenceError == "" {
				suite.EvidenceError = item.ref.Project + ": " + sourceErr.Error()
			}
			suite.Sources = append(suite.Sources, sources...)
		}
		if err := validateFleetContract(base); err != nil {
			suite.ReportError = err.Error()
			index.Suites = append(index.Suites, suite)
			continue
		}
		if !groupHasResults(group) {
			index.Suites = append(index.Suites, suite)
			continue
		}
		report, err := collectFleetReport(group)
		if err != nil {
			suite.ReportError = err.Error()
		} else {
			suite.Report = &report
		}
		index.Suites = append(index.Suites, suite)
	}
	return index, nil
}

func isLinkedWorktree(root string) bool {
	info, err := os.Stat(filepath.Join(root, ".git"))
	return err == nil && !info.IsDir()
}

// repositoryIdentity resolves Git's common directory without invoking Git.
// Linked worktrees have distinct working directories and gitdirs but share a
// common directory; counting them as repositories would duplicate the same
// committed evidence. Non-Git projects use their canonical directory.
func repositoryIdentity(root string) (string, error) {
	root, err := filepath.EvalSymlinks(root)
	if err != nil {
		return "", err
	}
	dotGit := filepath.Join(root, ".git")
	info, err := os.Stat(dotGit)
	if err != nil {
		if os.IsNotExist(err) {
			return root, nil
		}
		return "", err
	}
	if info.IsDir() {
		return filepath.EvalSymlinks(dotGit)
	}
	raw, err := os.ReadFile(dotGit)
	if err != nil {
		return "", err
	}
	line := strings.TrimSpace(string(raw))
	if !strings.HasPrefix(line, "gitdir:") {
		return root, nil
	}
	gitDir := strings.TrimSpace(strings.TrimPrefix(line, "gitdir:"))
	if !filepath.IsAbs(gitDir) {
		gitDir = filepath.Join(root, gitDir)
	}
	gitDir = filepath.Clean(gitDir)
	commonRaw, err := os.ReadFile(filepath.Join(gitDir, "commondir"))
	if err != nil {
		if os.IsNotExist(err) {
			return filepath.EvalSymlinks(gitDir)
		}
		return "", err
	}
	common := strings.TrimSpace(string(commonRaw))
	if !filepath.IsAbs(common) {
		common = filepath.Join(gitDir, common)
	}
	return filepath.EvalSymlinks(filepath.Clean(common))
}

func validateFleetContract(d Declaration) error {
	if d.Metric == "" || len(d.Arms) < 2 {
		return fmt.Errorf("experiment %q: metric and at least two arms are required", d.Name)
	}
	if d.Paired && len(d.Arms) != 2 {
		return fmt.Errorf("experiment %q: paired inference requires exactly two declared arms", d.Name)
	}
	seen := map[string]bool{}
	for _, arm := range d.Arms {
		if arm == "" || seen[arm] {
			return fmt.Errorf("experiment %q: empty or duplicate arm", d.Name)
		}
		seen[arm] = true
	}
	return nil
}

func groupHasResults(group []declaredAt) bool {
	for _, item := range group {
		if len(item.dec.Results) > 0 {
			return true
		}
	}
	return false
}

func effectiveUnitKind(d Declaration) string {
	if strings.TrimSpace(d.UnitKind) == "" {
		return "task"
	}
	return d.UnitKind
}

func groupProjects(group []declaredAt) []string {
	projects := make([]string, 0, len(group))
	for _, item := range group {
		projects = append(projects, item.ref.Project)
	}
	return projects
}

func incompatibleReason(group []declaredAt) string {
	base := group[0].dec
	for _, item := range group[1:] {
		d := item.dec
		switch {
		case d.Metric != base.Metric:
			return fmt.Sprintf("metric mismatch: %q vs %q", base.Metric, d.Metric)
		case !slices.Equal(d.Arms, base.Arms):
			return fmt.Sprintf("arm mismatch: %v vs %v", base.Arms, d.Arms)
		case d.Paired != base.Paired:
			return "paired and unpaired declarations cannot be pooled"
		case effectiveUnitKind(d) != effectiveUnitKind(base):
			return fmt.Sprintf("experimental unit mismatch: %q vs %q", effectiveUnitKind(base), effectiveUnitKind(d))
		case d.Hypothesis != base.Hypothesis:
			return "hypothesis mismatch"
		case d.Threshold != base.Threshold:
			return "decision-threshold mismatch"
		case d.StoppingRule != base.StoppingRule:
			return "stopping-rule mismatch"
		}
	}
	return ""
}

func collectFleetReport(group []declaredAt) (Report, error) {
	tmp, err := os.MkdirTemp("", "commandem-experiment-fleet-")
	if err != nil {
		return Report{}, err
	}
	defer os.RemoveAll(tmp)
	combined, err := os.OpenFile(filepath.Join(tmp, "results.jsonl"), os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return Report{}, err
	}
	encoder := json.NewEncoder(combined)
	var sources []Source
	for _, item := range group {
		if len(item.dec.Results) == 0 {
			continue
		}
		root := filepath.Dir(item.ref.Path)
		single, ingestErr := Ingest(root, item.dec)
		if ingestErr != nil {
			combined.Close()
			return Report{}, fmt.Errorf("%s: %w", item.ref.Project, ingestErr)
		}
		for _, source := range single.Sources {
			source.Project = item.ref.Project
			sources = append(sources, source)
		}
		for _, relative := range item.dec.Results {
			path, pathErr := experimentPath(root, relative)
			if pathErr != nil {
				combined.Close()
				return Report{}, fmt.Errorf("%s: %w", item.ref.Project, pathErr)
			}
			file, openErr := os.Open(path)
			if openErr != nil {
				combined.Close()
				return Report{}, openErr
			}
			scanner := bufio.NewScanner(file)
			scanner.Buffer(make([]byte, 4096), 1024*1024)
			for scanner.Scan() {
				var row Row
				if json.Unmarshal(scanner.Bytes(), &row) != nil {
					file.Close()
					combined.Close()
					return Report{}, fmt.Errorf("%s: invalid row after project validation", item.ref.Project)
				}
				prefix := item.ref.Project + "/"
				row.RunID = prefix + row.RunID
				row.Unit = prefix + row.Unit
				if row.PairID != "" {
					row.PairID = prefix + row.PairID
				}
				if err := encoder.Encode(row); err != nil {
					file.Close()
					combined.Close()
					return Report{}, err
				}
			}
			scanErr := scanner.Err()
			file.Close()
			if scanErr != nil {
				combined.Close()
				return Report{}, scanErr
			}
		}
	}
	if err := combined.Close(); err != nil {
		return Report{}, err
	}
	aggregate := group[0].dec
	aggregate.Results = []string{"results.jsonl"}
	report, err := Ingest(tmp, aggregate)
	if err != nil {
		return Report{}, err
	}
	report.Sources = sources
	report.Projects = groupProjects(group)
	return report, nil
}
