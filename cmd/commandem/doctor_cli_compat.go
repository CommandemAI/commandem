package main

import (
	"context"
	"errors"
	"strings"

	"github.com/CommandemAI/commandem/internal/clitracking"
)

// cliCompatDependency is a hint, never an error: an installed agent CLI whose
// version this Commandem build does not declare (Mission m-da697044). Omitted
// when every installed CLI is supported. It reads local versions only.
func cliCompatDependency() (depCheck, bool) {
	deps := defaultCLITrackingDependencies()
	deps.Latest = func(context.Context, clitracking.Target) (clitracking.Latest, error) {
		return clitracking.Latest{}, errors.New("not checked by doctor")
	}
	return cliCompatDependencyFrom(deps)
}

func cliCompatDependencyFrom(deps cliTrackingDependencies) (depCheck, bool) {
	reports, err := collectCLITrackingReports(context.Background(), nil, deps)
	if err != nil {
		return depCheck{}, false
	}
	var flagged []string
	for _, r := range reports {
		switch r.SupportState {
		case "", "supported":
		default:
			flagged = append(flagged, r.Name+" "+r.Installed+" ("+r.SupportState+")")
		}
	}
	if len(flagged) == 0 {
		return depCheck{}, false
	}
	return dep("cli-versions", depWarn, false,
		"unverified with this Commandem build: "+strings.Join(flagged, ", "),
		"run `commandem clis`; a Commandem update declares newer versions"), true
}
