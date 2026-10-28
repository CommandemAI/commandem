package launchd

import (
	"strings"
	"testing"
)

func TestParsePositiveInt(t *testing.T) {
	tests := []struct {
		input   string
		want    int
		wantErr bool
	}{
		{"0", 0, false},
		{"1", 1, false},
		{"12345", 12345, false},
		{"99999", 99999, false},
		{"", 0, true},
		{"abc", 0, true},
		{"-1", 0, true},
		{"12.3", 0, true},
		{"12 34", 0, true},
	}
	for _, tc := range tests {
		t.Run(tc.input, func(t *testing.T) {
			got, err := parsePositiveInt(tc.input)
			if tc.wantErr {
				if err == nil {
					t.Errorf("parsePositiveInt(%q) = %d, want error", tc.input, got)
				}
				return
			}
			if err != nil {
				t.Fatalf("parsePositiveInt(%q) unexpected error: %v", tc.input, err)
			}
			if got != tc.want {
				t.Errorf("parsePositiveInt(%q) = %d, want %d", tc.input, got, tc.want)
			}
		})
	}
}

func TestDaemonSpec(t *testing.T) {
	s := daemonSpec()
	if s.Label != Label {
		t.Errorf("Label = %q, want %q", s.Label, Label)
	}
	if len(s.Args) != 1 || s.Args[0] != "daemon" {
		t.Errorf("Args = %v, want [daemon]", s.Args)
	}
	if !s.KeepAlive {
		t.Error("daemon KeepAlive must be true")
	}
	if s.LogBase != "commandem-daemon.log" {
		t.Errorf("LogBase = %q, want commandem-daemon.log", s.LogBase)
	}
}

func TestRunnerSpec(t *testing.T) {
	t.Run("no extra args", func(t *testing.T) {
		s := runnerSpec(nil)
		if s.Label != RunnerLabel {
			t.Errorf("Label = %q, want %q", s.Label, RunnerLabel)
		}
		if s.KeepAlive {
			t.Error("runner KeepAlive must be false")
		}
		if s.LogBase != "commandem-runner.log" {
			t.Errorf("LogBase = %q, want commandem-runner.log", s.LogBase)
		}
		// Must always include runner + --from-launchd.
		if len(s.Args) < 2 || s.Args[0] != "runner" || s.Args[1] != "--from-launchd" {
			t.Errorf("Args = %v, want [runner --from-launchd ...]", s.Args)
		}
	})

	t.Run("with extra args", func(t *testing.T) {
		s := runnerSpec([]string{"--interval", "5m", "--budget-runs", "3"})
		// --from-launchd is always present, extra args follow.
		want := []string{"runner", "--from-launchd", "--interval", "5m", "--budget-runs", "3"}
		if len(s.Args) != len(want) {
			t.Fatalf("Args len = %d, want %d: %v", len(s.Args), len(want), s.Args)
		}
		for i, w := range want {
			if s.Args[i] != w {
				t.Errorf("Args[%d] = %q, want %q", i, s.Args[i], w)
			}
		}
	})
}

func TestLabelsAreDistinct(t *testing.T) {
	if Label == RunnerLabel {
		t.Fatal("daemon and runner labels must be distinct")
	}
	// Both should use the reverse-domain convention.
	for _, l := range []string{Label, RunnerLabel} {
		if !strings.HasPrefix(l, "com.scarcrux.commandem.") {
			t.Errorf("label %q does not follow reverse-domain convention", l)
		}
	}
}

func TestVulnsSpecDefaultsToDailyAndCarriesExtraArgs(t *testing.T) {
	s := vulnsSpec(0, []string{"myproject"})
	if s.StartInterval != 86400 {
		t.Errorf("StartInterval = %d, want 86400 (daily default)", s.StartInterval)
	}
	if s.KeepAlive {
		t.Error("vulnsSpec must be one-shot (KeepAlive=false); StartInterval drives cadence")
	}
	if s.Label != VulnsLabel {
		t.Errorf("Label = %q, want VulnsLabel", s.Label)
	}
	want := []string{"vulns", "myproject"}
	if strings.Join(s.Args, " ") != strings.Join(want, " ") {
		t.Errorf("Args = %v, want %v", s.Args, want)
	}
}

func TestVulnsSpecHonorsExplicitInterval(t *testing.T) {
	if s := vulnsSpec(3600, nil); s.StartInterval != 3600 {
		t.Errorf("StartInterval = %d, want 3600", s.StartInterval)
	}
}

