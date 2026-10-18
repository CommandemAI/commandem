//go:build darwin || linux

package chatarchiveauthority

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/CommandemAI/commandem/internal/agentaccount"
	"github.com/CommandemAI/commandem/internal/chatarchive"
	"github.com/CommandemAI/commandem/internal/privacy"
	claudesrc "github.com/CommandemAI/commandem/internal/sources/claude"
)

type fixture struct {
	reader                                                  *Reader
	request                                                 Request
	root, support, work, profile, source, accounts, project string
	mode                                                    privacy.Mode
	policyCalls                                             int
}

func makeFixture(t *testing.T) *fixture {
	t.Helper()
	root, e := filepath.EvalSymlinks(t.TempDir())
	if e != nil {
		t.Fatal(e)
	}
	f := &fixture{root: root, support: filepath.Join(root, "support"), work: filepath.Join(root, "project"), profile: filepath.Join(root, "profile"), mode: privacy.ModeStandard}
	t.Setenv("HOME", root)
	t.Setenv("USERPROFILE", root)
	t.Setenv("CFFIXED_USER_HOME", root)
	t.Setenv("COMMANDEM_HOME", f.support)
	t.Setenv("POLARIS_HOME", "")
	t.Setenv("CLAUDE_CONFIG_DIR", filepath.Join(root, "default-profile"))
	for _, dir := range []string{f.support, f.work, f.profile, filepath.Join(f.support, "projects"), filepath.Join(f.support, "agent-accounts", "claude")} {
		if e = os.MkdirAll(dir, 0700); e != nil {
			t.Fatal(e)
		}
	}
	f.project = filepath.Join(f.support, "projects", "project.toml")
	f.accounts = filepath.Join(f.support, "agent-accounts", "claude", "accounts.json")
	if e = os.WriteFile(f.project, []byte(fmt.Sprintf("name = %q\nworking_dir = %q\n", "Fixture", f.work)), 0600); e != nil {
		t.Fatal(e)
	}
	raw, _ := json.Marshal(map[string]any{"profiles": []any{map[string]any{"name": "Work", "home": f.profile}}})
	if e = os.WriteFile(f.accounts, raw, 0600); e != nil {
		t.Fatal(e)
	}
	dir := filepath.Join(f.profile, "projects", claudesrc.EncodePath(f.work))
	if e = os.MkdirAll(dir, 0700); e != nil {
		t.Fatal(e)
	}
	f.source = filepath.Join(dir, "fixture-session.jsonl")
	var source []byte
	for _, text := range []string{"first", "second", "third"} {
		line, _ := json.Marshal(map[string]any{"type": "user", "cwd": f.work, "sessionId": "fixture-session", "message": map[string]any{"role": "user", "content": text}})
		source = append(source, append(line, '\n')...)
	}
	if e = os.WriteFile(f.source, source, 0600); e != nil {
		t.Fatal(e)
	}
	f.reader, e = New(Config{TrustedStateParent: f.support, TrustedPrivacy: func(context.Context) (privacy.Mode, error) { f.policyCalls++; return f.mode, nil }})
	if e != nil {
		t.Fatal(e)
	}
	f.request = Request{Project: "Fixture", Provider: "claude", Profile: "work", SessionID: "fixture-session", RequestedPrivacy: "standard", Limit: 1}
	return f
}
func assertBlocked(t *testing.T, f *fixture) {
	t.Helper()
	p, e := f.reader.ReadPage(context.Background(), f.request)
	if e == nil || len(p.Messages) != 0 || p.OlderCursor != "" || p.OldestReached {
		t.Fatal("unqualified authority admitted", e, len(p.Messages))
	}
}
func TestAuthorityActualRegisteredProfilePages(t *testing.T) {
	f := makeFixture(t)
	p, e := f.reader.ReadPage(context.Background(), f.request)
	if e != nil || len(p.Messages) != 1 || p.Messages[0].Text != "third" || p.OlderCursor == "" {
		t.Fatal(e, p.State)
	}
	if f.policyCalls < 2 {
		t.Fatal("fresh authorization not delivered")
	}
	f.request.Cursor = p.OlderCursor
	p, e = f.reader.ReadPage(context.Background(), f.request)
	if e != nil || len(p.Messages) != 1 || p.Messages[0].Text != "second" {
		t.Fatal(e, p.State)
	}
}
func TestAuthorityContinuationRevocation(t *testing.T) {
	for _, arm := range []string{"profile_removed", "profile_repointed", "project_removed", "project_repointed", "policy_strict"} {
		t.Run(arm, func(t *testing.T) {
			f := makeFixture(t)
			p, e := f.reader.ReadPage(context.Background(), f.request)
			if e != nil || p.OlderCursor == "" {
				t.Fatal(e)
			}
			f.request.Cursor = p.OlderCursor
			switch arm {
			case "profile_removed":
				e = os.Remove(f.accounts)
			case "profile_repointed":
				next := filepath.Join(f.root, "repointed-profile")
				e = os.Mkdir(next, 0700)
				if e == nil {
					raw, _ := json.Marshal(map[string]any{"profiles": []any{map[string]any{"name": "Work", "home": next}}})
					e = os.WriteFile(f.accounts, raw, 0600)
				}
			case "project_removed":
				e = os.Remove(f.project)
			case "project_repointed":
				next := filepath.Join(f.root, "other")
				e = os.Mkdir(next, 0700)
				if e == nil {
					e = os.WriteFile(f.project, []byte(fmt.Sprintf("name = %q\nworking_dir = %q\n", "Fixture", next)), 0600)
				}
			case "policy_strict":
				f.mode = privacy.ModeStrict
			}
			if e != nil {
				t.Fatal(e)
			}
			assertBlocked(t, f)
		})
	}
}
func TestAuthorityPrivacyUnsupportedAndExactSelectors(t *testing.T) {
	for _, arm := range []string{"strict", "incognito", "unknown_trusted", "requested_strict", "requested_empty", "codex", "gemini", "local", "unknown_provider", "project_prefix", "unknown_profile"} {
		t.Run(arm, func(t *testing.T) {
			f := makeFixture(t)
			switch arm {
			case "strict":
				f.mode = privacy.ModeStrict
			case "incognito":
				f.mode = privacy.ModeIncognito
			case "unknown_trusted":
				f.mode = "unknown"
			case "requested_strict":
				f.request.RequestedPrivacy = "strict"
			case "requested_empty":
				f.request.RequestedPrivacy = ""
			case "project_prefix":
				f.request.Project = "Fix"
			case "unknown_profile":
				f.request.Profile = "missing"
			default:
				f.request.Provider = arm
			}
			assertBlocked(t, f)
			if _, e := os.Stat(filepath.Join(f.support, statePurpose)); !os.IsNotExist(e) {
				t.Fatal("denied request created key state")
			}
		})
	}
}
func TestAuthorityActualCollisionAndMissingIdentity(t *testing.T) {
	for _, missing := range []bool{false, true} {
		t.Run(fmt.Sprint(missing), func(t *testing.T) {
			f := makeFixture(t)
			var raw []byte
			if !missing {
				foreign := f.work + ".peer"
				mine := f.work + "_peer"
				if claudesrc.EncodePath(mine) != claudesrc.EncodePath(foreign) {
					t.Fatal("collision not delivered")
				}
				for _, d := range []string{mine, foreign} {
					if e := os.Mkdir(d, 0700); e != nil {
						t.Fatal(e)
					}
				}
				if e := os.WriteFile(f.project, []byte(fmt.Sprintf("name = %q\nworking_dir = %q\n", "Fixture", mine)), 0600); e != nil {
					t.Fatal(e)
				}
				dir := filepath.Join(f.profile, "projects", claudesrc.EncodePath(mine))
				if e := os.MkdirAll(dir, 0700); e != nil {
					t.Fatal(e)
				}
				f.source = filepath.Join(dir, f.request.SessionID+".jsonl")
				line, _ := json.Marshal(map[string]any{"type": "user", "cwd": foreign, "sessionId": f.request.SessionID, "message": map[string]any{"role": "user", "content": "foreign header"}})
				raw = append(line, '\n')
			}
			raw = append(raw, []byte("{\"type\":\"user\",\"message\":{\"role\":\"user\",\"content\":\"tail\"}}\n")...)
			if e := os.WriteFile(f.source, raw, 0600); e != nil {
				t.Fatal(e)
			}
			assertBlocked(t, f)
			if _, e := os.Stat(filepath.Join(f.support, statePurpose)); !os.IsNotExist(e) {
				t.Fatal("unproved identity created key")
			}
		})
	}
}

