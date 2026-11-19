package agents

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/policy"
)

func watermarkSettings(t *testing.T, args []string) map[string]json.RawMessage {
	t.Helper()
	for i := 0; i+1 < len(args); i++ {
		if args[i] == "--settings" {
			var m map[string]json.RawMessage
			if err := json.Unmarshal([]byte(args[i+1]), &m); err != nil {
				t.Fatal(err)
			}
			return m
		}
	}
	t.Fatal("WATERMARK_ADDON_MISSING: no settings contribution")
	return nil
}

func TestWatermarkHookDisabledPreservesArguments(t *testing.T) {
	args := []string{"-p", "--settings", "user-owned-settings.json"}
	got, err := watermarkHookArgs(args, "")
	if err != nil || !reflect.DeepEqual(got, args) {
		t.Fatalf("disabled addon changed argv: %v %v", got, err)
	}
}

func TestWatermarkHookDoesNotManufactureApproval(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	base := chatArgs(policy.EffectiveFor(""), "default", "", false, "", "", "", false, false, AutonomyStandard)
	saved := append([]string(nil), base...)
	got, err := watermarkHookArgs(base, "'/owned/commandem' __watermark-file-hook --project '/owned/project'")
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(base, saved) {
		t.Fatal("addon mutated caller argv")
	}
	var without []string
	for i := 0; i < len(got); i++ {
		if got[i] == "--settings" {
			i++
			continue
		}
		without = append(without, got[i])
	}
	if !reflect.DeepEqual(without, base) {
		t.Fatalf("permission argv changed: %v", got)
	}
	var hooks map[string]json.RawMessage
	if err := json.Unmarshal(watermarkSettings(t, got)["hooks"], &hooks); err != nil {
		t.Fatal(err)
	}
	if len(hooks["PreToolUse"]) != 0 || !strings.Contains(string(hooks["PostToolUse"]), "Write|Edit|MultiEdit|NotebookEdit") {
		t.Fatal("post-write addon absent or approval fabricated")
	}
}

func TestWatermarkHookPreservesForeignSettingsAndTier(t *testing.T) {
	settings := `{"foreign":{"exact":9007199254740993},"hooks":{"PreToolUse":[{"matcher":"Write","hooks":[{"type":"command","command":"owned-tier-hook"}]}],"PostToolUse":[{"matcher":"Other","hooks":[{"type":"command","command":"foreign-hook"}]}],"Stop":[{"hooks":[]}]}}`
	base := []string{"-p", "--settings", settings}
	saved := append([]string(nil), base...)
	got, err := watermarkHookArgs(base, "owned-watermark-hook")
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(base, saved) {
		t.Fatal("addon mutated original settings")
	}
	m := watermarkSettings(t, got)
	if !strings.Contains(string(m["foreign"]), "9007199254740993") {
		t.Fatal("foreign numeric value changed")
	}
	var hooks map[string]json.RawMessage
	if err := json.Unmarshal(m["hooks"], &hooks); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(hooks["PreToolUse"]), "owned-tier-hook") || string(hooks["Stop"]) != `[{"hooks":[]}]` {
		t.Fatal("unrelated hooks changed")
	}
	var post []json.RawMessage
	if err := json.Unmarshal(hooks["PostToolUse"], &post); err != nil {
		t.Fatal(err)
	}
	if len(post) != 2 || !strings.Contains(string(post[0]), "foreign-hook") || !strings.Contains(string(post[1]), "owned-watermark-hook") {
		t.Fatalf("WATERMARK_FOREIGN_COMPOSITION: %s", hooks["PostToolUse"])
	}
}

func TestWatermarkHookRefusesAmbiguousSettings(t *testing.T) {
	for _, raw := range []string{`not-json`, `null`, `[]`, `{"hooks":null}`, `{"hooks":{"PostToolUse":{}}}`, `{"hooks":{},"hooks":{}}`, `{"hooks":{"Stop":[],"Stop":[]}}`} {
		t.Run(raw, func(t *testing.T) {
			args := []string{"-p", "--settings", raw}
			old := append([]string(nil), args...)
			if _, err := watermarkHookArgs(args, "owned-watermark-hook"); err == nil {
				t.Fatal("WATERMARK_AMBIGUOUS_SETTINGS_ACCEPTED")
			}
			if !reflect.DeepEqual(args, old) {
				t.Fatal("invalid settings mutated")
			}
		})
	}
	if _, err := watermarkHookArgs([]string{"--settings", `{}`, "--settings", `{}`}, "owned-watermark-hook"); err == nil {
		t.Fatal("duplicate settings options accepted")
	}
}
