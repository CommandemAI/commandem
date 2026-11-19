package credentialroute

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const fixtureValue = "fixture-value-not-for-output"

type harness struct {
	t         *testing.T
	s         Store
	work      string
	calls     int
	presCalls int
	now       time.Time
}

func newHarness(t *testing.T, ref, presence string) *harness {
	h := &harness{t: t, work: t.TempDir(), now: time.Date(2026, 11, 19, 12, 0, 0, 0, time.UTC)}
	h.s = Store{
		Root:       filepath.Join(t.TempDir(), "state"),
		Read:       func(context.Context, string) (string, error) { h.calls++; return fixtureValue, nil },
		Now:        func() time.Time { return h.now },
		Unattended: func() bool { return false },
		ReadPresence: func(context.Context, string) (string, error) {
			h.presCalls++
			return fixtureValue, nil
		},
	}
	if err := h.s.AddRoute("fixture", ref, presence); err != nil {
		t.Fatal(err)
	}
	return h
}
func (h *harness) read(agent, run string) (Access, error) {
	return h.s.WithCredentialFor(context.Background(), Request{Name: "fixture", Project: "P", Root: h.work, Agent: agent, RunID: run}, nil)
}
func (h *harness) grant(spec GrantSpec) {
	spec.Project, spec.Root = "P", h.work
	if err := h.s.GrantWith("fixture", spec, true); err != nil {
		h.t.Fatal(err)
	}
}

func TestAgentGrantRefusesOtherAgentsBeforeAnyRead(t *testing.T) {
	h := newHarness(t, "keychain:item", "")
	h.grant(GrantSpec{Agents: []string{"codex", "claude", "claude"}})
	if a, err := h.read("gemini", ""); err == nil || a.Reason != "agent_not_granted" || a.Status != "denied" || h.calls != 0 {
		t.Fatalf("other agent not refused: %+v %v calls=%d", a, err, h.calls)
	}
	if a, err := h.read("", ""); err == nil || a.Reason != "agent_not_granted" || h.calls != 0 {
		t.Fatal("agentless read passed an agent-restricted grant")
	}
	if a, err := h.read("claude", ""); err != nil || a.Status != "resolved" || a.Agent != "claude" || h.calls != 1 {
		t.Fatalf("granted agent refused: %+v %v", a, err)
	}
	routes, _ := h.s.List()
	if got := routes[0].Grants[0].Agents; len(got) != 2 || got[0] != "claude" || got[1] != "codex" {
		t.Fatalf("agents not normalized: %v", got)
	}
}

func TestGrantWithoutAgentsStillMeansAnyAgent(t *testing.T) {
	h := newHarness(t, "keychain:item", "")
	h.grant(GrantSpec{})
	for _, agent := range []string{"", "claude", "acp:fixture"} {
		if a, err := h.read(agent, ""); err != nil || a.Status != "resolved" {
			t.Fatalf("legacy grant refused agent %q: %v", agent, err)
		}
	}
	if err := h.s.GrantWith("fixture", GrantSpec{Project: "P", Root: h.work, Agents: []string{"cursor"}}, true); err == nil {
		t.Fatal("unknown agent accepted in a grant")
	}
	if err := h.s.GrantWith("fixture", GrantSpec{Project: "P", Root: h.work, Agents: []string{"acp:fix-1"}}, true); err != nil {
		t.Fatal(err)
	}
}

func TestGrantExpiryUsesInjectedClockAndRunBinding(t *testing.T) {
	h := newHarness(t, "keychain:item", "")
	if err := h.s.GrantWith("fixture", GrantSpec{Project: "P", Root: h.work, ExpiresAt: h.now.Add(-time.Minute)}, true); err == nil {
		t.Fatal("already-expired grant accepted")
	}
	h.grant(GrantSpec{ExpiresAt: h.now.Add(time.Hour)})
	if _, err := h.read("claude", ""); err != nil || h.calls != 1 {
		t.Fatal("unexpired grant refused")
	}
	h.now = h.now.Add(time.Hour)
	if a, err := h.read("claude", ""); err == nil || a.Reason != "grant_expired" || h.calls != 1 {
		t.Fatalf("expired grant read: %+v %v calls=%d", a, err, h.calls)
	}
	h.grant(GrantSpec{RunID: "run-1"})
	if a, err := h.read("claude", "run-2"); err == nil || a.Reason != "grant_expired" || h.calls != 1 {
		t.Fatal("run-bound grant honored by another run")
	}
	if a, err := h.read("claude", ""); err == nil || a.Reason != "grant_expired" {
		t.Fatal("run-bound grant honored with no run")
	}
	if a, err := h.read("claude", "run-1"); err != nil || a.RunID != "run-1" || h.calls != 2 {
		t.Fatal("run-bound grant refused its own run")
	}
}