func TestRoadmapPollSpecDefaultsAndCarriesExtraArgs(t *testing.T) {
	s := roadmapPollSpec(0, nil)
	if s.StartInterval != DefaultRoadmapPollInterval {
		t.Errorf("StartInterval = %d, want %d (45m default)", s.StartInterval, DefaultRoadmapPollInterval)
	}
	if s.KeepAlive {
		t.Error("roadmapPollSpec must be one-shot (KeepAlive=false); StartInterval drives cadence")
	}
	if s.Label != RoadmapPollLabel {
		t.Errorf("Label = %q, want RoadmapPollLabel", s.Label)
	}
	want := []string{"roadmap", "--poll"}
	if strings.Join(s.Args, " ") != strings.Join(want, " ") {
		t.Errorf("Args = %v, want %v", s.Args, want)
	}
}

func TestRoadmapPollSpecHonorsExplicitInterval(t *testing.T) {
	if s := roadmapPollSpec(1800, nil); s.StartInterval != 1800 {
		t.Errorf("StartInterval = %d, want 1800", s.StartInterval)
	}
}

func TestAnnounceReleaseDeferredSpecDefaultsToFiveMinutes(t *testing.T) {
	s := announceReleaseDeferredSpec(0)
	if s.StartInterval != 300 {
		t.Errorf("StartInterval = %d, want 300 (5m default)", s.StartInterval)
	}
	if s.KeepAlive {
		t.Error("announceReleaseDeferredSpec must be one-shot (KeepAlive=false); StartInterval drives cadence")
	}
	if s.Label != AnnounceReleaseDeferredLabel {
		t.Errorf("Label = %q, want AnnounceReleaseDeferredLabel", s.Label)
	}
	want := []string{"announce", "release-deferred"}
	if strings.Join(s.Args, " ") != strings.Join(want, " ") {
		t.Errorf("Args = %v, want %v", s.Args, want)
	}
}

func TestAnnounceReleaseDeferredSpecHonorsExplicitInterval(t *testing.T) {
	if s := announceReleaseDeferredSpec(60); s.StartInterval != 60 {
		t.Errorf("StartInterval = %d, want 60", s.StartInterval)
	}
}

func TestAutomationsSpecUsesClosedWatcher(t *testing.T) {
	s := automationsSpec([]string{"--interval", "45s"})
	want := []string{"triggers", "--watch", "--interval", "45s"}
	if strings.Join(s.Args, " ") != strings.Join(want, " ") || !s.KeepAlive || s.Label != AutomationsLabel {
		t.Fatalf("automations spec = %+v, want args %v with KeepAlive", s, want)
	}
}

// LabelPrefix honors COMMANDEM_LABEL_PREFIX and falls back to the default;
// every job label derives from that single prefix (no copy-pasted literal).
func TestLabelPrefixOverride(t *testing.T) {
	t.Setenv("COMMANDEM_LABEL_PREFIX", "")
	if got := LabelPrefix(); got != defaultLabelPrefix {
		t.Errorf("default LabelPrefix() = %q, want %q", got, defaultLabelPrefix)
	}
	t.Setenv("COMMANDEM_LABEL_PREFIX", "com.example.pol")
	if got := LabelPrefix(); got != "com.example.pol" {
		t.Errorf("overridden LabelPrefix() = %q, want com.example.pol", got)
	}
}

func TestCheckAbsBin(t *testing.T) {
	if err := checkAbsBin("/usr/bin/commandem"); err != nil {
		t.Errorf("absolute path should be accepted: %v", err)
	}
	if err := checkAbsBin("relative/commandem"); err == nil {
		t.Error("relative path should be rejected")
	}
	if err := checkAbsBin(""); err == nil {
		t.Error("empty path should be rejected")
	}
}

func TestLabelsShareDefaultPrefix(t *testing.T) {
	for _, l := range []string{Label, RunnerLabel, NotifyLabel, SlackLabel, ClaudeCheckLabel, LinksLabel, AutomationsLabel, VulnsLabel, RoadmapPollLabel, AnnounceReleaseDeferredLabel} {
		if !strings.HasPrefix(l, defaultLabelPrefix+".") {
			t.Errorf("label %q does not derive from the default prefix %q", l, defaultLabelPrefix)
		}
	}
}
