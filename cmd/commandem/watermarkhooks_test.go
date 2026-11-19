package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/registry"
	"github.com/CommandemAI/commandem/internal/watermarkhook"
)

func TestWatermarkBindingChangesAreOwnerEffects(t *testing.T) {
	for _, action := range []string{"bind", "mode"} {
		if !pluginOwnerEffect("plugins", []string{"hook", action, "fixture-project"}) {
			t.Errorf("WATERMARK_PLUGIN_CAN_ARM_HOOK: %s must be an owner effect", action)
		}
	}
	if pluginOwnerEffect("plugins", []string{"hook", "status", "fixture-project"}) {
		t.Error("WATERMARK_STATUS_NOT_INERT: status must remain readable")
	}
}

func TestWatermarkHookActualOuterGuards(t *testing.T) {
	for _, marker := range []string{"COMMANDEM_PLUGIN", "COMMANDEM_AGENT_RUN"} {
		t.Run(marker, func(t *testing.T) {
			t.Setenv(marker, "1")
			gate := pluginFleetGate
			if marker == "COMMANDEM_AGENT_RUN" {
				gate = agentSelfGate
			}
			for _, args := range [][]string{
				{"plugins", "hook", "bind", "fixture", "/bundle", "/python"},
				{"plugins", "hook", "mode", "fixture", "clean"},
				{"plugins", "--json", "hook", "--yes", "mode", "fixture", "check"},
				{"plugins", "--registry", "fixture-value", "hook", "bind", "fixture", "/bundle", "/python"},
			} {
				if refused, code := gate(args); !refused || code != 1 {
					t.Errorf("WATERMARK_OUTER_GUARD_MISSED: %v", args)
				}
			}
			if refused, _ := gate([]string{"plugins", "hook", "status", "fixture", "--json"}); refused {
				t.Error("read-only status refused")
			}
		})
	}
}

func TestWatermarkHookMutationHandlerRejectsAgentAndPlugin(t *testing.T) {
	for _, marker := range []string{"COMMANDEM_PLUGIN", "COMMANDEM_AGENT_RUN"} {
		t.Run(marker, func(t *testing.T) {
			t.Setenv(marker, "1")
			for _, args := range [][]string{
				{"plugins", "hook", "bind", "nonexistent-fixture", "/unread/bundle", "/unread/python", "--json"},
				{"plugins", "hook", "mode", "nonexistent-fixture", "clean", "--json"},
			} {
				code, output := execVerb(t, args...)
				if code != 1 || !strings.Contains(output, "owner-only") {
					t.Fatalf("mutation did not refuse before project resolution: %d %s", code, output)
				}
			}
		})
	}
}

func TestWatermarkHookCobraStatusIsExplicitlyOff(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("COMMANDEM_HOME", filepath.Join(home, "support"))
	t.Setenv("POLARIS_HOME", "")
	root := filepath.Join(home, "workspace-é")
	if err := os.Mkdir(root, 0700); err != nil {
		t.Fatal(err)
	}
	if _, err := registry.Register(registry.ProjectConfig{Name: "WatermarkFixture", WorkingDir: root}); err != nil {
		t.Fatal(err)
	}
	code, output := execVerb(t, "plugins", "hook", "status", "WatermarkFixture", "--json")
	var status watermarkhook.Status
	wantState := "off"
	if runtime.GOOS != "darwin" {
		wantState = "unavailable"
	}
	if code != 0 || json.Unmarshal([]byte(output), &status) != nil || status.SchemaVersion != 1 || status.Mode != "off" || status.State != wantState {
		t.Fatalf("status not truthful unconfigured Off: %d %s", code, output)
	}
}

func TestWatermarkHookHiddenReceiverRejectsMalformedInvocation(t *testing.T) {
	for _, args := range [][]string{{"__watermark-file-hook"}, {"__watermark-file-hook", "--project", "/unread", "--unexpected"}} {
		if code, output := execVerb(t, args...); code != 1 || !strings.Contains(output, "unavailable") {
			t.Fatalf("malformed receiver invocation accepted: %d %s", code, output)
		}
	}
}
