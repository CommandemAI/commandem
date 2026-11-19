// Package chatchecks binds explicit Mission checks to an isolated chat workspace.
// It is a same-user evidence mechanism, not an OS sandbox or an authorship proof.
package chatchecks

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/CommandemAI/commandem/internal/safegit"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/CommandemAI/commandem/internal/gatecontract"
	"github.com/CommandemAI/commandem/internal/store"
	"github.com/CommandemAI/commandem/internal/support"
)

type Scope struct {
	CheckSequence       int        `json:"check_sequence"`
	SchemaVersion       int        `json:"schema_version"`
	ID                  string     `json:"id"`
	Project             string     `json:"project"`
	Root                string     `json:"root"`
	Workspace           string     `json:"workspace"`
	Branch              string     `json:"branch"`
	Base                string     `json:"base"`
	MissionRef          string     `json:"mission_ref"`
	Provider            string     `json:"provider"`
	Account             string     `json:"account"`
	SessionID           string     `json:"session_id"`
	GatePath            string     `json:"gate_path"`
	GateRevision        string     `json:"gate_revision"`
	GateSHA256          string     `json:"gate_sha256"`
	CreatedAt           time.Time  `json:"created_at"`
	FirstSuccessfulTurn *time.Time `json:"first_successful_turn,omitempty"`
}

type Store struct{ Root string }

func Default() Store { return Store{Root: support.Path("chat-checks")} }

var safeID = regexp.MustCompile(`^[a-f0-9]{24}$`)

func nonce() string {
	b := make([]byte, 12)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return hex.EncodeToString(b)
}
func digest(b []byte) string { s := sha256.Sum256(b); return hex.EncodeToString(s[:]) }
func (s Store) path(id string) (string, error) {
	if !safeID.MatchString(id) {
		return "", errors.New("invalid chat check scope id")
	}
	return filepath.Join(s.Root, id, "scope.json"), nil
}
func git(ctx context.Context, dir string, input []byte, args ...string) ([]byte, error) {
	cmd := safegit.Command(ctx, dir, args...)
	for _, e := range os.Environ() {
		if !strings.HasPrefix(e, "GIT_") {
			cmd.Env = append(cmd.Env, e)
		}
	}
	cmd.Stdin = strings.NewReader(string(input))
	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("chat workspace git %s failed: %w", args[0], err)
	}
	return out, nil
}
func (s Store) Load(id string) (Scope, error) {
	p, err := s.path(id)
	if err != nil {
		return Scope{}, err
	}
	b, err := boundedRecord(p)
	if err != nil {
		return Scope{}, fmt.Errorf("chat check scope unavailable: %w", err)
	}
	var v Scope
	if json.Unmarshal(b, &v) != nil || v.SchemaVersion != 1 || v.ID != id || v.CheckSequence < 0 {
		return Scope{}, errors.New("chat check scope metadata is invalid")
	}
	return v, nil
}
func (s Store) save(v Scope) error {
	p, err := s.path(v.ID)
	if err != nil {
		return err
	}
	// Preserve additive fields written by a newer reader on every progress
	// update; a session bind must not downgrade its scope metadata.
	knownBytes, err := json.Marshal(v)
	if err != nil {
		return err
	}
	var known map[string]json.RawMessage
	if err := json.Unmarshal(knownBytes, &known); err != nil {
		return err
	}
	merged := map[string]json.RawMessage{}
	prior, readErr := boundedRecord(p)
	if readErr == nil {
		if err := json.Unmarshal(prior, &merged); err != nil {
			return err
		}
	} else if !errors.Is(readErr, os.ErrNotExist) {
		return readErr
	}
	for key, value := range known {
		merged[key] = value
	}
	b, err := json.MarshalIndent(merged, "", "  ")
	if err != nil {
		return err
	}
	if len(b) > 4<<20 {
		return errors.New("chat scope metadata exceeds its write bound")
	}
	return store.WriteAtomic(p, append(b, '\n'), 0600)
}

