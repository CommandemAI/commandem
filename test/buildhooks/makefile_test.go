// Package buildhooks exercises the actual Make install/receipt pipeline with
// shared fake Go/lipo tools. Real Git operates only in an owned scratch repo;
// no real compiler, owner Git state, or installed artifact is used by Make.
// The one-native/two-universal/zero-refused build contract remains exact.
package buildhooks

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func repoRoot(t *testing.T) string {
	t.Helper()
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("runtime.Caller failed")
	}
	return filepath.Dir(filepath.Dir(filepath.Dir(file)))
}

// The actual receipt guard rejects redirected destinations; macOS /var is an
// alias for /private/var, so use physical paths for our owned temp directories.
func physicalTempDir(t *testing.T) string {
	t.Helper()
	path, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return path
}

type buildHarness struct {
	t          *testing.T
	root       string
	fakeBin    string
	log        string
	fakeGitDir string
	env        map[string]string
	lastEnv    []string
	runs       int
}

func newHarness(t *testing.T) *buildHarness {
	t.Helper()
	folder := physicalTempDir(t)
	root := repoRoot(t)
	// Python stages these repository inputs in a subprocess. Register their
	// paths with the Go test cache before executing the scratch harness.
	for _, input := range []string{
		"Makefile",
		"scripts/cli_receipt_test_fixture.py",
		"scripts/cli-install-receipt.py",
		"scripts/go_package_jobs.py",
	} {
		f, err := os.Open(filepath.Join(root, input))
		if err != nil {
			t.Fatalf("install fixture input %s: %v", input, err)
		}
		if err := f.Close(); err != nil {
			t.Fatal(err)
		}
	}
	cmd := exec.Command("python3", "-B", filepath.Join(root, "scripts", "cli_receipt_test_fixture.py"), "--prepare-go-make-harness", folder)
	raw, err := cmd.Output()
	if err != nil {
		if e, ok := err.(*exec.ExitError); ok {
			t.Fatalf("preparing scratch fixture: %v\n%s", err, e.Stderr)
		}
		t.Fatal(err)
	}
	var fixture struct {
		Root              string            `json:"root"`
		FakeBin           string            `json:"fake_bin"`
		Log               string            `json:"log"`
		GitDir            string            `json:"git_dir"`
		Env               map[string]string `json:"env"`
		PreparationBuilds int               `json:"preparation_builds"`
		ScratchGitOnly    bool              `json:"scratch_git_only"`
	}
	if err := json.Unmarshal(raw, &fixture); err != nil {
		t.Fatalf("fixture manifest: %v\n%s", err, raw)
	}
	if fixture.PreparationBuilds != 0 || !fixture.ScratchGitOnly {
		t.Fatalf("fixture preparation must not build/install: %s", raw)
	}
	h := &buildHarness{t: t, root: fixture.Root, fakeBin: fixture.FakeBin, log: fixture.Log, fakeGitDir: fixture.GitDir, env: fixture.Env}
	h.save("preparation.json", raw)
	t.Cleanup(func() {
		for _, name := range []string{"fake-calls.jsonl", "git-calls.log", "fake-go.json"} {
			if data, err := os.ReadFile(filepath.Join(folder, name)); err == nil {
				h.save(name, data)
			}
		}
	})
	if got := h.goArchInvocations(); len(got) != 0 {
		t.Fatalf("preparation performed builds: %v", got)
	}
	return h
}

func (h *buildHarness) save(name string, data []byte) {
	h.t.Helper()
	if root := os.Getenv("COMMANDEM_BUILDHOOKS_EVIDENCE_DIR"); root != "" {
		folder := filepath.Join(root, h.t.Name())
		if err := os.MkdirAll(folder, 0o700); err != nil {
			h.t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(folder, name), data, 0o600); err != nil {
			h.t.Fatal(err)
		}
	}
}

func (h *buildHarness) run(target, gobindir string, extraEnv ...string) ([]byte, error) {
	h.t.Helper()
	env := make(map[string]string, len(h.env))
	for k, v := range h.env {
		env[k] = v
	}
	for _, item := range extraEnv {
		k, v, ok := strings.Cut(item, "=")
		if !ok {
			h.t.Fatalf("invalid fixture environment %q", item)
		}
		env[k] = v
	}
	cmd := exec.Command("make", target, "GOBINDIR="+gobindir)
	cmd.Dir = h.root
	for k, v := range env {
		cmd.Env = append(cmd.Env, k+"="+v)
	}
	h.lastEnv = cmd.Env
	out, err := cmd.CombinedOutput()
	h.runs++
	h.save(fmt.Sprintf("make-%d.log", h.runs), out)
	return out, err
}

