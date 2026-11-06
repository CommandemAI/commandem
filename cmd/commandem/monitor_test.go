package main

import (
	"encoding/json"
	"github.com/CommandemAI/commandem/internal/monitor"
	"github.com/CommandemAI/commandem/internal/support"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/registry"
)

func TestProjectHasMonitoring(t *testing.T) {
	cases := []struct {
		name string
		cfg  registry.ProjectConfig
		want bool
	}{
		{"none", registry.ProjectConfig{Name: "p"}, false},
		{"legacy health_url", registry.ProjectConfig{Name: "p", HealthURL: "https://x"}, true},
		{"legacy check", registry.ProjectConfig{Name: "p", Checks: []registry.CheckSpec{{URL: "https://x"}}}, true},
		{"env with health_url", registry.ProjectConfig{Name: "p", Environments: []registry.Environment{
			{Name: "staging", HealthURL: "https://staging"},
		}}, true},
		{"env with no checks at all", registry.ProjectConfig{Name: "p", Environments: []registry.Environment{
			{Name: "staging", DeployCommand: "echo x"},
		}}, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := projectHasMonitoring(tc.cfg); got != tc.want {
				t.Errorf("projectHasMonitoring = %v, want %v", got, tc.want)
			}
		})
	}
}

// TestProjectMonitorsFor_Legacy pins the back-compat invariant: a project
// with no declared [[environment]] blocks gets exactly one ProjectMonitor
// entry keyed by its PLAIN name -- byte-identical to before environments
// existed.
func TestProjectMonitorsFor_Legacy(t *testing.T) {
	cfg := registry.ProjectConfig{Name: "legacy", HealthURL: "https://x"}
	pms := projectMonitorsFor([]registry.ProjectConfig{cfg}, "")
	if len(pms) != 1 || pms[0].Name != "legacy" {
		t.Fatalf("projectMonitorsFor = %#v, want one entry keyed \"legacy\"", pms)
	}

	// An --env filter on a legacy (no-environments) project matches nothing.
	if pms := projectMonitorsFor([]registry.ProjectConfig{cfg}, "staging"); len(pms) != 0 {
		t.Errorf("--env staging on a legacy project should match nothing, got %#v", pms)
	}
}

// TestProjectMonitorsFor_Environments pins the namespacing + --env scoping
// contract for a project that HAS declared [[environment]] blocks.
func TestProjectMonitorsFor_Environments(t *testing.T) {
	cfg := registry.ProjectConfig{Name: "multi", Environments: []registry.Environment{
		{Name: "staging", HealthURL: "https://staging"},
		{Name: "production", HealthURL: "https://prod"},
		{Name: "qa", DeployCommand: "echo x"}, // no checks declared -- excluded
	}}

	all := projectMonitorsFor([]registry.ProjectConfig{cfg}, "")
	if len(all) != 2 {
		t.Fatalf("projectMonitorsFor (no filter) = %#v, want 2 (qa has no checks)", all)
	}
	wantKeys := map[string]bool{"multi:staging": true, "multi:production": true}
	for _, pm := range all {
		if !wantKeys[pm.Name] {
			t.Errorf("unexpected key %q", pm.Name)
		}
	}

	staging := projectMonitorsFor([]registry.ProjectConfig{cfg}, "staging")
	if len(staging) != 1 || staging[0].Name != "multi:staging" {
		t.Errorf("--env staging = %#v, want exactly multi:staging", staging)
	}

	// Case-insensitive.
	if got := projectMonitorsFor([]registry.ProjectConfig{cfg}, "STAGING"); len(got) != 1 {
		t.Errorf("--env STAGING should case-insensitively match, got %#v", got)
	}

	if got := projectMonitorsFor([]registry.ProjectConfig{cfg}, "nonexistent"); len(got) != 0 {
		t.Errorf("--env nonexistent should match nothing, got %#v", got)
	}
}

