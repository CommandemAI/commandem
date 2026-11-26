package workbench

// Workbench environment: a per-project [workbench] section in commandem.toml
// that makes a fresh slot usable without hand setup.
//
// Trigger (competitor review, 2026-11-19): other worktree managers copy
// untracked config, give each worktree its own dev-server ports and run
// setup/teardown scripts; a Commandem slot came up bare (no .env, shared
// ports, no install step), so every lane repeated that by hand.
//
// Safety rules, all enforced here and tested:
//   - only files git ignores are copied, and never over an existing file, so
//     a copy can never become a tracked change or clobber a lane's own edits;
//   - only from the same user's primary checkout (owner check on the
//     directory and on each file);
//   - copied content is never read into a log or message; reports carry
//     names only;
//   - setup/teardown run under a time limit, in their own process group, and
//     log to a file under the support directory.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/BurntSushi/toml"

	"github.com/CommandemAI/commandem/internal/filelock"
	"github.com/CommandemAI/commandem/internal/store"
)

const (
	// DefaultEnvTimeout bounds setup and teardown unless the section says so.
	DefaultEnvTimeout = 120 * time.Second
	maxEnvTimeout     = 30 * time.Minute
	// PortBase is where the first port block starts; blocks are allocated
	// first-fit above it, across every project, so two slots never overlap.
	PortBase = 41000
	portTop  = 65000
	// MaxPortBlock caps one slot's block.
	MaxPortBlock = 1000

	envSchema = 1
)

// EnvConfig is the [workbench] table of commandem.toml (additive: absent
// means a slot behaves exactly as before).
type EnvConfig struct {
	Setup          string   `toml:"setup"`
	Teardown       string   `toml:"teardown"`
	Copy           []string `toml:"copy"`
	Ports          int      `toml:"ports"`
	TimeoutSeconds int      `toml:"timeout_seconds"`
}

// Empty reports whether the section asks for nothing.
func (c EnvConfig) Empty() bool {
	return c.Setup == "" && c.Teardown == "" && len(c.Copy) == 0 && c.Ports <= 0
}

// Timeout is the limit for one setup or teardown run.
func (c EnvConfig) Timeout() time.Duration {
	if c.TimeoutSeconds <= 0 {
		return DefaultEnvTimeout
	}
	d := time.Duration(c.TimeoutSeconds) * time.Second
	if d > maxEnvTimeout {
		return maxEnvTimeout
	}
	return d
}

// PortCount is the block size to allocate (0 = none).
func (c EnvConfig) PortCount() int {
	if c.Ports <= 0 {
		return 0
	}
	if c.Ports > MaxPortBlock {
		return MaxPortBlock
	}
	return c.Ports
}

// ReadEnvConfig reads [workbench] from primary's commandem.toml. A missing
// file or section is the zero config, not an error; a malformed file is an
// error so a typo is never silently read as "no environment".
func ReadEnvConfig(primary string) (EnvConfig, error) {
	mp := filepath.Join(primary, "commandem.toml")
	if _, err := os.Stat(mp); err != nil {
		if os.IsNotExist(err) {
			return EnvConfig{}, nil
		}
		return EnvConfig{}, err
	}
	var f struct {
		Workbench EnvConfig `toml:"workbench"`
	}
	if _, err := toml.DecodeFile(mp, &f); err != nil {
		return EnvConfig{}, fmt.Errorf("read [workbench] from %s: %w", mp, err)
	}
	return f.Workbench, nil
}

// --- copying ignored files ---

// Skip is one file that was not copied, with the reason. Names only.
type Skip struct {
	Name   string `json:"name"`
	Reason string `json:"reason"`
}

// CopyReport lists names, never contents.
type CopyReport struct {
	Copied  []string `json:"copied,omitempty"`
	Skipped []Skip   `json:"skipped,omitempty"`
}

