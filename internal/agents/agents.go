// Package agents implements ROADMAP phase 15b on the dry-run-first
// path: polaris can run a headless Claude agent against a project in
// PLAN mode (read-only — Claude proposes, changes nothing), persist
// the proposed plan as durable state, and only execute it after an
// explicit, separate `polaris approve`.
//
// No new dependency: this drives the `claude` CLI already on PATH
// (the same binary `polaris open` uses), via `claude -p
// --permission-mode plan|acceptEdits`. Session persistence is left
// ON so `polaris sessions` shows the agent's transcript like any
// other Claude session.
//
// Spend safety here is quota/contention-aware, not dollar-based (the
// user runs Claude on a Max subscription): plan runs are bounded
// single invocations the human inspects before any execute, and
// MaxBudgetUSD is still passed as a hard backstop.
package agents

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/example-org/private-repo/internal/claudebin"
	"github.com/example-org/private-repo/internal/support"
)

// Phase is the lifecycle of one agent task. The dry-run-first
// contract: a task is always Planned before it can be Executed; there
// is no path that executes without an intervening explicit approve.
type Phase string

const (
	Running  Phase = "running"  // a claude subprocess is in flight right now
	Planned  Phase = "planned"  // plan produced, awaiting `polaris approve`
	Executed Phase = "executed" // approved + run with write permission
	Failed   Phase = "failed"   // plan or execute errored

	// Runtime phases (phase 15b full agent runtime). Added additively;
	// the synchronous ask/approve path keeps emitting the legacy four
	// above until later increments migrate it. The status/stream/
	// menubar surface gains these in their own increments.
	Queued           Phase = "queued"            // enqueued, runner hasn't picked it up
	Planning         Phase = "planning"          // runner is producing the plan
	AwaitingApproval Phase = "awaiting-approval" // plan done, needs `polaris approve`
	Executing        Phase = "executing"         // approved + running with write perm
	Done             Phase = "done"              // executed to completion
	Killed           Phase = "killed"            // SIGTERM'd via `polaris kill`
)

// State is the durable record for a project's current agent task.
// One in-flight task per project keeps the model and the status
// surface simple; a new `polaris ask` overwrites the previous record.
type State struct {
	Project   string    `json:"project"`
	Task      string    `json:"task"`
	Plan      string    `json:"plan"`
	Phase     Phase     `json:"phase"`
	Err       string    `json:"err,omitempty"`
	Model     string    `json:"model,omitempty"`  // claude --model (approve reuses the plan's)
	Effort    string    `json:"effort,omitempty"` // claude --effort (approve reuses the plan's)
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
	// RunID links this per-project "current task" pointer to its full
	// Run record (phase 15b). Empty for legacy/synchronous entries;
	// absent in v1 files (additive, defaults to "").
	RunID string `json:"run_id,omitempty"`
}

// Store persists one State per project at
// ~/Library/Application Support/polaris/agents.json. Mirrors the
// proven CheckStore pattern: RWMutex for data, a separate saveMu so
// concurrent saves can't race the tmp->path rename, path-injectable
// constructor for testability.
type Store struct {
	path   string
	mu     sync.RWMutex
	saveMu sync.Mutex
	data   map[string]*State
	runs   map[string]*AgentRun // keyed by RunID; see runs.go
}

type storeFile struct {
	SchemaVersion int               `json:"schema_version"`
	Agents        map[string]*State `json:"agents"`
	Runs          []*AgentRun       `json:"runs,omitempty"`
}

// v2 (phase 15b) adds State.RunID + the `runs` array (see runs.go).
// Purely additive: load ignores SchemaVersion and unknown fields, so
// a v1 file loads as v2 and an old binary tolerates a v2 file.
const storeSchemaVersion = 2

// StorePath is the canonical on-disk location.
func StorePath() string { return support.Path("agents.json") }

// LoadStore reads the agent store from the canonical location.
func LoadStore() (*Store, error) { return LoadStoreAt(StorePath()) }

// LoadStoreAt reads from an explicit path (testability). Missing file
// is not an error — an empty store is returned.
func LoadStoreAt(path string) (*Store, error) {
	s := &Store{path: path, data: map[string]*State{}, runs: map[string]*AgentRun{}}
	if path == "" {
		return nil, errors.New("could not determine agents store path")
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return s, nil
		}
		return nil, fmt.Errorf("read agents store: %w", err)
	}
	var f storeFile
	if err := json.Unmarshal(raw, &f); err != nil {
		return nil, fmt.Errorf("parse agents store: %w", err)
	}
	if f.Agents != nil {
		s.data = f.Agents
	}
	for _, r := range f.Runs {
		if r != nil && r.RunID != "" {
			s.runs[r.RunID] = r
		}
	}
	return s, nil
}

