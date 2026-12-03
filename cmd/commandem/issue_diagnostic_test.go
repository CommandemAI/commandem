package main

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/injectscan"
)

func TestIssueGitHubFailureSuppressesChildOutputAndNamesNextStep(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX fake gh")
	}
	dir := t.TempDir()
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("COMMANDEM_NO_REDACT", "1")
	t.Setenv("COMMANDEM_TEST_GH_PRIVATE", "fixture-upstream-private-text")
	if err := os.WriteFile(filepath.Join(dir, "gh"), []byte(`#!/bin/sh
case "$1:$2" in
  issue:view|run:view) ;;
  *) exit 97 ;;
esac
case "$COMMANDEM_TEST_GH_MODE" in
  auth) printf '%s\n' 'gh: HTTP 401: Bad credentials' >&2 ;;
  denied) printf '%s\n' 'gh: HTTP 404: object unavailable' >&2 ;;
  success)
    case "$1:$4:$5" in
      issue:--json:number,title,body,url)
        printf '%s\n' '{"number":23,"title":"Fixture title","body":"Fixture body"}' ;;
      run:--json:databaseId,displayTitle,name,conclusion,url)
        printf '%s\n' '{"databaseId":42,"displayTitle":"Fixture run","name":"Check","conclusion":"failure"}' ;;
      run:--json:jobs)
        printf '%s\n' '{"jobs":[{"name":"Fixture job","conclusion":"failure"}]}' ;;
      *) exit 98 ;;
    esac
    exit 0 ;;
  *) exit 98 ;;
esac
printf '%s\n' "$COMMANDEM_TEST_GH_PRIVATE" >&2
printf '%s\n' 'fixture-child-stdout'
exit 1
`), 0o700); err != nil {
		t.Fatal(err)
	}

	fetches := []struct {
		name, input, objectName, title string
		fetch                          func(context.Context, string, string) (string, []injectscan.Finding, error)
	}{
		{"issue", "23", "issue number", "Fixture body", taskFromIssue},
		{"CI", "42", "workflow run ID", "Fixture job", taskFromCIRun},
	}
	for _, tc := range fetches {
		t.Run(tc.name, func(t *testing.T) {
			for _, mode := range []string{"auth", "denied"} {
				t.Run(mode, func(t *testing.T) {
					t.Setenv("COMMANDEM_TEST_GH_MODE", mode)
					task, findings, err := tc.fetch(t.Context(), dir, "fixture-private-argument")
					if err == nil || task != "" || findings != nil {
						t.Fatal("failed gh lookup returned a task or no error")
					}
					detail := err.Error()
					for _, private := range []string{"fixture-upstream-private-text", "fixture-child-stdout", "fixture-private-argument"} {
						if strings.Contains(detail, private) {
							t.Error("diagnostic echoed fixture input or child output")
						}
					}
					if mode == "auth" {
						if !strings.Contains(detail, "gh auth status") {
							t.Error("auth refusal omitted the sign-in check")
						}
					} else if !strings.Contains(detail, tc.objectName) || !strings.Contains(detail, "retry") ||
						strings.Contains(detail, "gh auth status") {
						t.Error("generic refusal omitted the object and retry guidance or misclassified auth")
					}
				})
			}
			t.Setenv("COMMANDEM_TEST_GH_MODE", "success")
			task, _, err := tc.fetch(t.Context(), dir, tc.input)
			if err != nil || !strings.Contains(task, "<<<UNTRUSTED_BEGIN>>>") ||
				!strings.Contains(task, tc.title) {
				t.Error("successful fake gh response did not produce the expected fenced task")
			}
		})
	}
}