func isIgnored(dir, rel string) (bool, error) {
	cmd := exec.Command("git", "-C", dir, "check-ignore", "-q", "--", rel)
	err := cmd.Run()
	if err == nil {
		return true, nil
	}
	var ee *exec.ExitError
	if errors.As(err, &ee) && ee.ExitCode() == 1 {
		return false, nil
	}
	return false, fmt.Errorf("git check-ignore %s: %w", rel, err)
}

func ownedByMe(info os.FileInfo) bool {
	return ownedByCurrentUser(info)
}

// CopyIgnored copies the files matching patterns (globs relative to the
// primary checkout) into dir. See the package rules above.
func CopyIgnored(primary, dir string, patterns []string) (CopyReport, error) {
	var rep CopyReport
	if len(patterns) == 0 {
		return rep, nil
	}
	pinfo, err := os.Stat(primary)
	if err != nil {
		return rep, err
	}
	if !ownedByMe(pinfo) {
		return rep, fmt.Errorf("primary checkout %s is not owned by this user; nothing copied", primary)
	}
	seen := map[string]bool{}
	for _, pat := range patterns {
		clean := filepath.Clean(pat)
		if pat == "" || filepath.IsAbs(clean) || clean == ".." || strings.HasPrefix(clean, ".."+string(filepath.Separator)) {
			rep.Skipped = append(rep.Skipped, Skip{Name: pat, Reason: "pattern must be relative and stay inside the checkout"})
			continue
		}
		matches, gerr := filepath.Glob(filepath.Join(primary, clean))
		if gerr != nil {
			rep.Skipped = append(rep.Skipped, Skip{Name: pat, Reason: "bad pattern"})
			continue
		}
		sort.Strings(matches)
		for _, m := range matches {
			rel, rerr := filepath.Rel(primary, m)
			if rerr != nil || seen[rel] {
				continue
			}
			seen[rel] = true
			skip := func(reason string) { rep.Skipped = append(rep.Skipped, Skip{Name: rel, Reason: reason}) }
			if rel == ".git" || strings.HasPrefix(rel, ".git"+string(filepath.Separator)) {
				skip("inside .git")
				continue
			}
			info, lerr := os.Lstat(m)
			if lerr != nil || !info.Mode().IsRegular() {
				skip("not a regular file")
				continue
			}
			if !ownedByMe(info) {
				skip("not owned by this user")
				continue
			}
			ign, ierr := isIgnored(primary, rel)
			if ierr != nil {
				return rep, ierr
			}
			if !ign {
				skip("not ignored by git (copying would add an untracked file)")
				continue
			}
			ignDst, derr := isIgnored(dir, rel)
			if derr != nil {
				return rep, derr
			}
			if !ignDst {
				skip("not ignored in the workbench")
				continue
			}
			dst := filepath.Join(dir, rel)
			if _, serr := os.Lstat(dst); serr == nil {
				skip("already exists")
				continue
			}
			if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
				return rep, err
			}
			if err := copyNoClobber(m, dst, info.Mode().Perm()&0o700); err != nil {
				if os.IsExist(err) {
					skip("already exists")
					continue
				}
				return rep, fmt.Errorf("copy %s: %w", rel, err)
			}
			rep.Copied = append(rep.Copied, rel)
		}
	}
	return rep, nil
}

func copyNoClobber(src, dst string, perm os.FileMode) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	if perm == 0 {
		perm = 0o600
	}
	out, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_EXCL, perm)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		os.Remove(dst)
		return err
	}
	return out.Close()
}

// --- port blocks and setup state ---

// SlotEnv is one slot's recorded environment state.
type SlotEnv struct {
	Base      string `json:"base"`
	Agent     string `json:"agent"`
	Dir       string `json:"dir,omitempty"`
	PortStart int    `json:"port_start,omitempty"`
	PortCount int    `json:"port_count,omitempty"`
	SetupDone bool   `json:"setup_done,omitempty"`
}