func (h *buildHarness) goArchInvocations() []string {
	h.t.Helper()
	raw, err := os.ReadFile(h.log)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		h.t.Fatal(err)
	}
	var archs []string
	for _, line := range bytes.Split(raw, []byte("\n")) {
		if len(line) == 0 {
			continue
		}
		var call struct {
			Tool string   `json:"tool"`
			Argv []string `json:"argv"`
			Arch string   `json:"GOARCH"`
		}
		if err := json.Unmarshal(line, &call); err != nil {
			h.t.Fatalf("invalid fake call: %v", err)
		}
		if call.Tool == "fake-go" && len(call.Argv) > 0 && call.Argv[0] == "build" {
			archs = append(archs, call.Arch)
		}
	}
	return archs
}

func (h *buildHarness) assertBuildInfo(raw []byte, arch string) {
	h.t.Helper()
	prefix := []byte("#!/bin/sh\nexit 91\n#FAKE-BUILD-INFO\n")
	if !bytes.HasPrefix(raw, prefix) {
		h.t.Fatalf("installed slice is not a complete shared-fake artifact: %q", raw)
	}
	var info struct {
		GoVersion string
		Path      string
		Settings  []struct{ Key, Value string }
	}
	if err := json.Unmarshal(raw[len(prefix):], &info); err != nil {
		h.t.Fatal(err)
	}
	if info.GoVersion != "go1.27.2" || info.Path != "example.test/fixture/cmd/commandem" {
		h.t.Fatalf("wrong fake compiler/module: %+v", info)
	}
	settings := map[string]string{}
	for _, row := range info.Settings {
		settings[row.Key] = row.Value
	}
	if settings["GOARCH"] != arch || settings["CGO_ENABLED"] != "0" {
		h.t.Fatalf("wrong slice build settings: %v", settings)
	}
}

// Actual helper verification reads bytes and metadata; it never executes the
// installed sentinel. Verify must add no builds, so original counts stay exact.
func (h *buildHarness) assertInstalled(gobindir, mode string, expected []string) {
	h.t.Helper()
	installed := filepath.Join(gobindir, "commandem")
	data, err := os.ReadFile(installed)
	if err != nil {
		h.t.Fatalf("installed binary missing: %v", err)
	}
	slices := map[string][]byte{}
	if mode == "native" {
		slices[expected[0]] = data
	} else {
		const prefix = "FAKE-FAT\n"
		if !bytes.HasPrefix(data, []byte(prefix)) {
			h.t.Fatalf("want fake lipo artifact, got %q", data)
		}
		if err := json.Unmarshal(data[len(prefix):], &slices); err != nil {
			h.t.Fatal(err)
		}
	}
	if len(slices) != len(expected) {
		h.t.Fatalf("want %d slices, got %d", len(expected), len(slices))
	}
	receiptPath := filepath.Join(h.fakeGitDir, "commandem-hook", "last-installed-go-receipt.json")
	receiptRaw, err := os.ReadFile(receiptPath)
	if err != nil {
		h.t.Fatalf("receipt missing: %v", err)
	}
	var receipt struct {
		Mode        string
		Destination string
		Binary      struct {
			SHA256 string `json:"sha256"`
		}
		Slices map[string]struct {
			Artifact struct {
				SHA256 string `json:"sha256"`
			}
		}
	}
	if err := json.Unmarshal(receiptRaw, &receipt); err != nil {
		h.t.Fatal(err)
	}
	if receipt.Mode != mode || receipt.Destination != installed || receipt.Binary.SHA256 != fmt.Sprintf("%x", sha256.Sum256(data)) || len(receipt.Slices) != len(expected) {
		h.t.Fatalf("wrong published receipt: %s", receiptRaw)
	}
	stamp, err := os.Stat(receiptPath)
	if err != nil || stamp.Mode().Perm() != 0o600 {
		h.t.Fatalf("receipt must be mode0600: %v", err)
	}
	for _, arch := range expected {
		slice, ok := slices[arch]
		if !ok {
			h.t.Fatalf("missing installed %s slice", arch)
		}
		h.assertBuildInfo(slice, arch)
		row, ok := receipt.Slices[arch]
		if !ok || row.Artifact.SHA256 != fmt.Sprintf("%x", sha256.Sum256(slice)) {
			h.t.Fatalf("receipt does not bind %s slice", arch)
		}
	}
	before := h.goArchInvocations()
	cmd := exec.Command("python3", "-B", "scripts/cli-install-receipt.py", "verify", "--repo", h.root, "--destination", installed)
	cmd.Dir, cmd.Env = h.root, h.lastEnv
	output, err := cmd.CombinedOutput()
	h.save("verify.log", output)
	h.save("receipt.json", receiptRaw)
	h.save("installed.fake", data)
	if err != nil {
		h.t.Fatalf("actual CLI receipt verification must pass: %v\n%s", err, output)
	}
	if !strings.Contains(string(output), "compiler-selected Go/embed inputs are compatible") {
		h.t.Fatalf("missing actual verification result: %s", output)
	}
	if got := h.goArchInvocations(); strings.Join(got, ",") != strings.Join(before, ",") {
		h.t.Fatalf("verification added builds: before=%v after=%v", before, got)
	}
}

