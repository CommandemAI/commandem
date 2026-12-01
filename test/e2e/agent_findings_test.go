package e2e

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"
	"time"
)

// All calls use the actual TestMain-built binary, never a reimplementation.
const agentFindingsDetailCanary = "private-findings-detail-do-not-echo"

type agentFindingsFixture struct {
	c                    *cli
	repo, support, hooks string
}

func newAgentFindingsFixture(t *testing.T) *agentFindingsFixture {
	t.Helper()
	c := newCLI(t)
	f := &agentFindingsFixture{c: c, repo: filepath.Join(c.home, "Code", "FindingsFixture"), support: filepath.Join(c.home, "state", "commandem"), hooks: filepath.Join(c.home, "empty-hooks")}
	for _, p := range []string{f.repo, f.support, f.hooks, filepath.Join(f.repo, ".claude", "agents")} {
		if err := os.MkdirAll(p, 0700); err != nil {
			t.Fatal(err)
		}
	}
	writeF(t, filepath.Join(f.repo, "commandem.toml"), "name = \"FindingsFixture\"\n")
	writeF(t, filepath.Join(f.repo, "evidence.txt"), "committed one line\n")
	writeF(t, filepath.Join(f.repo, ".claude", "agents", "original.md"), "---\nname: original\ndescription: preserved fixture\n---\nOriginal instructions.\n")
	for _, args := range [][]string{
		{"init", "-q", "-b", "main"}, {"config", "core.hooksPath", f.hooks},
		{"config", "user.name", "fixture-agent"},
		{"config", "user.email", "fixture-agent@users.noreply.github.com"},
		{"add", "--all"}, {"commit", "-q", "-m", "fixture: one committed evidence line"},
	} {
		f.git(args...)
	}
	_, stderr, code := f.run("", "add", f.repo)
	if code != 0 {
		t.Fatalf("register private fixture: exit=%d stderr=%s", code, stderr)
	}
	return f
}

func (f *agentFindingsFixture) env() []string {
	return append(baseEnv(f.c.home), "COMMANDEM_HOME="+f.support, "GIT_CONFIG_NOSYSTEM=1", "GIT_TERMINAL_PROMPT=0")
}

func (f *agentFindingsFixture) git(args ...string) string {
	f.c.t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	prefix := []string{"-C", f.repo}
	cmd := exec.CommandContext(ctx, "git", append(prefix, args...)...)
	cmd.Env = f.env()
	cmd.WaitDelay = time.Second
	out, err := cmd.CombinedOutput()
	if ctx.Err() != nil {
		f.c.t.Fatalf("private git %v timed out: %v", args, ctx.Err())
	}
	if err != nil {
		f.c.t.Fatalf("private git %v: %v\n%s", args, err, out)
	}
	return string(out)
}

func (f *agentFindingsFixture) run(stdin string, args ...string) (string, string, int) {
	f.c.t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, binPath, args...)
	cmd.Env, cmd.Dir = f.env(), f.repo
	cmd.Stdin = strings.NewReader(stdin)
	cmd.WaitDelay = time.Second
	var out, errb bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errb
	err := cmd.Run()
	if ctx.Err() != nil {
		f.c.t.Fatalf("findings CLI %v timed out: %v", args, ctx.Err())
	}
	if err == nil {
		return out.String(), errb.String(), 0
	}
	if ee, ok := err.(*exec.ExitError); ok {
		return out.String(), errb.String(), ee.ExitCode()
	}
	f.c.t.Fatalf("findings CLI %v could not start/wait: %v", args, err)
	return "", "", -1
}

func agentFindingsReport(line int) string {
	return fmt.Sprintf(`[{"file":"evidence.txt","line":%d,"grade":"confirmed","detail":%q}]`, line, agentFindingsDetailCanary)
}