// PortBlock is the recorded range shown by workbench list and take.
type PortBlock struct {
	Start int `json:"start"`
	Count int `json:"count"`
}

type envState struct {
	Schema int                `json:"schema"`
	Slots  map[string]SlotEnv `json:"slots"`
}

// EnvStore persists slot environment state in one file under Dir. One global
// file (not per project) so port blocks can never collide across projects.
type EnvStore struct{ Dir string }

func (s EnvStore) path() string { return filepath.Join(s.Dir, "workbench-env.json") }

// LogPath is the setup/teardown log for one slot.
func (s EnvStore) LogPath(base, agent string) string {
	return filepath.Join(s.Dir, "workbench-logs", slotKey(base, agent)+".log")
}

func slotKey(base, agent string) string { return Slugify(base) + "/" + Slugify(agent) }

// ErrEnvStateNewer is returned when the file was written by a newer schema.
var ErrEnvStateNewer = errors.New("workbench environment state was written by a newer commandem; update before changing it")

func (s EnvStore) load() (envState, error) {
	st := envState{Schema: envSchema, Slots: map[string]SlotEnv{}}
	raw, err := os.ReadFile(s.path())
	if err != nil {
		if os.IsNotExist(err) {
			return st, nil
		}
		return st, err
	}
	var in envState
	if err := json.Unmarshal(raw, &in); err != nil {
		_ = os.Rename(s.path(), s.path()+".corrupt")
		return st, nil
	}
	if in.Schema > envSchema {
		return st, ErrEnvStateNewer
	}
	if in.Slots != nil {
		st.Slots = in.Slots
	}
	return st, nil
}

func (s EnvStore) withLock(fn func(*envState) (bool, error)) error {
	if err := os.MkdirAll(s.Dir, 0o755); err != nil {
		return err
	}
	lf, err := os.OpenFile(s.path()+".lck", os.O_CREATE|os.O_RDWR, 0o644)
	if err != nil {
		return err
	}
	defer lf.Close()
	if err := filelock.Lock(lf); err != nil {
		return err
	}
	defer filelock.Unlock(lf)
	st, err := s.load()
	if err != nil {
		return err
	}
	write, err := fn(&st)
	if err != nil || !write {
		return err
	}
	st.Schema = envSchema
	raw, merr := json.MarshalIndent(st, "", "  ")
	if merr != nil {
		return merr
	}
	return store.WriteAtomic(s.path(), raw, 0o600)
}

// Lookup returns the recorded state for a slot.
func (s EnvStore) Lookup(base, agent string) (SlotEnv, bool) {
	st, err := s.load()
	if err != nil {
		return SlotEnv{}, false
	}
	e, ok := st.Slots[slotKey(base, agent)]
	return e, ok
}

// LookupDir finds the slot whose directory contains dir (nil dir match = none).
func (s EnvStore) portBlock(base, agent string) *PortBlock {
	if entry, ok := s.Lookup(base, agent); ok && entry.PortCount > 0 {
		return &PortBlock{Start: entry.PortStart, Count: entry.PortCount}
	}
	return nil
}

func (s EnvStore) LookupDir(dir string) (SlotEnv, bool) {
	st, err := s.load()
	if err != nil {
		return SlotEnv{}, false
	}
	dir = filepath.Clean(dir)
	for _, e := range st.Slots {
		if e.Dir != "" && (dir == e.Dir || strings.HasPrefix(dir, e.Dir+string(filepath.Separator))) {
			return e, true
		}
	}
	return SlotEnv{}, false
}

