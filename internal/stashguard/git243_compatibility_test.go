package stashguard

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// Ignore inherited repository/config/trace selectors. Every mutation below is
// confined to a new private repository, never a linked worktree or owner config.
func git243FixtureEnv(trace string) []string {
	var env []string
	for _, entry := range os.Environ() {
		if !strings.HasPrefix(entry, "GIT_") {
			env = append(env, entry)
		}
	}
	env = append(env, "GIT_CONFIG_GLOBAL="+os.DevNull, "GIT_CONFIG_SYSTEM="+os.DevNull,
		"GIT_CONFIG_NOSYSTEM=1", "GIT_OPTIONAL_LOCKS=0", "LC_ALL=C")
	if trace != "" {
		env = append(env, "GIT_TRACE2_EVENT="+trace)
	}
	return env
}

func git243Run(t *testing.T, binary, repo, trace string, args ...string) (string, int) {
	t.Helper()
	cmd := exec.Command(binary, args...)
	cmd.Dir = repo
	cmd.Env = git243FixtureEnv(trace)
	out, err := cmd.CombinedOutput()
	if err == nil {
		return string(out), 0
	}
	if exit, ok := err.(*exec.ExitError); ok {
		return string(out), exit.ExitCode()
	}
	t.Fatalf("GIT243_INSTRUMENT_INVALID: launch %s: %v", filepath.Base(binary), err)
	return "", -1
}

func git243Repo(t *testing.T, gitPath string) string {
	t.Helper()
	repo := t.TempDir()
	if out, code := git243Run(t, gitPath, repo, "", "init", "-q", "-b", "main"); code != 0 {
		t.Fatalf("GIT243_INSTRUMENT_INVALID: private init exit=%d: %s", code, out)
	}
	return repo
}

func git243BuiltinInventory(t *testing.T, gitPath string) map[string]bool {
	t.Helper()
	out, code := git243Run(t, gitPath, t.TempDir(), "", "--list-cmds=builtins")
	if code != 0 {
		t.Fatalf("GIT243_INSTRUMENT_INVALID: builtin inventory exit=%d: %s", code, out)
	}
	set := make(map[string]bool)
	for _, name := range strings.Fields(out) {
		set[name] = true
	}
	if !set["status"] || !set["stash"] {
		t.Fatal("GIT243_INSTRUMENT_INVALID: genuine git inventory lacks status/stash")
	}
	return set
}

const git243Refusal = "commandem: refused -- git stash is guarded for agent-spawned git."

// These names exist as builtins on newer Git but not Ubuntu's supported Git
// 2.43. A repo-local non-shell alias must reach the OUTER shim lookup. Passing
// -c alias.<name>=stash or using !git stash would exercise a different branch.
func TestGit243MissingBuiltinAliasesAreGuarded(t *testing.T) {
	gitPath := realGitPath(t)
	builtins := git243BuiltinInventory(t, gitPath)
	t.Run("plain-stash-opposite", func(t *testing.T) {
		repo := git243Repo(t, gitPath)
		shim := filepath.Join(setupRealGit(t, gitPath), "git")
		out, code := git243Run(t, shim, repo, "", "stash", "pop")
		if code == 0 || !strings.Contains(out, git243Refusal) {
			t.Fatalf("GIT243_DIRECT_STASH_NOT_GUARDED: exit=%d output=%q", code, out)
		}
	})
	for _, name := range []string{"backfill", "diff-pairs", "refs", "replay"} {
		t.Run(name, func(t *testing.T) {
			if builtins[name] {
				t.Skipf("installed Git has real %s builtin; same-named alias cannot execute", name)
			}
			repo := git243Repo(t, gitPath)
			if out, code := git243Run(t, gitPath, repo, "", "config", "--local", "alias."+name, "stash"); code != 0 {
				t.Fatalf("GIT243_INSTRUMENT_INVALID: local alias exit=%d: %s", code, out)
			}
			if out, code := git243Run(t, gitPath, repo, "", "config", "--local", "--get", "alias."+name); code != 0 || out != "stash\n" {
				t.Fatalf("GIT243_INSTRUMENT_INVALID: local alias not delivered: exit=%d output=%q", code, out)
			}
			// Empty repo is intentional: raw pop and a guard refusal both fail.
			// Requiring the exact guard marker makes exit status insufficient.
			raw, rawCode := git243Run(t, gitPath, repo, "", name, "pop")
			if rawCode == 0 || strings.Contains(raw, git243Refusal) {
				t.Fatalf("GIT243_INSTRUMENT_INVALID: raw empty-stash opposite exit=%d output=%q", rawCode, raw)
			}
			shim := filepath.Join(setupRealGit(t, gitPath), "git")
			out, code := git243Run(t, shim, repo, "", name, "pop")
			facts, _ := json.Marshal(map[string]any{"name": name, "actual_builtin": false,
				"raw_exit": rawCode, "raw_output": raw, "shim_exit": code,
				"guard_refusal": strings.Contains(out, git243Refusal)})
			t.Log("GIT243_ALIAS_FACTS " + string(facts))
			if code == 0 || !strings.Contains(out, git243Refusal) {
				t.Errorf("GIT243_ALIAS_BYPASS: repo-local alias.%s=stash reached raw Git instead of guard: exit=%d output=%q", name, code, out)
			}
		})
	}
}