func TestExpiryDuringSlowReadBlocksTheValue(t *testing.T) {
	h := newHarness(t, "keychain:item", "")
	h.grant(GrantSpec{ExpiresAt: h.now.Add(time.Minute)})
	h.s.Read = func(context.Context, string) (string, error) { h.now = h.now.Add(time.Hour); return fixtureValue, nil }
	used := false
	a, err := h.s.WithCredentialFor(context.Background(), Request{Name: "fixture", Project: "P", Root: h.work}, func(string) error { used = true; return nil })
	if err == nil || used || a.Reason != "grant_changed" {
		t.Fatalf("value released after expiry: %+v", a)
	}
}

func TestPresenceRequiredNeverFallsBackAndFailsUnattended(t *testing.T) {
	h := newHarness(t, "keychain:item", PresenceNeeded)
	h.grant(GrantSpec{})
	h.s.Unattended = func() bool { return true }
	a, err := h.read("claude", "")
	if err == nil || a.Reason != "presence_required_unattended" || h.calls != 0 || h.presCalls != 0 {
		t.Fatalf("unattended presence read ran: %+v calls=%d/%d", a, h.calls, h.presCalls)
	}
	h.s.Unattended = func() bool { return false }
	a, err = h.read("claude", "")
	if err != nil || a.Status != "resolved" || h.presCalls != 1 || h.calls != 0 {
		t.Fatalf("attended read did not use only the presence reader: %+v calls=%d/%d", a, h.calls, h.presCalls)
	}
	h.s.ReadPresence = func(context.Context, string) (string, error) { return "", &ReaderError{Code: "presence_denied"} }
	if a, err = h.read("claude", ""); err == nil || a.Reason != "presence_denied" || h.calls != 0 {
		t.Fatalf("declined prompt fell back: %+v", a)
	}
}

func TestPresenceUnattendedFromEnvironmentAndKeychainOnly(t *testing.T) {
	for _, env := range []string{"COMMANDEM_AGENT_RUN", "COMMANDEM_PLUGIN"} {
		t.Setenv("COMMANDEM_AGENT_RUN", "")
		t.Setenv("COMMANDEM_PLUGIN", "")
		t.Setenv(env, "1")
		h := newHarness(t, "keychain:item", PresenceNeeded)
		h.s.Unattended = nil
		h.grant(GrantSpec{})
		if a, err := h.read("claude", ""); err == nil || a.Reason != "presence_required_unattended" || h.presCalls != 0 {
			t.Fatalf("%s did not block a presence read", env)
		}
	}
	s := Store{Root: filepath.Join(t.TempDir(), "state")}
	if err := s.AddRoute("fixture", "op://vault/item/field", PresenceNeeded); err == nil {
		t.Fatal("presence accepted for a non-keychain reference")
	}
}

func TestNewerSchemaIsNeverRewrittenAndLegacyStaysReadable(t *testing.T) {
	h := newHarness(t, "keychain:item", "")
	path := filepath.Join(h.s.Root, "routes.json")
	h.grant(GrantSpec{})
	b, _ := os.ReadFile(path)
	if !strings.Contains(string(b), `"schema_version": 1`) {
		t.Fatalf("plain grant should stay schema 1: %s", b)
	}
	h.grant(GrantSpec{Agents: []string{"claude"}})
	b, _ = os.ReadFile(path)
	if !strings.Contains(string(b), `"schema_version": 2`) || !strings.Contains(string(b), `"agents"`) {
		t.Fatalf("agent grant should stamp schema 2: %s", b)
	}
	newer := strings.Replace(string(b), `"schema_version": 2`, `"schema_version": 3`, 1)
	if err := os.WriteFile(path, []byte(newer), 0600); err != nil {
		t.Fatal(err)
	}
	err := h.s.GrantWith("fixture", GrantSpec{Project: "P", Root: h.work}, false)
	after, _ := os.ReadFile(path)
	if err == nil || !strings.Contains(err.Error(), "newer") || string(after) != newer {
		t.Fatalf("newer schema rewritten or not named: %v", err)
	}
	if err := h.s.AddRoute("other", "keychain:x", ""); err == nil {
		t.Fatal("add succeeded on a newer file")
	}
}

