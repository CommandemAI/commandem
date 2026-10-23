package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/CommandemAI/commandem/internal/agentaccount"
	claudesource "github.com/CommandemAI/commandem/internal/sources/claude"
)

// opRouteFixturePrivateClaudeCatalog is opt-in admission for older scheduler
// controls that need a usable local route before they exercise their original
// behavior. It changes no roles or policy, and missing-catalog controls do not
// call it. Signal children invoke it after their own fixture environment reset.
func opRouteFixturePrivateClaudeCatalog(t *testing.T) {
	t.Helper()
	for _, key := range []string{"HOME", "COMMANDEM_HOME"} {
		path := os.Getenv(key)
		info, err := os.Stat(path)
		if !filepath.IsAbs(path) || err != nil || !info.IsDir() {
			t.Fatalf("route fixture requires admitted private %s directory", key)
		}
	}
	home := t.TempDir()
	t.Setenv("CLAUDE_CONFIG_DIR", home)
	levels := []string{"low", "medium", "high", "xhigh", "max"}
	var models []map[string]any
	for _, alias := range []string{"Opus", "Sonnet", "Haiku"} {
		var options []map[string]string
		for _, level := range levels {
			options = append(options, map[string]string{"id": level})
		}
		models = append(models, map[string]any{"short_name": alias, "section": "main", "thinking": map[string]any{"type": "effort", "effort_options": options}})
	}
	raw, err := json.Marshal(map[string]any{"version": 2, "fetchedAt": int64(1791941286198), "catalog": map[string]any{"surface": "cc", "config": map[string]any{"models": models}}})
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(home, "cache", "model-catalog")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "fixture-cc.json"), raw, 0o600); err != nil {
		t.Fatal(err)
	}
	catalog, err := claudesource.ModelsAt(home)
	if err != nil || !reflect.DeepEqual(catalog.Models, []string{"opus", "sonnet", "haiku"}) {
		t.Fatalf("route fixture local catalog readback failed: models=%v err=%v", catalog.Models, err)
	}
	for _, alias := range catalog.Models {
		if !reflect.DeepEqual(catalog.Efforts[alias], levels) {
			t.Fatalf("route fixture effort readback failed for %s", alias)
		}
	}
	profile, err := agentaccount.ResolveInspection("claude", agentaccount.DefaultName)
	if err != nil {
		t.Fatalf("route fixture Profile inspection failed: %v", err)
	}
	actual, err := os.Stat(profile.Home)
	expected, expectedErr := os.Stat(home)
	if err != nil || expectedErr != nil || !os.SameFile(actual, expected) || profile.Name != agentaccount.DefaultName {
		t.Fatal("route fixture inspection did not resolve the exact admitted default home")
	}
}
