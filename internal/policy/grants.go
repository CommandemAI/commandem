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
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/CommandemAI/commandem/internal/filelock"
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
	if err = filelock.Lock(lock); err != nil {
		return err
	}
	defer filelock.Unlock(lock)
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
	err := mutateGrants(func(d *GrantDoc) error {
		if len(d.Grants) >= 10000 {
			return fmt.Errorf("permission store is full; revoke unused grants")
		}
		d.Grants = append(d.Grants, g)
		return nil
	})
	if err == nil && GrantWritten != nil {
		GrantWritten(GrantsPath())
	}
	return err
}

// GrantWritten, when set, is called synchronously with the grants file path
// after AddGrant wrote it (every scope writes it, session included). The posture guard uses it
// to tell its baseline that this one file changed on the owner's approval.
var GrantWritten func(path string)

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

// GrantMatchResult is in-process matching metadata, not stored or wire state.
// IgnoredMatchingRecord is set only for a scope-eligible record whose action
// covers a requested action but is rejected by the supplied eligibility test.
// A successful match suppresses it: other inactive candidates do not add noise.
type GrantMatchResult struct {
	Allowed               bool
	IgnoredMatchingRecord bool
}

// errGrantMatchLost aborts mutateGrants before serialization when a match
// observed before the lock is no longer eligible in the current document.
// errOutsideProject keeps its text: file grants still need a one-time approval
// outside the project (GrantFiles returns it unchanged).
var errOutsideProject = errors.New("outside-project access requires a one-time approval")

var errGrantMatchLost = errors.New("permission grant no longer matches under lock")

// GrantsAllow retains the original generic API. Runtime engine consumers use
// their common filtered wrapper to apply current guardrail eligibility to both
// stored records and requested actions.
func GrantsAllow(project, conversation string, actions []GrantAction, conversationOnly bool) (bool, error) {
	result, err := GrantsAllowFiltered(project, conversation, actions, conversationOnly, nil)
	return result.Allowed, err
}

// GrantsAllowFiltered matches with an optional pure eligibility predicate over
// the actual stored record. eligible must not mutate the record, perform IO or
// acquire locks: it runs both before and inside the existing grant-store lock.
// No matching record is removed or touched when eligibility rejects it.
func GrantsAllowFiltered(project, conversation string, actions []GrantAction, conversationOnly bool, eligible func(Grant) bool) (GrantMatchResult, error) {
	return grantsAllowFiltered(project, conversation, actions, conversationOnly, eligible, nil)
}

// grantsAllowFiltered shares the public transaction implementation. The optional
// observation callback runs outside eligibility and before lock acquisition;
// public callers always pass nil. It carries no document or authority.
func grantsAllowFiltered(project, conversation string, actions []GrantAction, conversationOnly bool, eligible func(Grant) bool, afterInitialMatch func()) (GrantMatchResult, error) {
	if len(actions) == 0 {
		return GrantMatchResult{}, nil
	}
	d, err := ReadGrants()
	if err != nil {
		return GrantMatchResult{}, err
	}
	match := func(d *GrantDoc) ([]int, bool, bool) {
		matches := []int{}
		ignored := false
		allMatched := true
		for _, a := range actions {
			found := -1
			for i, g := range d.Grants {
				if g.Scope != "global" && g.Scope != "project" && g.Scope != "session" {
					continue
				}
				if g.Scope != "global" && g.Project != strings.ToLower(project) {
					continue
				}
				if g.Scope == "session" && (conversation == "" || g.Conversation != conversation) {
					continue
				}
				covers := false
				for _, allowed := range g.Actions {
					if grantActionCovers(allowed, a) {
						covers = true
						break
					}
				}
				if !covers {
					continue
				}
				// Scope identity and real coverage precede eligibility. Unrelated
				// records cannot cause a forced confirmation or explanatory noise.
				if eligible != nil && !eligible(g) {
					ignored = true
					continue
				}
				// Evaluate eligibility first even for a legacy project/global
				// record that conversationOnly would otherwise skip silently.
				if conversationOnly && g.Scope != "session" {
					continue
				}
				found = i
				break
			}
			if found < 0 {
				allMatched = false
				continue
			}
			matches = append(matches, found)
		}
		if !allMatched {
			return nil, false, ignored
		}
		return matches, true, false
	}
	if _, ok, ignored := match(&d); !ok {
		return GrantMatchResult{IgnoredMatchingRecord: ignored}, nil
	}
	if afterInitialMatch != nil {
		afterInitialMatch()
	}
	result := GrantMatchResult{}
	err = mutateGrants(func(current *GrantDoc) error {
		indices, ok, ignored := match(current)
		if !ok {
			result.IgnoredMatchingRecord = ignored
			return errGrantMatchLost
		}
		now := time.Now().UTC()
		for _, i := range indices {
			current.Grants[i].LastUsedAt = &now
		}
		result.Allowed = true
		return nil
	})
	if errors.Is(err, errGrantMatchLost) {
		return result, nil
	}
	if err != nil {
		result.Allowed = false
	}
	if err == nil && result.Allowed && GrantWritten != nil {
		GrantWritten(GrantsPath()) // the last-used stamp rewrote the file
	}
	return result, err
}

