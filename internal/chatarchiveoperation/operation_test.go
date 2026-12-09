//go:build darwin || linux

package chatarchiveoperation

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/chatarchive"
	claudesrc "github.com/CommandemAI/commandem/internal/sources/claude"
)

// fixture builds one real host: a registry project, a Claude account
// profile, two on-disk transcripts, and a policy grant naming one of
// them -- the exact shape chatarchivehost/chatarchivepolicy's own test
// fixtures already use, since Operation adds no new identity rule of its
// own; it only wires the existing chain together.
type fixture struct {
	root, support, state, policy, work, profile, sourceA, sourceB, policyFile, accounts string
	now                                                                                 time.Time
	token                                                                               string
	row, document                                                                       map[string]any
	op                                                                                  *Operation
}

func makeFixture(t *testing.T) *fixture {
	t.Helper()
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	f := &fixture{
		root: root, support: filepath.Join(root, "support"), state: filepath.Join(root, "state"),
		policy: filepath.Join(root, "policy"), work: filepath.Join(root, "project"),
		profile: filepath.Join(root, "profile"), now: time.Date(2026, 10, 20, 12, 0, 0, 0, time.UTC),
		token: "synthetic-host-token",
	}
	for _, key := range []string{"HOME", "USERPROFILE", "CFFIXED_USER_HOME"} {
		t.Setenv(key, root)
	}
	t.Setenv("COMMANDEM_HOME", f.support)
	t.Setenv("POLARIS_HOME", "")
	t.Setenv("CLAUDE_CONFIG_DIR", filepath.Join(root, "default-profile"))
	for _, p := range []string{f.support, f.state, f.policy, f.work, f.profile, filepath.Join(f.support, "projects"), filepath.Join(f.support, "agent-accounts", "claude")} {
		if err = os.MkdirAll(p, 0700); err != nil {
			t.Fatal(err)
		}
	}
	project := filepath.Join(f.support, "projects", "fixture.toml")
	if err = os.WriteFile(project, []byte(fmt.Sprintf("name = %q\nworking_dir = %q\n", "Fixture", f.work)), 0600); err != nil {
		t.Fatal(err)
	}
	f.accounts = filepath.Join(f.support, "agent-accounts", "claude", "accounts.json")
	raw, _ := json.Marshal(map[string]any{"profiles": []any{map[string]any{"name": "Work", "home": f.profile}}})
	if err = os.WriteFile(f.accounts, raw, 0600); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(f.profile, "projects", claudesrc.EncodePath(f.work))
	if err = os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	f.sourceA = filepath.Join(dir, "session-a.jsonl")
	f.sourceB = filepath.Join(dir, "session-b.jsonl")
	f.writeSource(t, f.sourceA, "session-a", "A")
	f.writeSource(t, f.sourceB, "session-b", "B")
	principalDigest := sha256.Sum256([]byte(f.token))
	f.row = map[string]any{
		"id": "grant-one", "purpose": "commandem.standard-archive-browse.v1",
		"principal_sha256": hex.EncodeToString(principalDigest[:]), "project": "Fixture",
		"working_dir": f.work, "provider": "claude", "profile": "Work", "profile_home": f.profile,
		"session_id": "session-a", "not_before": f.now.Add(-time.Hour).Format(time.RFC3339Nano),
		"expires_at": f.now.Add(time.Hour).Format(time.RFC3339Nano), "revoked": false,
	}
	f.document = map[string]any{"schema_version": 1, "revision": "revision-one", "grants": []any{f.row}}
	f.policyFile = filepath.Join(f.policy, "archive-browse-policy.json")
	f.writePolicy(t)
	f.op = New(Config{PolicyParent: f.policy, StateParent: f.state, Now: func() time.Time { return f.now }})
	return f
}