// Get returns the shared *State for project (nil if absent). The
// pointer aliases the store's live entry - treat it as read-only;
// mutating it races a concurrent Set/save (see save's deep copy).
func (s *Store) Get(project string) *State {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.data[project]
}

// All returns a fresh map (safe to add/remove keys), but the *State
// values alias the store's live entries - read-only, same caveat as Get.
func (s *Store) All() map[string]*State {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make(map[string]*State, len(s.data))
	for k, v := range s.data {
		out[k] = v
	}
	return out
}

func (s *Store) Set(st *State) error {
	s.mu.Lock()
	st.UpdatedAt = time.Now().UTC()
	s.data[st.Project] = st
	s.mu.Unlock()
	return s.save()
}

func (s *Store) save() error {
	s.saveMu.Lock()
	defer s.saveMu.Unlock()
	// Snapshot a DEEP copy under the read lock: json.Marshal must not
	// traverse the live map / shared *State pointers, which a
	// concurrent Set() (or a caller mutating a *State handed out by
	// Get/All) writes. State has only value fields, so *v is a full
	// copy. (Confirmed race before this: TestStoreConcurrentSaves
	// under -race.)
	s.mu.RLock()
	agents := make(map[string]*State, len(s.data))
	for k, v := range s.data {
		cp := *v
		agents[k] = &cp
	}
	runs := make([]*AgentRun, 0, len(s.runs))
	for _, r := range s.runs {
		cp := *r
		runs = append(runs, &cp)
	}
	s.mu.RUnlock()
	f := storeFile{SchemaVersion: storeSchemaVersion, Agents: agents, Runs: runs}
	if s.path == "" {
		return errors.New("no agents store path")
	}
	if err := os.MkdirAll(filepath.Dir(s.path), 0o755); err != nil {
		return fmt.Errorf("create state dir: %w", err)
	}
	data, err := json.MarshalIndent(f, "", "  ")
	if err != nil {
		return fmt.Errorf("marshal agents store: %w", err)
	}
	tmp := s.path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return fmt.Errorf("write agents store: %w", err)
	}
	if err := os.Rename(tmp, s.path); err != nil {
		return fmt.Errorf("install agents store: %w", err)
	}
	return nil
}

// MaxBudgetUSD is the hard backstop passed to every `claude` run via
// --max-budget-usd. On a Max subscription this rarely binds, but it
// guarantees a runaway agent loop can't burn unbounded credits once
// the plan included in the 20x subscription lands.
const MaxBudgetUSD = "5"

// ValidModes are the claude --permission-mode values polaris exposes
// via `polaris ask --mode`. "plan" is read-only (dry-run-first
// default); the others execute with escalating autonomy. dontAsk and
// bypassPermissions are the "approve in advance" / full-auto options.
var ValidModes = map[string]bool{
	"plan":              true,
	"acceptEdits":       true,
	"dontAsk":           true,
	"bypassPermissions": true,
	"default":           true,
}

// Run drives the agent in an explicit permission mode. Plan/Execute
// are the named convenience paths; Run backs `polaris ask --mode`,
// where a non-plan mode means "approve in advance" (no separate
// `polaris approve` step).
func Run(ctx context.Context, workingDir, task, mode, model, effort string) (string, error) {
	return runClaude(ctx, workingDir, task, mode, model, effort)
}

// Plan runs the agent in PLAN mode: read-only, Claude proposes an
// approach and changes nothing. Returns the plan text. This is the
// safe, bounded, inspect-before-execute step.
func Plan(ctx context.Context, workingDir, task, model, effort string) (string, error) {
	return runClaude(ctx, workingDir, task, "plan", model, effort)
}

// Execute runs the agent with write permission (acceptEdits). Only
// called by `polaris approve` after a human reviewed the plan.
func Execute(ctx context.Context, workingDir, task, model, effort string) (string, error) {
	return runClaude(ctx, workingDir, task, "acceptEdits", model, effort)
}

