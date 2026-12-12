// Package agents implements ROADMAP phase 15b on the dry-run-first
// path: commandem can run a headless Claude agent against a project in
// PLAN mode (read-only — Claude proposes, changes nothing), persist
// the proposed plan as durable state, and only execute it after an
// explicit, separate `commandem approve`.
//
// No new dependency: this drives the `claude` CLI already on PATH
// (the same binary `commandem open` uses), via `claude -p
// --permission-mode plan|acceptEdits`. Session persistence is left
// ON so `commandem sessions` shows the agent's transcript like any
// other Claude session.
//
// Spend safety here is quota/contention-aware, not dollar-based (the
// user runs Claude on a Max subscription): plan runs are bounded
// single invocations the human inspects before any execute, and
// MaxBudgetUSD is still passed as a hard backstop.
package agents

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/CommandemAI/commandem/internal/safegit"
	"github.com/CommandemAI/commandem/internal/worktree"
	"io"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/CommandemAI/commandem/internal/agentpolicy"
	"github.com/CommandemAI/commandem/internal/claudebin"
	"github.com/CommandemAI/commandem/internal/cliupdate"
	"github.com/CommandemAI/commandem/internal/egressproxy"
	"github.com/CommandemAI/commandem/internal/log"
	"github.com/CommandemAI/commandem/internal/policy"
	"github.com/CommandemAI/commandem/internal/sandbox"
	"github.com/CommandemAI/commandem/internal/stashguard"
	"github.com/CommandemAI/commandem/internal/store"
	"github.com/CommandemAI/commandem/internal/support"
)

// Phase is the lifecycle of one agent task. The dry-run-first
// contract: a task is always Planned before it can be Executed; there
// is no path that executes without an intervening explicit approve.
type Phase string

const (
	Running  Phase = "running"  // a claude subprocess is in flight right now
	Planned  Phase = "planned"  // plan produced, awaiting `commandem approve`
	Executed Phase = "executed" // approved + run with write permission
	Failed   Phase = "failed"   // plan or execute errored

	// Runtime phases (phase 15b full agent runtime). Added additively;
	// the synchronous ask/approve path keeps emitting the legacy four
	// above until later increments migrate it. The status/stream/
	// menubar surface gains these in their own increments.
	Queued                Phase = "queued"                  // enqueued, runner hasn't picked it up
	Planning              Phase = "planning"                // runner is producing the plan
	AwaitingApproval      Phase = "awaiting-approval"       // plan done, needs `commandem approve`
	AwaitingContextReview Phase = "awaiting_context_review" // quota relay needs an explicit context decision
	Executing             Phase = "executing"               // approved + running with write perm
	WaitingQuota          Phase = "waiting_quota"           // parked until a known provider reset
	Done                  Phase = "done"                    // executed to completion
	Killed                Phase = "killed"                  // SIGTERM'd via `commandem kill`
)

// State is the durable record for a project's current agent task.
// One in-flight task per project keeps the model and the status
// surface simple; a new `commandem ask` overwrites the previous record.
type State struct {
	Agent     string    `json:"agent,omitempty"`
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
	// WaitingInput is true when a live chat session has finished
	// Claude's turn and is waiting for the user to type. Set by the
	// chat proxy on result/error (Claude done), cleared on user turn
	// and session end. Ephemeral per-session but persisted in
	// agents.json so the status/stream pipeline can surface it.
	WaitingInput bool `json:"waiting_input,omitempty"`
	// LastChatSession is the claude session id of the most recent chat
	// the proxy itself ran for this project. The window's "Most recent"
	// (@latest) resumes THIS, not the newest file on disk - the latter
	// is frequently the user's live interactive Claude Code session,
	// which claude refuses to resume concurrently ("No conversation
	// found with session ID"). Recorded only when a real user turn was
	// sent, so abandoned spawns never become the resume target.
	LastChatSession string `json:"last_chat_session,omitempty"`
	// LastChatPrivacy is the privacy mode (standard, incognito, strict,
	// unknown) the LastChatSession ran under. A nudge, assist or handoff that
	// continues or descends from that session inherits the stricter of this and
	// its own launch privacy, so a run staged by an app helper (which carries no
	// COMMANDEM_PRIVACY_MODE) cannot launder an incognito session into
	// "standard". Absent on state written before this field existed.
	LastChatPrivacy string `json:"last_chat_privacy,omitempty"`
	// SessionPrivacies records the privacy of each chat session id this state
	// has seen (newest last, capped), so a verb that acts on a known session
	// inherits THAT session's privacy, and one that does not know the session
	// inherits the strictest of them rather than whichever tab wrote last.
	SessionPrivacies []SessionPrivacy `json:"session_privacies,omitempty"`
	// PrivacyFloor is the strictest privacy ever recorded for this state, kept
	// when the per-session list evicts old entries (FIFO at 100): an evicted
	// incognito session must never read as standard.
	PrivacyFloor string `json:"privacy_floor,omitempty"`
	// OversizeRedirects maps a PICKED session id that was too large to
	// replay to the fresh session that continued it. Without it, a pane that
	// keeps an oversized session pinned started a NEW fresh session on every
	// spawn (relaunch, reconnect, re-bind), repeating the oversize notice and
	// abandoning the previous continuation each time (owner, 2026-10-08).
	// Additive; older binaries ignore it.
	OversizeRedirects map[string]string `json:"oversize_redirects,omitempty"`
	// ChatWaitingInput is the PROVIDER-NEUTRAL sibling of WaitingInput
	// (Mission 111 follow-up, 2026-10-13): true when a live commandem chat
	// for this project -- ANY provider (claude, codex, gemini, local,
	// antigravity, a named API profile) -- finished its most recent turn and
	// is waiting for the user to type next. WaitingInput stays claude-ONLY on
	// purpose: snapshot.mergeStallInputs and rules.stalledSession pair it
	// with claude-transcript-parsed fields (LastRole/LastTurnAt/LastModel),
	// so a non-claude wait must never set it -- a genuinely stalled claude
	// session (you spoke, claude went silent) would otherwise read as parked
	// just because an unrelated codex pane happened to finish a turn. Every
	// chat proxy -- chat.go's claude path too, so the two signals stay in
	// lockstep -- sets ChatWaitingInput on turn completion (result/error) and
	// clears it on the next user turn or session end. ChatWaitingAgent names
	// which one is waiting ("claude" | "codex" | "gemini" | "local" | ...);
	// empty when ChatWaitingInput is false. Unlike WaitingInput,
	// SetChatWaitingInput UPSERTS: a codex-only project (never touched by
	// `ask`/claude chat) has no State entry yet, and a no-op-if-missing
	// contract would silently never record the signal.
	ChatWaitingInput bool `json:"chat_waiting_input,omitempty"`
	// ChatWaitingAgent is the provider name for ChatWaitingInput; see above.
	ChatWaitingAgent string `json:"chat_waiting_agent,omitempty"`
	// One entry per conversation; a pane clears only its own observation.
	ChatWaitingOwners map[string]string `json:"chat_waiting_owners,omitempty"`
}

// Store persists one State per project at
// ~/Library/Application Support/commandem/agents.json. Mirrors the
// proven CheckStore pattern: RWMutex for data, a separate saveMu so
// concurrent saves can't race the tmp->path rename, path-injectable
// constructor for testability.
type Store struct {
	path   string
	mu     sync.RWMutex
	saveMu sync.Mutex
	data   map[string]*State
	runs   map[string]*AgentRun // keyed by RunID; see runs.go
	// capsErr: the run-caps sidecar could not be read (see runcaps.go).
	capsErr error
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
func LoadStoreAt(path string) (*Store, error) { return loadStoreAt(path, true) }

// LoadStoreReadOnly is LoadStoreAt for read-only verbs: a corrupt agents.json
// is reported as an error and left untouched, never quarantined (renamed).
func LoadStoreReadOnly() (*Store, error) { return loadStoreAt(StorePath(), false) }

func loadStoreAt(path string, quarantine bool) (*Store, error) {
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
		if !quarantine {
			return nil, fmt.Errorf("agents.json is unreadable (left untouched): %w", err)
		}
		// Corrupt agents.json: quarantine the bytes and self-heal with an
		// empty store rather than failing every agent verb (queue, enqueue,
		// runner, kill) until manual repair. The run history is preserved in
		// agents.json.corrupt for recovery -- not a silent overwrite. A
		// FUTURE-schema file parses fine and is caught by reloadFromDisk's
		// write-back ceiling instead.
		if dst, qerr := store.QuarantineCorrupt(path); qerr == nil {
			log.Warnf("agents: corrupt %s quarantined to %s; starting empty (parse: %v)", path, dst, err)
		} else {
			log.Warnf("agents: corrupt %s could not be quarantined (%v); starting empty (parse: %v)", path, qerr, err)
		}
		return s, nil
	}
	if f.Agents != nil {
		s.data = f.Agents
	}
	for _, r := range f.Runs {
		if r != nil && r.RunID != "" {
			s.runs[r.RunID] = r
		}
	}
	s.restoreCaps()
	return s, nil
}

// Get returns a COPY of the State for project (nil if absent). Returning
// a copy (not the live entry) means a caller can freely read or mutate it
// without racing a concurrent Set/save -- the prior contract relied on
// callers honoring a "treat as read-only" comment, which is not
// enforceable. The provider-neutral waiting-owner map is also copied; other legacy
// fields retain their existing behavior. Task Set calls preserve the waiting
// metadata, which is owned by SetChatWaitingInput rather than task updates.
func (s *Store) Get(project string) *State {
	s.mu.RLock()
	defer s.mu.RUnlock()
	st := s.data[project]
	if st == nil {
		return nil
	}
	cp := *st
	cp.ChatWaitingOwners = cloneChatWaitingOwners(st.ChatWaitingOwners)
	return &cp
}

func (s *Store) Set(st *State) error {
	return s.mutate(func() error {
		st.UpdatedAt = time.Now().UTC()
		cp := *st
		if previous := s.data[st.Project]; previous != nil {
			// A task update does not own the independent chat observations.
			cp.ChatWaitingOwners = cloneChatWaitingOwners(previous.ChatWaitingOwners)
			cp.ChatWaitingInput = previous.ChatWaitingInput
			cp.ChatWaitingAgent = previous.ChatWaitingAgent
		} else {
			cp.ChatWaitingOwners = cloneChatWaitingOwners(st.ChatWaitingOwners)
		}
		s.data[st.Project] = &cp
		return nil
	})
}

