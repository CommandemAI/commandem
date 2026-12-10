package policy

import (
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/CommandemAI/commandem/internal/registry"
)

// SiteDeployProjects is the allowlist of the owner's own Cloudflare Pages
// projects (owner decision 2026-12-10: "allow my site deploys through without
// prompting"). A `wrangler pages deploy --project-name X` with X on this list
// does not card outside Ask mode; the gate discloses it in the audit log.
//
// The only source is the global policy.toml key `site_deploy_projects` (a
// project file never counts, so a repository cannot widen it). Absent, empty
// or unreadable means no allowlist: every deploy keeps carding. Nothing is
// seeded from project scripts at run time, because an agent that can edit a
// deploy script could then add its own target; DiscoverSiteDeployProjects is
// a one-shot helper whose output the owner confirms before writing the key.
func SiteDeployProjects() []string {
	key := GlobalPath()
	siteDeployCache.Lock()
	defer siteDeployCache.Unlock()
	if siteDeployCache.key == key && time.Since(siteDeployCache.at) < 30*time.Second {
		return siteDeployCache.list
	}
	var list []string
	if g := LoadGlobal(); g.readErr == nil {
		for _, n := range g.SiteDeployProjects {
			if n = strings.TrimSpace(n); n != "" && n != "-" {
				list = append(list, n)
			}
		}
	}
	siteDeployCache.key, siteDeployCache.at, siteDeployCache.list = key, time.Now(), list
	return list
}

var siteDeployCache struct {
	sync.Mutex
	key  string
	at   time.Time
	list []string
}

var pagesDeployProject = regexp.MustCompile(`wrangler\s+pages\s+(?:deploy|publish)\b[^\n"]*?--project-name[ =]([A-Za-z0-9][A-Za-z0-9._-]*)`)

// DiscoverSiteDeployProjects reads the deploy scripts of the registered
// projects once and returns the `--project-name` values it finds. The gate
// never calls it; it exists so the owner can confirm a list before it is
// written into the global policy.toml.
func DiscoverSiteDeployProjects() []string {
	cfgs, _ := registry.Load()
	seen := map[string]bool{}
	for _, c := range cfgs {
		if c.WorkingDir == "" {
			continue
		}
		files := []string{filepath.Join(c.WorkingDir, "package.json"), filepath.Join(c.WorkingDir, "Makefile")}
		if ents, err := os.ReadDir(filepath.Join(c.WorkingDir, "scripts")); err == nil {
			for _, e := range ents {
				if !e.IsDir() {
					files = append(files, filepath.Join(c.WorkingDir, "scripts", e.Name()))
				}
			}
		}
		for _, f := range files {
			fi, err := os.Stat(f)
			if err != nil || fi.Size() > 256*1024 {
				continue
			}
			b, err := os.ReadFile(f)
			if err != nil {
				continue
			}
			for _, m := range pagesDeployProject.FindAllStringSubmatch(string(b), -1) {
				seen[strings.ToLower(m[1])] = true
			}
		}
	}
	var out []string
	for n := range seen {
		out = append(out, n)
	}
	sort.Strings(out)
	return out
}

// ResetSiteDeployCacheForTest drops the cached allowlist so a test that
// rewrites policy.toml sees the new file.
func ResetSiteDeployCacheForTest() {
	siteDeployCache.Lock()
	siteDeployCache.key = ""
	siteDeployCache.Unlock()
}
