package policy

// Grants: provider-independent, human-approved EXACT-OPERATION allowances --
// the runtime data half of the fleet permission surface, beside the
// hand-authored rules in policy.toml / project manifests.
//
// Origin + rework record: this store began life as a separate
// internal/permissions package with its own verb and manager (the codex
// shared-permissions session, 2026-09-13). Its author's own closing
// assessment -- "that duplicates parts of the existing system and falls
// short of my stated plan to extend it" -- and the owner's rework decision
// moved it HERE: policy owns both kinds of permission state, the gate
// consults one authority, and `commandem policy grants` lists/revokes.
// The store code, matching semantics and tests carried over intact.
//
// Boundaries that make grants DATA, not config: grants are written only by
// a live human answering an approval card (never hand-authored, never by an
// agent -- an unattended run has no gate, so no Allow, so no grant), match
// EXACT operations (never shell prefixes or inferred equivalents), and live
// in their own locked JSON file -- NOT policy.toml, whose hand-editable,
// tomledit-written, authorization-pinned config must never take runtime
// writes. The disclosure invariant is enforced at BOTH ends: the gate
// routes standing scopes of liftable/hard-floor commands through the
// disclosed alwaysAllow paths instead of this store (see scopedAllowRoute
// in internal/agents), and GrantsAllow's conversationOnly flag refuses to
// let a standing grant -- even a hand-forged one -- silently authorize an
// elevated or floor operation.

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/CommandemAI/commandem/internal/secrets"
	"github.com/CommandemAI/commandem/internal/store"
	"github.com/CommandemAI/commandem/internal/support"
)

type GrantAction struct {
	Kind      string `json:"kind"`
	Resource  string `json:"resource"`
	Directory string `json:"directory,omitempty"`
}
type Grant struct {
	ID           string        `json:"id"`
	Scope        string        `json:"scope"`
	Project      string        `json:"project,omitempty"`
	Conversation string        `json:"conversation,omitempty"`
	Actions      []GrantAction `json:"actions"`
	LastUsedAt   *time.Time    `json:"last_used_at,omitempty"`
	CreatedAt    time.Time     `json:"created_at"`
	Provider     string        `json:"provider"`
}
type GrantDoc struct {
	Version int     `json:"version"`
	Grants  []Grant `json:"grants"`
}

// GrantsPath keeps the donor's file name: "permissions" is the user-facing
// concept; only the code ownership moved.
func GrantsPath() string { return support.Path("permissions.json") }

func ReadGrants() (GrantDoc, error) {
	d := GrantDoc{Version: 1, Grants: []Grant{}}
	b, err := os.ReadFile(GrantsPath())
	if os.IsNotExist(err) {
		return d, nil
	}
	if err != nil {
		return d, err
	}
	if len(b) > 4*1024*1024 {
		return d, fmt.Errorf("permission store exceeds 4 MiB")
	}
	if err = json.Unmarshal(b, &d); err != nil {
		return d, fmt.Errorf("invalid permission store: %w", err)
	}
	if d.Version != 1 {
		return d, fmt.Errorf("unsupported permission store version")
	}
	return d, nil
}

func mutateGrants(fn func(*GrantDoc) error) error {
	if err := os.MkdirAll(filepath.Dir(GrantsPath()), 0700); err != nil {
		return err
	}
	lock, err := os.OpenFile(GrantsPath()+".lock", os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return err
	}
	defer lock.Close()
	if err = syscall.Flock(int(lock.Fd()), syscall.LOCK_EX); err != nil {
		return err
	}
	defer syscall.Flock(int(lock.Fd()), syscall.LOCK_UN)
	d, err := ReadGrants()
	if err != nil {
		return err
	}
	if err = fn(&d); err != nil {
		return err
	}
	b, err := json.MarshalIndent(d, "", "  ")
	if err != nil {
		return err
	}
	if len(b) > 4*1024*1024 {
		return fmt.Errorf("permission store exceeds 4 MiB; revoke unused grants")
	}
	return store.WriteAtomic(GrantsPath(), b, 0600)
}

func AddGrant(project, conversation, provider, scope string, actions []GrantAction) error {
	if scope != "session" && scope != "project" && scope != "global" {
		return fmt.Errorf("unknown permission scope")
	}
	if project == "" || (scope == "session" && conversation == "") {
		return fmt.Errorf("permission scope has no owner")
	}
	if len(actions) == 0 {
		return fmt.Errorf("no equivalent reusable permission for this request")
	}
	for _, a := range actions {
		if len(secrets.Scan(a.Resource)) > 0 {
			return fmt.Errorf("credential-like content cannot be saved as a permission")
		}
		if a.Resource == "" || (a.Kind != "command" && a.Kind != "file.write") {
			return fmt.Errorf("unsupported permission action")
		}
	}
	var nonce [16]byte
	if _, err := rand.Read(nonce[:]); err != nil {
		return err
	}
	g := Grant{ID: hex.EncodeToString(nonce[:]), Scope: scope, Project: strings.ToLower(project), Conversation: conversation, Provider: provider, Actions: actions, CreatedAt: time.Now().UTC()}
	if scope == "global" {
		g.Project = ""
	}
	if scope != "session" {
		g.Conversation = ""
	}
	return mutateGrants(func(d *GrantDoc) error {
		if len(d.Grants) >= 10000 {
			return fmt.Errorf("permission store is full; revoke unused grants")
		}
		d.Grants = append(d.Grants, g)
		return nil
	})
}

