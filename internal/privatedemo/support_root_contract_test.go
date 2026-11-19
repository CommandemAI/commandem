package privatedemo

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/CommandemAI/commandem/internal/support"
)

func installPrivateDemoSupportEnvironment(t *testing.T, environment map[string]string) {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	for _, key := range []string{"POLARIS_HOME", "POLARIS_SUPPORT_DIR", "COMMANDEM_HOME", "COMMANDEM_SUPPORT_DIR"} {
		t.Setenv(key, "")
	}
	for key, value := range environment {
		t.Setenv(key, value)
	}
}

// The old fixture admits and CheckBrake succeeds, yet the real runner's
// support.Path selector points at an absent brake in swift-support. This test
// must fail before the private environment producer and validators converge.
func TestAdmittedPrivateDemoBrakeMatchesActualRunnerSupportPath(t *testing.T) {
	_, environment := fixture(t)
	config, err := Admit(lookup(environment))
	if err != nil {
		t.Fatalf("fixture admission failed: %v", err)
	}
	if err := config.CheckBrake(); err != nil {
		t.Fatalf("fixture brake control failed: %v", err)
	}
	installPrivateDemoSupportEnvironment(t, environment)
	actual := support.Path("agents.runner.stop") // agents.stopSentinelPath uses this exact API.
	want := filepath.Join(config.Home, "agents.runner.stop")
	if actual != want {
		t.Errorf("admitted private brake differs from actual runner support.Path: got %q want %q", actual, want)
	}
	if bytes, err := os.ReadFile(actual); err != nil || string(bytes) != "stop\n" {
		t.Errorf("actual runner path does not see the admitted stop brake: %v", err)
	}
}

func TestPrivateDemoUnifiedRootAdmitsAndSplitRootRefuses(t *testing.T) {
	t.Run("unified_healthy_control", func(t *testing.T) {
		fixtureConfig, environment := fixture(t)
		environment["COMMANDEM_SUPPORT_DIR"] = fixtureConfig.Home
		installPrivateDemoSupportEnvironment(t, environment)
		want := filepath.Join(fixtureConfig.Home, "agents.runner.stop")
		if actual := support.Path("agents.runner.stop"); actual != want {
			t.Fatalf("unified environment did not select its actual brake: got %q want %q", actual, want)
		}
		if bytes, err := os.ReadFile(want); err != nil || string(bytes) != "stop\n" {
			t.Fatalf("unified fixture is not actually stopped: %v", err)
		}
		config, err := Admit(lookup(environment))
		if err != nil {
			t.Fatalf("unified private state root must admit: %v", err)
		}
		if config.Home != config.Support {
			t.Error("admitted unified environment produced split config roots")
		}
	})
	t.Run("split_root_refusal_control", func(t *testing.T) {
		config, environment := fixture(t)
		environment["COMMANDEM_SUPPORT_DIR"] = filepath.Join(config.Root, "swift-support")
		if _, err := Admit(lookup(environment)); err == nil {
			t.Error("split root admitted although configured and actual runner brakes can differ")
		}
	})
}
