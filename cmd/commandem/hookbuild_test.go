package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/registry"
)

func TestPostCommitMenubarWorkerSurvivesHarnessAndRetriesPending(t *testing.T) {
	hook, err := os.ReadFile(filepath.Join("..", "..", "scripts", "git-hooks", "post-commit"))
	if err != nil {
		t.Fatal(err)
	}
	worker, err := os.ReadFile(filepath.Join("..", "..", "scripts", "git-hooks", "menubar-build-worker.sh"))
	if err != nil {
		t.Fatal(err)
	}
	h := string(hook)
	w := string(worker)
	for _, contract := range []string{
		`pending_retry=1`,
		`sha="$pending_sha"`,
		`launchctl submit -l "$label"`,
		`cp "$root/scripts/git-hooks/menubar-build-worker.sh" "$worker"`,
		`"$HOME" "$label"`,
	} {
		if !strings.Contains(h, contract) {
			t.Fatalf("post-commit hook lost durable worker contract %q", contract)
		}
	}
	for _, contract := range []string{
		`echo "$$" > "$lockdir/pid"`,
		`git -C "$buildtree" checkout --detach -q "$sha"`,
		`echo "$sha" > "$pending"`,
		`[ "$#" -eq 10 ]`,
		`launchctl remove "$label"`,
	} {
		if !strings.Contains(w, contract) {
			t.Fatalf("menubar worker lost recovery contract %q", contract)
		}
	}
	if strings.Contains(w, "rebuilt + installed") {
		t.Fatal("menubar worker must not duplicate build.sh's successful-install notification")
	}
}

func TestParseHookBuildFailure(t *testing.T) {
	data := "sha=c823d83d65ab\nat=2026-09-27T07:31:00Z\nreason=build.sh failed (exit 1)\nlog=/x/menubar-build.log\n---\nerror: input file was modified\nsha=NOT-THIS\n"
	f := parseHookBuildFailure(data)
	if f.SHA != "c823d83d65ab" || f.At != "2026-09-27T07:31:00Z" || f.Reason != "build.sh failed (exit 1)" || f.Log != "/x/menubar-build.log" {
		t.Fatalf("parsed %+v", f)
	}
}

func TestParseHookBuildFailureTolerant(t *testing.T) {
	f := parseHookBuildFailure("garbage\n\n=\nreason=x")
	if f.Reason != "x" || f.SHA != "" {
		t.Fatalf("parsed %+v", f)
	}
}

func TestSweepHookBuildFailuresOnePerMarker(t *testing.T) {
	dir := t.TempDir()
	marker := filepath.Join(dir, "menubar-build.failed")
	os.WriteFile(marker, []byte("sha=abc\nreason=r\n"), 0o644)
	projects := []registry.ProjectConfig{
		{Name: "Commandem", WorkingDir: "/a"},
		{Name: "Commandem-opus3", WorkingDir: "/b"},
		{Name: "Other", WorkingDir: "/c"},
	}
	got := sweepHookBuildFailuresWith(projects, func(wd string) string {
		if wd == "/c" {
			return ""
		}
		return marker // both workbenches share one repo
	})
	if len(got) != 1 || got[0].Project != "Commandem" || got[0].SHA != "abc" {
		t.Fatalf("got %+v", got)
	}
}