// SetWaitingInput sets or clears the WaitingInput flag for a project.
// If no State exists for the project, SetWaitingInput is a no-op (the
// flag only makes sense alongside an existing agent/chat record).
func (s *Store) SetWaitingInput(project string, waiting bool) error {
	return s.mutate(func() error {
		st := s.data[project]
		if st == nil {
			return nil
		}
		st.WaitingInput = waiting
		st.UpdatedAt = time.Now().UTC()
		return nil
	})
}

// SetChatWaitingInput records an ambient waiting observation. Runtime callers
// pass a conversation owner; the three-argument form retains an agent-keyed
// compatibility bucket. It never refreshes an unrelated task's UpdatedAt.
func (s *Store) SetChatWaitingInput(project, agent string, waiting bool, owners ...string) error {
	owner := "legacy/" + agent
	if len(owners) > 0 {
		owner = owners[0]
	}
	if project == "" || strings.TrimSpace(agent) == "" || len(agent) > 256 || owner == "" || len(owner) > 256 {
		return fmt.Errorf("chat waiting identity is unavailable or exceeds its bound")
	}
	return s.mutate(func() error {
		st := s.data[project]
		if st == nil {
			if !waiting {
				return nil
			}
			st = &State{Project: project, CreatedAt: time.Now().UTC()}
			s.data[project] = st
		}
		if waiting {
			if st.ChatWaitingOwners == nil {
				st.ChatWaitingOwners = map[string]string{}
			}
			if _, exists := st.ChatWaitingOwners[owner]; !exists && len(st.ChatWaitingOwners) >= 128 {
				return fmt.Errorf("chat waiting owner limit reached")
			}
			st.ChatWaitingOwners[owner] = agent
		} else {
			delete(st.ChatWaitingOwners, owner)
		}
		st.ChatWaitingInput = len(st.ChatWaitingOwners) > 0
		st.ChatWaitingAgent = ""
		if st.ChatWaitingInput {
			keys := make([]string, 0, len(st.ChatWaitingOwners))
			for key := range st.ChatWaitingOwners {
				keys = append(keys, key)
			}
			sort.Strings(keys)
			st.ChatWaitingAgent = st.ChatWaitingOwners[keys[0]]
		} else {
			st.ChatWaitingOwners = nil
		}
		return nil
	})
}

func cloneChatWaitingOwners(owners map[string]string) map[string]string {
	if owners == nil {
		return nil
	}
	copy := make(map[string]string, len(owners))
	for owner, agent := range owners {
		copy[owner] = agent
	}
	return copy
}

// ChatSessionStoreKey builds the agents.json key LastChatSession/
// SetLastChatSession are keyed by. Claude's own branch is BYTE-IDENTICAL to
// what chat.go already built inline before this helper existed (a bare
// project name, or "project#claude-account:X" for a named account), so
// existing persisted keys keep resolving unchanged. A non-claude agent gets
// its own namespaced key ("project#agent:codex[#account:X]") so two agents
// chatting in the same project never collide on one last-chat pointer --
// mission 607 task 8's "owned-session continuation" needs to resolve the
// right session per agent, not whichever one wrote last.
func ChatSessionStoreKey(project, agent, account string) string {
	agent = strings.ToLower(strings.TrimSpace(agent))
	if agent == "" || agent == "claude" {
		if account != "" && account != "default" {
			return project + "#claude-account:" + account
		}
		return project
	}
	key := project + "#agent:" + agent
	if account != "" && account != "default" {
		key += "#account:" + account
	}
	return key
}

// LastChatSession returns the project's recorded most-recent chat
// session id (and whether one is recorded). Used by the chat proxy to
// resolve "@latest" to Commandem's OWN last conversation rather than the
// newest file on disk (which is often the user's live IDE session).
func (s *Store) LastChatSession(project string) (string, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	st := s.data[project]
	if st == nil || st.LastChatSession == "" {
		return "", false
	}
	return st.LastChatSession, true
}

// OversizeRedirect returns the session that continued an oversized picked
// session, if one was recorded.
func (s *Store) OversizeRedirect(project, picked string) (string, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	st := s.data[project]
	if st == nil || picked == "" {
		return "", false
	}
	to, ok := st.OversizeRedirects[picked]
	return to, ok && to != ""
}

// SetOversizeRedirect records that the oversized picked session continues as
// `to`. Upserts the project State like SetLastChatSession.
func (s *Store) SetOversizeRedirect(project, picked, to string) error {
	if picked == "" || to == "" || picked == to {
		return nil
	}
	return s.mutate(func() error {
		st := s.data[project]
		if st == nil {
			now := time.Now().UTC()
			st = &State{Project: project, CreatedAt: now}
			s.data[project] = st
		}
		if st.OversizeRedirects == nil {
			st.OversizeRedirects = map[string]string{}
		}
		st.OversizeRedirects[picked] = to
		st.UpdatedAt = time.Now().UTC()
		return nil
	})
}

// SetLastChatSession records the session id of the chat the proxy just
// ran for a project. Unlike SetWaitingInput it UPSERTS - a chat can be
// the first agent activity a project ever sees, so a missing State is
// created (not a no-op). Pass "" to clear.
func (s *Store) SetLastChatSession(project, id string) error {
	return s.mutate(func() error {
		st := s.data[project]
		if st == nil {
			now := time.Now().UTC()
			st = &State{Project: project, CreatedAt: now}
			s.data[project] = st
		}
		st.LastChatSession = id
		st.UpdatedAt = time.Now().UTC()
		return nil
	})
}

// SessionPrivacy is one recorded (session id, privacy) pair.
type SessionPrivacy struct {
	Session string `json:"session"`
	Privacy string `json:"privacy"`
}

const maxSessionPrivacies = 100

// SetLastChatSessionPrivacy is SetLastChatSession plus the privacy the session
// ran under. An empty id clears both.
func (s *Store) SetLastChatSessionPrivacy(project, id, privacy string) error {
	return s.mutate(func() error {
		st := s.data[project]
		if st == nil {
			now := time.Now().UTC()
			st = &State{Project: project, CreatedAt: now}
			s.data[project] = st
		}
		st.LastChatSession = id
		if id == "" {
			privacy = ""
		}
		st.LastChatPrivacy = privacy
		if id != "" && privacy != "" {
			st.PrivacyFloor = StricterPrivacy(st.PrivacyFloor, privacy)
			found := false
			for i := range st.SessionPrivacies {
				if st.SessionPrivacies[i].Session == id {
					// A session never becomes less private by being touched again.
					st.SessionPrivacies[i].Privacy = StricterPrivacy(st.SessionPrivacies[i].Privacy, privacy)
					found = true
				}
			}
			if !found {
				st.SessionPrivacies = append(st.SessionPrivacies, SessionPrivacy{Session: id, Privacy: privacy})
				if n := len(st.SessionPrivacies); n > maxSessionPrivacies {
					st.SessionPrivacies = append([]SessionPrivacy(nil), st.SessionPrivacies[n-maxSessionPrivacies:]...)
				}
			}
		}
		st.UpdatedAt = time.Now().UTC()
		return nil
	})
}

// ProjectChatPrivacy is the STRICTEST privacy recorded for any chat session of
// the project (the bare project key and every "project#..." key): for a verb
// that cannot say which session it descends from. Deliberately
// over-conservative: one incognito session makes every such descendant
// incognito, however recent a standard session is. "" when nothing is recorded.
func (s *Store) ProjectChatPrivacy(project string) string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := ""
	for k, st := range s.data {
		if st == nil || (k != project && !strings.HasPrefix(k, project+"#")) {
			continue
		}
		if st.LastChatPrivacy != "" {
			out = StricterPrivacy(out, st.LastChatPrivacy)
		}
		if st.PrivacyFloor != "" {
			out = StricterPrivacy(out, st.PrivacyFloor)
		}
		for _, sp := range st.SessionPrivacies {
			out = StricterPrivacy(out, sp.Privacy)
		}
	}
	return out
}

// SessionPrivacyOf is the privacy recorded for one session id of the project,
// or ("", false) when that session was never recorded.
func (s *Store) SessionPrivacyOf(project, session string) (string, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out, found := "", false
	for k, st := range s.data {
		if st == nil || (k != project && !strings.HasPrefix(k, project+"#")) {
			continue
		}
		for _, sp := range st.SessionPrivacies {
			if sp.Session == session {
				out, found = StricterPrivacy(out, sp.Privacy), true
			}
		}
		if st.LastChatSession == session && st.LastChatPrivacy != "" {
			out, found = StricterPrivacy(out, st.LastChatPrivacy), true
		}
	}
	return out, found
}

// InheritedPrivacy is what a run descending from a project's chat records: the
// session's own privacy when the caller knows the session, else the strictest
// across the project's recorded sessions, never less strict than the launch.
func (s *Store) InheritedPrivacy(project, session string) string {
	p := ""
	if session != "" {
		if sp, ok := s.SessionPrivacyOf(project, session); ok {
			p = sp
		} else {
			p = s.ProjectChatPrivacy(project)
		}
	} else {
		p = s.ProjectChatPrivacy(project)
	}
	return StricterPrivacy(launchPrivacy(), p)
}

// CopyChatPrivacy carries a project's chat session records (last session and
// every recorded privacy) to a new name, for a rename.
func (s *Store) CopyChatPrivacy(oldName, newName string) error {
	return s.mutate(func() error {
		for k, st := range s.data {
			if st == nil || (k != oldName && !strings.HasPrefix(k, oldName+"#")) {
				continue
			}
			nk := newName + strings.TrimPrefix(k, oldName)
			dst := s.data[nk]
			if dst == nil {
				now := time.Now().UTC()
				dst = &State{Project: newName, CreatedAt: now}
				s.data[nk] = dst
			}
			if dst.LastChatSession == "" {
				dst.LastChatSession = st.LastChatSession
			}
			if st.LastChatPrivacy != "" {
				dst.LastChatPrivacy = StricterPrivacy(dst.LastChatPrivacy, st.LastChatPrivacy)
			}
			if st.PrivacyFloor != "" {
				dst.PrivacyFloor = StricterPrivacy(dst.PrivacyFloor, st.PrivacyFloor)
			}
			dst.SessionPrivacies = append(dst.SessionPrivacies, st.SessionPrivacies...)
			dst.UpdatedAt = time.Now().UTC()
		}
		return nil
	})
}