// Without a configured same-named alias, an omitted name retains the real
// builtin behavior on newer Git. A configured stash alias is deliberately
// refused conservatively, even when newer Git would prefer its builtin.
// Trace only measured commands, never inventory/init/config setup.
// Compare exact behavior and actual process counts, never elapsed timings.
func TestGit243ConservativeLookupPreservesNewerBuiltins(t *testing.T) {
	gitPath := realGitPath(t)
	builtins := git243BuiltinInventory(t, gitPath)
	for _, name := range []string{"backfill", "diff-pairs", "refs", "replay"} {
		t.Run(name, func(t *testing.T) {
			if !builtins[name] {
				t.Skipf("installed Git has no %s builtin; alias guard is covered by the opposed test", name)
			}
			repo := git243Repo(t, gitPath)
			shim := filepath.Join(setupRealGit(t, gitPath), "git")
			dir := t.TempDir()
			rawTrace, shimTrace := filepath.Join(dir, "raw.jsonl"), filepath.Join(dir, "shim.jsonl")
			raw, rawCode := git243Run(t, gitPath, repo, rawTrace, name, "-h")
			out, code := git243Run(t, shim, repo, shimTrace, name, "-h")
			if code != rawCode || out != raw || strings.Contains(out, git243Refusal) {
				t.Errorf("GIT243_NEWER_BUILTIN_CHANGED: %s raw=(%d,%q) shim=(%d,%q)", name, rawCode, raw, code, out)
			}
			rawStarts, shimStarts := countGitProcessStarts(t, rawTrace), countGitProcessStarts(t, shimTrace)
			rawTraceBytes, err := os.ReadFile(rawTrace)
			if err != nil {
				t.Fatalf("GIT243_INSTRUMENT_INVALID: read raw measured trace: %v", err)
			}
			shimTraceBytes, err := os.ReadFile(shimTrace)
			if err != nil {
				t.Fatalf("GIT243_INSTRUMENT_INVALID: read shim measured trace: %v", err)
			}
			facts, _ := json.Marshal(map[string]any{"name": name, "actual_builtin": true,
				"raw_exit": rawCode, "shim_exit": code, "raw_git_starts": rawStarts, "shim_git_starts": shimStarts,
				"real_git": gitPath, "raw_trace_jsonl": string(rawTraceBytes), "shim_trace_jsonl": string(shimTraceBytes)})
			t.Log("GIT243_LOOKUP_FACTS " + string(facts))
			if rawStarts < 1 || shimStarts != rawStarts+1 {
				t.Errorf("GIT243_LOOKUP_COST: %s raw=%d shim=%d, want exactly one additional alias lookup", name, rawStarts, shimStarts)
			}
		})
	}
}