// runClaude drives the `claude` CLI headlessly. Session persistence is
// intentionally left on (no --no-session-persistence) so the agent's
// work shows up in `polaris sessions`.
// RiskyToolDenylist is applied via --disallowedTools to EVERY spawned
// agent, in every mode (including bypassPermissions). The principle:
// an unattended agent may do anything locally reversible — edit, add,
// rm a file, commit — because that all resolves to a reviewable diff
// you can revert. It may NOT do anything that escapes a reviewable
// local diff: push outward, rewrite/destroy history, or repoint
// remotes/tags. You review the agent's commits and push yourself.
// This is the safety floor that makes `--mode bypassPermissions`
// tolerable; it is not user-overridable by design.
var RiskyToolDenylist = []string{
	"Bash(git push:*)",
	"Bash(git reset:*)",
	"Bash(git rebase:*)",
	"Bash(git filter-repo:*)",
	"Bash(git filter-branch:*)",
	"Bash(git remote:*)",
	"Bash(git tag:*)",
}

// claudeArgs builds the argv for a headless agent run. Pure + exported-
// to-package so it's unit-testable without invoking claude. Order:
// flags before the positional task (the prompt is the final arg).
func claudeArgs(task, mode, model, effort string) []string {
	a := []string{
		"-p",
		"--permission-mode", mode,
		"--max-budget-usd", MaxBudgetUSD,
		"--disallowedTools", strings.Join(RiskyToolDenylist, " "),
	}
	a = append(a, modelArgs(model)...)
	a = append(a, effortArgs(effort)...)
	return append(a, task)
}

// modelArgs returns ["--model", m] for a real selection, or nothing
// for "" / "default" (let claude use its configured default). Shared
// by agent runs and the chat proxy so the safety floor is identical.
func modelArgs(model string) []string {
	if m := strings.TrimSpace(model); m != "" && m != "default" {
		return []string{"--model", m}
	}
	return nil
}

// effortArgs returns ["--effort", e] for low|medium|high, or nothing
// for "" / "default" (claude's session default). Shared so chat and
// agent runs behave identically.
func effortArgs(effort string) []string {
	switch strings.TrimSpace(effort) {
	case "low", "medium", "high":
		return []string{"--effort", strings.TrimSpace(effort)}
	default:
		return nil
	}
}

// nestedSessionVars are the env markers Claude Code sets to detect a
// genuinely nested interactive session (which would share runtime
// resources). polaris may itself be launched from inside one — the
// menubar app opened from a dev terminal, `polaris chat`/`ask` run
// from within Claude Code — but a headless `claude -p` is a separate
// process tree, not a nested session, so the guard is a false
// positive here. Stripping CLAUDECODE is exactly the escape hatch
// claude's own error message documents.
var nestedSessionVars = []string{"CLAUDECODE", "CLAUDE_CODE_SSE_PORT"}

// claudeEnv returns the parent environment minus the nested-session
// markers, so every claude polaris spawns runs cleanly regardless of
// how polaris was launched. A no-op when the vars are unset (polaris
// run normally), strictly a false-positive fix — never widens what an
// agent may do (that is governed by mode + the denylist).
func claudeEnv() []string {
	src := os.Environ()
	out := make([]string, 0, len(src))
	for _, kv := range src {
		drop := false
		for _, v := range nestedSessionVars {
			if strings.HasPrefix(kv, v+"=") {
				drop = true
				break
			}
		}
		if !drop {
			out = append(out, kv)
		}
	}
	// Ensure node/claude resolve even under a minimal GUI PATH (the
	// menubar spawns polaris with /usr/bin:/bin:/usr/sbin:/sbin).
	return claudebin.EnsurePATH(out)
}

func runClaude(ctx context.Context, workingDir, task, mode, model, effort string) (string, error) {
	claudeBin := claudebin.Path()
	if claudeBin == "" {
		return "", errors.New(claudebin.NotFoundMsg)
	}
	// Single-flight: agents share the user's Claude quota, so a second
	// concurrent run (another terminal, a script, the menubar) is
	// refused with a clear ErrBusy rather than silently doubling the
	// quota draw and risking rate-limit spillover into interactive use.
	release, lerr := Acquire(workingDir, filepath.Base(workingDir), task)
	if lerr != nil {
		return "", lerr
	}
	defer release()
	args := claudeArgs(task, mode, model, effort)
	cmd := exec.CommandContext(ctx, claudeBin, args...)
	cmd.Dir = workingDir
	cmd.Env = claudeEnv()
	out, err := cmd.Output()
	if err != nil {
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) {
			return "", fmt.Errorf("claude (%s) failed: %s",
				mode, strings.TrimSpace(string(exitErr.Stderr)))
		}
		return "", fmt.Errorf("claude (%s) failed: %w", mode, err)
	}
	return strings.TrimSpace(string(out)), nil
}