// StricterPrivacy returns the more restrictive of two privacy values
// (strict > incognito > unknown > standard). Empty counts as standard.
func StricterPrivacy(a, b string) string {
	rank := func(m string) int {
		switch m {
		case PrivacyStrict:
			return 3
		case PrivacyIncognito:
			return 2
		case PrivacyUnknown:
			return 1
		}
		return 0
	}
	if a == "" {
		a = PrivacyStandard
	}
	if b == "" {
		b = PrivacyStandard
	}
	if rank(b) > rank(a) {
		return b
	}
	return a
}

// mutate runs fn (which mutates s.data / s.runs; the lock is held for
// it) as a cross-process-atomic read-modify-write of agents.json: it
// takes the file flock, RELOADS the on-disk state into the store, runs
// fn against that fresh state, then persists — all under the lock. This
// is what stops two commandem processes (e.g. `runner` transitioning a run
// while `kill`/`enqueue` writes another) from clobbering each other's
// whole-file save. With no path (in-memory test store) it degrades to a
// plain locked mutate+save. fn must not call another mutating method
// (it already holds the file flock; a nested flock on a new fd would
// self-deadlock).
//
// fn returns an error to REFUSE the write: because fn runs against the
// freshly-reloaded on-disk state, it can reject an illegal change (e.g.
// PutRun resurrecting a run another process already marked terminal) and
// the store is left untouched — mutate skips the save and returns fn's
// error. A nil return commits as before.
func (s *Store) mutate(fn func() error) error {
	if s.path == "" {
		s.mu.Lock()
		ferr := fn()
		if ferr == nil {
			ferr = s.capTerminalRunsLocked()
		}
		s.mu.Unlock()
		if ferr != nil {
			return ferr
		}
		return s.save()
	}
	var opErr error
	_ = withFileLock(s.path, func() {
		if err := s.reloadFromDisk(); err != nil {
			opErr = err
			return
		}
		s.mu.Lock()
		ferr := fn()
		if ferr == nil {
			// Housekeeping in the same critical section: cap the terminal-run
			// history so agents.json can't grow unbounded (see maxTerminalRuns).
			// Runs only on a committed write -- a refused fn leaves the store
			// byte-identical.
			ferr = s.capTerminalRunsLocked()
		}
		s.mu.Unlock()
		if ferr != nil {
			// A failed cap may follow fn's in-memory mutation. Restore the
			// exact persisted maps before returning the refused write.
			opErr = ferr
			if err := s.reloadFromDisk(); err != nil {
				opErr = errors.Join(ferr, fmt.Errorf("restore refused agents mutation: %w", err))
			}
			return
		}
		if cerr := s.writeCaps(); cerr != nil {
			opErr = cerr
			return
		}
		opErr = s.save()
	})
	return opErr
}

// reloadFromDisk replaces the in-memory maps with the current on-disk
// agents.json. Only called from mutate, under the file flock, so the
// reload+mutate+save is one atomic critical section. A missing file
// keeps the current (empty) state — there is no concurrent writer yet.
func (s *Store) reloadFromDisk() error {
	raw, err := os.ReadFile(s.path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			s.mu.Lock()
			s.restoreCaps()
			s.mu.Unlock()
			return nil
		}
		return fmt.Errorf("reload agents store: %w", err)
	}
	var f storeFile
	if err := json.Unmarshal(raw, &f); err != nil {
		// Corrupt agents.json on the WRITE path: quarantine + self-heal
		// empty, exactly as LoadStoreAt does on the read path, so a
		// mutating verb (enqueue/queue/runner/kill) tolerates a damaged
		// store instead of hard-failing until manual repair. This is what
		// makes the quarantine invariant truly unified (read AND write);
		// the corrupt bytes survive as agents.json.corrupt. A future-schema
		// file parses fine and is caught by the ceiling below, never here.
		if dst, qerr := store.QuarantineCorrupt(s.path); qerr == nil {
			log.Warnf("agents: corrupt %s quarantined to %s (write path); continuing empty (parse: %v)", s.path, dst, err)
		} else {
			log.Warnf("agents: corrupt %s could not be quarantined (%v); continuing empty (parse: %v)", s.path, qerr, err)
		}
		s.mu.Lock()
		s.data = map[string]*State{}
		s.runs = map[string]*AgentRun{}
		s.mu.Unlock()
		return nil
	}
	// Refuse to rewrite a file a newer commandem wrote: this reload feeds a
	// mutate+save, which would otherwise strip fields this binary doesn't
	// know (downgrade data loss). Reads elsewhere tolerate a future
	// version; only the write-back path guards.
	if f.SchemaVersion > storeSchemaVersion {
		return fmt.Errorf("agents.json written by a newer commandem (v%d > v%d); refusing to rewrite (run `commandem update`)",
			f.SchemaVersion, storeSchemaVersion)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if f.Agents != nil {
		s.data = f.Agents
	} else {
		s.data = map[string]*State{}
	}
	s.runs = map[string]*AgentRun{}
	for _, r := range f.Runs {
		if r != nil && r.RunID != "" {
			s.runs[r.RunID] = r
		}
	}
	s.restoreCaps()
	return nil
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
	data, err := json.MarshalIndent(f, "", "  ")
	if err != nil {
		return fmt.Errorf("marshal agents store: %w", err)
	}
	return store.WriteAtomic(s.path, data, 0o644)
}

// MaxBudgetUSD is the hard backstop passed to every `claude` run via
// --max-budget-usd. On a Max subscription this rarely binds, but it
// guarantees a runaway agent loop can't burn unbounded credits once
// the plan included in the 20x subscription lands.
const MaxBudgetUSD = "5"

// ModeNames are the claude --permission-mode values commandem exposes via
// `commandem ask/chat/enqueue --mode`, in rough escalating-autonomy order.
// commandem forwards the value verbatim to `claude --permission-mode`, so
// this set tracks claude's own choices (re-check `claude --help` on a
// claude upgrade and add any new ones here -- this is the single source
// the validation set + the --mode help/error text both derive from):
//   - plan: read-only, no execution (the dry-run-first default for ask)
//   - default: prompt for each tool that needs permission (the chat default).
//     A headless turn has nobody to answer, so it cannot edit; an approved run
//     (approve --run) executes it as acceptEdits, runner --auto-execute does not
//   - acceptEdits: auto-accept file edits, prompt for the rest
//   - dontAsk: auto-approve prompts but still honor deny rules + the hook
//   - auto: claude decides per tool (its automatic mode)
//   - bypassPermissions: skip the permission system entirely (full auto)
//
// Every mode still runs under the non-overridable RiskyToolDenylist floor
// (applied via --disallowedTools regardless of mode), so even
// bypassPermissions/auto cannot reach the egress category by name.
var ModeNames = []string{"plan", "default", "acceptEdits", "dontAsk", "auto", "bypassPermissions"}

// ValidModes is ModeNames as a set for O(1) --mode validation.
var ValidModes = func() map[string]bool {
	m := make(map[string]bool, len(ModeNames))
	for _, n := range ModeNames {
		m[n] = true
	}
	return m
}()

// ModesHelp renders the mode list for --mode flag help and invalid-mode
// errors, so there is exactly one place to update when claude adds a mode.
func ModesHelp() string { return strings.Join(ModeNames, "|") }

// Run drives the agent in an explicit permission mode. Plan/Execute
// are the named convenience paths; Run backs `commandem ask --mode`,
// where a non-plan mode means "approve in advance" (no separate
// `commandem approve` step). memLimitMB > 0 activates the RSS watchdog
// (see WatchMemory); 0 means no limit.
func Run(ctx context.Context, workingDir, task, mode, model, effort string, memLimitMB int) (string, float64, error) {
	return runClaude(ctx, workingDir, task, mode, model, effort, memLimitMB)
}

// Plan runs the agent in PLAN mode: read-only, Claude proposes an
// approach and changes nothing. Returns the plan text and the cost
// reported by the claude CLI (0 on Max plan). This is the safe,
// bounded, inspect-before-execute step.
func Plan(ctx context.Context, workingDir, task, model, effort string, memLimitMB int) (string, float64, error) {
	return runClaude(ctx, workingDir, task, "plan", model, effort, memLimitMB)
}

// Execute runs the agent with WRITE permission. mode is the stored run/plan
// permission mode (enqueue --mode); empty or "plan" falls back to "acceptEdits"
// (plan is read-only, not a write mode). "default" is forwarded as is, which in
// a headless turn cannot edit; only the human-approved path
// (ApprovedExecuteMode) upgrades it. Every mode still runs under the
// non-overridable RiskyToolDenylist floor. (Audit M4: the mode was previously
// validated + persisted but ignored -- always acceptEdits -- so an explicit
// `--mode bypassPermissions` was silently downgraded.)
// Returns the output text and the cost reported by the claude CLI (0 on Max plan).
func Execute(ctx context.Context, workingDir, task, mode, model, effort string, memLimitMB int) (string, float64, error) {
	return runClaude(ctx, workingDir, task, executeMode(mode), model, effort, memLimitMB)
}

// ExecuteTurn is Execute with the session join key retained, including when
// a turn emits a session before failing. Permissions are identical to Execute.
func ExecuteTurn(ctx context.Context, workingDir, task, mode, model, effort string, memLimitMB int) (string, string, float64, error) {
	return runClaudeTurn(ctx, workingDir, task, executeMode(mode), model, effort, "", memLimitMB, false, nil)
}

// PlanWithAccount and ExecuteTurnWithAccount preserve the queued runner's
// plan/approve lifecycle while binding both turns to the same Profile.
func PlanWithAccount(ctx context.Context, workingDir, task, model, effort string, memLimitMB int, account, agentHome string) (string, float64, error) {
	result, _, cost, err := runClaudeTurnAt(ctx, workingDir, task, "plan", model, effort, "", memLimitMB, false, nil, account, agentHome)
	return result, cost, err
}

func ExecuteTurnWithAccount(ctx context.Context, workingDir, task, mode, model, effort string, memLimitMB int, account, agentHome string) (string, string, float64, error) {
	return runClaudeTurnAt(ctx, workingDir, task, executeMode(mode), model, effort, "", memLimitMB, false, nil, account, agentHome)
}

// executeMode resolves a stored mode to the permission mode used for
// EXECUTION by the unattended runner (--auto-execute): plan / "" ->
// acceptEdits (the safe write default); any other mode, including "default",
// is forwarded verbatim (the user's explicit choice, still floored by the
// denylist). "default" prompts before each edit, so a headless turn in it
// cannot write; the runner keeps that meaning on purpose, since it is the only
// execute path with no per-run human. See ApprovedExecuteMode.
func executeMode(mode string) string {
	mode = strings.TrimSpace(mode)
	if mode == "" || mode == "plan" {
		return "acceptEdits"
	}
	return mode
}

