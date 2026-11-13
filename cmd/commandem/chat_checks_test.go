package main

import (
	"context"
	"encoding/json"
	"github.com/CommandemAI/commandem/internal/chatchecks"
	"github.com/CommandemAI/commandem/internal/gatecontract"
	"os"
	"path/filepath"
	"sort"
	"testing"
)

func TestChatCheckCreatesOnlyAnIsolatedMissionScope(t *testing.T) {
	opGateFixtureEnv(t)
	root := opGateFixtureProject(t, "ChatFixture", "m-12345678", "Fixture goal", "")
	opGateFixtureContract(t, root, "ChatFixture", "m-12345678", "chat.json", "test -f outcome")
	before := opGateGit(t, root, "rev-parse", "HEAD")
	code, out := chatCheckVerb(t, "create", "ChatFixture", "m-12345678", "claude", "default")
	if code != 0 {
		t.Fatalf("create isolated chat scope: exit %d: %s", code, out)
	}
	var scope struct {
		ID        string `json:"id"`
		Workspace string `json:"workspace"`
		Base      string `json:"base"`
		Mission   string `json:"mission_ref"`
		Session   string `json:"session_id"`
	}
	if err := json.Unmarshal([]byte(out), &scope); err != nil {
		t.Fatal(err)
	}
	if scope.ID == "" || scope.Workspace == root || scope.Base != before || scope.Mission != "ChatFixture@m-12345678" || scope.Session != "" {
		t.Fatalf("scope %+v", scope)
	}
	if got := opGateGit(t, root, "rev-parse", "HEAD"); got != before {
		t.Fatal("shared root moved")
	}
	if err := os.WriteFile(filepath.Join(root, "unrelated"), []byte("owner"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(scope.Workspace, "unrelated")); !os.IsNotExist(err) {
		t.Fatal("shared edit entered isolated scope")
	}
	code, out = chatCheckVerb(t, "check", "ChatFixture", scope.ID, "", "")
	if code == 0 {
		t.Fatalf("unbound/unchanged chat certified: %s", out)
	}
}

func chatCheckFixture(t *testing.T, commands ...string) (string, chatchecks.Scope) {
	t.Helper()
	opGateFixtureEnv(t)
	acceptChatChecks(t)
	root := opGateFixtureProject(t, "CheckFixture", "m-12345678", "Checked deliverable", "")
	command := `test "$(cat outcome 2>/dev/null)" = good`
	if len(commands) > 0 {
		command = commands[0]
	}
	opGateFixtureContract(t, root, "CheckFixture", "m-12345678", "chat.json", command)
	code, out := chatCheckVerb(t, "create", "CheckFixture", "m-12345678", "claude", "default")
	if code != 0 {
		t.Fatalf("scope create %d: %s", code, out)
	}
	var scope chatchecks.Scope
	if err := json.Unmarshal([]byte(out), &scope); err != nil {
		t.Fatal(err)
	}
	return root, scope
}
func TestChatCheckRealGateDiscriminatesAndKeepsTheChatIndex(t *testing.T) {
	root, v := chatCheckFixture(t)
	history := chatchecks.Default()
	if err := history.BindTurn(v.ID, v.Project, v.Provider, v.Account, "session-fixture", true); err != nil {
		t.Fatal(err)
	}
	before := opGateGit(t, v.Workspace, "diff", "--cached", "--binary")
	// A changed candidate that does not satisfy the check. (An unchanged one is
	// not_discriminating, so "unverified", since the verifier: see
	// TestChatCheckUnchangedCandidateIsUnverified.)
	if err := os.WriteFile(filepath.Join(v.Workspace, "outcome"), []byte("bad"), 0600); err != nil {
		t.Fatal(err)
	}
	a, err := history.Check(context.Background(), v.ID, nil)
	if err != nil || a.Status != "failed" {
		t.Fatalf("bad candidate acquitted: %+v %v", a, err)
	}
	if err := os.WriteFile(filepath.Join(v.Workspace, "outcome"), []byte("good"), 0600); err != nil {
		t.Fatal(err)
	}
	a, err = history.Check(context.Background(), v.ID, nil)
	if err != nil || a.Status != "verified" || a.Result == nil || a.Result.Status != gatecontract.ResultPassed || a.SubjectKind != "chat" {
		t.Fatalf("actual changed candidate not verified: %+v %v", a, err)
	}
	if got := opGateGit(t, v.Workspace, "diff", "--cached", "--binary"); got != before {
		t.Fatal("checker staged the chat's index")
	}
	if _, err := os.Stat(filepath.Join(root, "outcome")); !os.IsNotExist(err) {
		t.Fatal("checker mutated owner checkout")
	}
	d, err := history.Debrief(context.Background(), v.ID)
	if err != nil || d.Status != "verified" || d.Checks != 2 || d.CostEvidence != "not_reported" {
		t.Fatalf("debrief %+v %v", d, err)
	}
	if err := os.WriteFile(filepath.Join(v.Workspace, "outcome"), []byte("later work"), 0600); err != nil {
		t.Fatal(err)
	}
	d, err = history.Debrief(context.Background(), v.ID)
	if err != nil || d.Status != "unverified" || d.Latest.Status != "verified" {
		t.Fatalf("new edits inherited old verification: %+v %v", d, err)
	}
}
func TestChatCheckMovingInputsAndEditedGateNeverCertify(t *testing.T) {
	_, v := chatCheckFixture(t)
	history := chatchecks.Default()
	if err := history.BindTurn(v.ID, v.Project, v.Provider, v.Account, "s", true); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(v.Workspace, "outcome"), []byte("good"), 0600); err != nil {
		t.Fatal(err)
	}
	runner := func(ctx context.Context, root string, c gatecontract.GateCheck, fixture, control string) gatecontract.CommandExecution {
		result := gatecontract.RunControl(ctx, root, c, fixture, control)
		if err := os.WriteFile(filepath.Join(v.Workspace, "concurrent"), []byte("new"), 0600); err != nil {
			t.Error(err)
		}
		return result
	}
	a, err := history.Check(context.Background(), v.ID, runner)
	if err == nil || a.Status == "verified" {
		t.Fatalf("moving candidate certified: %+v %v", a, err)
	}
	if err := os.WriteFile(filepath.Join(v.Workspace, v.GatePath), []byte("{}"), 0600); err != nil {
		t.Fatal(err)
	}
	a, err = history.Check(context.Background(), v.ID, nil)
	if err == nil || a.Status == "verified" {
		t.Fatalf("changed gate certified: %+v %v", a, err)
	}
}
func TestChatCheckBindingPrivacyAndOwnerOpposites(t *testing.T) {
	_, v := chatCheckFixture(t)
	history := chatchecks.Default()
	if err := history.BindTurn(v.ID, v.Project, v.Provider, v.Account, "failed-session", false); err != nil {
		t.Fatal(err)
	}
	current, err := history.Load(v.ID)
	if err != nil || current.SessionID != "" {
		t.Fatal("failed turn bound a chat")
	}
	if err := history.BindTurn(v.ID, v.Project, v.Provider, "other", "s", true); err == nil {
		t.Fatal("cross-account binding accepted")
	}
	if _, err := history.Route(context.Background(), v.ID, v.Project, v.Provider, v.Account, "foreign", false); err == nil {
		t.Fatal("foreign resume accepted")
	}
	if _, err := history.Route(context.Background(), v.ID, v.Project, v.Provider, v.Account, "", true); err == nil {
		t.Fatal("incognito scope accepted")
	}
	for _, marker := range []string{"COMMANDEM_AGENT_RUN", "COMMANDEM_PLUGIN"} {
		t.Setenv(marker, "1")
		for _, args := range [][]string{{"gate", "chat-create", "CheckFixture", "--id", "m-12345678", "--agent", "claude", "--account", "default"}, {"gate", "chat-check", "CheckFixture", "--id", v.ID}} {
			code, _ := execVerb(t, args...)
			if code == 0 {
				t.Fatalf("%s self-authorized %v", marker, args)
			}
		}
		t.Setenv(marker, "")
	}
	t.Setenv("COMMANDEM_PRIVACY_MODE", "incognito")
	if code, _ := chatCheckVerb(t, "debrief", "CheckFixture", v.ID, "", ""); code == 0 {
		t.Fatal("incognito read persisted scope")
	}
}