func TestResolveForChildIsAllOrNothingAndLeavesNoValueBehind(t *testing.T) {
	h := newHarness(t, "keychain:item", "")
	if err := h.s.AddRoute("second.key", "keychain:two", ""); err != nil {
		t.Fatal(err)
	}
	h.grant(GrantSpec{Agents: []string{"claude"}})
	req := ChildRequest{Project: "P", Root: h.work, Agent: "claude", Specs: []ChildEnvSpec{{Name: "fixture", Env: "FIXTURE_TOKEN"}, {Name: "second.key"}}}
	// second.key is not granted: nothing may be injected, not even the first.
	env, receipts, err := h.s.ResolveForChild(context.Background(), req)
	if err == nil || env != nil || len(receipts) != 2 || receipts[1].Reason != "project_not_granted" {
		t.Fatalf("partial injection: %v %v", env, err)
	}
	if err := h.s.GrantWith("second.key", GrantSpec{Project: "P", Root: h.work, Agents: []string{"claude"}}, true); err != nil {
		t.Fatal(err)
	}
	env, receipts, err = h.s.ResolveForChild(context.Background(), req)
	if err != nil || len(env) != 2 || env[0] != "FIXTURE_TOKEN="+fixtureValue || env[1] != "SECOND_KEY="+fixtureValue || len(receipts) != 2 {
		t.Fatalf("resolve: %v %v", env, err)
	}
	req.Agent = "codex"
	if env, _, err = h.s.ResolveForChild(context.Background(), req); err == nil || env != nil {
		t.Fatal("wrong agent received an environment")
	}
	for _, bad := range []string{"PATH", "DYLD_INSERT_LIBRARIES", "COMMANDEM_HOME", "lower"} {
		r := ChildRequest{Project: "P", Root: h.work, Agent: "claude", Specs: []ChildEnvSpec{{Name: "fixture", Env: bad}}}
		if _, rc, err := h.s.ResolveForChild(context.Background(), r); err == nil || len(rc) != 0 {
			t.Fatalf("reserved env %q accepted", bad)
		}
	}
	files, _ := os.ReadDir(filepath.Join(h.s.Root, "access"))
	for _, f := range files {
		b, _ := os.ReadFile(filepath.Join(h.s.Root, "access", f.Name()))
		if strings.Contains(string(b), fixtureValue) {
			t.Fatal("value in a receipt")
		}
	}
}

func TestResolveForChildHonorsUnattendedForPresence(t *testing.T) {
	h := newHarness(t, "keychain:item", PresenceNeeded)
	h.grant(GrantSpec{})
	env, _, err := h.s.ResolveForChild(context.Background(), ChildRequest{Project: "P", Root: h.work, Agent: "claude", Unattended: true, Specs: []ChildEnvSpec{{Name: "fixture"}}})
	if err == nil || env != nil || h.presCalls != 0 || !strings.Contains(err.Error(), "presence_required_unattended") {
		t.Fatalf("unattended child resolve prompted: %v", err)
	}
}

func TestAuditListsReadsWithoutValuesAndFiltersBySince(t *testing.T) {
	h := newHarness(t, "keychain:item", "")
	h.grant(GrantSpec{Agents: []string{"claude"}})
	h.read("claude", "")
	h.now = h.now.Add(48 * time.Hour)
	h.read("codex", "")
	all, err := h.s.Audit(time.Time{})
	if err != nil || len(all) != 2 || all[0].Outcome != "resolved" || all[1].Reason != "agent_not_granted" || all[1].Agent != "codex" {
		t.Fatalf("audit: %+v %v", all, err)
	}
	recent, _ := h.s.Audit(h.now.Add(-time.Hour))
	if len(recent) != 1 || recent[0].Agent != "codex" {
		t.Fatalf("since filter: %+v", recent)
	}
	b, _ := json.Marshal(all)
	if strings.Contains(string(b), fixtureValue) || strings.Contains(string(b), "keychain:item") {
		t.Fatal("audit carries a value or reference")
	}
}