// ApprovedExecuteMode is executeMode for a run a human just approved
// (`approve --run`, which the launch card goes through): "default" also
// becomes acceptEdits. A headless turn has nobody to answer "default"'s
// per-edit prompt, so claude denies every write and the run ends "made no
// changes" (seed run 1793828387-1dc7c776376b, where the stored "default" came
// from the owner's default_mode preference). The human's approval is the gate,
// and the same denylist floor applies in acceptEdits.
func ApprovedExecuteMode(mode string) string {
	if strings.TrimSpace(mode) == "default" {
		return "acceptEdits"
	}
	return executeMode(mode)
}

// ModeCanEditHeadless reports whether a headless execute turn in the mode the
// runner would use can write without a human answering prompts.
func ModeCanEditHeadless(mode string) bool { return executeMode(mode) != "default" }

// runClaude drives the `claude` CLI headlessly. Session persistence is
// intentionally left on (no --no-session-persistence) so the agent's
// work shows up in `commandem sessions`.
// RiskyToolDenylist is applied via --disallowedTools to EVERY spawned
// agent, in every mode (including bypassPermissions). The principle:
// an unattended agent may do anything locally reversible — edit, add,
// rm a file, commit — because that all resolves to a reviewable diff
// you can revert. It may NOT do anything that escapes a reviewable
// local diff: push outward, rewrite/destroy history, repoint
// remotes/tags, or exfiltrate over the network. You review the agent's
// commits and push yourself. This is the safety floor that makes
// `--mode bypassPermissions` (and autopilot) tolerable; it is not
// user-overridable by design.
//
// HONEST SCOPE (do not overstate this as "physically cannot push"): it is
// a best-effort DENY-BY-NAME floor. It blocks the common DIRECT egress and
// history vectors below, but claude's --disallowedTools matches on the
// command prefix, so a determined agent in bypass mode can still wrap a
// denied command to evade the matcher (e.g. `git -C <dir> push`, or
// `sh -c "curl ..."`). Closing those wrapper/flag permutations needs a
// real sandbox or network isolation, not more name patterns. The denylist
// raises the floor; it is not an airtight guarantee. For fully-unattended
// runs where that gap matters, run the agent network-isolated.
// The guardrail FLOOR moved to internal/agentpolicy (phase 298) so it is
// independently auditable + importable by the codex/gemini paths. These are
// thin RE-EXPORTS kept so the ~20 existing callers (and the other files in this
// package) are unchanged; new code should import internal/agentpolicy directly.
// The doc comments live with the definitions in that package.
var (
	RiskyToolDenylist      = agentpolicy.RiskyToolDenylist
	webFetchTools          = agentpolicy.WebFetchTools
	denylistProtectedFloor = agentpolicy.ProtectedFloor
)

func denylistFriendlyName(entry string) string { return agentpolicy.FriendlyName(entry) }
func matchDenylistEntry(allowValue string) (string, bool) {
	return agentpolicy.MatchEntry(allowValue)
}

// EffectiveDenylistWith / effectiveDenylistOver / EffectiveDenylist re-export
// internal/agentpolicy (phase 298). effectiveDenylistOver stays a lowercase
// wrapper because claudeArgs applies it over the per-project fleet-policy base.
func EffectiveDenylistWith(allowWeb bool, allow []string) (denylist, lifted, refused, unknown []string) {
	return agentpolicy.EffectiveDenylistWith(allowWeb, allow)
}

func effectiveDenylistOver(base []string, allowWeb bool, allow []string) (denylist, lifted, refused, unknown []string) {
	return agentpolicy.EffectiveDenylistOver(base, allowWeb, allow)
}

func EffectiveDenylist(allowWeb bool) []string { return agentpolicy.EffectiveDenylist(allowWeb) }

// ChatDenylist is the --disallowedTools floor for an INTERACTIVE chat session.
// allowElevated=false (the default) returns the full RiskyToolDenylist -- chat
// is then exactly as locked down as every other spawned agent, a hard wall with
// no override. allowElevated=true keeps ONLY the hard floor (denylistProtectedFloor:
// history rewrite, remote shells, publishers, cloud CLIs) as a --disallowedTools
// wall and DROPS the liftable remainder (git push / gh / curl / wget / WebFetch)
// from it, so those tools reach the PreToolUse gate instead of being blocked
// before it -- the supervising human then Allow/Denies each one (never silent).
//
// It is the interactive analogue of the per-run `--allow` hatch: the SAME
// reachable set (RiskyToolDenylist minus denylistProtectedFloor), but decided live by
// a watching human rather than a flag. The hard floor is NEVER liftable, here or
// anywhere. SAFETY: the caller MUST pass allowElevated=true ONLY when a live
// PreToolUse gate exists (settingsJSON != ""); without the gate, a dropped entry
// would run UNGATED. Pure + exported for unit testing.
func ChatDenylist(allowElevated bool) []string { return agentpolicy.ChatDenylist(allowElevated) }

// MatchElevatedTool reports whether a gated tool call corresponds to a LIFTABLE
// denylist entry -- the set interactive chat elevates to a human prompt rather
// than hard-denying. `tool` is the claude tool name; `command` is the Bash
// command string (empty for non-Bash tools like WebFetch). It returns the
// friendly label for the prompt ("git push", "gh", "WebFetch") when matched. A
// hard-floor tool NEVER matches here (and can't reach the gate anyway -- claude
// blocks it via --disallowedTools), so an "elevated" label can only ever mark a
// liftable tool. The Bash match is word-boundary aware ("git push origin" hits
// "git push", but "git pushup" does not). Pure + exported for unit testing.
func MatchElevatedTool(tool, command string) (friendly string, ok bool) {
	return agentpolicy.MatchElevatedTool(tool, command)
}

// MatchFloorTool reports whether a gated tool call corresponds to a HARD-FLOOR
// denylist entry (git history rewrite, remote shells, publishers, cloud CLIs)
// -- the set that reaches the gate ONLY when the session armed one-time
// overrides (policyChatWall drops the floor from --disallowedTools there).
// Mirrors MatchElevatedTool's matching exactly; the two sets are disjoint by
// construction. Pure + exported for unit testing.
func MatchFloorTool(tool, command string) (friendly string, ok bool) {
	return agentpolicy.MatchFloorTool(tool, command)
}

// claudeArgs builds the argv for a headless agent run. Pure + exported-
// to-package so it's unit-testable without invoking claude. Order:
// flags before the positional task (the prompt is the final arg).
// allow is the per-run `--allow` escape hatch (nil for every non-autopilot/
// orchestrate/conduct path); EffectiveDenylistWith folds it into the floor.
func claudeArgs(workingDir, task, mode, model, effort string, allowWeb bool, allow []string) []string {
	return claudeArgsWithPolicy(policy.EffectiveFor(workingDir), task, mode, model, effort, allowWeb, allow)
}