func RevokeGrant(id string) error {
	return mutateGrants(func(d *GrantDoc) error {
		for i, g := range d.Grants {
			if g.ID == id {
				d.Grants = append(d.Grants[:i], d.Grants[i+1:]...)
				return nil
			}
		}
		return fmt.Errorf("permission grant not found")
	})
}

// GrantsAllow reports whether every action is covered by a matching grant,
// stamping last-used on a hit. conversationOnly restricts matching to
// session-scoped grants: callers set it for LIFTABLE and HARD-FLOOR
// operations, whose STANDING allowances must only ever come from the
// disclosed policy paths (unsafe_allow / floor mode) -- so a project/global
// entry in this file, which could only exist hand-written, can never become
// a silent standing lift.
// grantActionCovers reports whether a saved grant action covers a requested
// one. File actions match exactly (a write grant names ONE canonical path).
// Command actions match by TOKEN-BOUNDARY PREFIX in the same directory -- the
// session-allow semantics the chat gate has always used (audit C3: equal, or
// continuing with a space, so a grant of "go test" covers "go test ./x" but
// never "go testify") -- with one restriction the STANDING store needs that
// the live gate does not: the part beyond the prefix must be plain arguments,
// never shell composition. A grant of "go test ./..." must not cover
// "go test ./... && git push" (pinned by TestClaudeGrantMatchesCodexRequest);
// prefix matching alone would have let a compound ride a grant that was never
// written for it. Exact equality (the donor's semantics) made every argument
// variation a fresh prompt, the fatigue the owner reported 2026-09-13.
func grantActionCovers(saved, want GrantAction) bool {
	if saved == want {
		return true
	}
	if saved.Kind != "command" || want.Kind != "command" || saved.Directory != want.Directory {
		return false
	}
	if !strings.HasPrefix(want.Resource, saved.Resource+" ") {
		return false
	}
	rest := want.Resource[len(saved.Resource):]
	return !strings.ContainsAny(rest, "|&;<>`\n") && !strings.Contains(rest, "$(")
}

func GrantsAllow(project, conversation string, actions []GrantAction, conversationOnly bool) (bool, error) {
	if len(actions) == 0 {
		return false, nil
	}
	d, err := ReadGrants()
	if err != nil {
		return false, err
	}
	match := func(d *GrantDoc) ([]int, bool) {
		matches := []int{}
		for _, a := range actions {
			found := -1
			for i, g := range d.Grants {
				if conversationOnly && g.Scope != "session" {
					continue
				}
				if g.Scope != "global" && g.Project != strings.ToLower(project) {
					continue
				}
				if g.Scope == "session" && (conversation == "" || g.Conversation != conversation) {
					continue
				}
				if g.Scope != "global" && g.Scope != "project" && g.Scope != "session" {
					continue
				}
				for _, allowed := range g.Actions {
					if grantActionCovers(allowed, a) {
						found = i
						break
					}
				}
				if found >= 0 {
					break
				}
			}
			if found < 0 {
				return nil, false
			}
			matches = append(matches, found)
		}
		return matches, true
	}
	if _, ok := match(&d); !ok {
		return false, nil
	}
	allowed := false
	err = mutateGrants(func(current *GrantDoc) error {
		indices, ok := match(current)
		if !ok {
			return nil
		}
		now := time.Now().UTC()
		for _, i := range indices {
			current.Grants[i].LastUsedAt = &now
		}
		allowed = true
		return nil
	})
	return allowed && err == nil, err
}

// LocalResource canonicalizes within-project paths for cross-provider matching.
// Symlink resolution prevents an in-project spelling from granting outside access.
func LocalResource(root, path string) (string, error) {
	root, err := filepath.Abs(root)
	if err != nil {
		return "", err
	}
	root, err = filepath.EvalSymlinks(root)
	if err != nil {
		return "", err
	}
	if !filepath.IsAbs(path) {
		path = filepath.Join(root, path)
	}
	path = filepath.Clean(path)
	suffix := []string{}
	for {
		resolved, e := filepath.EvalSymlinks(path)
		if e == nil {
			path = resolved
			break
		}
		if !os.IsNotExist(e) {
			return "", e
		}
		parent := filepath.Dir(path)
		if parent == path {
			return "", e
		}
		suffix = append(suffix, filepath.Base(path))
		path = parent
	}
	for i := len(suffix) - 1; i >= 0; i-- {
		path = filepath.Join(path, suffix[i])
	}
	rel, err := filepath.Rel(root, path)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("outside-project access requires a one-time approval")
	}
	return filepath.ToSlash(rel), nil
}

func GrantCommand(root, cwd, command string) ([]GrantAction, error) {
	if command == "" {
		return nil, fmt.Errorf("missing command")
	}
	if cwd == "" {
		cwd = root
	}
	dir, err := LocalResource(root, cwd)
	if err != nil {
		return nil, err
	}
	return []GrantAction{{Kind: "command", Resource: command, Directory: dir}}, nil
}

func GrantFiles(root string, paths []string) ([]GrantAction, error) {
	out := []GrantAction{}
	for _, p := range paths {
		if p == "" {
			return nil, fmt.Errorf("missing file path")
		}
		r, err := LocalResource(root, p)
		if err != nil {
			return nil, err
		}
		out = append(out, GrantAction{Kind: "file.write", Resource: r})
	}
	return out, nil
}

func GrantsForProject(grants []Grant, project string) []Grant {
	out := []Grant{}
	for _, g := range grants {
		if g.Scope == "global" || g.Project == strings.ToLower(project) {
			out = append(out, g)
		}
	}
	return out
}
