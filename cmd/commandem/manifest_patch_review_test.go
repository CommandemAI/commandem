package main

import (
	"github.com/CommandemAI/commandem/internal/registry"
	"os"
	"testing"
)

func TestManifestPatchReviewReplacesExplicitMaps(t *testing.T) {
	for _, patch := range []string{`{"roles":{},"roles_tasks":{},"limits":{"windows":{},"near":{"thresholds":{}}}}`, `{"roles":{"worker":"codex"},"roles_tasks":{"docs":"worker"},"limits":{"windows":{"seven_day":"queue"},"near":{"thresholds":{"seven_day":90}}}}`} {
		t.Run(patch, func(t *testing.T) {
			t.Setenv("HOME", t.TempDir())
			dir := roleFixture(t, `run_command = "keep"
[roles]
worker = "claude"
reviewer = "claude"
[roles.tasks]
code = "worker"
[limits]
on_exhausted = "queue"
[limits.windows]
five_hour = "wait"
[limits.near]
action = "queue"
[limits.near.thresholds]
five_hour = 80
`)
			input, err := os.CreateTemp(t.TempDir(), "patch")
			if err != nil {
				t.Fatal(err)
			}
			defer input.Close()
			if _, err = input.WriteString(patch); err != nil {
				t.Fatal(err)
			}
			input.Seek(0, 0)
			old := os.Stdin
			os.Stdin = input
			defer func() { os.Stdin = old }()
			code, _, diag := roleVerb(t, "manifest", "role-fixture", "--write", "--json")
			if code != 0 {
				t.Fatalf("patch exit %d: %s", code, diag)
			}
			got, err := registry.ReadManifestFields(dir)
			if err != nil {
				t.Fatal(err)
			}
			if _, exists := got.Roles["reviewer"]; exists {
				t.Error("explicit roles replacement retained removed reviewer")
			}
			if _, exists := got.RolesTasks["code"]; exists {
				t.Error("explicit task-role replacement retained removed code binding")
			}
			if _, exists := got.Limits.Windows["five_hour"]; exists {
				t.Error("explicit windows replacement retained removed five_hour")
			}
			if _, exists := got.Limits.Near.Thresholds["five_hour"]; exists {
				t.Error("explicit thresholds replacement retained removed five_hour")
			}
			if got.RunCommand != "keep" || got.Limits.OnExhausted != "queue" || got.Limits.Near.Action != "queue" {
				t.Fatalf("omitted fields changed: %+v", got)
			}
			if patch[10] != '}' && got.Roles["worker"] != "codex" {
				t.Error("replacement binding was not delivered")
			}
		})
	}
}
