package brief

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestAutoBriefRemoteVisibility(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	t.Setenv("COMMANDEM_AGENT_RUN", "")
	t.Setenv("COMMANDEM_PLUGIN", "")
	root, bin := t.TempDir(), t.TempDir()
	t.Setenv("PATH", bin+":/usr/bin:/bin")
	git := func(args ...string) {
		t.Helper()
		if out, err := exec.Command("git", append([]string{"-C", root}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v: %s", args, err, out)
		}
	}
	git("init", "-q", "--template="+t.TempDir())
	if got := autoBriefSkip(root); got != "unverified_remote_visibility" {
		t.Errorf("no remote must fail closed: %q", got)
	}
	git("remote", "add", "origin", "https://github.com/example/private.git")
	trace := filepath.Join(t.TempDir(), "calls")
	t.Setenv("VISIBILITY_CALLS", trace)
	t.Setenv("FIXTURE_VISIBILITY", "PRIVATE")
	gh := filepath.Join(bin, "gh")
	if err := os.WriteFile(gh, []byte(`#!/bin/sh
[ "$1 $2 $4 $5" = "repo view --json visibility" ] || exit 2
echo "$3" >> "$VISIBILITY_CALLS"
[ "$FIXTURE_VISIBILITY" != unknown ] || exit 1
printf '{"visibility":"%s"}\n' "$FIXTURE_VISIBILITY"
`), 0700); err != nil {
		t.Fatal(err)
	}
	if got := autoBriefSkip(root); got != "" {
		t.Errorf("private remote refused: %s", got)
	}
	t.Setenv("FIXTURE_VISIBILITY", "PUBLIC")
	if got := autoBriefSkip(root); got != "" {
		t.Errorf("fresh private cache ignored: %s", got)
	}
	if data, err := os.ReadFile(trace); err != nil || strings.Count(string(data), "\n") != 1 {
		t.Errorf("expected one visibility lookup, got %q (%v)", data, err)
	}
	aged := time.Now().Add(-11 * time.Minute)
	if err := filepath.Walk(os.Getenv("COMMANDEM_HOME"), func(p string, info os.FileInfo, err error) error {
		if err != nil || info.IsDir() {
			return err
		}
		return os.Chtimes(p, aged, aged)
	}); err != nil {
		t.Fatal(err)
	}
	if got := autoBriefSkip(root); got != "public_remote" {
		t.Errorf("expired private result survived public refresh: %q", got)
	}
	git("remote", "set-url", "origin", "https://github.com/example/permissions.git")
	t.Setenv("FIXTURE_VISIBILITY", "PRIVATE")
	if got := autoBriefSkip(root); got != "" {
		t.Fatalf("could not prime private cache: %q", got)
	}
	if err := filepath.Walk(os.Getenv("COMMANDEM_HOME"), func(p string, info os.FileInfo, err error) error {
		if err != nil || info.IsDir() {
			return err
		}
		return os.Chmod(p, 0644)
	}); err != nil {
		t.Fatal(err)
	}
	t.Setenv("FIXTURE_VISIBILITY", "PUBLIC")
	if got := autoBriefSkip(root); got != "public_remote" {
		t.Errorf("accepted a private cache with loose permissions: %q", got)
	}
	t.Setenv("FIXTURE_VISIBILITY", "unknown")
	git("remote", "set-url", "origin", "https://github.com/example/unknown.git")
	if got := autoBriefSkip(root); got != "unverified_remote_visibility" {
		t.Errorf("unknown remote: %q", got)
	}
	if err := os.Remove(gh); err != nil {
		t.Fatal(err)
	}
	git("remote", "set-url", "origin", "https://github.com/example/private.git")
	if got := autoBriefSkip(root); got != "unverified_remote_visibility" {
		t.Errorf("missing gh must fail closed: %q", got)
	}
}