func assertAgentFindingsJSON(t *testing.T, raw string, line int, valid bool) {
	t.Helper()
	var envelope struct {
		Findings *struct {
			AllValid *bool `json:"all_valid"`
			Results  []struct {
				File   string `json:"file"`
				Line   int    `json:"line"`
				Valid  *bool  `json:"valid"`
				Reason string `json:"reason"`
			} `json:"results"`
			Limits []string `json:"limits"`
		} `json:"findings"`
	}
	if err := json.Unmarshal([]byte(raw), &envelope); err != nil {
		t.Fatalf("named findings JSON: %v\n%s", err, raw)
	}
	if envelope.Findings == nil {
		t.Fatalf("missing named findings object: %s", raw)
	}
	got := envelope.Findings
	if got.AllValid == nil || *got.AllValid != valid || len(got.Results) != 1 {
		t.Fatalf("wrong all_valid/results: %s", raw)
	}
	row := got.Results[0]
	if row.File != "evidence.txt" || row.Line != line || row.Valid == nil || *row.Valid != valid {
		t.Fatalf("wrong cited location/result: %s", raw)
	}
	if !valid && row.Reason == "" {
		t.Fatalf("invalid location has no reason: %s", raw)
	}
	if len(got.Limits) == 0 {
		t.Fatalf("limits must disclose scope: %s", raw)
	}
	for _, limit := range got.Limits {
		if strings.TrimSpace(limit) == "" {
			t.Fatalf("empty limit: %s", raw)
		}
	}
	if strings.Contains(raw, agentFindingsDetailCanary) {
		t.Fatal("report detail leaked to the findings projection")
	}
}

func TestAgentFindingsCommittedEvidence(t *testing.T) {
	t.Parallel()
	f := newAgentFindingsFixture(t)
	beforeHead := f.git("rev-parse", "HEAD")
	args := []string{"agents", "FindingsFixture", "--check-findings", "-", "--json"}
	for _, tc := range []struct {
		name  string
		line  int
		valid bool
		dirty bool
	}{
		{"committed-line-one", 1, true, false},
		{"beyond-committed-line", 2, false, false},
		{"dirty-second-line-is-not-head", 2, false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if tc.dirty {
				writeF(t, filepath.Join(f.repo, "evidence.txt"), "committed one line\nuncommitted second line\n")
			}
			before := f.snapshot(t)
			out, stderr, code := f.run(agentFindingsReport(tc.line), args...)
			if (code == 0) != tc.valid {
				t.Fatalf("exit=%d valid=%v stdout=%s stderr=%s", code, tc.valid, out, stderr)
			}
			if stderr != "" {
				t.Fatalf("location verdict should not be an infrastructure/parse error: %s", stderr)
			}
			assertAgentFindingsJSON(t, out, tc.line, tc.valid)
			f.assertUnchanged(t, before)
		})
	}
	if after := f.git("rev-parse", "HEAD"); after != beforeHead {
		t.Fatalf("validator changed HEAD: before=%q after=%q", beforeHead, after)
	}
}

func TestAgentFindingsInputAdmission(t *testing.T) {
	t.Parallel()
	f := newAgentFindingsFixture(t)
	good := agentFindingsReport(1)
	for _, tc := range []struct{ name, stdin string }{
		{"malformed", "["},
		{"ungraded", `[{"file":"evidence.txt","line":1,"detail":"x"}]`},
		{"malformed-grade-canary", `[{"file":"evidence.txt","line":1,"grade":"sk-findings-grade-private-canary","detail":"x"}]`},
		{"second-document", good + "\n[]"},
		{"trailing-garbage", good + "garbage"},
		{"empty-report", "[]"},
		{"zero-line", agentFindingsReport(0)},
		{"unknown-field", `[{"file":"evidence.txt","line":1,"grade":"confirmed","detail":"x","trusted":true}]`},
		{"over-one-mib", good + strings.Repeat(" ", (1<<20)+1-len(good))},
	} {
		t.Run(tc.name, func(t *testing.T) {
			before := f.snapshot(t)
			out, stderr, code := f.run(tc.stdin, "agents", "FindingsFixture", "--check-findings", "-", "--json")
			if code == 0 || out != "" || !strings.Contains(stderr, "invalid findings report") {
				t.Fatalf("expected clean parse/admission refusal: exit=%d stdout=%q stderr=%q", code, out, stderr)
			}
			if strings.Contains(stderr, agentFindingsDetailCanary) {
				t.Fatal("detail leaked into parse/admission diagnostic")
			}
			if strings.Contains(out, "sk-findings-grade-private-canary") || strings.Contains(stderr, "sk-findings-grade-private-canary") {
				t.Fatal("invalid grade value leaked into findings output/diagnostic")
			}
			f.assertUnchanged(t, before)
		})
	}
	t.Run("exact-one-mib", func(t *testing.T) {
		before := f.snapshot(t)
		out, stderr, code := f.run(good+strings.Repeat(" ", (1<<20)-len(good)), "agents", "FindingsFixture", "--check-findings", "-", "--json")
		if code != 0 || stderr != "" {
			t.Fatalf("inclusive one-MiB boundary: exit=%d stderr=%s", code, stderr)
		}
		assertAgentFindingsJSON(t, out, 1, true)
		f.assertUnchanged(t, before)
	})
	for _, selector := range []string{"", "evidence.txt"} {
		t.Run("selector-"+selector, func(t *testing.T) {
			before := f.snapshot(t)
			out, stderr, code := f.run(good, "agents", "FindingsFixture", "--check-findings="+selector, "--json")
			if code == 0 || out != "" || !strings.Contains(stderr, "check-findings") {
				t.Fatalf("stdin-only selector refusal: exit=%d stdout=%q stderr=%q", code, out, stderr)
			}
			f.assertUnchanged(t, before)
		})
	}
}