func claudeArgsWithPolicy(eff policy.Effective, task, mode, model, effort string, allowWeb bool, allow []string) []string {
	// FLEET POLICY: the deny base is the project's effective policy (default
	// floor minus explicit unsafe_allow lifts, plus user deny entries), with
	// the ask tier FOLDED INTO deny -- an unattended run has no human to ask,
	// and "ask me first" means "not without me". Per-run flags apply last,
	// unchanged. Lifts are disclosed at spawn (see runClaudeTurnLocked).
	denylist, _, _, _ := effectiveDenylistOver(eff.UnattendedDenyEntries(), allowWeb, allow)
	a := []string{
		"-p",
		"--permission-mode", mode,
		"--max-budget-usd", MaxBudgetUSD,
		"--disallowedTools", strings.Join(denylist, " "),
	}
	a = append(a, modelArgs(model)...)
	a = append(a, effortArgs(effort)...)
	// Prompt is the final positional; the "--" end-of-options separator is
	// added by withStreamJSON (the LAST transform), so it lands after every
	// flag-splice (resume, stream-json) rather than trapping them as
	// positionals. See withStreamJSON.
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

// effortArgs returns ["--effort", e] for the CLI's accepted set
// (low|medium|high|xhigh|max, verified against claude --help on 2.1.165),
// or nothing for "" / "default" (claude's session default). xhigh/max are
// Opus-tier (the CLI errors clearly if paired with sonnet/haiku -- we pass
// the choice through and let it enforce). Shared so chat + agent runs
// behave identically.
func effortArgs(effort string) []string {
	switch strings.TrimSpace(effort) {
	case "low", "medium", "high", "xhigh", "max":
		return []string{"--effort", strings.TrimSpace(effort)}
	default:
		return nil
	}
}

// claudeEnv is the per-spawn environment for a headless claude. The strip
// + PATH logic now lives once in claudebin.CleanEnv (it was hand-copied
// four times); this thin alias keeps the local call sites readable.
func claudeEnv() []string { return claudebin.CleanEnv() }

// IsUnattendedChild reports whether THIS process was spawned inside an
// unattended agent run (the COMMANDEM_AGENT_RUN marker RunTurn sets). Used to
// refuse self-escalation paths -- e.g. a run cannot arm its own cap broker
// (best-effort, the marker's honesty class: an agent could strip the env).
func IsUnattendedChild() bool { return os.Getenv("COMMANDEM_AGENT_RUN") == "1" }

// withStreamJSON splices --output-format stream-json --verbose into argv ahead
// of the trailing positional task, then a "--" end-of-options separator right
// before the prompt. This is the LAST transform before exec, so the separator
// lands after EVERY flag (resume, stream-json, the floor) -- which is why the
// separator lives here and not in claudeArgs (adding it earlier trapped the
// later flag-splices as positionals, so claude ran without stream-json: the
// A-sweep dogfood regression, 2026-08-29). The "--" is load-bearing because the
// cross-project memory seed ALWAYS starts with "--- REFERENCE: lessons ...",
// which claude would otherwise parse as an unknown flag and error on turn 1.
// claude honors "--" (verified). Switching to stream-json is what lets runClaude
// contribute rate_limit_event telemetry the same way the chat path does --
// TestProbeRateLimitEvent confirmed claude -p emits the event with this shape.
func withStreamJSON(args []string) []string {
	if len(args) == 0 {
		return args
	}
	task := args[len(args)-1]
	out := make([]string, 0, len(args)+4)
	out = append(out, args[:len(args)-1]...)
	out = append(out,
		"--output-format", "stream-json",
		"--verbose", // stream-json emits full events only with --verbose
		"--",        // end of options: the prompt is positional even if it starts with "--"
	)
	return append(out, task)
}

// parseAgentRun reads one headless run's stream-json output, contributes
// per-line side-effects (rate-limit telemetry via the injected recorder;
// captures the session id from the system-init event), and extracts the
// final result text from claude's "result" event. Pure (no I/O beyond
// the reader + the injected recorder), so it's unit-testable without
// spawning claude -- TestParseAgentRun pins the contract against a
// canned transcript captured by the probe.
//
// The recorder argument lets tests verify telemetry calls without
// touching the filesystem; runClaude passes recordRateLimitEvent.
//
// resultText is the assistant's final answer (mirrors the prior plain-
// text runClaude return). errMsg is non-empty iff claude reported an
// error event (which the caller surfaces as a runClaude error).
// mcpServers is the sorted, deduplicated set of observed MCP server names;
// the caller records it once the session ID is known (phase 491).
// maxStreamLineBytes caps a single claude stream-json line. One event (a
// result with a large file-context dump) can be big, so the cap is
// generous; a line past it stops the scan and is surfaced as a loud error
// (never a silent truncation). Shared by parseAgentRun and the chat reader.
const maxStreamLineBytes = 64 * 1024 * 1024

func parseAgentRun(r io.Reader, projectName string,
	record func(project, session string, ev ChatEvent),
) (resultText, sessionID, errMsg string, costUSD float64, mcpServers []string, scanErr error) {
	return parseAgentRunForAccount(r, projectName, "default", record)
}

// tally is optional (variadic so the existing callers and fixtures stay
// unchanged): when present, each turn's reported usage accumulates into it.
func parseAgentRunForAccount(r io.Reader, projectName, account string,
	record func(project, session string, ev ChatEvent), tally ...*TokenTally,
) (resultText, sessionID, errMsg string, costUSD float64, mcpServers []string, scanErr error) {
	d := parseAgentRunDetail(r, projectName, account, record, tally...)
	return d.resultText, d.sessionID, d.errMsg, d.costUSD, d.mcpServers, d.scanErr
}

// agentRunDetail is everything one headless turn's stream reports. planText
// and planFile exist for plan mode: current claude CLIs write the plan to
// <config>/plans/<slug>.md with the Write tool and then call ExitPlanMode,
// which headless sessions reject ("No such tool available: ExitPlanMode"),
// so the result text is only a pointer at the file (2026-09-24: the runner's
// "plan" for mission 542 was one sentence naming a 320-line file the app
// never showed). resolvePlanResult turns these into the real plan.
type agentRunDetail struct {
	resultText, sessionID, errMsg string
	costUSD                       float64
	zeroCostReported              bool // explicit provider result, distinct from absent cost
	mcpServers                    []string
	scanErr                       error
	planText                      string // ExitPlanMode's input.plan, when emitted
	planFile                      string // last plans/*.md the turn wrote
}

func parseAgentRunDetail(r io.Reader, projectName, account string,
	record func(project, session string, ev ChatEvent), tally ...*TokenTally,
) (d agentRunDetail) {
	return parseAgentRunDetailObserved(r, projectName, account, record, nil, tally...)
}

type sessionObserverKey struct{}

// WithSessionObserver returns a context whose headless Claude turns call fn
// with the session id the moment the stream's init event reports it, instead
// of only returning it at turn end. fn runs on the goroutine that is running
// the turn, so a caller may mutate its own run record from it without a lock.
// It is how a queue run records its session while still in flight.
func WithSessionObserver(ctx context.Context, fn func(sessionID string)) context.Context {
	return context.WithValue(ctx, sessionObserverKey{}, fn)
}

// NotifySessionObserver delivers a session id to the observer on ctx, as the
// real stream parser does. Exported so a caller-level test can drive the real
// context wiring with a fake turn. No-op without an observer.
func NotifySessionObserver(ctx context.Context, id string) {
	if fn := sessionObserverFrom(ctx); fn != nil {
		fn(id)
	}
}

func sessionObserverFrom(ctx context.Context) func(string) {
	fn, _ := ctx.Value(sessionObserverKey{}).(func(string))
	return fn
}

func parseAgentRunDetailObserved(r io.Reader, projectName, account string,
	record func(project, session string, ev ChatEvent), onSession func(string), tally ...*TokenTally,
) (d agentRunDetail) {
	var resultText, sessionID, errMsg string
	var costUSD float64
	var mcpServers []string
	var scanErr error
	var pendingContinuity []ContinuityObservation
	defer func() {
		d.resultText, d.sessionID, d.errMsg, d.costUSD, d.mcpServers, d.scanErr =
			resultText, sessionID, errMsg, costUSD, mcpServers, scanErr
	}()
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 0, 64*1024), maxStreamLineBytes)
	now := time.Now()
	servers := make(map[string]struct{})
	for sc.Scan() {
		line := sc.Bytes()
		if len(tally) > 0 {
			observeClaudeModel(line, tally[0])
		}

		// Shared dispatch: mapClaudeEvent is the canonical parser the
		// chat path already uses. Hooking it here means agent runs
		// contribute rate-limit observations the same way chat does,
		// so the runner quota gate (RunnerShouldPause) sees agent-side
		// telemetry too -- that was the unblocked premise the probe
		// confirmed.
		for _, ev := range mapClaudeEventForAccount(line, now, account) {
			if ev.ContinuityReason != "" && ev.ContinuityReason != ContinuityNone && ev.ContinuityReason.Valid() {
				observedAt, _ := time.Parse(time.RFC3339Nano, ev.Ts)
				observation := ContinuityObservation{Reason: ev.ContinuityReason, ObservedAt: observedAt}
				if sessionID == "" {
					pendingContinuity = append(pendingContinuity, observation)
				} else {
					RecordContinuityObservation(sessionID, observation.Reason, observation.ObservedAt)
				}
			}
			switch ev.Event {
			case "session":
				if ev.Session != "" {
					first := sessionID != ev.Session
					sessionID = ev.Session
					if first && onSession != nil {
						onSession(sessionID)
					}
					for _, observation := range pendingContinuity {
						RecordContinuityObservation(sessionID, observation.Reason, observation.ObservedAt)
					}
					pendingContinuity = nil
				}
			case "tool":
				if rest, ok := strings.CutPrefix(ev.Tool, "mcp__"); ok {
					server, _, _ := strings.Cut(rest, "__")
					servers[server] = struct{}{}
				}
				if ev.Tool == "Write" && isPlanFile(ev.FilePath) {
					d.planFile = ev.FilePath
				}
			case "tool_result":
				ScreenForInjection(projectName, "tool_result", ev.Text)
			case "plan":
				d.planText = ev.Text
			case "ratelimit":
				if record != nil {
					record(projectName, sessionID, ev)
				}
				// A BLOCKED window is a refusal, not telemetry. claude
				// reports it on the rate_limit_event and then ends the turn
				// without an error result, so a run that spent nothing used
				// to finish "successfully" with empty output -- the quota
				// story readable only in the telemetry nobody joined to the
				// receipt. Convert it here, in the words ClassifyQuotaError
				// already reads, so the window + reset survive to the run.
				if quotaBlockedStatus(ev.RateStatus) && errMsg == "" {
					errMsg = claudeRateLimitRefusal(ev)
				}
			case "result":
				if len(tally) > 0 {
					tally[0].Add(int64(ev.PromptTokens), int64(ev.OutputTokens))
				}
			case "error":
				errMsg = ev.Message
			}
		}

		// Result text: mapClaudeEvent intentionally drops it (the
		// chat path streams deltas instead), so extract here. Only
		// the `result` event carries the assembled final answer.
		var head struct {
			Type string `json:"type"`
		}
		if err := json.Unmarshal(line, &head); err != nil || head.Type != "result" {
			continue
		}
		var rr struct {
			Result   string   `json:"result"`
			IsError  bool     `json:"is_error"`
			CostUSD  *float64 `json:"total_cost_usd"`
			NumTurns int      `json:"num_turns"`
		}
		if json.Unmarshal(line, &rr) == nil {
			if !rr.IsError {
				resultText = rr.Result
			}
			// total_cost_usd is reported on the result event; capture it for
			// the autopilot budget cap (callers that don't need it ignore it).
			if rr.CostUSD != nil {
				d.zeroCostReported = *rr.CostUSD == 0
				if *rr.CostUSD > 0 {
					costUSD = *rr.CostUSD
				}
			}
		}
	}
	if scanErr = sc.Err(); scanErr != nil {
		// A scanner failure (most likely a single stream-json line past
		// the 8MB cap) stops us reading claude's stdout mid-stream. Drain
		// the rest so claude can finish writing and exit -- otherwise it
		// blocks on a full pipe and cmd.Wait() wedges forever (the
		// unattended runner has no ctx-cancel rescue, so this would hold
		// the single-flight lock until `commandem kill`).
		_, _ = io.Copy(io.Discard, r)
	}
	for server := range servers {
		mcpServers = append(mcpServers, server)
	}
	sort.Strings(mcpServers)
	return d
}

// observeClaudeModel feeds the model Claude's stream-json itself names to the
// run's tally: the system init event's "model", else (when no init named one)
// the first key of the result event's "modelUsage". A structured field is what
// ran; the model's own reply text is only a self-report (2026-11-22: haiku
// "self-reported Sonnet 5.5" in `doctor --live` because nothing fed this).
func observeClaudeModel(line []byte, tally *TokenTally) {
	if tally == nil || !bytes.Contains(line, []byte(`"model`)) {
		return
	}
	var ev struct {
		Type       string                     `json:"type"`
		Subtype    string                     `json:"subtype"`
		Model      string                     `json:"model"`
		ModelUsage map[string]json.RawMessage `json:"modelUsage"`
	}
	if json.Unmarshal(line, &ev) != nil {
		return
	}
	switch {
	case ev.Type == "system" && ev.Subtype == "init" && ev.Model != "":
		tally.SetActualModel(ev.Model)
	case ev.Type == "result" && tally.ActualModel() == "" && len(ev.ModelUsage) > 0:
		names := make([]string, 0, len(ev.ModelUsage))
		for name := range ev.ModelUsage {
			names = append(names, name)
		}
		sort.Strings(names)
		tally.SetActualModel(names[0])
	}
}

// maxPlanBytes bounds a plan stored on the run record (agents.json) and
// rendered by the app; a plan past it is cut on a line boundary with a note
// naming the file that holds the rest.
const maxPlanBytes = 64 << 10

// isPlanFile reports whether path is a claude plan-mode plan file:
// <config dir>/plans/<slug>.md. In plan mode that is the only file claude may
// write, so a Write there is the plan.
func isPlanFile(path string) bool {
	return path != "" && strings.EqualFold(filepath.Ext(path), ".md") &&
		filepath.Base(filepath.Dir(path)) == "plans"
}

