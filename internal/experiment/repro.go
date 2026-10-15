package experiment

import (
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/BurntSushi/toml"
	privacydata "github.com/CommandemAI/commandem/internal/privacy"
)

const (
	ReproPass = "pass"
	ReproFail = "fail"
	ReproSkip = "skip"
)

type ReproducibilityCheck struct {
	Name     string   `json:"name"`
	Status   string   `json:"status"`
	Evidence []string `json:"evidence"`
}

type ReproducibilityReport struct {
	Experiment string                 `json:"experiment"`
	Ready      bool                   `json:"ready"`
	Checks     []ReproducibilityCheck `json:"checks"`
}

// CheckManifestReproducibility audits every declared experiment without
// executing its regeneration command. It names the local evidence behind each
// result so health output is actionable and a passing report is reconstructable.
func CheckManifestReproducibility(manifest string) ([]ReproducibilityReport, error) {
	var config struct {
		Experiments []Declaration `toml:"experiment"`
	}
	if _, err := toml.DecodeFile(manifest, &config); err != nil {
		return nil, err
	}
	seen := map[string]bool{}
	reports := make([]ReproducibilityReport, 0, len(config.Experiments))
	for _, declaration := range config.Experiments {
		if declaration.Name == "" || seen[declaration.Name] {
			return nil, fmt.Errorf("empty or duplicate experiment name %q", declaration.Name)
		}
		seen[declaration.Name] = true
		if declaration.LifecycleOnly {
			continue
		}
		reports = append(reports, CheckReproducibility(filepath.Dir(manifest), declaration))
	}
	sort.Slice(reports, func(i, j int) bool { return reports[i].Experiment < reports[j].Experiment })
	return reports, nil
}

func CheckReproducibility(root string, declaration Declaration) ReproducibilityReport {
	report := ReproducibilityReport{Experiment: declaration.Name, Ready: true, Checks: []ReproducibilityCheck{}}
	add := func(check ReproducibilityCheck) {
		if check.Status == ReproFail {
			report.Ready = false
		}
		report.Checks = append(report.Checks, check)
	}
	add(checkSeed(declaration))
	add(checkEnvironment(root, declaration))
	add(checkDatasheet(root, declaration))
	add(checkRegeneration(declaration))
	add(checkProtocol(root, declaration))
	add(checkArtifactHygiene(root, declaration))
	return report
}

func reproOptOut(declaration Declaration, key string) (string, bool) {
	reason := strings.TrimSpace(declaration.ReproducibilityOptOut[key])
	return reason, reason != ""
}

func optOutCheck(declaration Declaration, key string) (ReproducibilityCheck, bool) {
	reason, ok := reproOptOut(declaration, key)
	if !ok {
		return ReproducibilityCheck{}, false
	}
	return ReproducibilityCheck{Name: key, Status: ReproSkip, Evidence: []string{"declared not applicable: " + reason}}, true
}

func checkSeed(declaration Declaration) ReproducibilityCheck {
	if skipped, ok := optOutCheck(declaration, "seed"); ok {
		return skipped
	}
	if declaration.Seed == nil {
		return ReproducibilityCheck{Name: "seed", Status: ReproFail, Evidence: []string{"no seed recorded and no seed opt-out reason"}}
	}
	return ReproducibilityCheck{Name: "seed", Status: ReproPass, Evidence: []string{fmt.Sprintf("seed=%d", *declaration.Seed)}}
}

func checkEnvironment(root string, declaration Declaration) ReproducibilityCheck {
	if skipped, ok := optOutCheck(declaration, "environment"); ok {
		return skipped
	}
	if len(declaration.Environment) == 0 {
		return ReproducibilityCheck{Name: "environment", Status: ReproFail, Evidence: []string{"no pinned environment files declared"}}
	}
	evidence, err := hashDeclaredFiles(root, declaration.Environment)
	if err != nil {
		return ReproducibilityCheck{Name: "environment", Status: ReproFail, Evidence: []string{err.Error()}}
	}
	return ReproducibilityCheck{Name: "environment", Status: ReproPass, Evidence: evidence}
}

func checkDatasheet(root string, declaration Declaration) ReproducibilityCheck {
	if skipped, ok := optOutCheck(declaration, "dataset"); ok {
		return skipped
	}
	if strings.TrimSpace(declaration.Datasheet) == "" {
		return ReproducibilityCheck{Name: "dataset", Status: ReproFail, Evidence: []string{"no dataset datasheet declared"}}
	}
	evidence, err := hashDeclaredFiles(root, []string{declaration.Datasheet})
	if err != nil {
		return ReproducibilityCheck{Name: "dataset", Status: ReproFail, Evidence: []string{err.Error()}}
	}
	return ReproducibilityCheck{Name: "dataset", Status: ReproPass, Evidence: evidence}
}