func TestAgentFindingsMixedActionsNoWrite(t *testing.T) {
	t.Parallel()
	f := newAgentFindingsFixture(t)
	for _, tc := range []struct {
		name  string
		extra []string
	}{
		{"create", []string{"--create", "created-by-incorrect-dispatch", "--description", "fixture"}},
		{"delete", []string{"--delete", "original"}},
		{"edit", []string{"--edit", "original", "--instructions", "must not replace"}},
		{"rename", []string{"--rename", "original", "--to", "renamed"}},
		{"compile-apply", []string{"--compile", "original", "--apply"}},
		{"import-apply", []string{"--import", "-", "--apply"}},
		{"export-file", []string{"--export", "original", "--to", "managed-agents", "--output", filepath.Join(f.repo, "exported.json")}},
		{"deploy-execute", []string{"--export", "original", "--to", "managed-agents", "--deploy", "--execute", "--yes"}},
		{"validate", []string{"--validate", "original"}},
		{"convert", []string{"--convert", "original", "--to", "json"}},
		{"show", []string{"--show", "original"}},
		{"template", []string{"--template", "bug-hunter-auditor"}},
		{"engine", []string{"--engine", "codex"}},
		{"apply-false", []string{"--apply=false"}},
		{"force-false", []string{"--force=false"}},
		{"execute-false", []string{"--execute=false"}},
		{"deploy-false", []string{"--deploy=false"}},
		{"yes-false", []string{"--yes=false"}},
		{"check-false", []string{"--check=false"}},
		{"yaml-false", []string{"--yaml=false"}},
		{"templates-false", []string{"--templates=false"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			before := f.snapshot(t)
			args := append([]string{"agents", "FindingsFixture", "--check-findings", "-", "--json"}, tc.extra...)
			out, stderr, code := f.run(agentFindingsReport(1), args...)
			if code == 0 || out != "" || !strings.Contains(stderr, "findings check does not support --") {
				t.Fatalf("mixed-action admission refusal missing: exit=%d stdout=%q stderr=%q", code, out, stderr)
			}
			f.assertUnchanged(t, before)
		})
	}
}

// Exact path/type/mode/regular-byte conservation for owned fixture and support
// state. Git administrative data is excluded; HEAD is asserted separately.
func (f *agentFindingsFixture) snapshot(t *testing.T) map[string]string {
	t.Helper()
	out := map[string]string{}
	for _, root := range []string{f.repo, f.support} {
		err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			rel, err := filepath.Rel(root, path)
			if err != nil {
				return err
			}
			if rel == ".git" && entry.IsDir() {
				return filepath.SkipDir
			}
			info, err := entry.Info()
			if err != nil {
				return err
			}
			key := root + "/" + filepath.ToSlash(rel)
			out[key] = info.Mode().String()
			if info.Mode().IsRegular() {
				data, err := os.ReadFile(path)
				if err != nil {
					return err
				}
				out[key] += ":" + string(data)
			} else if !entry.IsDir() {
				return fmt.Errorf("unexpected nonregular fixture path %q", key)
			}
			return nil
		})
		if err != nil {
			t.Fatalf("snapshot owned fixture: %v", err)
		}
	}
	return out
}