// resolvePlanResult returns the plan a plan-mode turn produced: the plan
// file's contents when the turn wrote one and it is readable, else
// ExitPlanMode's plan text, else the turn's result text (older CLIs, and
// agents that answer in prose). read is injected for tests.
func resolvePlanResult(result, planText, planFile string, read func(string) ([]byte, error)) string {
	if isPlanFile(planFile) && read != nil {
		if b, err := read(planFile); err == nil {
			if s := strings.TrimSpace(string(b)); s != "" {
				return capPlan(s, planFile)
			}
		}
	}
	if s := strings.TrimSpace(planText); s != "" {
		return capPlan(s, planFile)
	}
	return result
}

// planFileRef finds a plans/*.md path named inside plan text -- what runs
// planned before resolvePlanResult stored in place of the plan ("the full
// plan is written to /Users/x/.claude/plans/slug.md").
var planFileRef = regexp.MustCompile("(/[^\\s'\"`<>()]+/plans/[^\\s'\"`<>()]+\\.md)")

// ResolveStoredPlan returns the plan to show or execute for a stored run
// plan. A plan that only POINTS at a plan file (runs planned before the
// parser captured the file) is replaced by that file when it is readable and
// longer than the pointer; any other plan is returned unchanged.
func ResolveStoredPlan(plan string, read func(string) ([]byte, error)) string {
	m := planFileRef.FindString(plan)
	if m == "" || read == nil {
		return plan
	}
	b, err := read(m)
	if err != nil {
		return plan
	}
	file := strings.TrimSpace(string(b))
	if len(file) <= len(strings.TrimSpace(plan)) {
		return plan
	}
	return capPlan(file, m)
}

func capPlan(s, planFile string) string {
	if len(s) <= maxPlanBytes {
		return s
	}
	cut := strings.LastIndexByte(s[:maxPlanBytes], '\n')
	if cut <= 0 {
		cut = maxPlanBytes
	}
	note := "\n\n[plan truncated for display"
	if planFile != "" {
		note += "; full plan: " + planFile
	}
	return strings.TrimRight(s[:cut], "\n") + note + "]"
}

func runClaude(ctx context.Context, workingDir, task, mode, model, effort string, memLimitMB int) (string, float64, error) {
	// allowWeb=false + allow=nil: the ask/plan/execute/runner paths keep the
	// full egress floor. Only autopilot/orchestrate/conduct lift the web subset
	// (--allow-web) or specific entries (--allow), via RunTurn.
	result, _, costUSD, err := runClaudeTurn(ctx, workingDir, task, mode, model, effort, "", memLimitMB, false, nil)
	return result, costUSD, err
}

// RunTurn runs ONE headless claude turn and returns its result text, the
// session id (for chaining a follow-up via resumeID), and the run cost.
// Pass an empty resumeID for the first turn and the returned sessionID for
// each subsequent one. This is the session-aware primitive the autopilot
// loop drives; the RiskyToolDenylist applies on every turn exactly as for
// any other agent run (claudeArgs).
// allowWeb=true lifts the web-fetch subset of the floor for this run (autopilot
// --allow-web); false keeps the full RiskyToolDenylist. allow is the per-run
// `--allow` escape hatch (nil for none): the named denylist entries lifted for
// THIS run, hard-floor entries refused. See EffectiveDenylistWith.
func RunTurn(ctx context.Context, workingDir, task, mode, model, effort, resumeID string, memLimitMB int, allowWeb bool, allow []string) (result, session string, costUSD float64, err error) {
	return RunTurnWithAccount(ctx, workingDir, task, mode, model, effort, resumeID, memLimitMB, allowWeb, allow, "", "")
}

// RunTurnWithAccount binds a headless Claude turn to one validated Profile.
// The empty values preserve the inherited provider default exactly.
func RunTurnWithAccount(ctx context.Context, workingDir, task, mode, model, effort, resumeID string, memLimitMB int, allowWeb bool, allow []string, account, agentHome string) (result, session string, costUSD float64, err error) {
	return runClaudeTurnAt(ctx, workingDir, task, mode, model, effort, resumeID, memLimitMB, allowWeb, allow, account, agentHome)
}

// RunSidecar runs a one-shot side query WITHOUT taking the single-flight
// quota lock. It backs the chat proxy's "sidecar reply" (roadmap phase 30):
// answer a quick side question WHILE the main chat turn is still running,
// without forking the live claude session (--resume of a held session is
// refused; the fork-live limitation is real). The CALLER (Chat) already
// holds the per-project lock for the whole session, and a sidecar is a
// child quota draw of that session, so re-Acquiring would self-refuse with
// ErrBusy -- hence runClaudeTurnLocked. Every OTHER guardrail is inherited
// unchanged: the RiskyToolDenylist floor, the MaxBudgetUSD cap, and the
// per-turn timeout (all via runClaudeTurnLocked -> claudeArgs).
//
// mode is fixed "default" (a plain Q&A turn, no auto-edit intent); the
// sidecar is meant to ANSWER using the supplied context, not to act. It has
// no --resume, so it never touches the live session's transcript; the
// conversational context rides IN THE PROMPT (see buildSidecarPrompt).
func RunSidecar(ctx context.Context, workingDir, prompt, model, effort string, memLimitMB int) (string, float64, error) {
	result, _, costUSD, err := runClaudeTurnLocked(ctx, workingDir, prompt, "default", model, effort, "", memLimitMB, false, nil)
	return result, costUSD, err
}

// defaultTurnTimeout is the per-turn wall-clock cap for a headless claude turn.
// A real autopilot turn can run many minutes (lots of tool calls), so it is
// deliberately generous -- the point is to bound a HUNG turn, not a busy one.
const defaultTurnTimeout = 20 * time.Minute

// turnTimeout returns the per-turn cap, overridable with COMMANDEM_TURN_TIMEOUT
// (a Go duration, e.g. "45m") for unusually long-horizon runs.
func turnTimeout() time.Duration {
	if v := os.Getenv("COMMANDEM_TURN_TIMEOUT"); v != "" {
		if d, err := time.ParseDuration(v); err == nil && d > 0 {
			return d
		}
	}
	return defaultTurnTimeout
}

// defaultStallTimeout is the no-output-at-all cap for a headless claude turn,
// distinct from turnTimeout: this fires on SILENCE (zero bytes read from
// claude's stdout for the whole window), not on total duration -- a turn
// doing real, visible work for the entire turnTimeout is never touched by
// it. It exists because a wedged claude (a hung MCP server, a stuck tool
// call holding the pipe open, a stalled network read) produces no output
// AND no error text, so the 20-minute total cap silently burns the whole
// budget on a hang indistinguishable from real work -- and once killed,
// both errMsg and stderr are empty, so the resulting error was a blank
// "claude (mode) failed: " with no diagnosis. Found 2026-09-26: three
// ImpossibleBench research cells hung for exactly this reason, only ever
// caught by the CALLING harness's own external 900s wall clock, three
// times slower than this catches it and with no clue why.
const defaultStallTimeout = 5 * time.Minute

// stallTimeout returns the no-output cap, overridable with
// COMMANDEM_TURN_STALL_TIMEOUT (a Go duration, e.g. "2m"). turnTimeout's
// own min-of-both-deadlines behavior (context.WithTimeout) means a shorter
// turnTimeout still wins, so this can never make a turn wait LONGER.
func stallTimeout() time.Duration {
	if v := os.Getenv("COMMANDEM_TURN_STALL_TIMEOUT"); v != "" {
		if d, err := time.ParseDuration(v); err == nil && d > 0 {
			return d
		}
	}
	return defaultStallTimeout
}

// stallWatchdog wraps a claude turn's stdout pipe to detect silence. Read
// forwards bytes unchanged and resets the stall clock on complete progress
// events, never keep_alive transport heartbeats. run cancels the turn when
// `window` passes without progress, and fired records that THIS
// watchdog -- not the outer turnTimeout or an outer caller's ctx -- is why
// the process died, so the caller can report a diagnosis instead of a blank
// error. Read/fired are safe to call concurrently: run only ever WRITES to
// firedFlag from its own goroutine, after which it returns, so a caller
// reading fired() after run has stopped (via its own ctx) never races it.
type stallWatchdog struct {
	r         io.Reader
	reset     chan struct{}
	mu        sync.Mutex
	firedFlag bool
	line      []byte // owned by Read; bounded by the stream scanner's limit
	oversize  bool
}

func newStallWatchdog(r io.Reader) *stallWatchdog {
	return &stallWatchdog{r: r, reset: make(chan struct{}, 1)}
}

func (w *stallWatchdog) Read(p []byte) (int, error) {
	n, err := w.r.Read(p)
	for _, b := range p[:n] {
		if b != '\n' {
			if len(w.line) < maxStreamLineBytes && !w.oversize {
				w.line = append(w.line, b)
			} else {
				w.oversize = true
			}
			continue
		}
		if !w.oversize {
			var event struct {
				Type string `json:"type"`
			}
			if json.Unmarshal(w.line, &event) == nil && knownClaudeTypes[event.Type] && event.Type != "keep_alive" {
				select {
				case w.reset <- struct{}{}:
				default:
				}
			}
		}
		w.line = w.line[:0]
		w.oversize = false
	}
	return n, err
}

func (w *stallWatchdog) fired() bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.firedFlag
}

// run blocks until ctx is done (the caller stops watching -- the normal
// case, once the turn's stdout hits EOF) or `window` passes with no progress
// events, in which case it calls cancel and records that it fired.
func (w *stallWatchdog) run(ctx context.Context, window time.Duration, cancel context.CancelFunc) {
	timer := time.NewTimer(window)
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-w.reset:
			if !timer.Stop() {
				<-timer.C
			}
			timer.Reset(window)
		case <-timer.C:
			w.mu.Lock()
			w.firedFlag = true
			w.mu.Unlock()
			cancel()
			return
		}
	}
}

// runClaudeTurn is the core single-turn run: spawn one headless claude
// (optionally resuming `resumeID`), parse its stream-json, and return the
// result text + session id + cost. runClaude wraps it for the plain
// (string, error) callers; RunTurn exposes it for the autopilot loop.
func runClaudeTurn(ctx context.Context, workingDir, task, mode, model, effort, resumeID string, memLimitMB int, allowWeb bool, allow []string) (result, session string, costUSD float64, err error) {
	return runClaudeTurnAt(ctx, workingDir, task, mode, model, effort, resumeID, memLimitMB, allowWeb, allow, "", "")
}