func TestHomeMonitorPollHasNoCheckOrWriteSideEffects(t *testing.T) {
	roleFixture(t, "")
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { calls.Add(1); w.WriteHeader(200) }))
	defer srv.Close()
	cfgs, err := registry.Load()
	if err != nil {
		t.Fatal(err)
	}
	cfg := cfgs[0]
	cfg.HealthURL = srv.URL
	if _, err := registry.Register(cfg); err != nil {
		t.Fatal(err)
	}
	old := time.Now().Add(-time.Hour).UTC().Truncate(time.Second)
	state := monitor.MonitorState{Projects: map[string]monitor.ProjectState{cfg.Name: {CurrentStatus: monitor.StatusDown, LastChecked: old, History: []monitor.HistoryEntry{{Status: monitor.StatusDown, Latency: 23, CheckedAt: old}}}}}
	if err := monitor.SaveState(state); err != nil {
		t.Fatal(err)
	}
	statePath := support.Path("monitor.json")
	before, err := os.ReadFile(statePath)
	if err != nil {
		t.Fatal(err)
	}
	_, src, _, _ := runtime.Caller(0)
	source, err := os.ReadFile(filepath.Join(filepath.Dir(src), "..", "..", "menubar", "Sources", "CommandemMenuBar", "HomeCommandCenter.swift"))
	if err != nil {
		t.Fatal(err)
	}
	// Execute the actual literal argv used by Home's monitor read, not a guessed command.
	part := strings.SplitN(string(source), "private func refreshMonitors()", 2)
	if len(part) != 2 {
		t.Fatal("Home monitor reader missing")
	}
	match := regexp.MustCompile(`fetch\((\["monitor"[^]]*\])`).FindStringSubmatch(part[1])
	if len(match) != 2 {
		t.Fatal("Home monitor argv missing")
	}
	var args []string
	if err := json.Unmarshal([]byte(match[1]), &args); err != nil {
		t.Fatal(err)
	}
	code, out, diag := roleVerb(t, args...)
	after, _ := os.ReadFile(statePath)
	var wire struct {
		Results []monitor.ResultJSON
		Cached  bool
	}
	if err := json.Unmarshal([]byte(out), &wire); err != nil {
		t.Fatal(err, out)
	}
	if code != 0 || calls.Load() != 0 || string(after) != string(before) || !wire.Cached || len(wire.Results) != 1 || wire.Results[0].Status != "down" || wire.Results[0].CheckedAt != old.Format(time.RFC3339) {
		t.Fatalf("Home poll executed checks/replaced evidence: code=%d calls=%d stateChanged=%t wire=%+v stderr=%s", code, calls.Load(), string(after) != string(before), wire, diag)
	}
	// Explicit owner live checks remain available and still update evidence.
	code, _, diag = roleVerb(t, "monitor", "--json")
	if code != 0 || calls.Load() != 1 {
		t.Fatalf("owner live check removed: %d %d %s", code, calls.Load(), diag)
	}
}

func TestCachedMonitorMissingAndBrokenState(t *testing.T) {
	roleFixture(t, "")
	cfgs, err := registry.Load()
	if err != nil {
		t.Fatal(err)
	}
	cfg := cfgs[0]
	cfg.HealthURL = "http://127.0.0.1:1"
	if _, err := registry.Register(cfg); err != nil {
		t.Fatal(err)
	}
	path := support.Path("monitor.json")
	code, out, _ := roleVerb(t, "monitor", "--cached", "--json")
	if code != 0 || !strings.Contains(out, `"status": "unknown"`) || !strings.Contains(out, "no recorded check") {
		t.Fatalf("absence called measured: %d %s", code, out)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("read created state: %v", err)
	}
	for _, raw := range []string{"invalid", `{"schema_version":999}`} {
		if err := os.WriteFile(path, []byte(raw), 0600); err != nil {
			t.Fatal(err)
		}
		code, out, _ = roleVerb(t, "monitor", "--cached", "--json")
		after, _ := os.ReadFile(path)
		if code == 0 || !strings.Contains(out, "source_error") || string(after) != raw {
			t.Fatalf("unreadable state hidden/changed: %d %s %s", code, out, after)
		}
	}
	for _, flags := range [][]string{{"--cached"}, {"--cached", "--json", "--watch"}, {"--cached", "--json", "--history"}} {
		code, _, _ := roleVerb(t, append([]string{"monitor"}, flags...)...)
		if code != 2 {
			t.Fatalf("ambiguous cached mode accepted: %v %d", flags, code)
		}
	}
}
