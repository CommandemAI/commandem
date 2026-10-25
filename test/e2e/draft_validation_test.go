package e2e

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

func runDraftValidationBinary(t *testing.T, home, state, input string, args ...string) (string, string, int) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, binPath, args...)
	cmd.Dir = home
	cmd.Env = append(baseEnv(home), "CFFIXED_USER_HOME="+home, "COMMANDEM_HOME="+state, "COMMANDEM_NO_ROADMAP_AUTOSYNC=1")
	cmd.Stdin = strings.NewReader(input)
	var out, errs strings.Builder
	cmd.Stdout, cmd.Stderr = &out, &errs
	cmd.WaitDelay = time.Second
	err := cmd.Run()
	if ctx.Err() != nil {
		t.Fatal("private draft validation child exceeded its bound")
	}
	if exit, ok := err.(*exec.ExitError); ok {
		return out.String(), errs.String(), exit.ExitCode()
	}
	if err != nil {
		t.Fatal("private draft validation child failed to start or drain")
	}
	return out.String(), errs.String(), 0
}

// The real binary must bypass migration and abandoned-session cleanup only for
// selected validation. Its ordinary preferences command retains both effects.
func TestDraftValidationBinaryReadOnly(t *testing.T) {
	for _, tc := range []struct {
		name  string
		args  []string
		input string
		code  int
		valid bool
	}{
		{"valid_prefs", []string{"prefs", "--validate-stdin", "--json"}, `default_mode = "plan"`, 0, true},
		{"invalid_manifest", []string{"manifest", "--validate-stdin", "--json"}, `name = "DRAFT_PRIVATE_CANARY"
check_command="true"
process_pattern="private"
`, 1, false},
		{"mixed_write", []string{"manifest", "--write", "--validate-stdin", "--json"}, "DRAFT_PRIVATE_CANARY", 2, false},
		{"malformed_selector", []string{"prefs", "--validate-stdin=invalid", "--json"}, "DRAFT_PRIVATE_CANARY", 2, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			home := t.TempDir()
			state := filepath.Join(home, "private-state")
			abandoned := filepath.Join(state, "incognito", "owned-draft-fixture")
			if err := os.MkdirAll(abandoned, 0700); err != nil {
				t.Fatal(err)
			}
			for name, data := range map[string]string{
				"preferences.json": `{"default_mode":"plan"}`,
				".env":             "COMMANDEM_DRAFT_PRIVATE_CANARY=private\n",
				"incognito/owned-draft-fixture/tombstone.json": `{"schema_version":1,"id":"owned-draft-fixture","pid":1073741824,"state":"active"}`,
				"incognito/owned-draft-fixture/sentinel":       "owned synthetic artifact",
			} {
				if err := os.WriteFile(filepath.Join(state, name), []byte(data), 0600); err != nil {
					t.Fatal(err)
				}
			}
			before := explanationFixtureSnapshot(t, home)
			out, errs, code := runDraftValidationBinary(t, home, state, tc.input, tc.args...)
			var got struct {
				SchemaVersion int `json:"schema_version"`
				Validation    struct {
					Valid bool   `json:"valid"`
					Code  string `json:"code"`
				} `json:"validation"`
			}
			if code != tc.code || json.Unmarshal([]byte(out), &got) != nil || got.SchemaVersion != 1 || got.Validation.Valid != tc.valid || got.Validation.Code == "" {
				t.Fatalf("categorical validation result missing: code=%d", code)
			}
			if strings.Contains(out+errs, "DRAFT_PRIVATE_CANARY") || strings.Contains(out+errs, home) {
				t.Fatal("private draft or fixture location leaked")
			}
			if !reflect.DeepEqual(before, explanationFixtureSnapshot(t, home)) {
				t.Fatal("validation ran startup migration/recovery or wrote state")
			}
			if _, _, code := runDraftValidationBinary(t, home, state, "", "prefs", "--json"); code != 0 {
				t.Fatal("ordinary preferences read changed behavior")
			}
			if _, err := os.Stat(filepath.Join(state, "settings.toml")); err != nil {
				t.Fatal("ordinary startup no longer migrates legacy preferences")
			}
			if _, err := os.Lstat(abandoned); !os.IsNotExist(err) {
				t.Fatal("ordinary startup no longer recovers abandoned private state")
			}
		})
	}
}
