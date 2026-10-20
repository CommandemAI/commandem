//go:build darwin || linux

package chatarchivehost

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/chatarchive"
	"github.com/CommandemAI/commandem/internal/chatarchiveauthority"
	"github.com/CommandemAI/commandem/internal/chatarchivepolicy"
	"github.com/CommandemAI/commandem/internal/privacy"
	claudesrc "github.com/CommandemAI/commandem/internal/sources/claude"
)

type fixture struct {
	root, support, state, policy, work, profile, sourceA, sourceB, policyFile, project, accounts string
	now                                                                                          time.Time
	principal                                                                                    chatarchivepolicy.Principal
	selection                                                                                    chatarchivepolicy.Selection
	row, document                                                                                map[string]any
	policyResolver                                                                               *chatarchivepolicy.Resolver
	host                                                                                         *Resolver
}

func makeFixture(t *testing.T) *fixture {
	t.Helper()
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	f := &fixture{root: root, support: filepath.Join(root, "support"), state: filepath.Join(root, "state"), policy: filepath.Join(root, "policy"), work: filepath.Join(root, "project"), profile: filepath.Join(root, "profile"), now: time.Date(2026, 10, 20, 12, 0, 0, 0, time.UTC)}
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
	f.project = filepath.Join(f.support, "projects", "fixture.toml")
	f.accounts = filepath.Join(f.support, "agent-accounts", "claude", "accounts.json")
	if err = os.WriteFile(f.project, []byte(fmt.Sprintf("name = %q\nworking_dir = %q\n", "Fixture", f.work)), 0600); err != nil {
		t.Fatal(err)
	}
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
	f.principal = chatarchivepolicy.Principal(sha256.Sum256([]byte("synthetic-host-principal")))
	f.selection = chatarchivepolicy.Selection{GrantID: "grant-one", Project: "Fixture", Provider: "claude", Profile: "work", SessionID: "session-a", RequestedPrivacy: "standard"}
	f.row = map[string]any{"id": "grant-one", "purpose": "commandem.standard-archive-browse.v1", "principal_sha256": hex.EncodeToString(f.principal[:]), "project": "Fixture", "working_dir": f.work, "provider": "claude", "profile": "Work", "profile_home": f.profile, "session_id": "session-a", "not_before": f.now.Add(-time.Hour).Format(time.RFC3339Nano), "expires_at": f.now.Add(time.Hour).Format(time.RFC3339Nano), "revoked": false}
	f.document = map[string]any{"schema_version": 1, "revision": "revision-one", "grants": []any{f.row}}
	f.policyFile = filepath.Join(f.policy, "archive-browse-policy.json")
	f.writePolicy(t)
	f.policyResolver, err = chatarchivepolicy.New(chatarchivepolicy.Config{PolicyParent: f.policy, StateParent: f.state, Now: func() time.Time { return f.now }})
	if err != nil {
		t.Fatal(err)
	}
	f.host, err = New(Config{Policy: f.policyResolver, StateParent: f.state})
	if err != nil {
		t.Fatal(err)
	}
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
func (f *fixture) session(t *testing.T) *Session {
	t.Helper()
	s, err := f.host.Resolve(context.Background(), f.principal, f.selection)
	if err != nil {
		t.Fatal(err)
	}
	return s
}
func tree(t *testing.T, root string) map[string]string {
	t.Helper()
	out := map[string]string{}
	err := filepath.Walk(root, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(root, path)
		if info.IsDir() {
			out[rel] = fmt.Sprintf("dir:%o", info.Mode().Perm())
			return nil
		}
		raw, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		out[rel] = fmt.Sprintf("%o:%x", info.Mode().Perm(), sha256.Sum256(raw))
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}
func requireBlocked(t *testing.T, p chatarchive.Page, err error) {
	t.Helper()
	if err == nil || err.Error() != "chat archive host unavailable" || p.State != "blocked" || len(p.Messages) != 0 || p.SourceID != "" || p.OlderCursor != "" || p.OldestReached || p.TailPending || p.RestartRequired {
		t.Fatal("not categorical zero-result refusal", p.State, err)
	}
}

func TestHostExactScopeAndLazyState(t *testing.T) {
	f := makeFixture(t)
	before := tree(t, f.root)
	s := f.session(t)
	if !reflect.DeepEqual(before, tree(t, f.root)) {
		t.Fatal("Resolve wrote state")
	}
	namespace := s.authorization.KeyNamespace()
	if filepath.Dir(namespace) != f.state || !strings.HasPrefix(filepath.Base(namespace), "chat-archive-host-policy-v2-") {
		t.Fatal("wrong namespace")
	}
	if _, err := os.Stat(namespace); !os.IsNotExist(err) {
		t.Fatal("namespace pre-created")
	}
	p, err := s.ReadPage(context.Background(), f.principal, "", 1)
	if err != nil || len(p.Messages) != 1 || p.Messages[0].Text != "A-third" || p.OlderCursor == "" || p.Work.BytesRead <= 0 {
		t.Fatal("exact A source not delivered", err)
	}
	info, err := os.Stat(filepath.Join(namespace, "cursor-key-v1"))
	if err != nil || info.Size() != 32 || info.Mode().Perm() != 0600 {
		t.Fatal("exact lazy key missing", err)
	}
	p, err = s.ReadPage(context.Background(), f.principal, p.OlderCursor, 1)
	if err != nil || len(p.Messages) != 1 || p.Messages[0].Text != "A-second" {
		t.Fatal("continuation A not delivered", err)
	}
	t.Log("DELIVERED exactA positiveBytes lazyV2Key sameAContinuation")
}

func TestHostBridgeContract(t *testing.T) {
	mode := os.Getenv("COMMANDEM_TEST_WRONG_ARCHIVE_BRIDGE")
	t.Run("healthy_A", func(t *testing.T) {
		f := makeFixture(t)
		s := f.session(t)
		p, err := s.ReadPage(context.Background(), f.principal, "", 1)
		if err != nil || len(p.Messages) != 1 || p.Messages[0].Text != "A-third" {
			t.Fatal("healthy opposite failed")
		}
		t.Log("HEALTHY_A_DELIVERED")
	})
	t.Run("selector_not_redirected", func(t *testing.T) {
		f := makeFixture(t)
		s := f.session(t)
		f.selection.SessionID = "session-b"
		var p chatarchive.Page
		var err error
		if mode == "selector" {
			// Deliberately unsafe NEW bridge, never production: Check(A) is not Request(B) authority.
			unsafeReader, e := chatarchiveauthority.New(chatarchiveauthority.Config{TrustedStateParent: f.state, TrustedPrivacy: func(ctx context.Context) (privacy.Mode, error) { return s.authorization.Check(ctx, f.principal) }})
			if e != nil {
				t.Fatal(e)
			}
			p, err = unsafeReader.ReadPage(context.Background(), chatarchiveauthority.Request{Project: "Fixture", Provider: "claude", Profile: "work", SessionID: "session-b", RequestedPrivacy: "standard", Limit: 1})
		} else {
			p, err = s.ReadPage(context.Background(), f.principal, "", 1)
		}
		if err != nil || len(p.Messages) != 1 {
			t.Fatal("source not delivered", err)
		}
		if p.Messages[0].Text != "A-third" {
			t.Fatal("SELECTOR_B_DISCLOSED")
		}
	})
	t.Run("no_mkdir_before_proof", func(t *testing.T) {
		f := makeFixture(t)
		f.writeSource(t, f.sourceA, "wrong-session", "wrong")
		s := f.session(t)
		before := tree(t, f.root)
		if mode == "mkdir" {
			if err := os.Mkdir(s.authorization.KeyNamespace(), 0700); err != nil {
				t.Fatal(err)
			}
		}
		p, err := s.ReadPage(context.Background(), f.principal, "", 1)
		requireBlocked(t, p, err)
		if !reflect.DeepEqual(before, tree(t, f.root)) {
			t.Fatal("PREMATURE_NAMESPACE_CREATED")
		}
	})
}
func TestHostWrongBridgeDiscriminators(t *testing.T) {
	if os.Getenv("COMMANDEM_TEST_WRONG_ARCHIVE_BRIDGE") != "" {
		t.Fatal("nested control")
	}
	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	for _, arm := range []struct{ name, marker string }{{"selector", "SELECTOR_B_DISCLOSED"}, {"mkdir", "PREMATURE_NAMESPACE_CREATED"}} {
		t.Run(arm.name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()
			cmd := exec.CommandContext(ctx, executable, "-test.run=^TestHostBridgeContract$", "-test.v")
			cmd.Env = append(os.Environ(), "COMMANDEM_TEST_WRONG_ARCHIVE_BRIDGE="+arm.name)
			var rawOut, rawErr bytes.Buffer
			cmd.Stdout = &rawOut
			cmd.Stderr = &rawErr
			err := cmd.Run()
			raw := append(append([]byte{}, rawOut.Bytes()...), rawErr.Bytes()...)
			// Preserve raw control evidence even on invalid setup. Assertions below
			// are unchanged; the split streams are only an observation repair.
			t.Logf("OMISSION_STDOUT_BEGIN %s\n%sOMISSION_STDOUT_END %s", arm.name, rawOut.String(), arm.name)
			t.Logf("OMISSION_STDERR_BEGIN %s\n%sOMISSION_STDERR_END %s", arm.name, rawErr.String(), arm.name)
			exit, ok := err.(*exec.ExitError)
			if ctx.Err() != nil || !ok || exit.ExitCode() != 1 || !strings.Contains(string(raw), "HEALTHY_A_DELIVERED") || strings.Count(string(raw), arm.marker) != 1 || strings.Count(string(raw), "--- FAIL: TestHostBridgeContract/") != 1 {
				t.Fatalf("omission control INVALID: %v %s", err, raw)
			}
			t.Log("ARTIFICIAL_OMISSION_SEMANTIC_RED", arm.name, "healthy opposite delivered; natural child1")
		})
	}
}

func TestHostEntryDenialFreshness(t *testing.T) {
	for _, arm := range []string{"revoked", "expired", "principal", "revision", "removed_policy", "project_repointed", "profile_repointed"} {
		t.Run(arm, func(t *testing.T) {
			f := makeFixture(t)
			s := f.session(t)
			principal := f.principal
			switch arm {
			case "revoked":
				f.row["revoked"] = true
				f.writePolicy(t)
			case "expired":
				f.now = f.now.Add(time.Hour)
			case "principal":
				principal = chatarchivepolicy.Principal(sha256.Sum256([]byte("other-principal")))
			case "revision":
				f.document["revision"] = "revision-two"
				f.writePolicy(t)
			case "removed_policy":
				if err := os.Remove(f.policyFile); err != nil {
					t.Fatal(err)
				}
			case "project_repointed":
				other := filepath.Join(f.root, "other")
				if err := os.Mkdir(other, 0700); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(f.project, []byte(fmt.Sprintf("name = %q\nworking_dir = %q\n", "Fixture", other)), 0600); err != nil {
					t.Fatal(err)
				}
			case "profile_repointed":
				other := filepath.Join(f.root, "other-profile")
				if err := os.Mkdir(other, 0700); err != nil {
					t.Fatal(err)
				}
				raw, _ := json.Marshal(map[string]any{"profiles": []any{map[string]any{"name": "Work", "home": other}}})
				if err := os.WriteFile(f.accounts, raw, 0600); err != nil {
					t.Fatal(err)
				}
			}
			before := tree(t, f.root)
			p, err := s.ReadPage(context.Background(), principal, "", 1)
			requireBlocked(t, p, err)
			if p.Work.BytesRead != 0 || !reflect.DeepEqual(before, tree(t, f.root)) {
				t.Fatal("entry denial accessed source or wrote state")
			}
		})
	}
}
func TestHostSourceProofBeforeKey(t *testing.T) {
	for _, arm := range []string{"missing", "wrong_metadata"} {
		t.Run(arm, func(t *testing.T) {
			f := makeFixture(t)
			s := f.session(t)
			if arm == "missing" {
				if err := os.Remove(f.sourceA); err != nil {
					t.Fatal(err)
				}
			} else {
				f.writeSource(t, f.sourceA, "other-session", "wrong")
			}
			before := tree(t, f.root)
			p, err := s.ReadPage(context.Background(), f.principal, "", 1)
			requireBlocked(t, p, err)
			if arm == "wrong_metadata" && p.Work.BytesRead == 0 {
				t.Fatal("proof fixture not read")
			}
			if !reflect.DeepEqual(before, tree(t, f.root)) {
				t.Fatal("unproved source created key state")
			}
		})
	}
}
func TestHostCursorIsolation(t *testing.T) {
	for _, arm := range []string{"generic", "v1", "other_revision", "other_session", "other_principal", "missing_key"} {
		t.Run(arm, func(t *testing.T) {
			f := makeFixture(t)
			s := f.session(t)
			var cursor string
			if arm == "v1" {
				// Synthetic valid old-domain cursor, not a claim any v1 cursor was issued.
				parent := filepath.Join(f.state, "chat-archive-host-policy-v1")
				if err := os.Mkdir(parent, 0700); err != nil {
					t.Fatal(err)
				}
				oldLeaf := strings.Repeat("a", 64)
				reader, err := chatarchive.NewReader(chatarchive.Config{StateDir: filepath.Join(parent, oldLeaf), RequireClaudeIdentity: true, Authorize: func(ctx context.Context, _ chatarchive.Scope) error {
					_, err := s.authorization.Check(ctx, f.principal)
					return err
				}})
				if err != nil {
					t.Fatal(err)
				}
				page, err := reader.ReadPage(context.Background(), chatarchive.Scope{Project: "Fixture", WorkingDir: f.work, Provider: "claude", Profile: "Work", ProfileHome: f.profile, SessionID: "session-a", TrustedPrivacy: "standard", RequestedPrivacy: "standard", PolicyVersion: "registered-claude-same-fd-v1:chat-archive-host-policy-v1:" + oldLeaf}, chatarchive.Request{Limit: 1})
				if err != nil || page.OlderCursor == "" || len(page.Messages) != 1 || page.Messages[0].Text != "A-third" {
					t.Fatal("old-domain fixture not delivered", err)
				}
				cursor = page.OlderCursor
			} else if arm == "generic" {
				reader, err := chatarchiveauthority.New(chatarchiveauthority.Config{TrustedStateParent: f.state, TrustedPrivacy: func(ctx context.Context) (privacy.Mode, error) { return s.authorization.Check(ctx, f.principal) }})
				if err != nil {
					t.Fatal(err)
				}
				p, err := reader.ReadPage(context.Background(), chatarchiveauthority.Request{Project: "Fixture", Provider: "claude", Profile: "work", SessionID: "session-a", RequestedPrivacy: "standard", Limit: 1})
				if err != nil {
					t.Fatal(err)
				}
				cursor = p.OlderCursor
			} else {
				p, err := s.ReadPage(context.Background(), f.principal, "", 1)
				if err != nil {
					t.Fatal(err)
				}
				cursor = p.OlderCursor
				if arm == "other_revision" {
					f.document["revision"] = "revision-two"
					f.writePolicy(t)
					s = f.session(t)
				} else if arm == "other_session" {
					f.row["id"] = "grant-two"
					f.row["session_id"] = "session-b"
					f.selection.GrantID = "grant-two"
					f.selection.SessionID = "session-b"
					f.writePolicy(t)
					s = f.session(t)
				} else if arm == "other_principal" {
					f.principal = chatarchivepolicy.Principal(sha256.Sum256([]byte("other-granted-principal")))
					f.row["principal_sha256"] = hex.EncodeToString(f.principal[:])
					f.writePolicy(t)
					s = f.session(t)
				} else {
					if err := os.Remove(filepath.Join(s.authorization.KeyNamespace(), "cursor-key-v1")); err != nil {
						t.Fatal(err)
					}
				}
			}
			before := tree(t, f.root)
			p, err := s.ReadPage(context.Background(), f.principal, cursor, 1)
			requireBlocked(t, p, err)
			if !reflect.DeepEqual(before, tree(t, f.root)) {
				t.Fatal("continuation minted replacement key")
			}
		})
	}
}
func TestHostInvalidCalls(t *testing.T) {
	f := makeFixture(t)
	for _, config := range []Config{{}, {Policy: f.policyResolver}, {Policy: f.policyResolver, StateParent: "relative"}, {Policy: f.policyResolver, StateParent: f.state + "/../state"}} {
		if host, err := New(config); err == nil || host != nil {
			t.Fatal("invalid host config accepted")
		}
	}
	before := tree(t, f.root)
	var absent *Resolver
	if s, err := absent.Resolve(context.Background(), f.principal, f.selection); err == nil || s != nil {
		t.Fatal("nil resolver accepted")
	}
	if s, err := f.host.Resolve(nil, f.principal, f.selection); err == nil || s != nil {
		t.Fatal("nil context accepted")
	}
	for _, bad := range []chatarchivepolicy.Selection{{GrantID: "missing", Project: "Fixture", Provider: "claude", Profile: "work", SessionID: "session-a", RequestedPrivacy: "standard"}, {GrantID: "grant-one", Project: "Fixture", Provider: "claude", Profile: "work", SessionID: "session-a", RequestedPrivacy: "strict"}} {
		if session, err := f.host.Resolve(context.Background(), f.principal, bad); err == nil || session != nil {
			t.Fatal("client assertion/missing grant accepted")
		}
	}
	s := f.session(t)
	cancelled, cancel := context.WithCancel(context.Background())
	cancel()
	for _, call := range []struct {
		s      *Session
		ctx    context.Context
		cursor string
		limit  int
	}{{nil, context.Background(), "", 1}, {s, nil, "", 1}, {s, cancelled, "", 1}, {s, context.Background(), "", -1}, {s, context.Background(), strings.Repeat("x", 4097), 1}} {
		p, err := call.s.ReadPage(call.ctx, f.principal, call.cursor, call.limit)
		requireBlocked(t, p, err)
	}
	if !reflect.DeepEqual(before, tree(t, f.root)) {
		t.Fatal("invalid calls wrote state")
	}
}

func TestHostContinuationEntryDenial(t *testing.T) {
	for _, arm := range []string{"revoked", "expired", "principal", "revision"} {
		t.Run(arm, func(t *testing.T) {
			f := makeFixture(t)
			session := f.session(t)
			first, err := session.ReadPage(context.Background(), f.principal, "", 1)
			if err != nil || first.OlderCursor == "" || first.Work.BytesRead <= 0 {
				t.Fatal("initial source/key not delivered", err)
			}
			current := f.principal
			switch arm {
			case "revoked":
				f.row["revoked"] = true
				f.writePolicy(t)
			case "expired":
				f.now = f.now.Add(time.Hour)
			case "principal":
				current = chatarchivepolicy.Principal(sha256.Sum256([]byte("other-current-principal")))
			case "revision":
				f.document["revision"] = "revision-two"
				f.writePolicy(t)
			}
			before := tree(t, f.root)
			page, err := session.ReadPage(context.Background(), current, first.OlderCursor, 1)
			requireBlocked(t, page, err)
			if page.Work.BytesRead != 0 || !reflect.DeepEqual(before, tree(t, f.root)) {
				t.Fatal("continuation entry denial read source or altered state")
			}
		})
	}
}
