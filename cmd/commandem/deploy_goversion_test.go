package main

import (
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"testing"
)

// TestDeployDockerfilesMatchGoMod: every deploy image must build with a Go at
// least as new as go.mod's `go` directive. Trigger (2026-09-24, the first
// Outpost rehearsal): deploy/node and deploy/registry both pinned
// golang:1.25 after go.mod moved to 1.26, and the official golang images set
// GOTOOLCHAIN=local, so `docker compose up --build` failed at
// `go mod download` ("go.mod requires go >= 1.26.0 (running go 1.25.14)").
// CI never saw it -- it reads go-version-file: go.mod -- so the documented
// self-host path was broken with every check green.
func TestDeployDockerfilesMatchGoMod(t *testing.T) {
	root := filepath.Join("..", "..")
	mod, err := os.ReadFile(filepath.Join(root, "go.mod"))
	if err != nil {
		t.Fatal(err)
	}
	m := regexp.MustCompile(`(?m)^go (\d+)\.(\d+)`).FindSubmatch(mod)
	if m == nil {
		t.Fatal("no go directive in go.mod")
	}
	want := [2]int{atoi(t, m[1]), atoi(t, m[2])}
	files, _ := filepath.Glob(filepath.Join(root, "deploy", "*", "Dockerfile"))
	if len(files) == 0 {
		if _, err := os.Stat(filepath.Join(root, "deploy")); os.IsNotExist(err) {
			t.Skip("requires deploy/, the private registry deployment config withheld from the public export")
		}
		t.Fatal("no deploy Dockerfiles found; the glob is stale")
	}
	from := regexp.MustCompile(`(?m)^FROM golang:(\d+)\.(\d+)`)
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		for _, g := range from.FindAllSubmatch(b, -1) {
			got := [2]int{atoi(t, g[1]), atoi(t, g[2])}
			if got[0] < want[0] || (got[0] == want[0] && got[1] < want[1]) {
				t.Errorf("%s builds with golang:%d.%d but go.mod requires go %d.%d (GOTOOLCHAIN=local in the image, so the build fails)",
					f, got[0], got[1], want[0], want[1])
			}
		}
	}
}

func atoi(t *testing.T, b []byte) int {
	t.Helper()
	n, err := strconv.Atoi(string(b))
	if err != nil {
		t.Fatal(err)
	}
	return n
}