func TestInstallNativeBuildsOnlyOneArch(t *testing.T) {
	h := newHarness(t)
	gobindir := physicalTempDir(t)
	out, err := h.run("install-native", gobindir, "GOARCH=arm64", "COMMANDEM_INSTALL_FROM_WORKTREE=1")
	if err != nil {
		t.Fatalf("make install-native failed: %v\n%s", err, out)
	}
	if got := h.goArchInvocations(); len(got) != 1 || got[0] != "arm64" {
		t.Fatalf("want exactly one native arm64 build, got %v\n%s", got, out)
	}
	h.assertInstalled(gobindir, "native", []string{"arm64"})
}

func TestInstallBuildsUniversal(t *testing.T) {
	h := newHarness(t)
	gobindir := physicalTempDir(t)
	out, err := h.run("install", gobindir, "COMMANDEM_INSTALL_FROM_WORKTREE=1")
	if err != nil {
		t.Fatalf("make install failed: %v\n%s", err, out)
	}
	archs := h.goArchInvocations()
	if len(archs) != 2 {
		t.Fatalf("want exactly two universal builds, got %v\n%s", archs, out)
	}
	got := map[string]bool{archs[0]: true, archs[1]: true}
	if !got["arm64"] || !got["amd64"] {
		t.Fatalf("want {arm64,amd64}, got %v", archs)
	}
	h.assertInstalled(gobindir, "universal", []string{"arm64", "amd64"})
}

func TestInstallNativeRefusesFromLinkedWorktree(t *testing.T) {
	h := newHarness(t)
	gobindir := physicalTempDir(t)
	linkedGitDir := filepath.Join(physicalTempDir(t), "worktrees", "agent-x", ".git")
	out, err := h.run("install-native", gobindir, "GOARCH=arm64", "FAKE_GIT_DIR="+linkedGitDir, "FAKE_GIT_COMMON_DIR="+h.fakeGitDir)
	if err == nil || !strings.Contains(string(out), "refusing to install from a linked worktree") {
		t.Fatalf("want linked-worktree refusal: %v\n%s", err, out)
	}
	if got := h.goArchInvocations(); len(got) != 0 {
		t.Fatalf("want zero refused builds, got %v", got)
	}
	for _, path := range []string{filepath.Join(gobindir, "commandem"), filepath.Join(h.fakeGitDir, "commandem-hook", "last-installed-go-receipt.json")} {
		if _, err := os.Stat(path); !os.IsNotExist(err) {
			t.Fatalf("guard must publish no artifact/receipt at %s: %v", path, err)
		}
	}
}

func TestInstallNativeWorktreeOverride(t *testing.T) {
	h := newHarness(t)
	gobindir := physicalTempDir(t)
	linkedGitDir := filepath.Join(physicalTempDir(t), "worktrees", "agent-x", ".git")
	out, err := h.run("install-native", gobindir, "GOARCH=arm64", "FAKE_GIT_DIR="+linkedGitDir, "FAKE_GIT_COMMON_DIR="+h.fakeGitDir, "COMMANDEM_INSTALL_FROM_WORKTREE=1")
	if err != nil {
		t.Fatalf("make install-native (with override) failed: %v\n%s", err, out)
	}
	if got := h.goArchInvocations(); len(got) != 1 || got[0] != "arm64" {
		t.Fatalf("want exactly one override arm64 build, got %v", got)
	}
	h.assertInstalled(gobindir, "native", []string{"arm64"})
}

func TestMain(m *testing.M) {
	if _, err := exec.LookPath("make"); err != nil {
		fmt.Fprintln(os.Stderr, "buildhooks: make not found; skipping existing Make harness")
		os.Exit(0)
	}
	os.Exit(m.Run())
}
