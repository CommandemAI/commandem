package main

import (
	"context"
	"fmt"
	"github.com/CommandemAI/commandem/internal/contract"
	"os/exec"
	"strings"
	"sync"
	"time"

	"github.com/CommandemAI/commandem/internal/antigravitybin"
	"github.com/CommandemAI/commandem/internal/claudebin"
	"github.com/CommandemAI/commandem/internal/clitracking"
	"github.com/CommandemAI/commandem/internal/cliupdate"
	"github.com/CommandemAI/commandem/internal/codexbin"
	"github.com/CommandemAI/commandem/internal/geminibin"
	"github.com/CommandemAI/commandem/internal/grokbin"
	"github.com/CommandemAI/commandem/internal/musebin"
)

// Selection precedes every probe, including rejected names. A health check or
// update preview must not silently launch a different agent's model canary.
func selectCLITrackingTargets(names []string) ([]clitracking.Target, error) {
	if len(names) == 0 {
		return clitracking.Registry(), nil
	}
	var out []clitracking.Target
	seen := map[string]bool{}
	for _, name := range names {
		target, ok := clitracking.Lookup(name)
		if !ok || target.ID != name {
			return nil, fmt.Errorf("unknown CLI %q; use an exact built-in name from commandem clis", name)
		}
		if !seen[name] {
			out = append(out, target)
			seen[name] = true
		}
	}
	return out, nil
}

type cliTrackingDependencies struct {
	RecordLag func([]cliReport, map[string]bool) error
	// RecordInstalled keeps the last observed installed versions for doctor.
	RecordInstalled func([]cliReport)
	Resolve         func(clitracking.Target) string
	Version         func(context.Context, clitracking.Target, string) cliProbeResult
	Latest          func(context.Context, clitracking.Target) (clitracking.Latest, error)
	Note            func(string) string
	Install         func(string) cliInstall
}

func resolveCLITrackingBinary(t clitracking.Target) string {
	switch t.ID {
	case "claude":
		return claudebin.Path()
	case "codex":
		return codexbin.Path()
	case "gemini":
		return geminibin.Path()
	case "grok":
		return grokbin.Path()
	case "muse":
		return musebin.Path()
	case "antigravity":
		return antigravitybin.Path()
	}
	if t.Binary == "" {
		return ""
	}
	p, _ := exec.LookPath(t.Binary)
	return p
}

func defaultCLITrackingDependencies() cliTrackingDependencies {
	return cliTrackingDependencies{
		Resolve: resolveCLITrackingBinary,
		Version: func(ctx context.Context, t clitracking.Target, bin string) cliProbeResult {
			release, err := cliupdate.BeginAgentUse(t.ID)
			if err != nil {
				return cliProbeResult{State: "unknown", Reason: "maintenance_launch_unavailable"}
			}
			defer release()
			return probeCLIInstalledVersion(ctx, t.ID, bin, nil)
		},
		Latest: func(ctx context.Context, t clitracking.Target) (clitracking.Latest, error) {
			return clitracking.FetchLatest(ctx, t, clitracking.FetchOptions{})
		},
		Note: func(name string) string {
			// These existing projections consume local evidence or bounded native
			// login-status commands. Never call Claude's live model canary here.
			switch name {
			case "claude":
				return recentClaudeAuthFailure(6 * time.Hour)
			case "codex", "gemini":
				release, err := cliupdate.BeginAgentUse(name)
				if err != nil {
					return "Account evidence deferred: maintenance launch unavailable."
				}
				defer release()
				return cliCanary(name)
			}
			return ""
		},
		Install: resolveCLIInstall,
	}
}