func checkRegeneration(declaration Declaration) ReproducibilityCheck {
	if skipped, ok := optOutCheck(declaration, "regeneration"); ok {
		return skipped
	}
	command := strings.TrimSpace(declaration.Regenerate)
	if command == "" {
		message := "no one-command regeneration path declared"
		if len(declaration.Results) == 0 {
			message = "pending suite has no one-command regeneration path declared"
		}
		return ReproducibilityCheck{Name: "regeneration", Status: ReproFail, Evidence: []string{message}}
	}
	return ReproducibilityCheck{Name: "regeneration", Status: ReproPass, Evidence: []string{command}}
}

func checkProtocol(root string, declaration Declaration) ReproducibilityCheck {
	if skipped, ok := optOutCheck(declaration, "protocol"); ok {
		return skipped
	}
	actual, err := ComputeProtocolHash(root, declaration)
	if err != nil {
		return ReproducibilityCheck{Name: "protocol", Status: ReproFail, Evidence: []string{err.Error()}}
	}
	if actual == "" {
		return ReproducibilityCheck{Name: "protocol", Status: ReproFail, Evidence: []string{"no scripts or results available to bind the protocol"}}
	}
	if declaration.ProtocolHash == "" {
		return ReproducibilityCheck{Name: "protocol", Status: ReproFail, Evidence: []string{"protocol hash is not frozen; current " + actual}}
	}
	if declaration.ProtocolHash != actual {
		return ReproducibilityCheck{Name: "protocol", Status: ReproFail, Evidence: []string{"protocol drift: declared " + declaration.ProtocolHash + ", current " + actual}}
	}
	return ReproducibilityCheck{Name: "protocol", Status: ReproPass, Evidence: []string{actual}}
}

func checkArtifactHygiene(root string, declaration Declaration) ReproducibilityCheck {
	if skipped, ok := optOutCheck(declaration, "artifact_hygiene"); ok {
		return skipped
	}
	paths := append(append([]string{}, declaration.Results...), declaration.Artifacts...)
	if len(paths) == 0 {
		return ReproducibilityCheck{Name: "artifact_hygiene", Status: ReproPass, Evidence: []string{"no result artifacts yet"}}
	}
	scan, err := privacydata.ScanProject(root, privacydata.ProjectPolicy{}, privacydata.ScanOptions{Paths: paths, MaxFiles: 2000, MaxBytes: 32 << 20})
	if err != nil {
		return ReproducibilityCheck{Name: "artifact_hygiene", Status: ReproFail, Evidence: []string{err.Error()}}
	}
	if scan.Truncated {
		return ReproducibilityCheck{Name: "artifact_hygiene", Status: ReproFail, Evidence: []string{"scan exceeded 2,000 files or 32 MiB; result is incomplete"}}
	}
	if len(scan.Findings) > 0 {
		evidence := make([]string, 0, len(scan.Findings))
		for _, finding := range scan.Findings {
			evidence = append(evidence, fmt.Sprintf("%s:%d %s/%s", finding.Path, finding.Line, finding.Category, finding.Kind))
		}
		return ReproducibilityCheck{Name: "artifact_hygiene", Status: ReproFail, Evidence: evidence}
	}
	return ReproducibilityCheck{Name: "artifact_hygiene", Status: ReproPass, Evidence: []string{fmt.Sprintf("%d files, %d bytes; no credential or personal-data findings", scan.FilesScanned, scan.BytesScanned)}}
}

func hashDeclaredFiles(root string, paths []string) ([]string, error) {
	evidence := make([]string, 0, len(paths))
	seen := map[string]bool{}
	for _, relative := range paths {
		if seen[relative] {
			return nil, fmt.Errorf("duplicate declared path %q", relative)
		}
		seen[relative] = true
		path, err := experimentPath(root, relative)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", relative, err)
		}
		info, err := os.Stat(path)
		if err != nil || !info.Mode().IsRegular() {
			return nil, fmt.Errorf("%s: missing regular file", relative)
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", relative, err)
		}
		evidence = append(evidence, fmt.Sprintf("%s sha256:%x", relative, sha256.Sum256(data)))
	}
	return evidence, nil
}