func runClaudeTurnAt(ctx context.Context, workingDir, task, mode, model, effort, resumeID string, memLimitMB int, allowWeb bool, allow []string, account, agentHome string) (result, session string, costUSD float64, err error) {
	// Single-flight: agents share the user's Claude quota, so a second
	// concurrent run (another terminal, a script, the menubar) is
	// refused with a clear ErrBusy rather than silently doubling the
	// quota draw and risking rate-limit spillover into interactive use.
	release, lerr := Acquire(workingDir, filepath.Base(workingDir), task)
	if lerr != nil {
		return "", "", 0, lerr
	}
	defer release()
	result, session, costUSD, err = runClaudeTurnLockedAt(ctx, workingDir, task, mode, model, effort, resumeID, memLimitMB, allowWeb, allow, account, agentHome)
	return result, session, costUSD, ClassifyQuotaError("claude", account, err)
}

// runClaudeTurnLocked is runClaudeTurn WITHOUT the single-flight Acquire.
// Two callers: runClaudeTurn (which takes the lock first), and the chat
// proxy's sidecar runner -- the chat session already HOLDS the per-project
// lock for its whole lifetime, so a sidecar re-acquiring would self-refuse
// with ErrBusy. A sidecar is a child quota draw of the session that owns
// the lock, not an unaccounted concurrent agent; every other guardrail
// (denylist floor, budget cap, per-turn timeout) applies unchanged via
// claudeArgs below.
// egressSandboxEnabled is the opt-in for by-construction egress isolation
// (COMMANDEM_EGRESS_SANDBOX=1). Default OFF: it requires the agent to honor
// HTTPS_PROXY (verified per model CLI) -- turning it on by default before that
// is confirmed would break every unattended run, so it ships opt-in. The
// MECHANISM is proven (internal/egressproxy + internal/sandbox e2e); the switch
// is the rollout gate. See the provably safe execution note (internal).
func egressSandboxEnabled() bool { return os.Getenv("COMMANDEM_EGRESS_SANDBOX") == "1" }

