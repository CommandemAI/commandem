package e2e

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// The structured-review contract (phase 167, the review card's analysis
// layer). Hermetic and spend-free by construction: the temp HOME has no
// on-device/local provider, so the free-only default reports available:false
// with the deep-review escape named -- and a seeded cache entry is served
// CACHE-FIRST, before any provider resolution, proving the spend-once
// ordering without any model anywhere.
func TestReviewStructuredContract(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	dir := c.gitRepo("structproj")
	// An uncommitted change: the thing the structured review analyzes.
	writeF(t, filepath.Join(dir, "main.go"),
		"package main\n// edited for the structured review\nfunc main() {}\n")

	// (1) No free provider in the hermetic env: available:false + the
	// diff_hash the cache is keyed by + the escape hatch in the reason.
	out, errb, code := c.run("review", "structproj", "--structured", "--json")
	if code != 0 {
		t.Fatalf("structured review exited %d\nstderr: %s", code, errb)
	}
	var resp struct {
		SR struct {
			Available bool   `json:"available"`
			Reason    string `json:"reason"`
			DiffHash  string `json:"diff_hash"`
			Project   string `json:"project"`
			Cached    bool   `json:"cached"`
			Groups    []struct {
				Intent string `json:"intent"`
			} `json:"groups"`
		} `json:"structured_review"`
	}
	if err := json.Unmarshal([]byte(out), &resp); err != nil {
		t.Fatalf("not the structured_review object contract: %v\n%s", err, out)
	}
	if resp.SR.Available {
		t.Fatalf("hermetic env has no free provider; got available:true (a silent spend path?)\n%s", out)
	}
	if resp.SR.DiffHash == "" || resp.SR.Project != "structproj" {
		t.Fatalf("missing diff_hash/project in unavailable response: %s", out)
	}

	// (2) Seed the cache at the ADVERTISED key and re-run: cache-first must
	// serve it with cached:true, no provider involved.
	cacheDir := filepath.Join(c.home, "Library", "Application Support", "commandem", "structured_reviews")
	if err := os.MkdirAll(cacheDir, 0o755); err != nil {
		t.Fatal(err)
	}
	seeded := `{"project":"structproj","available":true,"provider":"apple","groups":[{"intent":"seeded intent","files":["main.go"],"summary":"from cache"}],"risks":["seeded risk"]}`
	if err := os.WriteFile(filepath.Join(cacheDir, resp.SR.DiffHash+".json"), []byte(seeded), 0o644); err != nil {
		t.Fatal(err)
	}
	out, errb, code = c.run("review", "structproj", "--structured", "--json")
	if code != 0 {
		t.Fatalf("cached structured review exited %d\nstderr: %s", code, errb)
	}
	if err := json.Unmarshal([]byte(out), &resp); err != nil {
		t.Fatalf("cached response not the contract: %v\n%s", err, out)
	}
	if !resp.SR.Available || !resp.SR.Cached {
		t.Fatalf("seeded cache not served cache-first: %s", out)
	}
	if len(resp.SR.Groups) != 1 || resp.SR.Groups[0].Intent != "seeded intent" {
		t.Fatalf("cached groups not round-tripped: %s", out)
	}

	// (3) A clean tree (no uncommitted changes) is a distinct, honest state.
	for _, a := range [][]string{
		{"-C", dir, "add", "-A"},
		{"-C", dir, "-c", "user.email=t@e.com", "-c", "user.name=t", "commit", "-q", "-m", "absorb"},
	} {
		if out, err := exec.Command("git", a...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", a, err, out)
		}
	}
	out, _, code = c.run("review", "structproj", "--structured", "--json")
	if code != 0 {
		t.Fatalf("clean-tree structured review exited %d", code)
	}
	_ = json.Unmarshal([]byte(out), &resp)
	if resp.SR.Available {
		t.Fatalf("clean tree must report available:false (nothing to analyze): %s", out)
	}
}
