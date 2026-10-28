package announce

import (
	"errors"
	"strings"
	"testing"
	"time"
)

// Trigger: "start when the allowance frees up" (Mission m-62902978) needs a
// decision over OBSERVED usage, never the provider's reported reset time
// alone (an early/promotional reset can land before it). EvaluateGate is the
// pure core of that decision -- no I/O, so every branch is a table test over
// synthetic GateObservations.

func TestEvaluateGateReadyWhenEveryWindowBelowThreshold(t *testing.T) {
	now := time.Date(2026, 10, 28, 12, 0, 0, 0, time.UTC)
	obs := GateObservation{
		Agent: "codex", ObservedAt: now.Add(-time.Minute),
		Windows: []GateWindow{{Name: "5h", UsedPercent: 10}, {Name: "weekly", UsedPercent: 40}},
	}
	ready, reason := EvaluateGate(obs, nil, 95, now, 0)
	if !ready {
		t.Fatalf("want ready, got not ready (%s)", reason)
	}
	if !strings.Contains(reason, "codex") || !strings.Contains(reason, "40") {
		t.Errorf("reason should name the agent and the highest window: %q", reason)
	}
}

func TestEvaluateGateHeldWhenAnyWindowAtOrOverThreshold(t *testing.T) {
	now := time.Date(2026, 11, 2, 3, 0, 0, 0, time.UTC)
	resetAt := time.Date(2026, 11, 2, 3, 12, 0, 0, time.UTC)
	obs := GateObservation{
		Agent: "codex", ObservedAt: now,
		Windows: []GateWindow{{Name: "weekly", UsedPercent: 100, ResetsAt: resetAt}},
	}
	ready, reason := EvaluateGate(obs, nil, 95, now, 0)
	if ready {
		t.Fatal("want held at 100% used with a 95% threshold")
	}
	want := "codex usage 100% (resets 2026-11-02 03:12)"
	if reason != want {
		t.Errorf("reason = %q, want %q", reason, want)
	}
}

func TestEvaluateGateHeldOnReaderError(t *testing.T) {
	now := time.Now().UTC()
	ready, reason := EvaluateGate(GateObservation{Agent: "claude"}, errors.New("boom"), 95, now, 0)
	if ready {
		t.Fatal("a reader error must never release")
	}
	if !strings.Contains(reason, "claude") || !strings.Contains(reason, "unknown") || !strings.Contains(reason, "boom") {
		t.Errorf("reason should disclose the unknown-usage cause: %q", reason)
	}
}

func TestEvaluateGateHeldOnNoObservation(t *testing.T) {
	ready, reason := EvaluateGate(GateObservation{Agent: "claude"}, nil, 95, time.Now().UTC(), 0)
	if ready {
		t.Fatal("a zero ObservedAt must never release")
	}
	if !strings.Contains(reason, "unknown") {
		t.Errorf("reason should say unknown: %q", reason)
	}
}

func TestEvaluateGateHeldOnStaleObservation(t *testing.T) {
	now := time.Now().UTC()
	obs := GateObservation{Agent: "codex", ObservedAt: now.Add(-time.Hour), Windows: []GateWindow{{Name: "5h", UsedPercent: 1}}}
	ready, reason := EvaluateGate(obs, nil, 95, now, 30*time.Minute)
	if ready {
		t.Fatal("an observation older than maxAge must never release, even at low usage")
	}
	if !strings.Contains(reason, "stale") {
		t.Errorf("reason should say stale: %q", reason)
	}
}

func TestEvaluateGateHeldOnNoWindowsReported(t *testing.T) {
	now := time.Now().UTC()
	obs := GateObservation{Agent: "claude", ObservedAt: now}
	ready, reason := EvaluateGate(obs, nil, 95, now, 0)
	if ready {
		t.Fatal("no reported windows must never release")
	}
	if !strings.Contains(reason, "unknown") {
		t.Errorf("reason should say unknown: %q", reason)
	}
}

func TestEvaluateGateHeldOnFutureObservation(t *testing.T) {
	now := time.Now().UTC()
	obs := GateObservation{Agent: "claude", ObservedAt: now.Add(5 * time.Minute), Windows: []GateWindow{{Name: "five_hour", UsedPercent: 1}}}
	ready, reason := EvaluateGate(obs, nil, 95, now, 0)
	if ready {
		t.Fatal("an observation stamped in the future must never release")
	}
	if !strings.Contains(reason, "unknown") {
		t.Errorf("reason should say unknown: %q", reason)
	}
}

func TestEvaluateGateAcceptsReadingStampedJustAfterNow(t *testing.T) {
	now := time.Now().UTC()
	obs := GateObservation{Agent: "codex", ObservedAt: now.Add(300 * time.Microsecond), Windows: []GateWindow{{Name: "weekly", UsedPercent: 10}}}
	ready, reason := EvaluateGate(obs, nil, 95, now, 0)
	if !ready {
		t.Fatalf("a reading stamped moments after now must count as fresh, got held: %q", reason)
	}
}

func TestEvaluateGateDefaultsMaxSignalAge(t *testing.T) {
	now := time.Now().UTC()
	obs := GateObservation{Agent: "claude", ObservedAt: now.Add(-GateMaxSignalAge - time.Second), Windows: []GateWindow{{Name: "five_hour", UsedPercent: 1}}}
	ready, _ := EvaluateGate(obs, nil, 95, now, 0) // maxAge=0 -> default
	if ready {
		t.Fatal("zero maxAge should fall back to GateMaxSignalAge, not disable staleness")
	}
}

func TestValidGateAgent(t *testing.T) {
	for _, agent := range []string{"claude", "codex"} {
		if !ValidGateAgent(agent) {
			t.Errorf("ValidGateAgent(%q) = false, want true", agent)
		}
	}
	for _, agent := range []string{"", "gemini", "CODEX", "claude "} {
		if ValidGateAgent(agent) {
			t.Errorf("ValidGateAgent(%q) = true, want false", agent)
		}
	}
}
