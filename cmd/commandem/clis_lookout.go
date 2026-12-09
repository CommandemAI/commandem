package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/CommandemAI/commandem/internal/clitracking"
	"github.com/CommandemAI/commandem/internal/rules"
	"github.com/CommandemAI/commandem/internal/store"
	"github.com/CommandemAI/commandem/internal/support"
)

const cliLagFile = "cli_release_lag.json"

func readCLIReleaseLag(path string) (map[string]clitracking.ReleaseLag, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return make(map[string]clitracking.ReleaseLag), nil
	}
	if err != nil {
		return nil, err
	}
	var lag map[string]clitracking.ReleaseLag
	if err := json.Unmarshal(data, &lag); err != nil || lag == nil {
		return nil, errors.New("invalid CLI release lag observations")
	}
	return lag, nil
}

func recordCLIReleaseLag(reports []cliReport, covered map[string]bool) error {
	path := support.Path(cliLagFile)
	release, err := store.Lock(path)
	if err != nil {
		return err
	}
	defer release()
	lag, err := readCLIReleaseLag(path)
	if err != nil {
		return err
	}
	now := time.Now().UTC()
	for _, report := range reports {
		name := report.Name
		if covered[name] || report.InstalledStatus != "known" || report.LatestStatus != "known" || !report.Behind {
			delete(lag, name)
			continue
		}
		lag[name] = lag[name].Observe(now, report.Installed, report.Latest, report.LatestChannel)
	}
	data, err := json.Marshal(lag)
	if err != nil {
		return err
	}
	return store.WriteAtomic(path, data, 0o600)
}

func admiralCLIReleaseLag(now time.Time, prefs support.Preferences) ([]rules.AdmCLIBehind, error) {
	lag, err := readCLIReleaseLag(support.InspectionPath(cliLagFile))
	if err != nil {
		return nil, err
	}
	return qualifyingCLIReleaseLag(now, prefs, lag), nil
}

func qualifyingCLIReleaseLag(now time.Time, prefs support.Preferences, lag map[string]clitracking.ReleaseLag) []rules.AdmCLIBehind {
	pins := strings.FieldsFunc(prefs.LookoutCLIPins, func(r rune) bool { return r == ',' || r == ' ' })
	var result []rules.AdmCLIBehind
	for _, target := range clitracking.Registry() {
		id := target.ID

		entry := lag[id]
		order, err := clitracking.CompareVersions(entry.Latest, entry.Installed)
		if slices.Contains(pins, id) || target.LatestSource.Channel == "" || entry.Channel != target.LatestSource.Channel ||
			err != nil || order <= 0 || entry.Observed.Before(now.Add(-48*time.Hour)) ||
			entry.Observed.After(now) || entry.Since.After(entry.Observed) ||
			!entry.Behind(now, prefs.LookoutCLIReleaseThreshold) {
			continue
		}
		result = append(result, rules.AdmCLIBehind{
			Name: id, Since: entry.Since,
			Evidence: fmt.Sprintf("installed %s, latest %s, channel %s; %d newer releases observed",
				entry.Installed, entry.Latest, entry.Channel, entry.Releases),
		})
	}
	return result
}
