package e2e

// Real pre-commit filename batching, not a fake dispatcher or a native build.
// This file is self-contained so a focused `go test <file>` need not trigger
// this package's TestMain (which builds an unrelated real Commandem binary).
import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"sort"
	"strings"
	"testing"
	"time"

	"go.yaml.in/yaml/v3"
)

func swiftDispatchSourceHook(t *testing.T) map[string]any {
	t.Helper()
	// File-mode qualification must run from test/e2e, like the full package.
	raw, err := os.ReadFile(filepath.Join("..", "..", ".pre-commit-config.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	var cfg struct {
		Repos []struct {
			Repo  string           `yaml:"repo"`
			Hooks []map[string]any `yaml:"hooks"`
		} `yaml:"repos"`
	}
	if err := yaml.Unmarshal(raw, &cfg); err != nil {
		t.Fatal(err)
	}
	var found []map[string]any
	for _, repo := range cfg.Repos {
		if repo.Repo != "local" {
			continue
		}
		for _, hook := range repo.Hooks {
			if hook["id"] == "swift-test-menubar" {
				found = append(found, hook)
			}
		}
	}
	if len(found) != 1 {
		t.Fatalf("need exact one real local Swift hook, got %d", len(found))
	}
	h := found[0]
	if h["language"] != "script" || h["pass_filenames"] != true || h["entry"] != "scripts/git-hooks/swift-test-focused.sh" {
		t.Fatalf("Swift hook dispatch contract changed: %#v", h)
	}
	return h
}

type swiftDispatchEvidence struct {
	entries        int
	files          []string
	statuses       []string
	stdout, stderr string
	exit           int
}

func swiftDispatchRun(t *testing.T, framework string, source map[string]any, serialOverride *bool, fail bool) swiftDispatchEvidence {
	t.Helper()
	root := t.TempDir()
	home, work, receipts := filepath.Join(root, "home"), filepath.Join(root, "work"), filepath.Join(root, "receipts")
	cache, tmp := filepath.Join(root, "pre-commit-home"), filepath.Join(root, "tmp")
	for _, p := range []string{home, work, receipts, cache, tmp} {
		if err := os.MkdirAll(p, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	env := []string{"PATH=" + os.Getenv("PATH"), "HOME=" + home, "XDG_CONFIG_HOME=" + filepath.Join(home, ".config"), "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=" + os.DevNull, "PRE_COMMIT_HOME=" + cache, "TMPDIR=" + tmp, "LC_ALL=C", "HOOK_RECEIPT_ROOT=" + receipts, "TRAVIS=1"}
	// TRAVIS is pre-commit's supported target_concurrency=2 branch, explicitly
	// bounding this synthetic dispatch fixture independently of host CPU/load.
	// No inherited PRE_COMMIT_NO_CONCURRENCY or other owner env is included.
	if fail {
		env = append(env, "HOOK_FAKE_EXIT=23")
	}
	git := exec.Command("git", "init", "-q", "-b", "main")
	git.Dir, git.Env = work, env
	if b, err := git.CombinedOutput(); err != nil {
		t.Fatalf("private git init: %v\n%s", err, b)
	}
	hook := map[string]any{}
	for k, v := range source {
		hook[k] = v
	}
	hook["entry"] = "fixture-entry.sh"
	if serialOverride != nil {
		hook["require_serial"] = *serialOverride
	}
	cfg := map[string]any{"default_stages": []string{"pre-commit"}, "repos": []any{map[string]any{"repo": "local", "hooks": []any{hook}}}}
	raw, err := yaml.Marshal(cfg)
	if err != nil {
		t.Fatal(err)
	}
	config := filepath.Join(work, ".pre-commit-config.yaml")
	if err := os.WriteFile(config, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	entry := `#!/bin/sh
set -eu
record="${HOOK_RECEIPT_ROOT:?}/$$"
/bin/mkdir "$record"
printf '%s\000' "$@" > "$record/argv"
printf '%s\n' "${HOOK_FAKE_EXIT:-0}" > "$record/status"
exit "${HOOK_FAKE_EXIT:-0}"
`
	if err := os.WriteFile(filepath.Join(work, "fixture-entry.sh"), []byte(entry), 0o700); err != nil {
		t.Fatal(err)
	}
	var expected []string
	for i := 0; i < 128; i++ {
		name := fmt.Sprintf("menubar/Sources/Fixture/Changed%03d.swift", i)
		path := filepath.Join(work, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte("// dispatch fixture only\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		expected = append(expected, name)
	}
	args := append([]string{"run", "swift-test-menubar", "--config", config, "--hook-stage", "pre-commit", "--color", "never", "--files"}, expected...)
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, framework, args...)
	cmd.Dir, cmd.Env, cmd.WaitDelay = work, env, 2*time.Second
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	err = cmd.Run()
	if ctx.Err() != nil {
		t.Fatalf("INVALID framework deadline: %v\n%s\n%s", ctx.Err(), stdout.String(), stderr.String())
	}
	code := 0
	if err != nil {
		if ee, ok := err.(*exec.ExitError); ok {
			code = ee.ExitCode()
		} else {
			t.Fatalf("framework launch: %v", err)
		}
	}
	result := swiftDispatchEvidence{stdout: stdout.String(), stderr: stderr.String(), exit: code}
	entries, err := os.ReadDir(receipts)
	if err != nil {
		t.Fatal(err)
	}
	for _, d := range entries {
		if !d.IsDir() {
			t.Fatalf("unexpected receipt file %q", d.Name())
		}
		argv, err := os.ReadFile(filepath.Join(receipts, d.Name(), "argv"))
		if err != nil {
			t.Fatal(err)
		}
		if len(argv) == 0 || argv[len(argv)-1] != 0 {
			t.Fatalf("incomplete argument receipt for %s", d.Name())
		}
		names := strings.Split(string(argv[:len(argv)-1]), "\x00")
		status, err := os.ReadFile(filepath.Join(receipts, d.Name(), "status"))
		if err != nil {
			t.Fatal(err)
		}
		result.files = append(result.files, names...)
		result.statuses = append(result.statuses, strings.TrimSpace(string(status)))
		result.entries++
	}
	sort.Strings(result.files)
	if !reflect.DeepEqual(result.files, expected) {
		t.Fatalf("INVALID exact file delivery: entries%d files%q want%q\n%s\n%s", result.entries, result.files, expected, result.stdout, result.stderr)
	}
	for _, status := range result.statuses {
		want := "0"
		if fail {
			want = "23"
		}
		if status != want {
			t.Fatalf("INVALID fake entry status%q want%q", status, want)
		}
	}
	if !fail && code != 0 {
		t.Fatalf("INVALID framework healthy exit%d\n%s\n%s", code, result.stdout, result.stderr)
	}
	t.Logf("real-framework entries=%d files=%d fake-statuses=%v exit=%d synthetic_concurrency=2", result.entries, len(result.files), result.statuses, result.exit)
	return result
}

func TestSwiftFocusedHookFrameworkSerialDispatch(t *testing.T) {
	t.Parallel()
	if runtime.GOOS == "windows" {
		t.Skip("POSIX hook fixture; native Windows dispatch not qualified")
	}
	framework, err := exec.LookPath("pre-commit")
	if err != nil {
		t.Skip("installed real pre-commit unavailable; no dispatch verdict")
	}
	source := swiftDispatchSourceHook(t)
	yes, no := true, false
	t.Run("production_config_single_dispatch", func(t *testing.T) {
		r := swiftDispatchRun(t, framework, source, nil, false)
		if r.entries != 1 {
			t.Errorf("real Swift hook must dispatch once for bounded128 filenames, got%d actual entries; --jobs2 inside each entry does not cap framework fan-out", r.entries)
		}
	})
	t.Run("omission_control_multiple_dispatches", func(t *testing.T) {
		r := swiftDispatchRun(t, framework, source, &no, false)
		if r.entries <= 1 {
			t.Fatalf("INVALID discriminator: omission produced%d entries, need>1", r.entries)
		}
	})
	t.Run("explicit_serial_control_all_files", func(t *testing.T) {
		r := swiftDispatchRun(t, framework, source, &yes, false)
		if r.entries != 1 {
			t.Errorf("require_serial produced%d entries, want1", r.entries)
		}
	})
	t.Run("serial_failure_propagates", func(t *testing.T) {
		r := swiftDispatchRun(t, framework, source, &yes, true)
		if r.entries != 1 || r.exit == 0 {
			t.Errorf("fake23 must refuse through real framework, got entries%d exit%d\n%s\n%s", r.entries, r.exit, r.stdout, r.stderr)
		}
	})
}
