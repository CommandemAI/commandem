package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/CommandemAI/commandem/internal/registry"
)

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
