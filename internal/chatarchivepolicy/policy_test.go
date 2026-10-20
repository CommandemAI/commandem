package chatarchivepolicy

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/privacy"
)

type fixture struct {
	root, support, policy, state, work, profile, otherWork, otherProfile string
	projectFile, accounts, path                                          string
	now                                                                  time.Time
	principal, otherPrincipal                                            Principal
	selection                                                            Selection
	resolver                                                             *Resolver
	readBytes                                                            int
}

func makeFixture(t *testing.T) *fixture {
	t.Helper()
	if !platformSupported() {
		t.Skip("host file inspection is explicitly unsupported on this platform")
	}
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	f := &fixture{root: root, support: filepath.Join(root, "support"), policy: filepath.Join(root, "policy"), state: filepath.Join(root, "state"), work: filepath.Join(root, "project"), profile: filepath.Join(root, "profile"), otherWork: filepath.Join(root, "other-project"), otherProfile: filepath.Join(root, "other-profile"), now: time.Date(2026, 10, 18, 12, 0, 0, 0, time.UTC)}
	for _, key := range []string{"HOME", "USERPROFILE", "CFFIXED_USER_HOME"} {
		t.Setenv(key, root)
	}
	t.Setenv("COMMANDEM_HOME", f.support)
	t.Setenv("POLARIS_HOME", "")
	t.Setenv("CLAUDE_CONFIG_DIR", filepath.Join(root, "default-profile"))
	for _, dir := range []string{f.support, f.policy, f.state, f.work, f.profile, f.otherWork, f.otherProfile, filepath.Join(f.support, "projects"), filepath.Join(f.support, "agent-accounts", "claude")} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	f.projectFile = filepath.Join(f.support, "projects", "fixture.toml")
	f.accounts = filepath.Join(f.support, "agent-accounts", "claude", "accounts.json")
	if err := os.WriteFile(f.projectFile, []byte(fmt.Sprintf("name = %q\nworking_dir = %q\n", "Fixture", f.work)), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(f.support, "projects", "other.toml"), []byte(fmt.Sprintf("name = %q\nworking_dir = %q\n", "Other", f.otherWork)), 0o600); err != nil {
		t.Fatal(err)
	}
	f.writeAccounts(t, f.profile)
	f.principal = Principal(sha256.Sum256([]byte("synthetic-principal-one")))
	f.otherPrincipal = Principal(sha256.Sum256([]byte("synthetic-principal-two")))
	f.selection = Selection{GrantID: "grant-one", Project: "Fixture", Provider: "claude", Profile: "work", SessionID: "session-one", RequestedPrivacy: "standard"}
	f.path = filepath.Join(f.policy, policyFile)
	f.write(t, f.document())
	f.resolver, err = New(Config{PolicyParent: f.policy, StateParent: f.state, Now: func() time.Time { return f.now }})
	if err != nil {
		t.Fatal(err)
	}
	f.resolver.observedRead = func(n int) { f.readBytes += n }
	return f
}