// collectCLITrackingReports has per-call dependencies, so fake controls exercise
// selection, missing binaries and unknown releases without network or vendor use.
func collectCLITrackingReports(ctx context.Context, names []string, deps cliTrackingDependencies) ([]cliReport, error) {
	targets, err := selectCLITrackingTargets(names)
	if err != nil {
		return nil, err
	}
	reports := make([]cliReport, len(targets))
	var wg sync.WaitGroup
	limit := make(chan struct{}, 3)
	for i, target := range targets {
		wg.Add(1)
		go func(i int, target clitracking.Target) {
			defer wg.Done()
			limit <- struct{}{}
			defer func() { <-limit }()
			r := cliReport{Name: target.ID, Binary: target.Binary, LatestStatus: "unknown", InstalledStatus: "unknown", AccountStatus: "not_checked", LatestSource: target.LatestSource.URL, LatestChannel: target.LatestSource.Channel}
			if target.Binary == "" {
				r.Status, r.InstalledStatus, r.LatestStatus = "not_applicable", "not_applicable", "not_applicable"
				r.Note = "No standalone agent CLI; configure the chosen local server separately."
				reports[i] = r
				return
			}
			bin := deps.Resolve(target)
			if bin == "" {
				r.InstalledStatus = "missing"
			} else {
				probe := deps.Version(ctx, target, bin)
				r.Installed = probe.Version
				if probe.State == "ok" && probe.Version != "" {
					r.InstalledStatus = "known"
				} else {
					r.Note = "Installed version unconfirmed: " + probe.Reason
				}
			}
			if target.LatestSource.Reason == "no_public_release_channel" {
				r.LatestReason = "No verified public release channel is configured for this CLI."
			} else if latest, err := deps.Latest(ctx, target); err == nil && latest.Version != "" {
				r.Latest, r.LatestStatus, r.LatestSource = latest.Version, "known", latest.SourceURL
			} else {
				r.LatestReason = "Release channel unavailable or unverified; latest version is unknown."
			}
			if r.InstalledStatus == "known" && r.LatestStatus == "known" {
				if order, err := clitracking.CompareVersions(r.Latest, r.Installed); err == nil {
					r.Behind = order > 0
					if order < 0 {
						r.VersionRelation = "ahead"
					} else if order > 0 {
						r.VersionRelation = "behind"
					} else {
						r.VersionRelation = "same"
					}
				} else {
					r.LatestStatus, r.LatestReason = "unknown", "Versions cannot be compared reliably."
				}
			}
			// Receipt-backed account evidence is independent of version parsing.
			// Missing or unfamiliar binaries must not hide an attributable failure.
			if target.ID == "claude" || target.ID == "codex" || target.ID == "gemini" {
				r.AccountStatus = "separate_profile_evidence"
			}
			if note := deps.Note(target.ID); note != "" {
				r.Note = strings.TrimSpace(r.Note + " " + note)
			}
			if r.InstalledStatus == "known" {
				if inst := deps.Install(target.ID); inst.Method != "unknown" {
					r.InstallMethod, r.UpdateCommand = inst.Method, inst.display()
				}
			}
			switch {
			case r.InstalledStatus == "missing":
				r.Status = "missing"
			case r.InstalledStatus != "known" || r.LatestStatus != "known":
				r.Status = "unknown"
			case r.Note != "":
				r.Status = "degraded"
			case r.VersionRelation == "ahead":
				r.Status = "ahead"
			case r.Behind:
				r.Status = "behind"
			default:
				r.Status = "ok"
			}
			applyCLISupport(&r)
			reports[i] = r
		}(i, target)
	}
	wg.Wait()
	return reports, nil
}

// cliCompatLoader reads the declared set; tests replace it.
var cliCompatLoader = contract.CLICompatActive

// applyCLISupport sets the support fields. An unreadable manifest declares
// nothing: every installed version reads as unverified and no update is offered.
func applyCLISupport(r *cliReport) {
	if r.InstalledStatus != "known" && r.LatestStatus != "known" {
		return
	}
	m, err := cliCompatLoader()
	if err != nil {
		m = contract.CLICompat{}
	}
	if r.InstalledStatus == "known" {
		r.SupportState, r.SupportReason = m.Classify(r.Name, r.Installed)
	}
	if r.LatestStatus == "known" {
		if m.Allows(r.Name, r.Latest) {
			r.LatestSupport = "supported"
		} else {
			r.LatestSupport = "waiting_for_update"
		}
	}
}
