package main

import (
	"encoding/json"
	"os"
	"sort"
	"strings"

	"github.com/CommandemAI/commandem/internal/contract"
	"github.com/CommandemAI/commandem/internal/store"
	"github.com/CommandemAI/commandem/internal/support"
)

const cliInstalledVersionsFile = "cli-installed-versions.json"

// recordCLIInstalledVersions keeps the versions the daily `clis --notify` job saw,
// so doctor can judge them without launching any CLI.
func recordCLIInstalledVersions(reports []cliReport) {
	seen := map[string]string{}
	for _, r := range reports {
		if r.InstalledStatus == "known" && r.Installed != "" {
			seen[r.Name] = r.Installed
		}
	}
	if data, err := json.Marshal(seen); err == nil {
		_ = store.WriteAtomic(support.Path(cliInstalledVersionsFile), data, 0o600)
	}
}

// cliCompatDependency is a hint, never an error: a CLI version `clis` last saw
// that this Commandem build does not declare (Mission m-da697044). It reads a
// cached file and launches no CLI, so doctor keeps its one read-only report.
// Omitted when nothing was recorded or every version is supported.
func cliCompatDependency() (depCheck, bool) {
	data, err := os.ReadFile(support.InspectionPath(cliInstalledVersionsFile))
	if err != nil {
		return depCheck{}, false
	}
	var seen map[string]string
	if json.Unmarshal(data, &seen) != nil {
		return depCheck{}, false
	}
	m, err := cliCompatLoader()
	if err != nil {
		m = contract.CLICompat{}
	}
	var flagged []string
	for name, version := range seen {
		if state, _ := m.Classify(name, version); state != contract.CLISupported {
			flagged = append(flagged, name+" "+version+" ("+state+")")
		}
	}
	if len(flagged) == 0 {
		return depCheck{}, false
	}
	sort.Strings(flagged)
	return dep("cli-versions", depWarn, false,
		"unverified with this Commandem build (as of the last daily `commandem clis --notify` check): "+strings.Join(flagged, ", "),
		"run `commandem clis`; a Commandem update declares newer versions"), true
}