// Ensure records the slot and, when count > 0, allocates its port block
// (first-fit above PortBase, across all projects). An existing block is
// returned unchanged, so a slot keeps its ports across re-takes.
func (s EnvStore) Ensure(base, agent, dir string, count int) (SlotEnv, error) {
	var out SlotEnv
	err := s.withLock(func(st *envState) (bool, error) {
		key := slotKey(base, agent)
		e := st.Slots[key]
		e.Base, e.Agent, e.Dir = base, agent, filepath.Clean(dir)
		if count > 0 && e.PortCount == 0 {
			start, aerr := firstFit(st.Slots, count)
			if aerr != nil {
				return false, aerr
			}
			e.PortStart, e.PortCount = start, count
		}
		st.Slots[key] = e
		out = e
		return true, nil
	})
	return out, err
}

func firstFit(slots map[string]SlotEnv, count int) (int, error) {
	blocks := make([]SlotEnv, 0, len(slots))
	for _, e := range slots {
		if e.PortCount > 0 {
			blocks = append(blocks, e)
		}
	}
	sort.Slice(blocks, func(i, j int) bool { return blocks[i].PortStart < blocks[j].PortStart })
	cand := PortBase
	for _, b := range blocks {
		if cand+count <= b.PortStart {
			break
		}
		if end := b.PortStart + b.PortCount; end > cand {
			cand = end
		}
	}
	if cand+count > portTop {
		return 0, fmt.Errorf("no free block of %d ports below %d", count, portTop)
	}
	return cand, nil
}

// MarkSetup records whether setup has completed for a slot.
func (s EnvStore) MarkSetup(base, agent string, done bool) error {
	return s.withLock(func(st *envState) (bool, error) {
		key := slotKey(base, agent)
		e, ok := st.Slots[key]
		if !ok {
			return false, nil
		}
		e.SetupDone = done
		st.Slots[key] = e
		return true, nil
	})
}

// Forget drops a slot's record, freeing its port block.
func (s EnvStore) Forget(base, agent string) error {
	return s.withLock(func(st *envState) (bool, error) {
		key := slotKey(base, agent)
		if _, ok := st.Slots[key]; !ok {
			return false, nil
		}
		delete(st.Slots, key)
		return true, nil
	})
}

// Environ is the variable block exported to setup, teardown and commands run
// through a workbench. Empty when the slot has no ports.
func (e SlotEnv) Environ() []string {
	if e.PortCount <= 0 {
		return nil
	}
	return []string{
		"COMMANDEM_PORT=" + strconv.Itoa(e.PortStart),
		"COMMANDEM_PORT_COUNT=" + strconv.Itoa(e.PortCount),
	}
}

// --- running setup / teardown ---

// RunScript runs script with sh -c in dir, bounded by timeout, in its own
// process group (so a timeout kills the whole tree), appending output to
// logPath. The error names the cause and the log, never the output.
func RunScript(dir, script string, env []string, timeout time.Duration, logPath, label string) error {
	if err := os.MkdirAll(filepath.Dir(logPath), 0o755); err != nil {
		return err
	}
	lf, err := os.OpenFile(logPath, os.O_WRONLY|os.O_CREATE|os.O_APPEND, 0o600)
	if err != nil {
		return err
	}
	defer lf.Close()
	fmt.Fprintf(lf, "\n=== %s %s (limit %s) ===\n", time.Now().UTC().Format(time.RFC3339), label, timeout)

	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	cmd := exec.Command("sh", "-c", script)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), env...)
	cmd.Stdout, cmd.Stderr = lf, lf
	setGroup(cmd)
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("%s could not start: %w", label, err)
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	select {
	case werr := <-done:
		if werr != nil {
			fmt.Fprintf(lf, "=== %s failed: %v ===\n", label, werr)
			return fmt.Errorf("%s failed (%v); see %s", label, werr, logPath)
		}
		fmt.Fprintf(lf, "=== %s ok ===\n", label)
		return nil
	case <-ctx.Done():
		killGroup(cmd.Process.Pid)
		<-done
		fmt.Fprintf(lf, "=== %s timed out ===\n", label)
		return fmt.Errorf("%s timed out after %s; see %s", label, timeout, logPath)
	}
}