// Create is called only by the explicit owner action, before the eligible chat.
// The owner working tree and index are read, never staged, reset or moved.
func (s Store) Create(ctx context.Context, project, root, mission, provider, account, gatePath string, incognito bool) (Scope, error) {
	if incognito {
		return Scope{}, errors.New("incognito cannot create persistent chat check evidence")
	}
	if project == "" || provider == "" || account == "" || !strings.HasPrefix(mission, project+"@m-") {
		return Scope{}, errors.New("chat checks need an exact project, Mission, provider and account")
	}
	canonical, err := filepath.EvalSymlinks(root)
	if err != nil {
		return Scope{}, err
	}
	root, err = filepath.Abs(canonical)
	if err != nil {
		return Scope{}, err
	}
	status, err := git(ctx, root, nil, "status", "--porcelain=v1", "--untracked-files=all")
	if err != nil {
		return Scope{}, err
	}
	if len(status) > 0 {
		return Scope{}, errors.New("commit or set aside project changes before creating an isolated checked chat; existing edits cannot be attributed")
	}
	baseBytes, err := git(ctx, root, nil, "rev-parse", "HEAD")
	if err != nil {
		return Scope{}, err
	}
	base := strings.TrimSpace(string(baseBytes))
	resolved, err := gatecontract.ContractPath(root, "", gatePath)
	if err != nil {
		return Scope{}, err
	}
	raw, err := os.ReadFile(resolved)
	if err != nil {
		return Scope{}, err
	}
	c, err := gatecontract.DecodeContract(raw)
	if err != nil {
		return Scope{}, err
	}
	if len(gatecontract.ValidateContract(c)) > 0 || c.Project != project || c.MissionRef != mission || c.Readiness(time.Now(), 24*time.Hour) != gatecontract.ReadinessPreflighted {
		return Scope{}, errors.New("Mission check must be uniquely attached, reviewed and freshly preflighted")
	}
	if c.BaseRevision != "" && c.BaseRevision != base {
		return Scope{}, errors.New("Mission gate baseline does not match this clean project HEAD")
	}
	rel, err := filepath.Rel(root, resolved)
	if err != nil || strings.HasPrefix(rel, "..") {
		return Scope{}, errors.New("gate is outside the project")
	}
	id := nonce()
	dir := filepath.Join(s.Root, id)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return Scope{}, err
	}
	v := Scope{SchemaVersion: 1, ID: id, Project: project, Root: root, Workspace: filepath.Join(dir, "workspace"), Branch: "chat-check/" + id, Base: base, MissionRef: mission, Provider: provider, Account: account, GatePath: rel, GateRevision: c.Revision, GateSHA256: digest(raw), CreatedAt: time.Now().UTC()}
	if _, err := git(ctx, root, nil, "worktree", "add", "-b", v.Branch, v.Workspace, base); err != nil {
		return Scope{}, err
	}
	// Recheck the source after Git admission. A racing owner edit cannot turn into
	// a claimed clean epoch; retain the new workspace for explicit recovery.
	after, err := git(ctx, root, nil, "status", "--porcelain=v1", "--untracked-files=all")
	head, herr := git(ctx, root, nil, "rev-parse", "HEAD")
	if err != nil || herr != nil || len(after) > 0 || strings.TrimSpace(string(head)) != base {
		return Scope{}, errors.New("project changed during scope creation; no chat was started; inspect the retained isolated workspace")
	}
	if err := s.save(v); err != nil {
		return Scope{}, err
	}
	return v, nil
}

// BindTurn is invoked by the proxy's successful-result path, never a provider
// prompt or a time-window guess. Failed turns do not create or change evidence.
func (s Store) BindTurn(id, project, provider, account, session string, succeeded bool) error {
	if !succeeded {
		return nil
	}
	if session == "" || len(session) > 256 {
		return errors.New("successful chat turn has no usable session identity")
	}
	p, err := s.path(id)
	if err != nil {
		return err
	}
	release, err := store.Lock(p)
	if err != nil {
		return err
	}
	defer release()
	v, err := s.Load(id)
	if err != nil {
		return err
	}
	if v.Project != project || v.Provider != provider || v.Account != account {
		return errors.New("chat check provider or account identity changed; create a new scope")
	}
	if v.SessionID != "" && v.SessionID != session {
		return errors.New("chat check session changed; create a new scope")
	}
	v.SessionID = session
	if v.FirstSuccessfulTurn == nil {
		at := time.Now().UTC()
		v.FirstSuccessfulTurn = &at
	}
	return s.save(v)
}

// Route refuses mismatched resumes and unavailable worktrees. It returns only
// the isolated directory; the canonical project and Mission identities stay put.
func (s Store) Route(ctx context.Context, id, project, provider, account, resume string, incognito bool) (Scope, error) {
	if incognito {
		return Scope{}, errors.New("incognito cannot use a persistent checked chat")
	}
	v, err := s.Load(id)
	if err != nil {
		return v, err
	}
	if v.Project != project || v.Provider != provider || v.Account != account {
		return v, errors.New("chat check project/provider/account mismatch")
	}
	if resume != "" && resume != v.SessionID {
		return v, errors.New("chat check cannot resume another session")
	}
	got, err := git(ctx, v.Workspace, nil, "rev-parse", "--show-toplevel")
	if err != nil {
		return v, err
	}
	actual, err := filepath.EvalSymlinks(strings.TrimSpace(string(got)))
	expected, eerr := filepath.EvalSymlinks(v.Workspace)
	if err != nil || eerr != nil || actual != expected {
		return v, errors.New("isolated chat workspace identity unavailable")
	}
	branch, branchErr := git(ctx, v.Workspace, nil, "symbolic-ref", "--short", "HEAD")
	origin, originErr := git(ctx, v.Root, nil, "rev-parse", "--path-format=absolute", "--git-common-dir")
	common, commonErr := git(ctx, v.Workspace, nil, "rev-parse", "--path-format=absolute", "--git-common-dir")
	if branchErr != nil || originErr != nil || commonErr != nil || strings.TrimSpace(string(branch)) != v.Branch || strings.TrimSpace(string(origin)) != strings.TrimSpace(string(common)) {
		return v, errors.New("isolated chat branch or repository identity changed")
	}
	return v, nil
}