func (f *fixture) writeSource(t *testing.T, path, session, marker string) {
	t.Helper()
	var raw []byte
	for _, n := range []string{"first", "second", "third"} {
		line, _ := json.Marshal(map[string]any{"type": "user", "cwd": f.work, "sessionId": session, "message": map[string]any{"role": "user", "content": marker + "-" + n}})
		raw = append(raw, append(line, '\n')...)
	}
	if err := os.WriteFile(path, raw, 0600); err != nil {
		t.Fatal(err)
	}
}

func (f *fixture) writePolicy(t *testing.T) {
	t.Helper()
	raw, _ := json.Marshal(f.document)
	if err := os.WriteFile(f.policyFile, raw, 0600); err != nil {
		t.Fatal(err)
	}
}

func (f *fixture) request() PageRequest {
	return PageRequest{PrincipalToken: f.token, GrantID: "grant-one", Project: "Fixture", Profile: "work", SessionID: "session-a", Limit: 1}
}

func requireBlocked(t *testing.T, p chatarchive.Page, err error) {
	t.Helper()
	if err == nil || p.State != "blocked" || len(p.Messages) != 0 || p.SourceID != "" || p.OlderCursor != "" || p.OldestReached || p.TailPending || p.RestartRequired {
		t.Fatalf("not a categorical zero-result refusal: state=%q err=%v", p.State, err)
	}
}

func TestOperationDeliversExactScopeAndContinuation(t *testing.T) {
	f := makeFixture(t)
	page, err := f.op.ReadPage(context.Background(), f.request())
	if err != nil || len(page.Messages) != 1 || page.Messages[0].Text != "A-third" || page.OlderCursor == "" {
		t.Fatalf("exact A source not delivered via the operation: %+v %v", page, err)
	}
	next, err := f.op.ReadPage(context.Background(), setCursor(f.request(), page.OlderCursor))
	if err != nil || len(next.Messages) != 1 || next.Messages[0].Text != "A-second" {
		t.Fatalf("continuation not delivered via the operation: %+v %v", next, err)
	}
}

func TestOperationUnconfiguredHostIsCategoricalBlocked(t *testing.T) {
	f := makeFixture(t)
	op := New(Config{PolicyParent: filepath.Join(f.root, "never-created"), StateParent: f.state})
	page, err := op.ReadPage(context.Background(), f.request())
	requireBlocked(t, page, err)
	if page.ReasonCode != "host_unavailable" {
		t.Fatalf("expected host_unavailable, got %q", page.ReasonCode)
	}
}

func TestOperationMissingFieldsAreInvalidRequest(t *testing.T) {
	f := makeFixture(t)
	for name, mutate := range map[string]func(PageRequest) PageRequest{
		"no_token":   func(r PageRequest) PageRequest { r.PrincipalToken = ""; return r },
		"no_grant":   func(r PageRequest) PageRequest { r.GrantID = ""; return r },
		"no_project": func(r PageRequest) PageRequest { r.Project = ""; return r },
		"no_profile": func(r PageRequest) PageRequest { r.Profile = ""; return r },
		"no_session": func(r PageRequest) PageRequest { r.SessionID = ""; return r },
	} {
		t.Run(name, func(t *testing.T) {
			page, err := f.op.ReadPage(context.Background(), mutate(f.request()))
			requireBlocked(t, page, err)
			if page.ReasonCode != "invalid_request" {
				t.Fatalf("expected invalid_request, got %q", page.ReasonCode)
			}
		})
	}
}

// --- Negative controls named in the task: other project's session id,
// traversal, a bad/foreign cursor, and an oversized page. ---

func TestOperationOtherProjectsSessionIDIsNotAuthorized(t *testing.T) {
	f := makeFixture(t)
	req := f.request()
	req.SessionID = "session-b" // grant-one names session-a only
	page, err := f.op.ReadPage(context.Background(), req)
	requireBlocked(t, page, err)
}