// A valid row cannot hide a second exact-name identity rejected by registry
// policy; unlike ordinary discovery, this new adapter is an authority boundary.
func TestAuthorityInvalidSameNameRegistrationRefuses(t *testing.T) {
	f := makeFixture(t)
	raw := fmt.Sprintf("name = %q\nworking_dir = %q\nbudget_tokens_week = -1\n", "Fixture", f.work)
	if e := os.WriteFile(filepath.Join(f.support, "projects", "second.toml"), []byte(raw), 0600); e != nil {
		t.Fatal(e)
	}
	assertBlocked(t, f)
}

func TestAuthorityCursorPurposeRejectsPermissiveReader(t *testing.T) {
	f := makeFixture(t)
	scope, e := f.reader.resolve(context.Background(), f.request)
	if e != nil {
		t.Fatal(e)
	}
	legacy, e := chatarchive.NewReader(chatarchive.Config{StateDir: filepath.Join(f.support, "permissive-cursor-purpose"), Authorize: func(context.Context, chatarchive.Scope) error { return nil }})
	if e != nil {
		t.Fatal(e)
	}
	p, e := legacy.ReadPage(context.Background(), scope, chatarchive.Request{Limit: 1})
	if e != nil || p.OlderCursor == "" {
		t.Fatal("legacy cursor not delivered", e)
	}
	f.request.Cursor = p.OlderCursor
	assertBlocked(t, f)
	if _, e := os.Stat(filepath.Join(f.support, statePurpose)); !os.IsNotExist(e) {
		t.Fatal("foreign-purpose cursor created trusted key")
	}
}
func TestAuthorityUnrelatedInvalidRegistrationUnavailable(t *testing.T) {
	f := makeFixture(t)
	if e := os.WriteFile(filepath.Join(f.support, "projects", "invalid.toml"), []byte("invalid = ["), 0600); e != nil {
		t.Fatal(e)
	}
	p, e := f.reader.ReadPage(context.Background(), f.request)
	if e == nil || p.ReasonCode != "registry_identity_unresolved" || len(p.Messages) != 0 {
		t.Fatal("unresolved registry must be explicit", e, p.ReasonCode)
	}
}

func TestAuthorityWhitespaceProfileNeverSelectsDefault(t *testing.T) {
	f := makeFixture(t)
	// Deliver a genuine available default namespace, so accidental fallback
	// cannot hide behind a missing directory or nonexistent session.
	defaultHome := filepath.Join(f.root, "default-profile")
	dir := filepath.Join(defaultHome, "projects", claudesrc.EncodePath(f.work))
	if e := os.MkdirAll(dir, 0700); e != nil {
		t.Fatal(e)
	}
	raw, e := os.ReadFile(f.source)
	if e != nil {
		t.Fatal(e)
	}
	if e = os.WriteFile(filepath.Join(dir, f.request.SessionID+".jsonl"), raw, 0600); e != nil {
		t.Fatal(e)
	}
	p, e := agentaccount.ResolveInspection("claude", " ")
	if e != nil || p.Name != "default" || p.Home != defaultHome {
		t.Fatal("shared legacy default policy not delivered", e)
	}
	f.request.Profile = " "
	assertBlocked(t, f)
}
