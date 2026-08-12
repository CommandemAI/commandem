//go:build linux

package launchd

import (
	"strings"
	"testing"
)

func TestRenderServiceUnit_Daemon(t *testing.T) {
	out, err := renderServiceUnit(daemonSpec(), "/home/me/go/bin/commandem",
		"/home/me/.local/state/commandem/logs/commandem-daemon.log")
	if err != nil {
		t.Fatalf("renderServiceUnit: %v", err)
	}
	s := string(out)
	for _, want := range []string{
		"[Service]",
		"Type=simple", // long-lived loop
		"ExecStart=/home/me/go/bin/commandem daemon",
		"Restart=always", // daemon respawns on exit
		"RestartSec=30",  // ThrottleInterval backstop
		"StandardOutput=append:/home/me/.local/state/commandem/logs/commandem-daemon.log",
		"WantedBy=default.target",
	} {
		if !strings.Contains(s, want) {
			t.Errorf("daemon service unit missing %q:\n%s", want, s)
		}
	}
}

func TestRenderServiceUnit_RunnerNoRestart(t *testing.T) {
	// The runner is a run-at-login one-shot: KeepAlive=false means Type=oneshot
	// and NO Restart (a deliberate `commandem kill` is never undone).
	out, err := renderServiceUnit(runnerSpec([]string{"--auto-execute"}),
		"/bin/commandem", "/log/r.log")
	if err != nil {
		t.Fatal(err)
	}
	s := string(out)
	if !strings.Contains(s, "Type=oneshot") {
		t.Errorf("runner must be Type=oneshot:\n%s", s)
	}
	if strings.Contains(s, "Restart=always") {
		t.Errorf("runner must NOT respawn (kill-switch safety):\n%s", s)
	}
	if !strings.Contains(s, "ExecStart=/bin/commandem runner --from-launchd --auto-execute") {
		t.Errorf("runner ExecStart wrong:\n%s", s)
	}
}

func TestRenderTimerUnit_Interval(t *testing.T) {
	// The claude-check job is periodic: it gets a .timer with the interval.
	out, err := renderTimerUnit(claudeCheckSpec(3600))
	if err != nil {
		t.Fatal(err)
	}
	s := string(out)
	for _, want := range []string{
		"[Timer]",
		"OnBootSec=3600",
		"OnUnitActiveSec=3600",
		"WantedBy=timers.target",
	} {
		if !strings.Contains(s, want) {
			t.Errorf("timer unit missing %q:\n%s", want, s)
		}
	}
}

func TestUnitNaming(t *testing.T) {
	if got := unitName(Label); got != Label+".service" {
		t.Errorf("unitName(%q) = %q, want %q.service", Label, got, Label)
	}
	if got := timerName(ClaudeCheckLabel); got != ClaudeCheckLabel+".timer" {
		t.Errorf("timerName(%q) = %q, want %q.timer", ClaudeCheckLabel, got, ClaudeCheckLabel)
	}
}

func TestServicePathFor_XDGConfig(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", "/tmp/xdgcfg")
	got, err := servicePathFor(Label)
	if err != nil {
		t.Fatal(err)
	}
	want := "/tmp/xdgcfg/systemd/user/" + Label + ".service"
	if got != want {
		t.Errorf("servicePathFor = %q, want %q", got, want)
	}
}

func TestLogPathFor_XDGState(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", "/tmp/xdgstate")
	got, err := logPathFor("commandem-daemon.log")
	if err != nil {
		t.Fatal(err)
	}
	want := "/tmp/xdgstate/commandem/logs/commandem-daemon.log"
	if got != want {
		t.Errorf("logPathFor = %q, want %q", got, want)
	}
}