// sandboxWritablePaths is the FULL-confinement opt-in (phase 347,
// `autopilot --sandbox`): a colon-separated list of directories the run may
// write (its worktree). Non-empty implies BOTH walls -- write confinement AND
// loopback-only egress through the whitelisting proxy. Set by the dispatching
// verb for its own process tree; empty = the write wall is off.
func sandboxWritablePaths() []string {
	raw := strings.TrimSpace(os.Getenv("COMMANDEM_SANDBOX_WRITABLE"))
	if raw == "" {
		return nil
	}
	var out []string
	for _, p := range strings.Split(raw, ":") {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}

type writeConfinementKey struct{}
type writeConfinementRequest struct{ paths []string }
type protectedFilesKey struct{}
type protectedFilesRequest struct{ paths []string }

// WithWriteConfinement asks the provider spawn to fail closed unless the OS
// can enforce that writes stay inside writable. Unlike the historical
// COMMANDEM_SANDBOX_WRITABLE switch, this is scoped to one turn: concurrent
// runner workers cannot overwrite each other's process-wide environment.
// Passing no paths creates a genuinely read-only turn apart from the narrow
// Claude transcript and Bash-scratch directories added by setupEgressSandbox.
func WithWriteConfinement(ctx context.Context, writable ...string) context.Context {
	paths := append([]string(nil), writable...)
	return context.WithValue(ctx, writeConfinementKey{}, writeConfinementRequest{paths: paths})
}

func writeConfinement(ctx context.Context) ([]string, bool) {
	req, ok := ctx.Value(writeConfinementKey{}).(writeConfinementRequest)
	return append([]string(nil), req.paths...), ok
}

// WriteConfinementRequested reports whether a caller armed the turn-scoped
// write wall. It exists so command-layer tests can pin the safety handoff
// without spawning or spending a provider turn.
func WriteConfinementRequested(ctx context.Context) bool {
	_, ok := writeConfinement(ctx)
	return ok
}

// WithProtectedFiles attaches exact canonical paths that the OS sandbox must
// deny writes to even though their parent worktree is writable. It is scoped
// to one run context, avoiding process-wide environment races between workers.
func WithProtectedFiles(ctx context.Context, paths ...string) context.Context {
	copyOfPaths := append([]string(nil), paths...)
	return context.WithValue(ctx, protectedFilesKey{}, protectedFilesRequest{paths: copyOfPaths})
}

func protectedFiles(ctx context.Context) ([]string, bool) {
	req, ok := ctx.Value(protectedFilesKey{}).(protectedFilesRequest)
	return append([]string(nil), req.paths...), ok
}

// egressAllowedHosts is the whitelist the proxy permits: the model API and any
// operator-declared extras. Everything else is denied by construction.
func egressAllowedHosts() []string {
	hosts := []string{"api.anthropic.com", ".anthropic.com"}
	if bu := os.Getenv("ANTHROPIC_BASE_URL"); bu != "" {
		if u, err := url.Parse(bu); err == nil && u.Hostname() != "" {
			hosts = append(hosts, u.Hostname())
		}
	}
	for _, h := range strings.Split(os.Getenv("COMMANDEM_EGRESS_ALLOW"), ",") {
		if h = strings.TrimSpace(h); h != "" {
			hosts = append(hosts, h)
		}
	}
	return hosts
}

// setupEgressSandbox wraps an unattended agent argv in the loopback-only OS
// sandbox and points it at a local whitelisting egress proxy, so the process
// reaches ONLY the model API host -- git push / curl / ssh to any other host
// fail by construction, not by name-matching. No-op when the opt-in is off;
// FAILS CLOSED when on but the sandbox can't be enforced (the caller asked for
// the protection, so running unconfined would be a silent downgrade).
func setupEgressSandbox(ctx context.Context, name string, args []string, workingDir ...string) (string, []string, []string, func(), error) {
	writable := sandboxWritablePaths()
	turnWritable, turnConfined := writeConfinement(ctx)
	protected, protectedRequested := protectedFiles(ctx)
	writable = append(writable, turnWritable...)
	if !egressSandboxEnabled() && len(writable) == 0 && !turnConfined && !protectedRequested {
		return name, args, nil, func() {}, nil
	}
	if !sandbox.Available() {
		return name, args, nil, func() {}, fmt.Errorf(
			"sandbox requested but OS isolation is unavailable here (needs macOS sandbox-exec); refusing to run unconfined")
	}
	if len(workingDir) > 0 {
		worktree.MarkConfined(workingDir[0]) // claude --sandbox, runner plan turn: capture git runs confined too
	}
	if protectedRequested && len(protected) == 0 {
		return name, args, nil, func() {}, errors.New("protected files were requested but no canonical paths were supplied; refusing false protection")
	}
	if protectedRequested && len(writable) == 0 {
		return name, args, nil, func() {}, errors.New("protected files require write confinement; refusing to run with only an egress sandbox")
	}
	if (len(writable) > 0 || turnConfined) && len(workingDir) > 0 {
		transcripts, err := sandboxTranscriptDir(workingDir[0])
		if err != nil {
			return name, args, nil, func() {}, fmt.Errorf("sandbox transcript directory: %w", err)
		}
		writable = append(writable, transcripts)
		scratch, err := sandboxClaudeScratchDirs(workingDir[0])
		if err != nil {
			return name, args, nil, func() {}, fmt.Errorf("sandbox claude scratch directory: %w", err)
		}
		writable = append(writable, scratch...)
	}
	privateReads := terminalSandboxReadDenials()
	// A turn-scoped write wall does not imply an egress policy. Runner planning
	// uses this branch so model traffic keeps its normal provider transport while
	// shell/Edit/Write descendants are mechanically unable to touch the checkout.
	if turnConfined && !egressSandboxEnabled() && len(sandboxWritablePaths()) == 0 {
		wName, wArgs, _ := sandbox.WrapWriteConfinedWithProtectedFiles(name, args, writable, protected, privateReads...)
		fmt.Fprintf(os.Stderr, "commandem: planning write sandbox ACTIVE (writes confined to provider state; project is read-only).\n")
		return wName, wArgs, nil, func() {}, nil
	}

	proxy, perr := egressproxy.New(egressAllowedHosts())
	if perr != nil {
		return name, args, nil, func() {}, fmt.Errorf("egress proxy: %w", perr)
	}
	var wName string
	var wArgs []string
	if len(writable) > 0 {
		// FULL confinement (phase 347): write wall + loopback wall in one
		// profile -- worktree plus its project transcript directory, with
		// egress only through the proxy. Do not rely on the historical
		// detached-writer observation: native resume needs persisted state.
		// IPC to already-running helpers remains outside this boundary.
		wName, wArgs, _ = sandbox.WrapConfinedWithProtectedFiles(name, args, writable, protected, privateReads...)
	} else {
		wName, wArgs, _ = sandbox.WrapLoopbackOnly(name, args, privateReads...)
	}
	px := "http://" + proxy.Addr()
	env := []string{
		"HTTPS_PROXY=" + px, "HTTP_PROXY=" + px, "ALL_PROXY=" + px,
		"https_proxy=" + px, "http_proxy=" + px, "all_proxy=" + px,
		"NO_PROXY=", "no_proxy=",
	}
	if len(writable) > 0 {
		fmt.Fprintf(os.Stderr, "commandem: FULL sandbox ACTIVE (writes confined to %s; loopback-only egress, allow %s) for this unattended run.\n",
			strings.Join(writable, ":"), strings.Join(egressAllowedHosts(), ","))
		if len(protected) > 0 {
			fmt.Fprintf(os.Stderr, "commandem: protected-file wall ACTIVE for %d path(s).\n", len(protected))
		}
	} else {
		fmt.Fprintf(os.Stderr, "commandem: egress sandbox ACTIVE (loopback-only; allow %s) for this unattended run.\n",
			strings.Join(egressAllowedHosts(), ","))
	}
	return wName, wArgs, env, func() { proxy.Close() }, nil
}

func runClaudeTurnLocked(ctx context.Context, workingDir, task, mode, model, effort, resumeID string, memLimitMB int, allowWeb bool, allow []string) (result, session string, costUSD float64, err error) {
	return runClaudeTurnLockedAt(ctx, workingDir, task, mode, model, effort, resumeID, memLimitMB, allowWeb, allow, "", "")
}

func runClaudeTurnLockedAt(ctx context.Context, workingDir, task, mode, model, effort, resumeID string, memLimitMB int, allowWeb bool, allow []string, account, agentHome string) (result, session string, costUSD float64, err error) {
	releaseMaintenance, maintenanceErr := cliupdate.BeginAgentUse("claude")
	if maintenanceErr != nil {
		return "", "", 0, maintenanceErr
	}
	defer releaseMaintenance()

	if err := privacyPreflight(ChatOpts{
		Project: workingDir, WorkingDir: workingDir, Account: account, Unattended: true,
		privacyRunID: RunIDFrom(ctx),
	}, "claude", task, true, privacyRecoveryNonChat); err != nil {
		return "", "", 0, err
	}
	claudeBin := claudebin.Path()
	if claudeBin == "" {
		return "", "", 0, errors.New(claudebin.NotFoundMsg)
	}

	// Splice --resume <id> before the positional task (claudeArgs puts the
	// task last; flags must precede it).
	// DISCLOSURE (the invariant that replaced floor immutability -- see
	// internal/policy): any config-lifted floor entry is named on stderr at
	// every spawn, and never silently.
	eff := effectiveChatSessionPolicy(ctx, workingDir)
	if err := eff.ReadError(); err != nil {
		return "", "", 0, err
	}
	for _, line := range eff.DisclosureLines() {
		fmt.Fprintln(os.Stderr, line)
	}
	if line := stashguard.DisclosureLine(); line != "" {
		fmt.Fprintln(os.Stderr, line)
	}
	tierEnv, tierCommand, tierErr := TierSpawn(workingDir, model)
	if tierErr != nil {
		return "", "", 0, tierErr
	}
	base := claudeArgsWithPolicy(eff, task, mode, model, effort, allowWeb, allow)
	// A run with its own cap (enqueue --max-budget-usd) hands each turn only
	// what remains of it, replacing the per-invocation backstop for that run,
	// and charges the turn's reported cost afterwards. Absent a ledger the
	// backstop above is unchanged.
	if rb := RunBudgetFrom(ctx); rb != nil {
		rem, rerr := rb.Reserve()
		if rerr != nil {
			return "", "", 0, rerr
		}
		setMaxBudgetArg(base, rem)
		defer func() { err = rb.Settle(costUSD, err) }()
	}
	base = append(TierHookArgs(base[:len(base)-1], tierCommand), task)
	n := len(base)
	withResume := make([]string, 0, n+2)
	withResume = append(withResume, base[:n-1]...)
	if resumeID != "" {
		withResume = append(withResume, "--resume", resumeID)
		withResume = append(withResume, claudeAccountSwitchArgs(claudeBin)...)
	}
	withResume = append(withResume, base[n-1])
	args := withStreamJSON(withResume)

	// Per-turn deadline: a wedged claude (a hung MCP server holding the stdout
	// pipe, an agent-spawned command blocking on stdin) would otherwise stall an
	// unattended runner/autopilot run FOREVER while holding the single-flight
	// lock above -- freezing the whole queue with only `commandem kill` to recover.
	// context.WithTimeout takes the min of any deadline the caller already set,
	// so a shorter caller deadline still wins. reapProcessGroup + WaitDelay then
	// reap the process group when this fires.
	turnCtx, cancelTurn := context.WithTimeout(ctx, turnTimeout())
	defer cancelTurn()
	// Opt-in by-construction egress isolation: wrap the argv in the loopback-only
	// sandbox + a whitelisting proxy so the run reaches only the model API.
	runName, runArgs, egressEnv, egressClose, eerr := setupEgressSandbox(ctx, claudeBin, args, workingDir)
	if eerr != nil {
		return "", "", 0, eerr
	}
	defer egressClose()
	if verr := safegit.VerifyDir(workingDir); verr != nil {
		return "", "", 0, fmt.Errorf("refusing to start a turn: %w", verr)
	}
	cmd := exec.CommandContext(turnCtx, runName, runArgs...)
	cmd.Dir = workingDir
	// COMMANDEM_AGENT_RUN marks every AUTONOMOUS claude turn -- the whole RunTurn
	// family (ask/autopilot/runner/orchestrate) AND the interactive-chat SIDECAR
	// (an auto-run alternative-answer helper, also RunTurn). Children inherit
	// it, so a `commandem <plugin>` invoked from any such turn's Bash is refused
	// by the plugin dispatcher (marketplace plugins are human-invoked). The
	// interactive chat MAIN turn spawns separately (chat.go) and is NOT marked
	// -- a human gates every tool call there. Best-effort floor (an agent with
	// Bash can strip the env), documented as such in docs/plugin-security.md.
	cmd.Env = append(append(append(claudebin.CleanEnvAt(agentHome), "COMMANDEM_AGENT_RUN=1", policy.PinnedEnvironment(), policy.PinnedProjectEnvironment()), egressEnv...), tierEnv...)
	applyRunID(cmd, ctx)
	reapProcessGroup(cmd)
	stdout, perr := cmd.StdoutPipe()
	if perr != nil {
		return "", "", 0, fmt.Errorf("claude (%s) stdout pipe: %w", mode, perr)
	}
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	prepareProviderChild(ctx, cmd, "claude", true)
	if serr := startReapedProcess(turnCtx, cmd); serr != nil {
		stdout.Close()
		return "", "", 0, fmt.Errorf("claude (%s) start: %w", mode, serr)
	}
	if werr := ProviderRequestWritten(turnCtx); werr != nil {
		cancelTurn()
		_ = stdout.Close()
		_ = cmd.Wait()
		return "", "", 0, fmt.Errorf("claude (%s) record provider request write: %w", mode, werr)
	}

	// Start the memory watchdog if a limit is configured.
	if memLimitMB > 0 {
		go WatchMemory(ctx, cmd.Process.Pid, memLimitMB, nil)
	}

	watchdog := newStallWatchdog(stdout)
	watchCtx, stopWatchdog := context.WithCancel(turnCtx)
	go watchdog.run(watchCtx, stallTimeout(), cancelTurn)
	detail := parseAgentRunDetailObserved(watchdog, filepath.Base(workingDir), account, recordRateLimitEvent, sessionObserverFrom(ctx), TallyFrom(ctx))
	stopWatchdog() // stdout hit EOF (or errored); the read loop is over, so further silence is expected, not a stall
	resultText, sessionID, errMsg, cost, mcpServers, scanErr := detail.resultText, detail.sessionID, detail.errMsg, detail.costUSD, detail.mcpServers, detail.scanErr
	if mode == "plan" {
		resultText = resolvePlanResult(resultText, detail.planText, detail.planFile, os.ReadFile)
	}

	RecordMCPTools(sessionID, mcpServers)

	waitErr := cmd.Wait()
	failure := func(message string) error {
		// A watchdog or parent cancellation can leave an earlier diagnostic in
		// the capture. Preserve the returned cause, without paging on that text.
		if turnCtx.Err() != nil {
			return fmt.Errorf("claude (%s) failed: %s", mode, message)
		}
		failure := ClassifyQuotaError("claude", account, claudeRunFailureAt(mode, message, account, agentHome))
		var quota *QuotaExhaustedError
		if detail.zeroCostReported && cost == 0 && scanErr == nil && errors.As(failure, &quota) {
			return &zeroCostQuotaRefusal{failure}
		}
		return failure
	}
	if waitErr != nil {
		// Surface whatever claude wrote on stderr. mapClaudeEvent's
		// `error` event message is more specific when claude itself
		// reports the failure; fall back to stderr for OS-level or
		// claude-startup failures.
		if errMsg != "" {
			return "", sessionID, cost, failure(errMsg)
		}
		if msg := strings.TrimSpace(stderr.String()); msg != "" {
			return "", sessionID, cost, failure(msg)
		}
		// Killed with nothing to say why. The stall watchdog names its own
		// kill precisely; a silent kill from elsewhere (the outer
		// turnTimeout, or an outer caller's own ctx) still gets a clear
		// diagnosis instead of the blank "claude (mode) failed: " that
		// made a genuinely hung turn indistinguishable from a mysteriously
		// dead one (2026-09-26).
		if watchdog.fired() {
			return "", sessionID, cost, fmt.Errorf(
				"claude (%s) produced no output for %s and was killed (likely hung: a stuck tool call, MCP server, or network stall)",
				mode, stallTimeout())
		}
		if turnCtx.Err() != nil {
			return "", sessionID, cost, fmt.Errorf(
				"claude (%s) was killed after %s with no output or error text (likely hung)",
				mode, turnTimeout())
		}
		return "", sessionID, cost, failure("")
	}
	if errMsg != "" {
		return "", sessionID, cost, failure(errMsg)
	}
	// claude exited cleanly but we couldn't read its whole stream (e.g. a
	// line past the 8MB cap): the result is incomplete, so fail loudly
	// rather than returning a silently-truncated plan/output.
	if scanErr != nil {
		return "", sessionID, cost, fmt.Errorf("claude (%s) output unreadable: %w", mode, scanErr)
	}
	return strings.TrimSpace(resultText), sessionID, cost, nil
}

// quotaBlockedStatus reports whether a claude rate_limit_event status means
// the turn was REFUSED rather than merely observed. "allowed" and
// "allowed_warning" are headroom telemetry; the blocked/rejected family is a
// refusal. External contract (claude stream-json): re-verify on upgrade.
func quotaBlockedStatus(status string) bool {
	switch strings.ToLower(strings.TrimSpace(status)) {
	case "blocked", "rejected", "exhausted":
		return true
	}
	return false
}

// claudeRateLimitRefusal renders a blocked rate_limit_event as the refusal
// text ClassifyQuotaError parses: "usage limit" triggers the typed error, the
// window word selects QuotaExhaustedError.Window, and an RFC3339 reset is
// lifted into ResetAt.
func claudeRateLimitRefusal(ev ChatEvent) string {
	msg := "claude usage limit reached"
	switch strings.ToLower(strings.TrimSpace(ev.RateType)) {
	case "five_hour", "5h", "session":
		msg += " (5-hour window)"
	case "seven_day", "7d", "weekly":
		msg += " (7-day window)"
	case "daily":
		msg += " (daily window)"
	}
	if ev.ResetsAt != "" {
		msg += "; resets at " + ev.ResetsAt
	}
	return msg
}

// customAutoLifted names the outward tools Custom auto runs without a card:
// the liftable (non-floor) entries of the risky-tool list.
func customAutoLifted() []string {
	var out []string
	for _, entry := range agentpolicy.RiskyToolDenylist {
		if !agentpolicy.ProtectedFloor[entry] {
			out = append(out, agentpolicy.FriendlyName(entry))
		}
	}
	return out
}