func TestReadPresenceUsesHelperPipeOnly(t *testing.T) {
	dir := t.TempDir()
	argvLog := filepath.Join(dir, "argv")
	helper := filepath.Join(dir, "helper")
	script := "#!/bin/sh\nprintf '%s ' \"$@\" > '" + argvLog + "'\ncase \"$HELPER_MODE\" in denied) exit 3;; esac\nprintf 'pipe-value\\n'\n"
	if err := os.WriteFile(helper, []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("COMMANDEM_KEYCHAIN_HELPER", helper)
	v, err := ReadPresence(context.Background(), "keychain:acct")
	argv, _ := os.ReadFile(argvLog)
	if err != nil || v != "pipe-value" || strings.TrimSpace(string(argv)) != "read --account acct" {
		t.Fatalf("helper read: %q %v argv=%q", v, err, argv)
	}
	t.Setenv("HELPER_MODE", "denied")
	if _, err = ReadPresence(context.Background(), "keychain:acct"); err == nil || !strings.Contains(err.Error(), "presence_denied") {
		t.Fatalf("declined prompt not classified: %v", err)
	}
	t.Setenv("COMMANDEM_KEYCHAIN_HELPER", filepath.Join(dir, "absent"))
	if _, err = ReadPresence(context.Background(), "keychain:acct"); err == nil || !strings.Contains(err.Error(), "presence_helper_missing") {
		t.Fatalf("missing helper not classified: %v", err)
	}
	if _, err = ReadPresence(context.Background(), "op://vault/item/field"); err == nil {
		t.Fatal("non-keychain reference sent to the helper")
	}
}

func TestParseEnvListValidatesManifestEntries(t *testing.T) {
	specs, err := ParseEnvList([]string{"ANTHROPIC_API_KEY=anthropic.key", "DEPLOY_TOKEN=deploy-1"})
	if err != nil || len(specs) != 2 || specs[0] != (ChildEnvSpec{Name: "anthropic.key", Env: "ANTHROPIC_API_KEY"}) {
		t.Fatalf("valid list: %v %v", specs, err)
	}
	if specs, err = ParseEnvList(nil); err != nil || len(specs) != 0 {
		t.Fatal("empty list must be valid")
	}
	for _, bad := range []string{"NOEQUALS", "lower=route", "PATH=route", "DYLD_X=route", "COMMANDEM_HOME=route", "A B=route", "KEY=", "KEY=bad route", "KEY=sk-live-value/with/slash"} {
		if _, err := ParseEnvList([]string{bad}); err == nil {
			t.Fatalf("accepted %q", bad)
		}
	}
	if _, err := ParseEnvList([]string{"A=one", "A=two"}); err == nil {
		t.Fatal("duplicate variable accepted")
	}
	if _, err := ParseEnvList(make([]string, 33)); err == nil {
		t.Fatal("unbounded list accepted")
	}
}

func TestPresenceAvailableRunsTheSelfCheckAndFailsClosed(t *testing.T) {
	dir := t.TempDir()
	helper := filepath.Join(dir, "helper")
	script := "#!/bin/sh\n[ \"$1\" = selfcheck ] || exit 9\n[ -z \"$SELFCHECK_FAIL\" ] || exit 1\n"
	if err := os.WriteFile(helper, []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("COMMANDEM_KEYCHAIN_HELPER", helper)
	if err := PresenceAvailable(context.Background()); err != nil {
		t.Fatalf("healthy helper reported unavailable: %v", err)
	}
	t.Setenv("SELFCHECK_FAIL", "1")
	if err := PresenceAvailable(context.Background()); err == nil || !strings.Contains(err.Error(), "presence_helper_unavailable") {
		t.Fatalf("failing self-check not reported: %v", err)
	}
	t.Setenv("COMMANDEM_KEYCHAIN_HELPER", filepath.Join(dir, "absent"))
	if err := PresenceAvailable(context.Background()); err == nil || !strings.Contains(err.Error(), "presence_helper_unavailable") {
		t.Fatalf("missing helper not reported: %v", err)
	}
}