func TestOperationTraversalSelectorsAreRejected(t *testing.T) {
	f := makeFixture(t)
	for _, bad := range []string{"../escape", "../../etc/passwd", "session-a/../session-b"} {
		req := f.request()
		req.SessionID = bad
		page, err := f.op.ReadPage(context.Background(), req)
		requireBlocked(t, page, err)
		if strings.Contains(page.ReasonCode, "panic") {
			t.Fatalf("traversal selector produced an unexpected reason: %q", page.ReasonCode)
		}
	}
}

func TestOperationBadCursorIsRejected(t *testing.T) {
	f := makeFixture(t)
	for _, bad := range []string{"not-a-real-cursor", "", strings.Repeat("x", 5000)} {
		if bad == "" {
			continue // empty cursor legitimately means "first page"; covered elsewhere
		}
		req := setCursor(f.request(), bad)
		page, err := f.op.ReadPage(context.Background(), req)
		requireBlocked(t, page, err)
	}
	// A real cursor minted for a DIFFERENT grant/session must not continue
	// this one (the stable-scope-digest check in chatarchive's cursor code).
	first, err := f.op.ReadPage(context.Background(), f.request())
	if err != nil || first.OlderCursor == "" {
		t.Fatal("setup: expected a continuable first page")
	}
	otherGrant := f.request()
	otherGrant.GrantID = "grant-two"
	f.row["id"] = "grant-two"
	f.row["session_id"] = "session-b"
	f.document["grants"] = []any{f.row}
	f.writePolicy(t)
	otherGrant.SessionID = "session-b"
	otherFirst, err := f.op.ReadPage(context.Background(), otherGrant)
	if err != nil || otherFirst.OlderCursor == "" {
		t.Fatal("setup: expected a continuable other-grant first page")
	}
	crossed := setCursor(otherGrant, first.OlderCursor)
	page, err := f.op.ReadPage(context.Background(), crossed)
	requireBlocked(t, page, err)
}

func TestOperationOversizedPageIsRejected(t *testing.T) {
	f := makeFixture(t)
	req := f.request()
	req.Limit = 10000 // far past chatarchive's own per-page row ceiling (100)
	page, err := f.op.ReadPage(context.Background(), req)
	// chatarchivehost.Session.ReadPage deliberately collapses EVERY post-
	// resolve failure (including chatarchive's own "invalid_request" for an
	// out-of-range limit) into the same categorical "host_unavailable"
	// refusal -- see chatarchivehost.blocked's doc comment and
	// TestHostInvalidCalls, which checks only p.State, never a specific
	// ReasonCode, for exactly this class of call. This operation inherits
	// that collapsing unchanged, so the assertion here is deliberately the
	// same categorical check, not a distinct reason code.
	requireBlocked(t, page, err)
}

func TestOperationRevokedGrantIsDenied(t *testing.T) {
	f := makeFixture(t)
	first, err := f.op.ReadPage(context.Background(), f.request())
	if err != nil {
		t.Fatal(err)
	}
	f.row["revoked"] = true
	f.writePolicy(t)
	page, err := f.op.ReadPage(context.Background(), setCursor(f.request(), first.OlderCursor))
	requireBlocked(t, page, err)
}

func TestOperationRechecksExpirationOnContinuation(t *testing.T) {
	f := makeFixture(t)
	ctx := context.Background()
	expires := f.now.Add(time.Hour)

	first, err := f.op.ReadPage(ctx, f.request())
	if err != nil || first.OlderCursor == "" {
		t.Fatalf("first page did not produce a cursor: %v", err)
	}
	req := setCursor(f.request(), first.OlderCursor)
	f.now = expires.Add(-time.Nanosecond)
	page, err := f.op.ReadPage(ctx, req)
	if err != nil || len(page.Messages) != 1 || page.Messages[0].Text != "A-second" {
		t.Fatalf("valid continuation before expiry failed: %v", err)
	}

	f.now = expires
	page, err = f.op.ReadPage(ctx, req)
	requireBlocked(t, page, err)
}

func setCursor(r PageRequest, cursor string) PageRequest {
	r.Cursor = cursor
	return r
}
