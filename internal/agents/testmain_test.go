package agents

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestMain clears the agent-run env markers before any test runs. The runtime
// SETS these on a spawn (RunTurn sets COMMANDEM_AGENT_RUN; a detached re-exec
// sets COMMANDEM_DETACHED; a plugin spawn sets COMMANDEM_PLUGIN). When `go test`
// itself runs INSIDE an agent/detached run -- a fan-out worktree autopilot, the
// runner, a soak -- an inherited marker changes the production behavior under
// test (the self-gate caps bypassPermissions, the elevated/override wall shifts,
// the plugin gate refuses), so a test that asserts the NON-agent shape fails
// only in that context. This is the "passes in a shell, fails inside an agent
// run" class the 2026-09-06 backlog fan-out surfaced. Clear them once so the
// baseline is a non-agent context; a test that needs one set does so via
// t.Setenv (auto-restored per test).
func TestMain(m *testing.M) {
	// A test binary is never the `local-turn` engine. agents.localAgent execs
	// os.Executable() with `local-turn <prompt>`; inside a test that is THIS
	// binary, which would run the whole suite again, and any test that reaches
	// that spawn would chain test binaries without end (a 7-process orphan chain
	// was found 2026-11-12). Refuse the argv before any initialization.
	if len(os.Args) > 1 && os.Args[1] == "local-turn" {
		fmt.Fprintln(os.Stderr, "test binary refuses to act as the local-turn engine")
		os.Exit(3)
	}
	// This package's test executable is not the CLI receiver. Refuse its
	// internal worker argv before initialization so a final-boundary publisher
	// cannot recursively execute this entire suite. The cmd package exercises
	// the actual receiver; focused agent controls inject a finite publisher.
	if len(os.Args) > 1 && os.Args[1] == "__privacy-recovery" {
		os.Exit(2)
	}
	// Tests that fake an agent run (COMMANDEM_AGENT_RUN=1) model a parent that
	// pinned no project; a real run always passes this variable, and a child
	// without it fails closed (Mission m-9f0d252a). Pin tests override it.
	os.Setenv("COMMANDEM_PROJECT_POLICY_PINS", "v1")
	os.Unsetenv("COMMANDEM_AGENT_RUN")
	os.Unsetenv("COMMANDEM_DETACHED")
	os.Unsetenv("COMMANDEM_PLUGIN")
	// ownCallKind refuses any GIT_* variable in the process (git's environment
	// can redirect a call), and git exports some into hooks, so a pre-push run
	// failed the own-workbench disclosure controls that pass under make test.
	// Tests that need a GIT_* variable set it themselves.
	for _, kv := range os.Environ() {
		if k, _, _ := strings.Cut(kv, "="); strings.HasPrefix(k, "GIT_") {
			os.Unsetenv(k)
		}
	}
	// A finite fake-provider re-exec already has roots supplied by its owning
	// test. Re-isolating it changes delivery witnesses and can violate the
	// provider sandbox before its protocol starts. Only exact known peers and
	// their explicit fixture markers retain that environment.
	if agentsOwnedTestHelper(os.Args[1:], os.Getenv) {
		os.Exit(m.Run())
	}
	tmp, err := os.MkdirTemp("", "commandem-agents-test-home-*")
	var physical string
	if err == nil {
		// Fake provider calls now acquire maintenance leases via support.Dir.
		// A private default HOME protects tests without their own override;
		// clearing inherited roots preserves per-test HOME isolation.
		physical, err = filepath.EvalSymlinks(tmp)
	}
	if err == nil {
		err = os.Setenv("COMMANDEM_PRIVACY_RECEIPT_HOME", tmp)
	}
	if err == nil {
		err = os.Setenv("HOME", physical)
	}
	for _, key := range []string{"COMMANDEM_HOME", "POLARIS_HOME", "XDG_DATA_HOME"} {
		if err == nil {
			err = os.Unsetenv(key)
		}
	}
	if err != nil {
		if tmp != "" {
			_ = os.RemoveAll(tmp)
		}
		fmt.Fprintln(os.Stderr, "agents tests: private support isolation unavailable")
		os.Exit(1)
	}
	code := m.Run()
	if tmp != "" {
		_ = os.RemoveAll(tmp)
	}
	os.Exit(code)
}

