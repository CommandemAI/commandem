package main

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/buildtimeout"
)

func TestSwiftGeneratorSelectionCLI(t *testing.T) {
	// 2 minutes on an idle machine; buildtimeout.Timeout stretches it under
	// load so machine contention (many parallel agent lanes compiling) can't
	// convert a healthy, still-progressing `go build` into a false "killed"
	// failure -- the same class of fixed-deadline false failure fixed in
	// cmd/commandem's activity_news_test.go (see internal/buildtimeout's doc
	// comment for the measured incident).
	ctx, cancel := context.WithTimeout(context.Background(), buildtimeout.Timeout(2*time.Minute))
	defer cancel()
	binary := filepath.Join(t.TempDir(), "gen")
	build := exec.CommandContext(ctx, "go", "build", "-o", binary, ".")
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build generator: %v %s", err, out)
	}
	run := func(args ...string) ([]byte, error) {
		t.Helper()
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		return exec.CommandContext(ctx, binary, args...).CombinedOutput()
	}
	for _, tc := range []struct {
		name string
		args []string
	}{
		{"missing", []string{"-lang", "swift"}},
		{"empty", []string{"-lang", "swift", "-payloads", ""}},
		{"duplicate", []string{"-lang", "swift", "-payloads", "project_news,project_news"}},
		{"unknown", []string{"-lang", "swift", "-payloads", "does_not_exist"}},
		{"unsupported", []string{"-lang", "swift", "-payloads", "project_news,status"}},
		{"empty_member", []string{"-lang", "swift", "-payloads", "project_news,"}},
		{"schema_selector", []string{"-payloads", "project_news"}},
		{"csharp_selector", []string{"-lang", "csharp", "-payloads", "project_news"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			absent := filepath.Join(root, "absent")
			args := append(append([]string{}, tc.args...), "-out", absent)
			if out, err := run(args...); err == nil {
				t.Fatalf("invalid selection accepted: %s", out)
			}
			if _, err := os.Stat(absent); !os.IsNotExist(err) {
				t.Fatal("refusal created output directory", err)
			}
			existing := filepath.Join(root, "existing")
			if err := os.Mkdir(existing, 0700); err != nil {
				t.Fatal(err)
			}
			sentinel := filepath.Join(existing, "sentinel")
			if err := os.WriteFile(sentinel, []byte("unchanged"), 0600); err != nil {
				t.Fatal(err)
			}
			args = append(append([]string{}, tc.args...), "-out", existing)
			if out, err := run(args...); err == nil {
				t.Fatalf("invalid selection accepted with existing output: %s", out)
			}
			entries, err := os.ReadDir(existing)
			if err != nil || len(entries) != 1 {
				t.Fatal("refusal mutated output", err)
			}
			got, err := os.ReadFile(sentinel)
			if err != nil || !bytes.Equal(got, []byte("unchanged")) {
				t.Fatal("refusal changed sentinel")
			}
		})
	}
	for _, tc := range []struct {
		name  string
		args  []string
		want  string
		count int
	}{
		{"swift", []string{"-lang", "swift", "-payloads", "project_news,project_news_unavailable"}, "ProjectNews.g.swift", 2},
		{"single", []string{"-lang", "swift", "-payloads", "project_news_unavailable"}, "ProjectNewsUnavailable.g.swift", 1},
		{"default", nil, "project_news.v1.json", 0},
		{"schema", []string{"-lang", "schema"}, "project_news.v1.json", 0},
		{"csharp", []string{"-lang", "csharp"}, "ProjectNews.g.cs", 0},
		{"catalog_default", nil, "agent_catalog.v1.json", 0},
		{"catalog_schema", []string{"-lang", "schema"}, "agent_catalog.v1.json", 0},
		{"catalog_csharp", []string{"-lang", "csharp"}, "AgentCatalog.g.cs", 0},
		{"catalog_swift", []string{"-lang", "swift", "-payloads", "agent_catalog"}, "AgentCatalog.g.swift", 1},
		{"catalog_selected_swift", []string{"-lang", "swift", "-payloads", "agent_catalog,project_news,project_news_unavailable"}, "AgentCatalog.g.swift", 3},
	} {
		t.Run(tc.name, func(t *testing.T) {
			out := filepath.Join(t.TempDir(), "generated")
			args := append(append([]string{}, tc.args...), "-out", out)
			if log, err := run(args...); err != nil {
				t.Fatalf("healthy generation: %v %s", err, log)
			}
			if _, err := os.Stat(filepath.Join(out, tc.want)); err != nil {
				t.Fatal(err)
			}
			if tc.count > 0 {
				entries, err := os.ReadDir(out)
				if err != nil || len(entries) != tc.count {
					t.Fatal("unexpected output set", err)
				}
			}
		})
	}
}