func (f *agentFindingsFixture) assertUnchanged(t *testing.T, before map[string]string) {
	t.Helper()
	if after := f.snapshot(t); !reflect.DeepEqual(before, after) {
		t.Fatal("read-only/refused findings command mutated owned repository or support state")
	}
}

func TestAgentFindingsRealBinaryPreservesLegacySupport(t *testing.T) {
	t.Parallel()
	if runtime.GOOS != "darwin" {
		t.Skip("legacy Application Support migration is Darwin-specific")
	}
	for _, tc := range []struct {
		name, input      string
		line             int
		valid, malformed bool
	}{
		{"valid", agentFindingsReport(1), 1, true, false},
		{"invalid-location", agentFindingsReport(2), 2, false, false},
		{"malformed-report", "[", 0, false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newAgentFindingsFixture(t)
			legacy := filepath.Join(f.c.home, "Library", "Application Support", "polaris")
			legacyProjects := filepath.Join(legacy, "projects")
			if err := os.MkdirAll(legacyProjects, 0700); err != nil {
				t.Fatal(err)
			}
			registered := filepath.Join(f.support, "projects")
			entries, err := os.ReadDir(registered)
			if err != nil {
				t.Fatal("INVALID registered fixture", err)
			}
			copied := 0
			for _, entry := range entries {
				if entry.IsDir() || filepath.Ext(entry.Name()) != ".toml" {
					continue
				}
				data, err := os.ReadFile(filepath.Join(registered, entry.Name()))
				if err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(filepath.Join(legacyProjects, entry.Name()), data, 0600); err != nil {
					t.Fatal(err)
				}
				copied++
			}
			if copied != 1 {
				t.Fatalf("INVALID expected exactly one private registry declaration, got %d", copied)
			}
			current := filepath.Join(f.c.home, "Library", "Application Support", "commandem")
			if _, err := os.Lstat(current); !os.IsNotExist(err) {
				t.Fatalf("INVALID current support already present/unavailable: %v", err)
			}
			f.support = legacy // Snapshot this observed legacy tree, not ignored override state.
			before := f.snapshot(t)
			// These exact child variables omit both support overrides. The binary
			// uses this private HOME, never the owner's real platform support root.
			env := append(baseEnv(f.c.home), "GIT_CONFIG_NOSYSTEM=1", "GIT_TERMINAL_PROMPT=0")
			ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
			defer cancel()
			cmd := exec.CommandContext(ctx, binPath, "agents", "FindingsFixture", "--check-findings", "-", "--json")
			cmd.Env, cmd.Dir = env, f.repo
			cmd.Stdin = strings.NewReader(tc.input)
			cmd.WaitDelay = time.Second
			var out, errout bytes.Buffer
			cmd.Stdout, cmd.Stderr = &out, &errout
			err = cmd.Run()
			if ctx.Err() != nil {
				t.Fatalf("INVALID actual legacy child timed out: %v", ctx.Err())
			}
			code := 0
			if err != nil {
				if ee, ok := err.(*exec.ExitError); ok {
					code = ee.ExitCode()
				} else {
					t.Fatalf("INVALID actual legacy child start/wait: %v", err)
				}
			}
			if tc.malformed {
				if code == 0 || out.Len() != 0 || !strings.Contains(errout.String(), "invalid findings report") {
					t.Fatalf("wrong parse refusal: code=%d out=%s err=%s", code, out.String(), errout.String())
				}
			} else {
				if (code == 0) != tc.valid || errout.Len() != 0 {
					t.Fatalf("wrong location verdict: code=%d out=%s err=%s", code, out.String(), errout.String())
				}
				assertAgentFindingsJSON(t, out.String(), tc.line, tc.valid)
			}
			f.assertUnchanged(t, before)
			if _, err := os.Lstat(current); !os.IsNotExist(err) {
				t.Fatalf("findings invocation created/migrated platform support: %v", err)
			}
		})
	}
}