func agentsOwnedTestHelper(args []string, getenv func(string) string) bool {
	selector := ""
	seenSelector := false
	for _, arg := range args {
		if arg == "--" {
			break
		}
		if strings.HasPrefix(arg, "-test.run=") {
			if seenSelector {
				return false
			}
			seenSelector = true
			selector = strings.TrimPrefix(arg, "-test.run=")
		}
	}
	peers := map[string]string{
		"TestACPChoiceScopeOwnedPeer":               "COMMANDEM_CHOICE_SCOPE_PEER",
		"TestCustomACPFixture":                      "COMMANDEM_CUSTOM_ACP_FIXTURE",
		"TestACPPresetProtocolFixture":              "COMMANDEM_ACP_PRESET_FIXTURE",
		"TestChatAutomaticPendingReceivingProcess":  "COMMANDEM_TEST_AUTOMATIC_PENDING_RECEIVER",
		"TestCodexAppServerFixture":                 "COMMANDEM_CODEX_RPC_FIXTURE",
		"TestPrivacyContextReceivingProcess":        "COMMANDEM_TEST_CONTEXT_RECEIVER",
		"TestCodexCapacityAdmissionProviderFixture": "COMMANDEM_CAPACITY_ADMISSION_FIXTURE",
		"TestGrokACPFixture":                        "COMMANDEM_GROK_QUAL_PEER",
		"TestMuseFixture":                           "COMMANDEM_MUSE_FIXTURE",
		"TestCodexNoticeCountFixtureProcess":        "COMMANDEM_NOTICE_COUNT_RPC_FIXTURE",
		"TestRuntimeAuthProviderFixture":            "COMMANDEM_G7_FIXTURE",
		"TestCodexSteeringProviderFixture":          "COMMANDEM_CODEX_STEERING_FIXTURE",
		"TestCodexRPCBacklogProviderFixture":        "COMMANDEM_RPC_BACKLOG_FIXTURE",
		"TestKiroV3OwnedProtocolPeer":               "COMMANDEM_KIRO_V3_R1_PEER",
		"TestGeminiACPFixture":                      "COMMANDEM_GEMINI_ACP_FIXTURE",
		"TestPrivacyOverrideBackpressurePeer":       "COMMANDEM_TEST_OVERRIDE_BACKPRESSURE",
		"TestPrivacyOverrideRuntimeRPCPeer":         "COMMANDEM_TEST_OVERRIDE_RPC",
	}
	for name, marker := range peers {
		if selector == "^"+name+"$" {
			return getenv(marker) == "1"
		}
	}
	if selector == "^TestCodexQuotaFixture$" {
		switch getenv("COMMANDEM_QUOTA_FIXTURE") {
		case "home", "ok", "error", "hang":
			return true
		}
	}
	return false
}

func TestOwnedTestHelperSelectionPreservesOnlyExplicitPeers(t *testing.T) {
	for _, tc := range []struct {
		name   string
		args   []string
		marker string
		value  string
		want   bool
	}{
		{"gemini", []string{"-test.run=^TestGeminiACPFixture$"}, "COMMANDEM_GEMINI_ACP_FIXTURE", "1", true},
		{"codex", []string{"-test.run=^TestCodexRPCBacklogProviderFixture$"}, "COMMANDEM_RPC_BACKLOG_FIXTURE", "1", true},
		{"grok", []string{"-test.run=^TestGrokACPFixture$"}, "COMMANDEM_GROK_QUAL_PEER", "1", true},
		{"quota", []string{"-test.run=^TestCodexQuotaFixture$"}, "COMMANDEM_QUOTA_FIXTURE", "home", true},
		{"missing-marker", []string{"-test.run=^TestGeminiACPFixture$"}, "", "", false},
		{"wrong-marker-value", []string{"-test.run=^TestGeminiACPFixture$"}, "COMMANDEM_GEMINI_ACP_FIXTURE", "true", false},
		{"wrong-marker", []string{"-test.run=^TestGeminiACPFixture$"}, "COMMANDEM_GROK_QUAL_PEER", "1", false},
		{"broad-selector", []string{"-test.run=Test.*Fixture"}, "COMMANDEM_GEMINI_ACP_FIXTURE", "1", false},
		{"ordinary-test", []string{"-test.run=^TestGeminiACPApprovalAndResume$"}, "COMMANDEM_GEMINI_ACP_FIXTURE", "1", false},
		{"duplicate-selector", []string{"-test.run=^TestGeminiACPFixture$", "-test.run=^TestGeminiACPFixture$"}, "COMMANDEM_GEMINI_ACP_FIXTURE", "1", false},
		{"argument-after-boundary", []string{"--", "-test.run=^TestGeminiACPFixture$"}, "COMMANDEM_GEMINI_ACP_FIXTURE", "1", false},
		{"unknown-quota-mode", []string{"-test.run=^TestCodexQuotaFixture$"}, "COMMANDEM_QUOTA_FIXTURE", "unexpected", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			getenv := func(key string) string {
				if key == tc.marker {
					return tc.value
				}
				return ""
			}
			if got := agentsOwnedTestHelper(tc.args, getenv); got != tc.want {
				t.Fatalf("owned helper admission=%v, want %v", got, tc.want)
			}
		})
	}
}
