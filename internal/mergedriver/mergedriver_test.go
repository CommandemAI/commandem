package mergedriver

import (
	"os"
	"path/filepath"
	"runtime/debug"
	"strings"
	"testing"
)

func TestMergeRoadmapAppendAndConflict(t *testing.T) {
	const base = "[[mission]]\nid = \"m-a64020cd\"\ntitle = \"Original\"\n"
	const comment = "\n  [[mission.comment]]\n  text = \"Keep this comment\"\n"
	const missions = "\n[[mission]]\nid = \"m-b84cffa0\"\ntitle = \"First\"\n\n[[mission]]\nid = \"m-54747e22\"\ntitle = \"Second\"\n"
	const campaign = "\n[[campaign]]\nid = \"c-new\"\ntitle = \"New campaign\"\n"
	for _, tc := range []struct {
		name, ours, theirs string
		want               string
	}{
		{"comment and missions", base + comment, base + missions, base + comment + missions},
		{"swapped sides", base + missions, base + comment, base + comment + missions},
		{"comment and campaign", base + comment, base + campaign, base + comment + campaign},
		{"two comments", base + comment, base + strings.Replace(comment, "Keep this comment", "Another comment", 1), base + strings.Replace(comment, "Keep this comment", "Another comment", 1) + comment},
		{"same field", strings.Replace(base, "Original", "Ours", 1), strings.Replace(base, "Original", "Theirs", 1), ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			write := func(name, content string) string {
				t.Helper()
				path := filepath.Join(dir, name)
				if err := os.WriteFile(path, []byte(content), 0600); err != nil {
					t.Fatal(err)
				}
				return path
			}
			ours := write("ours", tc.ours)
			merged, err := MergeRoadmap(write("base", base), ours, write("theirs", tc.theirs))
			got, readErr := os.ReadFile(ours)
			if err != nil || readErr != nil {
				t.Fatalf("merge error = %v, read error = %v", err, readErr)
			}
			if tc.want == "" {
				if merged || !strings.Contains(string(got), "<<<<<<< ours") {
					t.Fatalf("field conflict unexpectedly resolved: %s", got)
				}
			} else if !merged || strings.TrimSpace(string(got)) != strings.TrimSpace(tc.want) {
				t.Fatalf("merged = %t, got:\n%s\nwant:\n%s", merged, got, tc.want)
			}
		})
	}
}

func TestMergeRoadmapRefusesStaleLayoutWithoutMarkers(t *testing.T) {
	const base = "name = \"Fixture\"\n\n# >>> commandem roadmap >>>\n[[mission]]\nid = \"m-00000001\"\ntitle = \"Base\"\n# <<< commandem roadmap <<<\n"
	const split = "manifest_schema = 2\nname = \"Fixture\"\n"
	stale := strings.Replace(base, "title = \"Base\"", "title = \"Lane change\"", 1)
	for _, inputs := range []struct{ name, ours, theirs string }{
		{"split target", split, stale},
		{"split incoming", stale, split},
	} {
		t.Run(inputs.name, func(t *testing.T) {
			dir := t.TempDir()
			write := func(name, content string) string {
				t.Helper()
				path := filepath.Join(dir, name)
				if err := os.WriteFile(path, []byte(content), 0600); err != nil {
					t.Fatal(err)
				}
				return path
			}
			ours := write("ours", inputs.ours)
			merged, err := MergeRoadmap(write("base", base), ours, write("theirs", inputs.theirs))
			got, readErr := os.ReadFile(ours)
			if merged || err == nil || !strings.Contains(err.Error(), "roadmap port") || readErr != nil || string(got) != split {
				t.Fatalf("merged=%t error=%v read=%v result=%q", merged, err, readErr, got)
			}
		})
	}
}

func TestCleanSourceMatchRequiresTwoCleanGitRevisions(t *testing.T) {
	build := func(vcs, rev, dirty string) *debug.BuildInfo {
		return &debug.BuildInfo{Settings: []debug.BuildSetting{
			{Key: "vcs", Value: vcs},
			{Key: "vcs.revision", Value: rev},
			{Key: "vcs.modified", Value: dirty},
		}}
	}
	current := build("git", "current", "false")
	for _, tc := range []struct {
		name      string
		candidate *debug.BuildInfo
		want      bool
	}{
		{"same clean revision", build("git", "current", "false"), true},
		{"older clean revision", build("git", "older", "false"), false},
		{"dirty same revision", build("git", "current", "true"), false},
		{"missing dirtiness", build("git", "current", ""), false},
		{"no git provenance", build("", "current", "false"), false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := sameCleanSource(current, tc.candidate); got != tc.want {
				t.Fatalf("sameCleanSource = %v, want %v", got, tc.want)
			}
		})
	}
}
