package policy

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

// The allowlist: the global key wins; absent, it is seeded from the deploy
// scripts of registered projects; an unreadable policy yields nothing.
func TestSiteDeployProjectsSources(t *testing.T) {
	home := t.TempDir()
	t.Setenv("COMMANDEM_HOME", home)
	t.Setenv("COMMANDEM_SUPPORT_DIR", home)
	siteDeployCache.Lock()
	siteDeployCache.key = ""
	siteDeployCache.Unlock()

	proj := t.TempDir()
	if err := os.WriteFile(filepath.Join(proj, "package.json"), []byte(`{"scripts":{"deploy":"npm run build && wrangler pages deploy ./build --project-name example-account --commit-dirty=true","other":"wrangler pages deploy x"}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(home, "projects"), 0o700); err != nil {
		t.Fatal(err)
	}
	cfg := "name = \"demo\"\nworking_dir = \"" + proj + "\"\n"
	if err := os.WriteFile(filepath.Join(home, "projects", "demo.toml"), []byte(cfg), 0o600); err != nil {
		t.Fatal(err)
	}
	reset := func() { siteDeployCache.Lock(); siteDeployCache.key = ""; siteDeployCache.Unlock() }

	// Registered deploy scripts never feed the gate's allowlist.
	if got := SiteDeployProjects(); len(got) != 0 {
		t.Fatalf("no key must mean no allowlist, got %v", got)
	}
	if got := DiscoverSiteDeployProjects(); !reflect.DeepEqual(got, []string{"example-account"}) {
		t.Fatalf("discovery = %v", got)
	}
	reset()
	if err := os.WriteFile(GlobalPath(), []byte("site_deploy_projects = [\"mine\"]\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := SiteDeployProjects(); !reflect.DeepEqual(got, []string{"mine"}) {
		t.Fatalf("global key = %v", got)
	}
	reset()
	if err := os.WriteFile(GlobalPath(), []byte("site_deploy_projects = [\"-\"]\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := SiteDeployProjects(); len(got) != 0 {
		t.Fatalf("dash only = %v", got)
	}
	reset()
	if err := os.WriteFile(GlobalPath(), []byte("not [valid toml"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := SiteDeployProjects(); len(got) != 0 {
		t.Fatalf("unreadable policy = %v", got)
	}
}
