package snapshot

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"sort"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/cache"
	"github.com/CommandemAI/commandem/internal/project"
	"github.com/CommandemAI/commandem/internal/support"
	"github.com/CommandemAI/commandem/internal/workspace"
)

// This is verification of the existing persisted-scope contract, not a new
// product defect or a stream/UI timing claim. Two fresh fetches share one
// process, context and registry; only the persisted active marker changes.
func TestFetchFreshWithOptionsRereadsPersistedWorkspaceBetweenCalls(t *testing.T) {
	root := t.TempDir()
	home := filepath.Join(root, "home")
	supportDir := filepath.Join(root, "support")
	emptyBin := filepath.Join(root, "empty-bin")
	for _, dir := range []string{home, supportDir, emptyBin,
		filepath.Join(home, ".claude"), filepath.Join(home, ".codex"), filepath.Join(home, ".gemini")} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatalf("create isolated fixture directory: %v", err)
		}
	}
	// Empty local account registries and profile roots prevent history reads
	// from inheriting an owner profile. Empty PATH makes git/gh/pgrep lookups
	// fail without running a subprocess; no fake provider or socket is used.
	for key, value := range map[string]string{
		"HOME":                     home,
		"USERPROFILE":              home,
		"COMMANDEM_HOME":           supportDir,
		"POLARIS_HOME":             supportDir,
		"COMMANDEM_SUPPORT_DIR":    supportDir,
		"POLARIS_SUPPORT_DIR":      supportDir,
		"CLAUDE_CONFIG_DIR":        filepath.Join(home, ".claude"),
		"CODEX_HOME":               filepath.Join(home, ".codex"),
		"GEMINI_CLI_HOME":          home,
		"COMMANDEM_WORKSPACE":      "",
		"COMMANDEM_ALL_WORKSPACES": "",
		"PATH":                     emptyBin,
	} {
		t.Setenv(key, value)
	}
	if got := support.Dir(); got != supportDir {
		t.Fatalf("fixture support isolation not delivered: got %q, want %q", got, supportDir)
	}
	if got, err := os.UserHomeDir(); err != nil || got != home {
		t.Fatalf("fixture home isolation not delivered: got %q, err %v", got, err)
	}
	for _, binary := range []string{"git", "gh", "pgrep"} {
		if _, err := exec.LookPath(binary); err == nil {
			t.Fatalf("fixture empty PATH unexpectedly resolves %s", binary)
		}
	}
	// Fetch's lazy activity singletons otherwise retain roots from whichever
	// package test first populated them. Do not reuse them across fixtures.
	resetAgentActivityCachesForTest()
	t.Cleanup(resetAgentActivityCachesForTest)

	allNames := []string{"SyntheticAlpha", "SyntheticBeta"}
	for _, name := range allNames {
		dir := filepath.Join(home, "projects", name)
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatalf("create empty non-git project: %v", err)
		}
		registerProject(t, name, dir)
	}
	expectedScopes := []workspace.Workspace{
		{Name: "scope-a", Projects: []string{"SyntheticAlpha"}},
		{Name: "scope-b", Projects: []string{"SyntheticBeta"}},
	}
	for _, scope := range expectedScopes {
		if err := workspace.Create(scope); err != nil {
			t.Fatalf("create synthetic workspace %s: %v", scope.Name, err)
		}
	}
	projectNames := func(items []project.Project) []string {
		names := make([]string, 0, len(items))
		for _, item := range items {
			names = append(names, item.Name)
		}
		sort.Strings(names)
		return names
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	opts := Options{}
	for _, phase := range []struct {
		workspaceName string
		member        string
		nonmember     string
	}{
		{workspaceName: "scope-a", member: "SyntheticAlpha", nonmember: "SyntheticBeta"},
		{workspaceName: "scope-b", member: "SyntheticBeta", nonmember: "SyntheticAlpha"},
	} {
		if err := workspace.SetActive(phase.workspaceName); err != nil {
			t.Fatalf("persist %s: %v", phase.workspaceName, err)
		}
		scopes, active, err := workspace.List()
		if err != nil || active != phase.workspaceName {
			t.Fatalf("persisted selection not delivered: active %q, err %v, want %q", active, err, phase.workspaceName)
		}
		if !reflect.DeepEqual(scopes, expectedScopes) {
			t.Fatalf("persisted workspace definitions = %+v, want exact names and members %+v", scopes, expectedScopes)
		}
		if active := workspace.ActiveName(); active != phase.workspaceName {
			t.Fatalf("effective selection not delivered: got %q, want %q", active, phase.workspaceName)
		}
		// No cache invalidation, singleton reset, environment change or process
		// restart occurs between A and B. Exercise the actual fresh pipeline.
		snap, err := FetchFreshWithOptions(ctx, opts)
		if err != nil {
			t.Fatalf("fresh fetch for %s: %v", phase.workspaceName, err)
		}
		if snap == nil {
			t.Fatalf("fresh fetch for %s returned no snapshot", phase.workspaceName)
		}
		got := projectNames(snap.Projects)
		if !reflect.DeepEqual(got, []string{phase.member}) {
			t.Fatalf("fresh scope %s = %v, want only %s; reject stale or out-of-scope %s",
				phase.workspaceName, got, phase.member, phase.nonmember)
		}
		// Cache the full registry before applying view scope. In particular,
		// A's fetch must not destroy B's cached row, and vice versa.
		cached := cache.Read(time.Minute)
		if cached == nil {
			t.Fatalf("fresh fetch for %s did not write its isolated cache", phase.workspaceName)
		}
		if got := projectNames(cached.Projects); !reflect.DeepEqual(got, allNames) {
			t.Fatalf("full cache after %s = %v, want %v", phase.workspaceName, got, allNames)
		}
		t.Logf("persisted=%s scoped=%v full_cache=%v", phase.workspaceName, got, projectNames(cached.Projects))
	}
}
