package main

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/clitracking"
)

func trackingFakeDependencies() cliTrackingDependencies {
	return cliTrackingDependencies{
		Resolve: func(clitracking.Target) string { return "/owned/fake" },
		Version: func(context.Context, clitracking.Target, string) cliProbeResult {
			return cliProbeResult{State: "ok", Version: "1.2.3"}
		},
		Latest: func(context.Context, clitracking.Target) (clitracking.Latest, error) {
			return clitracking.Latest{Version: "1.2.3", SourceURL: "https://official.invalid/latest"}, nil
		},
		Note: func(string) string { return "" }, Install: func(string) cliInstall { return cliInstall{Method: "unknown"} },
	}
}

func TestCLITrackingSelectionPrecedesAllDependencies(t *testing.T) {
	deps := trackingFakeDependencies()
	deps.Resolve = func(clitracking.Target) string { t.Fatal("invalid selection reached dependency"); return "" }
	if _, err := collectCLITrackingReports(context.Background(), []string{"codex", "acp:private"}, deps); err == nil {
		t.Fatal("custom profile must not gain maintenance authority")
	}
	if _, err := collectCLITrackingReports(context.Background(), []string{"CODEX"}, deps); err == nil {
		t.Fatal("maintenance targets require exact canonical IDs")
	}
	deps = trackingFakeDependencies()
	var selected []string
	deps.Resolve = func(target clitracking.Target) string { selected = append(selected, target.ID); return "/owned/fake" }
	got, err := collectCLITrackingReports(context.Background(), []string{"copilot", "copilot"}, deps)
	if err != nil || len(got) != 1 || !reflect.DeepEqual(selected, []string{"copilot"}) {
		t.Fatalf("selection=%v reports=%v error=%v", selected, got, err)
	}
}

func TestCLITrackingUnknownIsNeverCurrent(t *testing.T) {
	for _, which := range []string{"release", "version", "comparison"} {
		t.Run(which, func(t *testing.T) {
			deps := trackingFakeDependencies()
			switch which {
			case "release":
				deps.Latest = func(context.Context, clitracking.Target) (clitracking.Latest, error) {
					return clitracking.Latest{}, errors.New("source unavailable")
				}
			case "version":
				deps.Version = func(context.Context, clitracking.Target, string) cliProbeResult {
					return cliProbeResult{State: "unknown", Reason: "version_output_invalid"}
				}
			case "comparison":
				deps.Latest = func(context.Context, clitracking.Target) (clitracking.Latest, error) {
					return clitracking.Latest{Version: "not-semver"}, nil
				}
			}
			got, err := collectCLITrackingReports(context.Background(), []string{"codex"}, deps)
			if err != nil || len(got) != 1 || got[0].Status != "unknown" || got[0].Behind {
				t.Fatalf("unknown reported current: %+v %v", got, err)
			}
		})
	}
}

func TestCLITrackingMissingAndLocalOpposites(t *testing.T) {
	deps := trackingFakeDependencies()
	deps.Resolve = func(clitracking.Target) string { return "" }
	deps.Version = func(context.Context, clitracking.Target, string) cliProbeResult {
		t.Fatal("missing binary was executed")
		return cliProbeResult{}
	}
	got, err := collectCLITrackingReports(context.Background(), []string{"aider"}, deps)
	if err != nil || got[0].Status != "missing" || got[0].LatestStatus != "known" {
		t.Fatalf("missing/version evidence lost: %+v %v", got, err)
	}
	deps.Resolve = func(clitracking.Target) string { t.Fatal("local has no standalone CLI"); return "" }
	deps.Latest = func(context.Context, clitracking.Target) (clitracking.Latest, error) {
		t.Fatal("local has no vendor latest")
		return clitracking.Latest{}, nil
	}
	got, err = collectCLITrackingReports(context.Background(), []string{"local"}, deps)
	if err != nil || got[0].Status != "not_applicable" {
		t.Fatalf("local=%+v %v", got, err)
	}
}

func TestCLITrackingVersionRelation(t *testing.T) {
	for _, tc := range []struct {
		installed, latest, status string
		behind                    bool
	}{
		{"1.2.3", "1.2.3", "ok", false}, {"1.2.3-rc.1", "1.2.3", "behind", true}, {"1.2.4", "1.2.3", "ahead", false},
	} {
		t.Run(tc.installed, func(t *testing.T) {
			deps := trackingFakeDependencies()
			deps.Version = func(context.Context, clitracking.Target, string) cliProbeResult {
				return cliProbeResult{State: "ok", Version: tc.installed}
			}
			deps.Latest = func(context.Context, clitracking.Target) (clitracking.Latest, error) {
				return clitracking.Latest{Version: tc.latest}, nil
			}
			got, err := collectCLITrackingReports(context.Background(), []string{"codex"}, deps)
			if err != nil || got[0].Status != tc.status || got[0].Behind != tc.behind {
				t.Fatalf("report=%+v error=%v", got, err)
			}
		})
	}
}

func TestCLITrackingAccountEvidenceIndependentOfVersion(t *testing.T) {
	for _, state := range []string{"known", "unknown", "missing"} {
		t.Run(state, func(t *testing.T) {
			deps := trackingFakeDependencies()
			if state == "unknown" {
				deps.Version = func(context.Context, clitracking.Target, string) cliProbeResult {
					return cliProbeResult{State: "unknown", Reason: "fixture_unknown"}
				}
			}
			if state == "missing" {
				deps.Resolve = func(clitracking.Target) string { return "" }
			}
			deps.Note = func(name string) string {
				if name != "gemini" {
					t.Fatal("wrong account target")
				}
				return "last real use failed authentication"
			}
			got, err := collectCLITrackingReports(context.Background(), []string{"gemini"}, deps)
			if err != nil || len(got) != 1 || !strings.Contains(got[0].Note, "last real use failed authentication") {
				t.Fatalf("independent account evidence lost for %s: %+v err=%v", state, got, err)
			}
		})
	}
}

func TestCLITrackingMuseHasNoVerifiedReleaseChannel(t *testing.T) {
	deps := trackingFakeDependencies()
	deps.Latest = func(context.Context, clitracking.Target) (clitracking.Latest, error) {
		return clitracking.Latest{}, clitracking.ErrNoLatestSource
	}
	got, err := collectCLITrackingReports(context.Background(), []string{"muse"}, deps)
	if err != nil || len(got) != 1 || got[0].InstalledStatus != "known" ||
		got[0].LatestStatus != "unknown" || got[0].Behind ||
		got[0].LatestReason != "No verified public release channel is configured for this CLI." {
		t.Fatalf("Muse release status: %+v, %v", got, err)
	}
}