func chatCheckVerb(t *testing.T, action, project, id, provider, account string) (int, string) {
	t.Helper()
	args := []string{"gate", "chat-" + action, project, "--id", id, "--json"}
	if action == "create" {
		args = append(args, "--agent", provider, "--account", account)
	}
	return execVerb(t, args...)
}

func TestChatCheckChangedControlFixtureCannotInheritPreflight(t *testing.T) {
	_, v := chatCheckFixture(t)
	history := chatchecks.Default()
	if err := history.BindTurn(v.ID, v.Project, v.Provider, v.Account, "s", true); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(v.Workspace, "outcome"), []byte("good"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(v.Workspace, ".commandem/gates/fixtures/op-control.txt"), []byte("changed control"), 0600); err != nil {
		t.Fatal(err)
	}
	a, err := history.Check(context.Background(), v.ID, nil)
	if err == nil && a.Status == "verified" {
		t.Fatalf("changed preflight fixture certified: %+v", a)
	}
}
func TestChatCheckAlreadyGreenBaseStaysUnverified(t *testing.T) {
	_, v := chatCheckFixture(t, "true")
	history := chatchecks.Default()
	if err := history.BindTurn(v.ID, v.Project, v.Provider, v.Account, "s", true); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(v.Workspace, "outcome"), []byte("good"), 0600); err != nil {
		t.Fatal(err)
	}
	a, err := history.Check(context.Background(), v.ID, nil)
	if err != nil || a.Status != "unverified" {
		t.Fatalf("already GREEN baseline certified: %+v %v", a, err)
	}
	summary, err := history.Summary(v.Project)
	if err != nil || summary.Verified != 0 || summary.Unverified != 1 || summary.Linked != 1 {
		t.Fatalf("summary %+v %v", summary, err)
	}
}