func (f *fixture) row() map[string]any {
	return map[string]any{"id": "grant-one", "purpose": policyPurpose, "principal_sha256": hex.EncodeToString(f.principal[:]), "project": "Fixture", "working_dir": f.work, "provider": "claude", "profile": "Work", "profile_home": f.profile, "session_id": "session-one", "not_before": f.now.Add(-time.Hour).Format(time.RFC3339Nano), "expires_at": f.now.Add(time.Hour).Format(time.RFC3339Nano), "revoked": false}
}
func (f *fixture) document() map[string]any {
	return map[string]any{"schema_version": 1, "revision": "revision-one", "grants": []any{f.row()}}
}
func (f *fixture) write(t *testing.T, value any) {
	t.Helper()
	raw, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	f.writeRaw(t, raw)
}
func (f *fixture) writeRaw(t *testing.T, raw []byte) {
	t.Helper()
	if err := os.WriteFile(f.path, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(f.path, 0o600); err != nil {
		t.Fatal(err)
	}
}
func (f *fixture) writeAccounts(t *testing.T, home string) {
	t.Helper()
	raw, _ := json.Marshal(map[string]any{"profiles": []any{map[string]any{"name": "Work", "home": home}, map[string]any{"name": "Other", "home": f.otherProfile}}})
	if err := os.WriteFile(f.accounts, raw, 0o600); err != nil {
		t.Fatal(err)
	}
}
func (f *fixture) resolve(t *testing.T) *Authorization {
	t.Helper()
	a, err := f.resolver.Resolve(context.Background(), f.principal, f.selection)
	if err != nil || a == nil {
		t.Fatalf("healthy exact host grant refused: %v", err)
	}
	mode, err := a.Check(context.Background(), f.principal)
	if err != nil || mode != privacy.ModeStandard {
		t.Fatalf("healthy fresh Check: %v", err)
	}
	return a
}
func denied(t *testing.T, a *Authorization, err error) {
	t.Helper()
	if err == nil || a != nil {
		t.Fatal("unqualified host policy admitted")
	}
	if !strings.HasPrefix(err.Error(), "archive browse policy: ") {
		t.Fatal("noncategorical policy error")
	}
}

func tree(t *testing.T, root string) map[string]string {
	t.Helper()
	out := map[string]string{}
	if err := filepath.Walk(root, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(root, path)
		if info.IsDir() {
			out[rel] = fmt.Sprintf("dir:%o", info.Mode().Perm())
			return nil
		}
		raw, e := os.ReadFile(path)
		if e != nil {
			return e
		}
		out[rel] = fmt.Sprintf("%o:%x", info.Mode().Perm(), sha256.Sum256(raw))
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	return out
}

func TestHostPolicyAdmissionSample(t *testing.T) {
	for _, arm := range []string{"healthy", "missing_policy", "client_standard_only", "revoked", "expired", "principal_mismatch", "revision_continuation"} {
		t.Run(arm, func(t *testing.T) {
			f := makeFixture(t)
			if arm == "healthy" {
				before := tree(t, f.root)
				a := f.resolve(t)
				if f.readBytes <= 0 || a.KeyNamespace() == "" {
					t.Fatal("real policy read or namespace was not delivered")
				}
				if _, err := os.Stat(a.KeyNamespace()); !os.IsNotExist(err) {
					t.Fatal("resolver created namespace state")
				}
				if !reflect.DeepEqual(before, tree(t, f.root)) {
					t.Fatal("resolver wrote filesystem state")
				}
				return
			}
			if arm == "revision_continuation" {
				a := f.resolve(t)
				doc := f.document()
				doc["revision"] = "revision-two"
				f.write(t, doc)
				if mode, err := a.Check(context.Background(), f.principal); err == nil || mode != "" {
					t.Fatal("old binding survived actual revision change")
				}
				return
			}
			principal := f.principal
			switch arm {
			case "missing_policy":
				if err := os.Remove(f.path); err != nil {
					t.Fatal(err)
				}
			case "client_standard_only":
				f.selection.GrantID = ""
			case "revoked":
				row := f.row()
				row["revoked"] = true
				doc := f.document()
				doc["grants"] = []any{row}
				f.write(t, doc)
			case "expired":
				row := f.row()
				row["not_before"] = f.now.Add(-2 * time.Hour).Format(time.RFC3339Nano)
				row["expires_at"] = f.now.Add(-time.Hour).Format(time.RFC3339Nano)
				doc := f.document()
				doc["grants"] = []any{row}
				f.write(t, doc)
			case "principal_mismatch":
				principal = f.otherPrincipal
			}
			a, err := f.resolver.Resolve(context.Background(), principal, f.selection)
			denied(t, a, err)
		})
	}
}

func TestHostPolicyPhysicalSample(t *testing.T) {
	for _, extra := range []int{0, 1} {
		t.Run(fmt.Sprintf("bytes_plus_%d", extra), func(t *testing.T) {
			f := makeFixture(t)
			raw, _ := json.Marshal(f.document())
			raw = append(raw, bytesOf(' ', policyBytes+extra-len(raw))...)
			f.writeRaw(t, raw)
			a, err := f.resolver.Resolve(context.Background(), f.principal, f.selection)
			if extra == 0 {
				if err != nil || a == nil || f.readBytes != policyBytes {
					t.Fatalf("exact policy bytes not delivered: %d %v", f.readBytes, err)
				}
			} else {
				denied(t, a, err)
			}
			if f.readBytes > policyBytes+1 {
				t.Fatal("policy physical budget exceeded")
			}
		})
	}
}
func bytesOf(value byte, n int) []byte { return []byte(strings.Repeat(string(value), n)) }

func TestHostPolicyRestrictiveSelections(t *testing.T) {
	for _, arm := range []string{"project", "profile", "session", "provider", "empty_privacy", "strict", "incognito", "unknown_privacy", "zero_principal", "future", "missing_grant"} {
		t.Run(arm, func(t *testing.T) {
			f := makeFixture(t)
			p := f.principal
			switch arm {
			case "project":
				f.selection.Project = "Other"
			case "profile":
				f.selection.Profile = "Other"
			case "session":
				f.selection.SessionID = "session-two"
			case "provider":
				f.selection.Provider = "codex"
			case "empty_privacy":
				f.selection.RequestedPrivacy = ""
			case "strict", "incognito", "unknown_privacy":
				f.selection.RequestedPrivacy = arm
			case "zero_principal":
				p = Principal{}
			case "missing_grant":
				f.selection.GrantID = "not-configured"
			case "future":
				row := f.row()
				row["not_before"] = f.now.Add(time.Hour).Format(time.RFC3339Nano)
				row["expires_at"] = f.now.Add(2 * time.Hour).Format(time.RFC3339Nano)
				doc := f.document()
				doc["grants"] = []any{row}
				f.write(t, doc)
			}
			a, err := f.resolver.Resolve(context.Background(), p, f.selection)
			denied(t, a, err)
		})
	}
}

func TestHostPolicyFreshBindingAndNamespace(t *testing.T) {
	for _, arm := range []string{"revoked", "removed", "record_changed", "project_removed", "project_repointed", "profile_removed", "profile_repointed", "expired_clock", "other_principal"} {
		t.Run(arm, func(t *testing.T) {
			f := makeFixture(t)
			a := f.resolve(t)
			p := f.principal
			switch arm {
			case "revoked":
				row := f.row()
				row["revoked"] = true
				doc := f.document()
				doc["grants"] = []any{row}
				f.write(t, doc)
			case "removed":
				f.write(t, map[string]any{"schema_version": 1, "revision": "revision-one", "grants": []any{}})
			case "record_changed":
				row := f.row()
				row["expires_at"] = f.now.Add(2 * time.Hour).Format(time.RFC3339Nano)
				doc := f.document()
				doc["grants"] = []any{row}
				f.write(t, doc)
			case "project_removed":
				if err := os.Remove(f.projectFile); err != nil {
					t.Fatal(err)
				}
			case "project_repointed":
				if err := os.WriteFile(f.projectFile, []byte(fmt.Sprintf("name = %q\nworking_dir = %q\n", "Fixture", f.otherWork)), 0o600); err != nil {
					t.Fatal(err)
				}
			case "profile_removed":
				if err := os.Remove(f.accounts); err != nil {
					t.Fatal(err)
				}
			case "profile_repointed":
				f.writeAccounts(t, f.otherProfile)
			case "expired_clock":
				f.now = f.now.Add(2 * time.Hour)
			case "other_principal":
				p = f.otherPrincipal
			}
			if mode, err := a.Check(context.Background(), p); err == nil || mode != "" {
				t.Fatal("stale binding admitted")
			}
		})
	}
	f := makeFixture(t)
	a := f.resolve(t)
	original := a.KeyNamespace()
	raw, _ := json.MarshalIndent(f.document(), "", "  ")
	f.writeRaw(t, raw)
	if mode, err := a.Check(context.Background(), f.principal); err != nil || mode != privacy.ModeStandard {
		t.Fatal("semantic-equivalent rewrite refused")
	}
	doc := f.document()
	doc["revision"] = "revision-two"
	f.write(t, doc)
	revised := f.resolve(t).KeyNamespace()
	if revised == original {
		t.Fatal("revision reused authority namespace")
	}
	row := f.row()
	row["principal_sha256"] = hex.EncodeToString(f.otherPrincipal[:])
	doc["grants"] = []any{row}
	f.write(t, doc)
	b, err := f.resolver.Resolve(context.Background(), f.otherPrincipal, f.selection)
	if err != nil || b.KeyNamespace() == revised {
		t.Fatal("other configured principal reused namespace")
	}
}

func TestHostPolicyStrictDocument(t *testing.T) {
	f := makeFixture(t)
	base, _ := json.Marshal(f.document())
	for _, arm := range []string{"unknown_key", "case_key", "unicode_fold_key", "duplicate_key", "trailing_document", "null_grants", "wrong_version", "null_revoked", "missing_revoked", "wrong_bool", "invalid_unselected", "duplicate_id", "too_many_grants", "too_long_duration", "unclean_path", "noncanonical_time", "invalid_utf8"} {
		t.Run(arm, func(t *testing.T) {
			doc := f.document()
			row := f.row()
			raw := []byte(nil)
			switch arm {
			case "unknown_key":
				doc["unknown"] = true
			case "case_key":
				doc["Revision"] = doc["revision"]
				delete(doc, "revision")
			case "unicode_fold_key":
				doc["reviſion"] = doc["revision"]
				delete(doc, "revision")
			case "duplicate_key":
				raw = append([]byte(`{"revision":"wrong",`), base[1:]...)
			case "trailing_document":
				raw = append(append([]byte{}, base...), []byte(` {}`)...)
			case "null_grants":
				doc["grants"] = nil
			case "wrong_version":
				doc["schema_version"] = 2
			case "null_revoked":
				row["revoked"] = nil
				doc["grants"] = []any{row}
			case "missing_revoked":
				delete(row, "revoked")
				doc["grants"] = []any{row}
			case "wrong_bool":
				row["revoked"] = "false"
				doc["grants"] = []any{row}
			case "invalid_unselected":
				bad := f.row()
				bad["id"] = "unselected"
				delete(bad, "expires_at")
				doc["grants"] = []any{row, bad}
			case "duplicate_id":
				doc["grants"] = []any{row, f.row()}
			case "too_many_grants":
				rows := []any{}
				for i := 0; i <= policyGrants; i++ {
					r := f.row()
					r["id"] = fmt.Sprintf("grant-%d", i)
					rows = append(rows, r)
				}
				doc["grants"] = rows
			case "too_long_duration":
				row["expires_at"] = f.now.Add(25 * time.Hour).Format(time.RFC3339Nano)
				doc["grants"] = []any{row}
			case "unclean_path":
				row["working_dir"] = f.work + "/../project"
				doc["grants"] = []any{row}
			case "noncanonical_time":
				row["expires_at"] = "2026-10-18T13:00:00+00:00"
				doc["grants"] = []any{row}
			case "invalid_utf8":
				raw = append(append([]byte{}, base...), 0xff)
			}
			if raw == nil {
				raw, _ = json.Marshal(doc)
			}
			if _, err := decodeDocument(raw); err == nil {
				t.Fatal("ambiguous/malformed policy admitted")
			}
		})
	}
}

func TestHostPolicyFormatBoundaries(t *testing.T) {
	f := makeFixture(t)
	for _, n := range []int{policyGrants, policyGrants + 1} {
		doc := f.document()
		rows := []any{}
		for i := 0; i < n; i++ {
			r := f.row()
			r["id"] = fmt.Sprintf("grant-%d", i)
			rows = append(rows, r)
		}
		doc["grants"] = rows
		raw, _ := json.Marshal(doc)
		_, err := decodeDocument(raw)
		if (err != nil) != (n > policyGrants) {
			t.Fatal("grant count boundary failed")
		}
	}
	for _, item := range []struct {
		key    string
		limit  int
		prefix string
	}{{"id", 64, ""}, {"project", 256, ""}, {"profile", 256, ""}, {"session_id", 256, ""}, {"working_dir", 4096, "/"}, {"profile_home", 4096, "/"}} {
		for _, extra := range []int{0, 1} {
			row := f.row()
			row[item.key] = item.prefix + strings.Repeat("x", item.limit+extra-len(item.prefix))
			doc := f.document()
			doc["grants"] = []any{row}
			raw, _ := json.Marshal(doc)
			_, err := decodeDocument(raw)
			if (err != nil) != (extra == 1) {
				t.Fatalf("field bound %s +%d failed", item.key, extra)
			}
		}
	}
	for _, extra := range []time.Duration{0, time.Nanosecond} {
		row := f.row()
		row["not_before"] = f.now.Format(time.RFC3339Nano)
		row["expires_at"] = f.now.Add(24*time.Hour + extra).Format(time.RFC3339Nano)
		doc := f.document()
		doc["grants"] = []any{row}
		raw, _ := json.Marshal(doc)
		_, err := decodeDocument(raw)
		if (err != nil) != (extra != 0) {
			t.Fatal("duration boundary failed")
		}
	}
	for _, key := range []string{"id", "purpose", "principal_sha256", "project", "working_dir", "provider", "profile", "profile_home", "session_id", "not_before", "expires_at", "revoked"} {
		row := f.row()
		row[key] = nil
		doc := f.document()
		doc["grants"] = []any{row}
		raw, _ := json.Marshal(doc)
		if _, err := decodeDocument(raw); err == nil {
			t.Fatalf("null scalar admitted: %s", key)
		}
	}
	for _, depth := range []int{policyDepth, policyDepth + 1} {
		raw := []byte(strings.Repeat("[", depth) + "0" + strings.Repeat("]", depth))
		if uniqueDocument(raw) != (depth == policyDepth) {
			t.Fatal("generic depth guard failed")
		}
	}
	for _, raw := range []string{`"\ud800"`, `"\udc00"`, `"\ud800x"`} {
		if _, ok := jsonString([]byte(raw)); ok {
			t.Fatal("unpaired Unicode escape silently normalized")
		}
	}
	if value, ok := jsonString([]byte(`"\ud83d\ude00"`)); !ok || value != "😀" {
		t.Fatal("valid Unicode pair refused")
	}
}

func TestHostPolicyUnknownOrZeroBindingDoesNotAuthorize(t *testing.T) {
	var a *Authorization
	if mode, err := a.Check(context.Background(), Principal{}); err == nil || mode != "" || a.KeyNamespace() != "" {
		t.Fatal("nil binding authorized")
	}
	a = &Authorization{}
	if mode, err := a.Check(context.Background(), Principal{}); err == nil || mode != "" || a.KeyNamespace() != "" {
		t.Fatal("zero binding authorized")
	}
	f := makeFixture(t)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	got, err := f.resolver.Resolve(ctx, f.principal, f.selection)
	denied(t, got, err)
}

// afterIdentityContext marks the existing final cancellation check, which is
// reached only after the real registered project/Profile checks succeeded.
// The fake clock changes there; no wall-clock timing or filesystem delay is
// inferred from this deterministic fixture.
type afterIdentityContext struct {
	context.Context
	checks        int
	afterIdentity func()
}

func (c *afterIdentityContext) Err() error {
	c.checks++
	if c.checks == 2 {
		c.afterIdentity()
	}
	return c.Context.Err()
}
func TestHostPolicyFinalClockWindow(t *testing.T) {
	for _, expire := range []bool{false, true} {
		name := "healthy"
		if expire {
			name = "expires_after_identity"
		}
		t.Run(name, func(t *testing.T) {
			f := makeFixture(t)
			delivered := false
			ctx := &afterIdentityContext{Context: context.Background()}
			ctx.afterIdentity = func() {
				if f.readBytes <= 0 {
					t.Fatal("policy read not delivered before identity boundary")
				}
				delivered = true
				if expire {
					f.now = f.now.Add(time.Hour)
				}
			}
			a, err := f.resolver.Resolve(ctx, f.principal, f.selection)
			if !delivered || ctx.checks != 2 {
				t.Fatal("post-identity clock treatment not delivered")
			}
			if expire {
				denied(t, a, err)
			} else if err != nil || a == nil {
				t.Fatal("unchanged clock refused")
			}
		})
	}
}

func TestHostPolicySingleLeafV2Namespace(t *testing.T) {
	f := makeFixture(t)
	before := tree(t, f.root)
	authorization := f.resolve(t)
	path := authorization.KeyNamespace()
	leaf := filepath.Base(path)
	if filepath.Dir(path) != f.state || !strings.HasPrefix(leaf, "chat-archive-host-policy-v2-") || len(leaf) != len("chat-archive-host-policy-v2-")+64 {
		t.Fatal("namespace is not exact v2 single leaf")
	}
	suffix := strings.TrimPrefix(leaf, "chat-archive-host-policy-v2-")
	if decoded, err := hex.DecodeString(suffix); err != nil || len(decoded) != 32 || suffix != strings.ToLower(suffix) {
		t.Fatal("invalid namespace digest")
	}
	if !reflect.DeepEqual(before, tree(t, f.root)) {
		t.Fatal("resolution created namespace")
	}
	if path == filepath.Join(f.state, "chat-archive-host-policy-v1", suffix) {
		t.Fatal("old v1 namespace reused")
	}
}
