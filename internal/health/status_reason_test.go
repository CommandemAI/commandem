package health

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/registry"
)

func TestHealthReasonsKeepWireStatuses(t *testing.T) {
	dir := t.TempDir()
	script := filepath.Join(dir, "scripts", "git-hooks", "background-suite.sh")
	if err := os.MkdirAll(filepath.Dir(script), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(script, []byte("#!/bin/sh\n"), 0600); err != nil {
		t.Fatal(err)
	}
	ledger := filepath.Join(dir, "suite.json")
	writeLedger := func(body string) {
		t.Helper()
		if err := os.WriteFile(ledger, []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
	}
	now := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	writeLedger(`{"last_green":{"at":"2026-12-05T10:00:00Z"}}`)
	stale := checkFullSuiteAt(dir, ledger, now)
	writeLedger(`{"last_run":{"result":"fail","at":"2026-12-10T11:00:00Z"}}`)
	broken := checkFullSuiteAt(dir, ledger, now)
	for _, tc := range []struct {
		result Result
		status Status
		reason string
	}{
		{checkTestDirectory(dir), StatusSkip, "not_configured"},
		{checkLinterConfigured(dir), StatusSkip, "not_configured"},
		{stale, StatusSkip, "stale"},
		{broken, StatusFail, ""},
	} {
		raw, err := json.Marshal(tc.result)
		if err != nil {
			t.Fatal(err)
		}
		var wire struct {
			Status Status `json:"status"`
			Reason string `json:"status_reason"`
		}
		if err := json.Unmarshal(raw, &wire); err != nil {
			t.Fatal(err)
		}
		if wire.Status != tc.status || wire.Reason != tc.reason {
			t.Errorf("%s: got %s, want status %q and reason %q", tc.result.Name, raw, tc.status, tc.reason)
		}
	}
}

func TestHealthScopesCheckoutChecks(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	dir := t.TempDir()
	for name, body := range map[string]string{
		"go.mod":         "module github.com/CommandemAI/commandem\n",
		"commandem.toml": "name='fixture'\n[[experiment]]\nname='study'\nmetric='pass'\narms=['a','b']\n",
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
	}
	checks := func(config registry.ProjectConfig) map[string]Result {
		t.Helper()
		results := map[string]Result{}
		for _, check := range RunProjectChecks(config).Checks {
			results[check.Name] = check
		}
		return results
	}
	config := registry.ProjectConfig{Name: "Commandem", WorkingDir: dir}
	base := checks(config)
	if base["research_reproducibility/study"].Status != StatusFail || base["roadmap_push_binding"].Name == "" {
		t.Fatalf("primary must audit its experiment and hooks: %+v", base)
	}
	config.Tags = []string{"agent-worktree"}
	for name := range checks(config) {
		if strings.HasPrefix(name, "research_reproducibility") || name == "roadmap_push_binding" || name == "memory_capture_hook" || name == "ticket_stamp_hook" {
			t.Errorf("workbench duplicated checkout check %q", name)
		}
	}
}

func TestHealthAuditsConfiguredOrPresentHooksOutsideCommandem(t *testing.T) {
	for _, tc := range []struct {
		name     string
		manifest string
		settings string
		hook     string
		want     Status
	}{
		{name: "absent and unconfigured", want: StatusSkip},
		{name: "manifest enabled", manifest: "\n[hooks]\nroadmap_push_binding=true\n", want: StatusFail},
		{name: "fleet enabled alone is not installed", settings: "[hooks]\nroadmap_push_binding=true\n", want: StatusSkip},
		{name: "existing outdated", hook: "#!/bin/sh\n# " + prePushMarker + "\n", want: StatusFail},
		{name: "existing current", hook: prePushHookScript, want: StatusPass},
		{name: "foreign hook", hook: "#!/bin/sh\nexit 0\n", want: StatusFail},
	} {
		t.Run(tc.name, func(t *testing.T) {
			support := t.TempDir()
			t.Setenv("COMMANDEM_HOME", support)
			dir := t.TempDir()
			hooks := filepath.Join(dir, ".git", "hooks")
			if err := os.MkdirAll(hooks, 0700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(dir, "commandem.toml"), []byte("name='fixture'\n"+tc.manifest), 0600); err != nil {
				t.Fatal(err)
			}
			if tc.settings != "" {
				if err := os.WriteFile(filepath.Join(support, "settings.toml"), []byte(tc.settings), 0600); err != nil {
					t.Fatal(err)
				}
			}
			if tc.hook != "" {
				if err := os.WriteFile(filepath.Join(hooks, "pre-push"), []byte(tc.hook), 0700); err != nil {
					t.Fatal(err)
				}
			}
			var got Result
			for _, row := range checkManagedHooks(dir, false, nil) {
				if row.Name == "roadmap_push_binding" {
					got = row
				}
			}
			if got.Status != tc.want {
				t.Errorf("managed pre-push check = %+v, want %s", got, tc.want)
			}
			if tc.want == StatusSkip && got.StatusReason != ReasonNotConfigured {
				t.Errorf("missing unconfigured hook must be informational: %+v", got)
			}
		})
	}
}