// LocalResource canonicalizes within-project paths for cross-provider matching.
// Symlink resolution prevents an in-project spelling from granting outside access.
func LocalResource(root, path string) (string, error) {
	root, err := ResolveLiteralPath("", root)
	if err != nil {
		return "", err
	}
	info, err := os.Stat(root)
	if err != nil {
		return "", err
	}
	if !info.IsDir() {
		return "", fmt.Errorf("project root is not a directory")
	}
	path, err = ResolveLiteralPath(root, path)
	if err != nil {
		return "", err
	}
	rel, err := filepath.Rel(root, path)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", errOutsideProject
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
	if errors.Is(err, errOutsideProject) {
		// Owner 2026-12-10: one-time-only is a bug. A command run from
		// outside the project root is remembered for that exact directory
		// only ("abs:" never equals a project-relative directory), so the
		// rule cannot cover the same text run anywhere else.
		abs, rerr := ResolveLiteralPath("", cwd)
		if rerr != nil {
			return nil, rerr
		}
		dir, err = "abs:"+filepath.ToSlash(abs), nil
	}
	if err != nil {
		return nil, err
	}
	return []GrantAction{{Kind: "command", Resource: NormalizeGrantCommand(command), Directory: dir}}, nil
}

var grantTrailingTrim = regexp.MustCompile(`\s+\|\s*(?:tail|head)(?:\s+-n?\s*\d+|\s+-\d+)?\s*$`)

// NormalizeGrantCommand removes harmless trailing output trims (`2>&1`,
// `| tail -N`, `| head -N`) so a saved rule names the command itself and a
// later call with different trims still matches. It only trims; it never
// widens. If anything composed remains (`;`, `&&`, `||`, another pipe or
// redirect, a backtick or `$(`), the command is returned unchanged, so
// compound commands keep their exact form. Grants save and match through
// GrantCommand, so both sides see the same form.
func NormalizeGrantCommand(command string) string {
	cur := strings.TrimSpace(command)
	for {
		next := cur
		if strings.HasSuffix(next, " 2>&1") {
			next = strings.TrimSpace(strings.TrimSuffix(next, "2>&1"))
		} else if loc := grantTrailingTrim.FindStringIndex(next); loc != nil {
			next = strings.TrimSpace(next[:loc[0]])
		}
		if next == cur {
			break
		}
		cur = next
	}
	if cur == "" || cur == strings.TrimSpace(command) ||
		strings.ContainsAny(cur, "|&;<>`\n") || strings.Contains(cur, "$(") {
		return command
	}
	return cur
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