func TestChatCheckLaterFailureAndMissingReceiptCannotRestoreOldPass(t *testing.T) {
	_, v := chatCheckFixture(t)
	history := chatchecks.Default()
	if err := history.BindTurn(v.ID, v.Project, v.Provider, v.Account, "s", true); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(v.Workspace, "outcome"), []byte("good"), 0600); err != nil {
		t.Fatal(err)
	}
	a, err := history.Check(context.Background(), v.ID, nil)
	if err != nil || a.Status != "verified" {
		t.Fatalf("healthy control: %+v %v", a, err)
	}
	forceFailure := func(ctx context.Context, root string, c gatecontract.GateCheck, fixture, control string) gatecontract.CommandExecution {
		result := gatecontract.RunControl(ctx, root, c, fixture, control)
		if control == "execution" {
			result.ExitCode = 1
		}
		return result
	}
	a, err = history.Check(context.Background(), v.ID, forceFailure)
	if err != nil || a.Status != "failed" {
		t.Fatalf("delivered failure: %+v %v", a, err)
	}
	files, err := filepath.Glob(filepath.Join(history.Root, v.ID, "checks", "*.json"))
	if err != nil || len(files) != 2 {
		t.Fatalf("records %v %v", files, err)
	}
	sort.Strings(files)
	earlier := filepath.Join(history.Root, v.ID, "checks", "0000-clock-went-back.json")
	if err := os.Rename(files[1], earlier); err != nil {
		t.Fatal(err)
	}
	d, err := history.Debrief(context.Background(), v.ID)
	if err == nil && d.Status != "failed" {
		t.Errorf("filename chronology hid a later failed gate behind old pass: %+v", d)
	}
	if err := os.Remove(earlier); err != nil {
		t.Fatal(err)
	}
	d, err = history.Debrief(context.Background(), v.ID)
	if err == nil && d.Status == "verified" {
		t.Error("missing latest receipt restored an old passing verdict")
	}
}

func TestChatCheckUnknownScopeFieldsSurviveBinding(t *testing.T) {
	_, v := chatCheckFixture(t)
	history := chatchecks.Default()
	path := filepath.Join(history.Root, v.ID, "scope.json")
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(b, &raw); err != nil {
		t.Fatal(err)
	}
	raw["future_evidence"] = json.RawMessage(`{"keep":[1,2,3]}`)
	b, err = json.Marshal(raw)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, b, 0600); err != nil {
		t.Fatal(err)
	}
	if err := history.BindTurn(v.ID, v.Project, v.Provider, v.Account, "s", true); err != nil {
		t.Fatal(err)
	}
	b, err = os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	raw = nil
	if err := json.Unmarshal(b, &raw); err != nil {
		t.Fatal(err)
	}
	if len(raw["future_evidence"]) == 0 {
		t.Fatal("session binding stripped additive future scope evidence")
	}
}

func TestChatCheckCannotCertifyAfterProjectRegistrationMoves(t *testing.T) {
	_, v := chatCheckFixture(t)
	history := chatchecks.Default()
	if err := history.BindTurn(v.ID, v.Project, v.Provider, v.Account, "s", true); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(v.Workspace, "outcome"), []byte("good"), 0600); err != nil {
		t.Fatal(err)
	}
	opGateFixtureProject(t, "CheckFixture", "m-12345678", "Different registered root", "")
	code, out := chatCheckVerb(t, "check", "CheckFixture", v.ID, "", "")
	if code == 0 {
		t.Fatalf("old workspace certified under a different registered project root: %s", out)
	}
}
