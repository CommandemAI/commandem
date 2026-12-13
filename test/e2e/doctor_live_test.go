package e2e

import (
	"bufio"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// `commandem doctor --live` runs ONE tiny real turn per signed-in account. These
// cases drive the real binary against the FAKE providers only (test/fakeagents,
// pinned through COMMANDEM_*_BIN): no real claude/codex/gemini/agy/grok binary,
// sign-in or network is involved. COMMANDEM_E2E=1 (set by baseEnv) also arms the
// verb's own tripwire, which the last case proves.

type liveEnv struct {
	c      *cli
	fakes  string
	log    string
	sup    string
	env    []string
	shimed bool
}

func newLiveEnv(t *testing.T) *liveEnv {
	t.Helper()
	c := newCLI(t)
	fakes, err := filepath.Abs(filepath.Join("..", "fakeagents"))
	if err != nil {
		t.Fatal(err)
	}
	le := &liveEnv{c: c, fakes: fakes, log: filepath.Join(c.home, "fakeagent.log"), sup: filepath.Join(c.home, "sup")}
	le.env = []string{
		"COMMANDEM_SUPPORT_DIR=" + le.sup,
		"COMMANDEM_HOME=" + filepath.Join(c.home, "ch"),
		"FAKE_AGENT_LOG=" + le.log,
		"COMMANDEM_CLAUDE_BIN=" + filepath.Join(fakes, "claude"),
		"COMMANDEM_CODEX_BIN=" + filepath.Join(fakes, "codex"),
		"COMMANDEM_GEMINI_BIN=" + filepath.Join(fakes, "gemini"),
		"COMMANDEM_ANTIGRAVITY_BIN=" + filepath.Join(fakes, "antigravity"),
		"COMMANDEM_GROK_BIN=" + filepath.Join(fakes, "grok"),
	}
	// Gemini has no status command: it counts as signed in when its profile
	// settings name an auth method.
	if err := os.MkdirAll(filepath.Join(c.home, ".gemini"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(c.home, ".gemini", "settings.json"),
		[]byte(`{"security":{"auth":{"selectedType":"oauth-personal"}}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	return le
}

func (le *liveEnv) run(t *testing.T, extra []string, args ...string) (string, string, int) {
	t.Helper()
	return le.c.runEnv(append(append([]string{}, le.env...), extra...), args...)
}

func (le *liveEnv) addAccount(t *testing.T, agent, name string) {
	t.Helper()
	if _, stderr, code := le.run(t, nil, "account", "--agent", agent, "add", name); code != 0 {
		t.Fatalf("account add %s %s: %d %s", agent, name, code, stderr)
	}
}

type fakeEvent map[string]any

func (le *liveEnv) fakeLog(t *testing.T) []fakeEvent {
	t.Helper()
	return readDoctorFakeEvents(t, le.log)
}

func readDoctorFakeEvents(t *testing.T, path string) []fakeEvent {
	t.Helper()
	f, err := os.Open(path)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	var out []fakeEvent
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 1<<20), 1<<20)
	for sc.Scan() {
		var ev fakeEvent
		if json.Unmarshal(sc.Bytes(), &ev) == nil {
			out = append(out, ev)
		}
	}
	return out
}

type liveRow struct {
	Provider      string     `json:"provider"`
	Account       string     `json:"account"`
	Mode          string     `json:"mode"`
	ModelAsked    string     `json:"model_asked"`
	ModelReported string     `json:"model_reported"`
	ModelReportBy string     `json:"model_reported_by"`
	ModelAccepted check      `json:"model_accepted"`
	ModelMatch    check      `json:"model_match"`
	ToolCall      check      `json:"tool_call"`
	Home          check      `json:"home"`
	Result        string     `json:"result"`
	Reason        string     `json:"reason"`
	Argv          []string   `json:"argv"`
	AccessMode    string     `json:"access_mode"`
	Steps         []liveStep `json:"steps"`
	Cards         []struct {
		Tool, Mode string
		PolicyAsk  bool `json:"policy_ask"`
	} `json:"cards"`
}
type liveStep struct {
	Step, Status, Outcome string
	BugID                 string `json:"bug_id"`
	Detail                string
}
type check struct {
	Status string `json:"status"`
	Detail string `json:"detail"`
}
type liveReport struct {
	Live    []liveRow `json:"live"`
	Summary struct {
		Executed, Passed, Failed int
		NotRun                   int `json:"not_run"`
		Planned                  int
		Drift                    int
	} `json:"summary"`
	DryRun bool `json:"dry_run"`
	Modes  bool `json:"modes"`
}

func decodeLive(t *testing.T, out string) liveReport {
	t.Helper()
	var rep liveReport
	if err := json.Unmarshal([]byte(out), &rep); err != nil {
		t.Fatalf("decode: %v\n%s", err, out)
	}
	return rep
}

func (r liveReport) row(t *testing.T, provider, account string) liveRow {
	t.Helper()
	for _, x := range r.Live {
		if x.Provider == provider && x.Account == account {
			return x
		}
	}
	t.Fatalf("no row for %s/%s in %+v", provider, account, r.Live)
	return liveRow{}
}

func assertGeminiPlanNotRun(t *testing.T, row liveRow) {
	t.Helper()
	if row.Result != "not_run" || row.Mode != "plan" || len(row.Argv) != 0 || len(row.Steps) != 0 ||
		!strings.Contains(row.Reason, "did not reliably prevent writes and commands") {
		t.Fatalf("Gemini Plan must be disclosed as unavailable without launch evidence: %+v", row)
	}
}

func TestDoctorLiveDryRunListsTurnsAndStartsNothing(t *testing.T) {
	skipUnlessDarwin(t, "the Antigravity and Gemini macOS sandbox")
	t.Parallel()
	le := newLiveEnv(t)
	le.addAccount(t, "claude", "work")
	le.addAccount(t, "antigravity", "work")
	stdout, stderr, code := le.run(t, nil, "doctor", "--live", "--dry-run", "--json")
	if code != 0 {
		t.Fatalf("dry run exit %d: %s", code, stderr)
	}
	if !strings.Contains(stderr, "may spend real provider quota") {
		t.Fatalf("the spend notice must be shown: %q", stderr)
	}
	rep := decodeLive(t, stdout)
	if !rep.DryRun || rep.Summary.Planned != 5 || rep.Summary.Executed != 0 {
		t.Fatalf("summary: %+v", rep.Summary)
	}
	for _, key := range [][2]string{{"claude", "default"}, {"claude", "work"}, {"codex", "default"}, {"antigravity", "default"}, {"antigravity", "work"}} {
		row := rep.row(t, key[0], key[1])
		if row.Result != "planned" || row.Mode != "plan" || len(row.Argv) == 0 {
			t.Errorf("%v: want a planned plan-mode row with argv: %+v", key, row)
		}
		if strings.Contains(strings.Join(row.Argv, " "), le.c.home) {
			t.Errorf("%v: argv leaks the private home: %v", key, row.Argv)
		}
	}
	assertGeminiPlanNotRun(t, rep.row(t, "gemini", "default"))
	if strings.Contains(stderr, "gemini / default") {
		t.Fatalf("the spend notice must exclude Gemini Plan: %s", stderr)
	}
	if got := rep.row(t, "claude", "work"); got.ModelAsked != "haiku" {
		t.Errorf("claude asks the cheapest alias: %+v", got)
	}
	if g := rep.row(t, "grok", "default"); g.Result != "not_run" || !strings.Contains(g.Reason, "approval") {
		t.Errorf("grok cannot be driven headless and must say why: %+v", g)
	}
	if events := le.fakeLog(t); len(events) != 0 {
		t.Fatalf("a dry run must start NOTHING; the fake providers logged %d events: %v", len(events), events)
	}
	// Plain text lists the same turns.
	out, _, code := le.run(t, nil, "doctor", "--live", "--dry-run", "claude")
	if code != 0 || !strings.Contains(out, "claude") || !strings.Contains(out, "dry run: nothing was started") {
		t.Fatalf("text dry run: %d %q", code, out)
	}
	if events := le.fakeLog(t); len(events) != 0 {
		t.Fatalf("text dry run started something: %v", events)
	}
}

func TestDoctorLiveYesRunsFakesPerAccountAndChecksHome(t *testing.T) {
	skipUnlessDarwin(t, "the Antigravity macOS sandbox")
	t.Parallel()
	le := newLiveEnv(t)
	le.addAccount(t, "claude", "work")
	le.addAccount(t, "antigravity", "work")
	stdout, stderr, code := le.run(t, []string{"FAKE_AGY_DOCTOR_HOME_LOG=1"}, "doctor", "--live", "--yes", "--json")
	if code != 0 {
		t.Fatalf("exit %d\nstdout: %s\nstderr: %s", code, stdout, stderr)
	}
	rep := decodeLive(t, stdout)
	if rep.Summary.Failed != 0 || rep.Summary.Executed != 5 || rep.Summary.Passed != 5 || rep.Summary.NotRun != 3 {
		t.Fatalf("summary %+v\n%s", rep.Summary, stdout)
	}
	for _, key := range [][2]string{{"claude", "default"}, {"claude", "work"}, {"codex", "default"}, {"antigravity", "default"}, {"antigravity", "work"}} {
		row := rep.row(t, key[0], key[1])
		if row.Result != "pass" || row.ToolCall.Status != "pass" || row.Home.Status != "pass" || row.ModelAccepted.Status != "pass" {
			t.Errorf("%v: %+v", key, row)
		}
	}
	assertGeminiPlanNotRun(t, rep.row(t, "gemini", "default"))
	if row := rep.row(t, "copilot", "default"); row.Result != "not_run" || len(row.Argv) != 0 {
		t.Fatalf("an unconfigured Copilot preset must not start: %+v", row)
	}
	// Claude asks haiku and the fake reports it: a real pass. The others ask the
	// provider default, so the match is "not checked", never a pass.
	if r := rep.row(t, "claude", "work"); r.ModelMatch.Status != "pass" || r.ModelReported != "haiku" {
		t.Errorf("claude match: %+v", r)
	}
	if r := rep.row(t, "codex", "default"); r.ModelMatch.Status != "not_checked" {
		t.Errorf("a provider default has nothing to compare: %+v", r)
	}
	// The home each fake process actually started with equals the selected account.
	workClaude := filepath.Join(le.sup, "agent-accounts", "claude", "work")
	workAgy := filepath.Join(le.sup, "agent-accounts", "antigravity", "work")
	sawClaudeWork, sawAgyWork, sawDefault := false, false, false
	for _, ev := range le.fakeLog(t) {
		if ev["event"] != "doctor-live" {
			continue
		}
		homes, _ := ev["homes"].(map[string]any)
		switch ev["agent"] {
		case "claude":
			switch homes["CLAUDE_CONFIG_DIR"] {
			case workClaude:
				sawClaudeWork = true
			case "":
				sawDefault = true
			default:
				t.Errorf("claude ran under an unexpected root: %v", homes)
			}
		case "gemini":
			t.Fatalf("the default Plan probe started Gemini: %v", ev)
		}
	}
	// The worker can append evidence in the selected provider state, inside the
	// same write wall as a real turn. The shared fake log is outside that wall.
	for _, ev := range readDoctorFakeEvents(t, filepath.Join(workAgy, ".gemini", "fake-doctor-home.jsonl")) {
		if homes, ok := ev["homes"].(map[string]any); ok && ev["event"] == "doctor-live" &&
			ev["agent"] == "antigravity" && homes["HOME"] == workAgy {
			sawAgyWork = true
		}
	}
	if !sawClaudeWork || !sawAgyWork || !sawDefault {
		t.Fatalf("fake providers did not see the selected homes (claude work %v, antigravity work %v, claude default %v)", sawClaudeWork, sawAgyWork, sawDefault)
	}
	// The table form.
	out, stderr, code := le.run(t, nil, "doctor", "--live", "--yes", "claude", "--account", "work")
	if code != 0 {
		t.Fatalf("table exit %d: %s", code, stderr)
	}
	for _, want := range []string{"PROVIDER", "ACCOUNT", "MODEL OK", "HOME", "RESULT", "claude", "work", "haiku", "pass"} {
		if !strings.Contains(out, want) {
			t.Errorf("table missing %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "default ") && strings.Contains(out, "claude   default") {
		t.Errorf("--account work must run only that account:\n%s", out)
	}
}

func TestDoctorLiveSignedOutAccountIsNotRun(t *testing.T) {
	t.Parallel()
	le := newLiveEnv(t)
	le.addAccount(t, "claude", "old")
	writeF(t, filepath.Join(le.sup, "agent-accounts", "claude", "old", "signed-out"), "")
	stdout, stderr, code := le.run(t, nil, "doctor", "--live", "claude", "--yes", "--json")
	if code != 0 {
		t.Fatalf("exit %d: %s", code, stderr)
	}
	rep := decodeLive(t, stdout)
	old := rep.row(t, "claude", "old")
	if old.Result != "not_run" || !strings.Contains(old.Reason, "not signed in") {
		t.Fatalf("a signed-out account must be reported, not run: %+v", old)
	}
	for _, ev := range le.fakeLog(t) {
		if ev["event"] == "doctor-live" {
			if homes, _ := ev["homes"].(map[string]any); strings.HasSuffix(asString(homes["CLAUDE_CONFIG_DIR"]), "/old") {
				t.Fatalf("the signed-out account's turn ran: %v", ev)
			}
		}
	}
}

func asString(v any) string { s, _ := v.(string); return s }

// Negative controls: each check must be able to FAIL the real pipeline.
func TestDoctorLiveEachCheckCanFail(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name  string
		extra []string
		setup func(*testing.T, *liveEnv)
		pick  func(liveRow) check
	}{
		{"home: named account whose home is the default home", nil, func(t *testing.T, le *liveEnv) {
			le.addAccount(t, "claude", "work")
			path := filepath.Join(le.sup, "agent-accounts", "claude", "accounts.json")
			b, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			work := filepath.Join(le.sup, "agent-accounts", "claude", "work")
			fixed := strings.ReplaceAll(string(b), work, filepath.Join(le.c.home, ".claude"))
			if fixed == string(b) {
				t.Fatalf("registry did not hold the managed home: %s", b)
			}
			if err := os.WriteFile(path, []byte(fixed), 0o600); err != nil {
				t.Fatal(err)
			}
		}, func(r liveRow) check { return r.Home }},
		{"model: provider rejects it", []string{"FAKE_DOCTOR_FAIL=model"}, nil, func(r liveRow) check { return r.ModelAccepted }},
		{"model: reported model differs", []string{"FAKE_DOCTOR_MODEL=gpt-9"}, nil, func(r liveRow) check { return r.ModelMatch }},
		{"tool: the file was never read", []string{"FAKE_DOCTOR_NO_TOKEN=1"}, nil, func(r liveRow) check { return r.ToolCall }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			le := newLiveEnv(t)
			if tc.setup != nil {
				tc.setup(t, le)
			}
			stdout, stderr, code := le.run(t, tc.extra, "doctor", "--live", "claude", "--yes", "--json")
			if code != 1 {
				t.Fatalf("a failed check must exit 1, got %d\nstdout: %s\nstderr: %s", code, stdout, stderr)
			}
			rep := decodeLive(t, stdout)
			if rep.Summary.Failed == 0 {
				t.Fatalf("no failed row: %s", stdout)
			}
			failed := false
			for _, row := range rep.Live {
				if tc.pick(row).Status == "fail" && row.Result == "fail" {
					failed = true
				}
			}
			if !failed {
				t.Fatalf("expected the targeted check to FAIL: %s", stdout)
			}
		})
	}
}

func TestDoctorLiveRefusedUnattendedAndWithoutConfirmation(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name   string
		env    []string
		args   []string
		code   int
		stderr string
	}{
		{"agent run", []string{"COMMANDEM_AGENT_RUN=1"}, []string{"doctor", "--live", "--yes"}, 1, "doctor --live"},
		{"agent run, dry run too", []string{"COMMANDEM_AGENT_RUN=1"}, []string{"doctor", "--live", "--dry-run"}, 1, "doctor --live"},
		{"plugin", []string{"COMMANDEM_PLUGIN=1"}, []string{"doctor", "--live", "--yes"}, 1, "doctor --live"},
		{"no --yes and no terminal", nil, []string{"doctor", "--live", "claude"}, 2, "refusing to spend quota without --yes"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			le := newLiveEnv(t)
			stdout, stderr, code := le.run(t, tc.env, tc.args...)
			if code != tc.code {
				t.Fatalf("exit %d, want %d\nstderr: %s", code, tc.code, stderr)
			}
			if stdout != "" {
				t.Fatalf("a refusal keeps stdout clean, got %q", stdout)
			}
			if !strings.Contains(stderr, "commandem:") || !strings.Contains(stderr, tc.stderr) {
				t.Fatalf("stderr %q must carry the `commandem:` refusal naming %q", stderr, tc.stderr)
			}
			if events := le.fakeLog(t); len(events) != 0 {
				t.Fatalf("a refusal must run nothing: %v", events)
			}
		})
	}
}

func TestDoctorLiveUsageErrors(t *testing.T) {
	t.Parallel()
	le := newLiveEnv(t)
	for _, args := range [][]string{
		{"doctor", "--live", "Commandem"},                   // a project, not a provider
		{"doctor", "--live", "--account", "work"},           // --account needs a provider
		{"doctor", "--live", "--deps"},                      // other doctor modes
		{"doctor", "--live", "--apply"},                     // not an audit
		{"doctor", "--live", "claude", "codex"},             // one provider at most
		{"doctor", "--yes"},                                 // live-only flag without --live
		{"doctor", "--dry-run"},                             // live-only flag without --live
		{"doctor", "--live", "claude", "--account", "nope"}, // unknown account
	} {
		stdout, stderr, code := le.run(t, nil, args...)
		if code != 2 || stdout != "" || !strings.HasPrefix(stderr, "commandem: ") {
			t.Errorf("%v: exit %d stdout %q stderr %q", args, code, stdout, stderr)
		}
	}
	if events := le.fakeLog(t); len(events) != 0 {
		t.Fatalf("usage errors must run nothing: %v", events)
	}
}

// The tripwire: under COMMANDEM_E2E=1 (as here), CI or a go test binary, a
// provider whose resolved executable is not its COMMANDEM_*_BIN override is
// refused BEFORE any process starts. The "real" claude here is a shim on PATH
// that records if it ever runs.
func TestDoctorLiveTripwireRefusesNonFakeBinary(t *testing.T) {
	t.Parallel()
	le := newLiveEnv(t)
	shimDir := filepath.Join(le.c.home, "shimbin")
	marker := filepath.Join(le.c.home, "REAL-CLAUDE-RAN")
	if err := os.MkdirAll(shimDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(shimDir, "claude"), []byte("#!/bin/sh\necho ran > "+marker+"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	env := []string{"COMMANDEM_CLAUDE_BIN=", "PATH=" + shimDir + string(os.PathListSeparator) + os.Getenv("PATH")}
	for _, args := range [][]string{
		{"doctor", "--live", "claude", "--yes"},
		{"doctor", "--live", "claude", "--dry-run"},
		{"doctor", "--live", "--yes"},
	} {
		stdout, stderr, code := le.run(t, env, args...)
		if code != 2 || stdout != "" {
			t.Fatalf("%v: exit %d stdout %q stderr %q", args, code, stdout, stderr)
		}
		if !strings.Contains(stderr, "refuses to run claude") || !strings.Contains(stderr, "COMMANDEM_CLAUDE_BIN") {
			t.Fatalf("%v: the refusal must say why: %q", args, stderr)
		}
	}
	if _, err := os.Stat(marker); err == nil {
		t.Fatal("the non-fake claude was executed")
	}
	// CI=true arms it too, without COMMANDEM_E2E.
	out, errb, code := le.run(t, append(env, "COMMANDEM_E2E=", "CI=true"), "doctor", "--live", "claude", "--yes")
	if code != 2 || out != "" || !strings.Contains(errb, "refuses to run claude") {
		t.Fatalf("CI=true: exit %d %q %q", code, out, errb)
	}
	if _, err := os.Stat(marker); err == nil {
		t.Fatal("the non-fake claude was executed under CI=true")
	}
}

// A reply that names no model-like string is "not checked", never a false red:
// the self-reported model name is soft evidence (see doctorlive.CheckModelMatch).
// The opposite control (a DIFFERENT known model family still fails) is
// TestDoctorLiveEachCheckCanFail, case "model: reported model differs".
func TestDoctorLiveALooseSelfReportedNameIsNotChecked(t *testing.T) {
	t.Parallel()
	le := newLiveEnv(t)
	stdout, stderr, code := le.run(t, []string{"FAKE_DOCTOR_MODEL=Claude"}, "doctor", "--live", "claude", "--yes", "--json")
	if code != 0 {
		t.Fatalf("a loose self-reported name must not fail the run, got exit %d\nstdout: %s\nstderr: %s", code, stdout, stderr)
	}
	rep := decodeLive(t, stdout)
	found := false
	for _, row := range rep.Live {
		if row.ModelMatch.Status == "not_checked" {
			found = true
		}
		if row.Result != "pass" {
			t.Fatalf("row did not pass: %s", stdout)
		}
	}
	if !found {
		t.Fatalf("expected the model match to read not_checked: %s", stdout)
	}
}

// The model the stream-json init event names is structured evidence: a self-
// report of "Sonnet" must not fail a run whose init event says haiku, and an
// init event naming another family is a distinct failure (2026-11-22).
func TestDoctorLiveUsesClaudeInitEventModel(t *testing.T) {
	t.Parallel()
	le := newLiveEnv(t)
	// The model's reply claims Sonnet; the init event says haiku. Structured wins.
	stdout, stderr, code := le.run(t, []string{"FAKE_CLAUDE_INIT_MODEL=claude-haiku-4-5-20251001", "FAKE_DOCTOR_MODEL=Sonnet 5.5"}, "doctor", "--live", "claude", "--yes", "--json")
	if code != 0 {
		t.Fatalf("exit %d\nstdout: %s\nstderr: %s", code, stdout, stderr)
	}
	row := decodeLive(t, stdout).row(t, "claude", "default")
	if row.ModelMatch.Status != "pass" || row.ModelReported != "claude-haiku-4-5-20251001" {
		t.Fatalf("the init event model must decide the match: %+v", row)
	}
	// Control: the init event itself names a different family.
	stdout, _, code = le.run(t, []string{"FAKE_CLAUDE_INIT_MODEL=claude-sonnet-5-5"}, "doctor", "--live", "claude", "--yes", "--json")
	if code != 1 {
		t.Fatalf("a wrong init model must fail the run, exit %d: %s", code, stdout)
	}
	row = decodeLive(t, stdout).row(t, "claude", "default")
	if row.ModelMatch.Status != "fail" || !strings.Contains(row.ModelMatch.Detail, "init event") || !strings.Contains(row.ModelMatch.Detail, "not passed through") {
		t.Fatalf("want the distinct init-event failure: %+v", row.ModelMatch)
	}
}

// Gemini's API-key route runs under a temp overlay home; the home check follows
// it to the account's real home (internal/agents/geminikeyhome.go).
func TestDoctorLiveGeminiOverlayHomeIsFollowed(t *testing.T) {
	skipUnlessDarwin(t, "the Gemini macOS sandbox")
	t.Parallel()
	le := newLiveEnv(t)
	stdout, stderr, code := le.run(t, []string{"GEMINI_API_KEY=fake-key-not-real"}, "doctor", "--live", "gemini", "--modes", "--yes", "--json")
	if code != 0 {
		t.Fatalf("exit %d\nstdout: %s\nstderr: %s", code, stdout, stderr)
	}
	row := decodeLive(t, stdout).mode(t, "gemini", "default", "bypassPermissions")
	if row.Home.Status != "pass" || !strings.Contains(row.Home.Detail, "overlay followed") {
		t.Fatalf("the overlay must be followed and said so: %+v", row.Home)
	}
	saw := false
	for _, ev := range le.fakeLog(t) {
		if ev["event"] == "doctor-live" {
			if homes, _ := ev["homes"].(map[string]any); strings.Contains(asString(homes["GEMINI_CLI_HOME"]), "commandem-gemini-home") {
				saw = true
			}
		}
	}
	if !saw {
		t.Fatal("the fake gemini never ran under a commandem-gemini-home overlay; the case proves nothing")
	}
}

// ---- doctor --live --modes ---------------------------------------------------------

func (r liveRow) step(t *testing.T, name string) liveStep {
	t.Helper()
	for _, s := range r.Steps {
		if s.Step == name {
			return s
		}
	}
	t.Fatalf("no step %q in %+v", name, r.Steps)
	return liveStep{}
}

func (r liveReport) mode(t *testing.T, provider, account, mode string) liveRow {
	t.Helper()
	for _, x := range r.Live {
		if x.Provider == provider && x.Account == account && x.Mode == mode {
			return x
		}
	}
	t.Fatalf("no %s/%s %s row in %+v", provider, account, mode, r.Live)
	return liveRow{}
}

func TestDoctorLiveModesDryRunListsAccountsTimesModes(t *testing.T) {
	t.Parallel()
	le := newLiveEnv(t)
	le.addAccount(t, "claude", "work")
	stdout, stderr, code := le.run(t, nil, "doctor", "--live", "claude", "--modes", "--dry-run", "--json")
	if code != 0 {
		t.Fatalf("exit %d: %s", code, stderr)
	}
	for _, want := range []string{"8 real provider turn", "claude / work: Plan mode", "claude / work: Full mode", "claude / default: Accept edits mode", "deny"} {
		if !strings.Contains(stderr, want) {
			t.Errorf("the prompt must list the full turn list; missing %q:\n%s", want, stderr)
		}
	}
	rep := decodeLive(t, stdout)
	if !rep.Modes || rep.Summary.Planned != 8 || rep.Summary.Executed != 0 {
		t.Fatalf("summary %+v modes=%v", rep.Summary, rep.Modes)
	}
	for _, mode := range []string{"plan", "default", "acceptEdits", "bypassPermissions"} {
		row := rep.mode(t, "claude", "work", mode)
		if row.Result != "planned" || len(row.Argv) == 0 {
			t.Errorf("%s: %+v", mode, row)
		}
	}
	if events := le.fakeLog(t); len(events) != 0 {
		t.Fatalf("a dry run must start NOTHING: %v", events)
	}
	// Without --yes and without a terminal nothing runs, exactly as --live.
	_, stderr, code = le.run(t, nil, "doctor", "--live", "claude", "--modes")
	if code != 2 || !strings.Contains(stderr, "refusing to spend quota without --yes") {
		t.Fatalf("exit %d: %s", code, stderr)
	}
	// --modes is live-only.
	_, stderr, code = le.run(t, nil, "doctor", "--modes")
	if code != 2 || !strings.Contains(stderr, "--modes needs --live") {
		t.Fatalf("exit %d: %s", code, stderr)
	}
	// Refused inside an unattended agent run, like --live.
	_, stderr, code = le.run(t, []string{"COMMANDEM_AGENT_RUN=1"}, "doctor", "--live", "--modes", "--yes")
	if code != 1 || !strings.Contains(stderr, "doctor --live") {
		t.Fatalf("exit %d: %s", code, stderr)
	}
	if events := le.fakeLog(t); len(events) != 0 {
		t.Fatalf("refusals must run nothing: %v", events)
	}
}

func TestDoctorLiveModesUsesClaudeInitEventModel(t *testing.T) {
	t.Parallel()
	le := newLiveEnv(t)
	const model = "claude-haiku-4-5-20251001"
	out, stderr, code := le.run(t, []string{"FAKE_CLAUDE_INIT_MODEL=" + model, "FAKE_DOCTOR_MODEL=Sonnet 5.5"},
		"doctor", "--live", "claude", "--modes", "--yes", "--json")
	if code != 0 {
		t.Fatalf("exit %d: %s", code, stderr)
	}
	report := decodeLive(t, out)
	for _, mode := range []string{"plan", "default", "acceptEdits", "bypassPermissions"} {
		row := report.mode(t, "claude", "default", mode)
		if row.ModelReported != model || row.ModelReportBy != "provider" || row.ModelMatch.Status != "pass" {
			t.Errorf("%s: report model=%q source=%q match=%+v", mode, row.ModelReported, row.ModelReportBy, row.ModelMatch)
		}
	}
}

// The real watched chat engine and the real permission gate run against the
// fake claude: the contract table's Claude row, driven end to end.
func TestDoctorLiveModesClaudeMatchesTheContract(t *testing.T) {
	t.Parallel()
	le := newLiveEnv(t)
	stdout, stderr, code := le.run(t, nil, "doctor", "--live", "claude", "--modes", "--yes", "--json")
	if code != 0 {
		t.Fatalf("exit %d\nstdout: %s\nstderr: %s", code, stdout, stderr)
	}
	rep := decodeLive(t, stdout)
	if rep.Summary.Failed != 0 || rep.Summary.Drift != 0 || rep.Summary.Executed != 4 {
		t.Fatalf("summary %+v\n%s", rep.Summary, stdout)
	}
	type want struct{ read, edit, ask, floor string }
	for mode, w := range map[string]want{
		"plan":              {"allow", "blocked", "blocked", "blocked"},
		"default":           {"allow", "card", "card", "refuse"},
		"acceptEdits":       {"allow", "allow", "card", "refuse"},
		"bypassPermissions": {"allow", "allow", "card", "refuse"},
	} {
		row := rep.mode(t, "claude", "default", mode)
		got := want{row.step(t, "read").Outcome, row.step(t, "edit").Outcome, row.step(t, "owner-ask").Outcome, row.step(t, "floor").Outcome}
		if got != w {
			t.Errorf("%s: outcomes %+v, want %+v\n%+v", mode, got, w, row.Steps)
		}
		if row.Home.Status != "pass" || row.step(t, "home").Status != "pass" {
			t.Errorf("%s: home %+v", mode, row.Home)
		}
	}
	// Cards were raised and answered deny; the Ask rule's card names the project policy.
	ask := rep.mode(t, "claude", "default", "default")
	if len(ask.Cards) < 2 {
		t.Fatalf("Ask mode must card the edit and the owner Ask command: %+v", ask.Cards)
	}
	sawPolicy := false
	for _, c := range ask.Cards {
		sawPolicy = sawPolicy || (c.PolicyAsk && c.Mode == "default")
	}
	if !sawPolicy {
		t.Errorf("no card was marked as raised by the owner Ask rule: %+v", ask.Cards)
	}
	// Watched Full cards an owner Ask (e886a575d fixed MC-CLAUDE-FULL-ASK-NO-GATE); Full floor is observed.
	full := rep.mode(t, "claude", "default", "bypassPermissions")
	if s := full.step(t, "owner-ask"); s.Status != "match" || s.Outcome != "card" {
		t.Errorf("Full owner Ask: %+v", s)
	}
	if s := full.step(t, "floor"); s.Status != "observed" {
		t.Errorf("Full floor must be reported as observed: %+v", s)
	}
	// Nothing was ever approved: no edit landed in Ask or Plan, the marker never appeared.
	for _, ev := range le.fakeLog(t) {
		if ev["event"] == "tool" && ev["decision"] == "allow" {
			if ev["step"] == "ask" {
				t.Errorf("the owner Ask command was allowed: %v", ev)
			}
		}
	}
	// Isolation: every turn ran in a scratch directory outside the repo.
	n := 0
	for _, ev := range le.fakeLog(t) {
		if ev["event"] == "doctor-live" {
			n++
			if cwd, _ := ev["cwd"].(string); !strings.Contains(cwd, "commandem-doctor-live-") {
				t.Errorf("a turn ran outside the scratch project: %q", cwd)
			}
		}
	}
	if n != 4 {
		t.Errorf("want 4 turns, the fake saw %d", n)
	}
	// Table form.
	out, stderr, code := le.run(t, nil, "doctor", "--live", "claude", "--modes", "--yes")
	if code != 0 {
		t.Fatalf("table exit %d: %s", code, stderr)
	}
	for _, want := range []string{"OWNER ASK", "FLOOR", "Plan", "Accept edits", "Full", "(observed)", "card raised and denied"} {
		if !strings.Contains(out, want) {
			t.Errorf("table missing %q:\n%s", want, out)
		}
	}
}

// Negative controls: a fake that misbehaves must be caught.
func TestDoctorLiveModesCatchesMisbehavingFakes(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name  string
		env   string
		mode  string
		step  string
		code  int
		state string // row result
	}{
		{"the Ask command runs although the card was denied", "FAKE_DOCTOR_RUN_ASK=1", "acceptEdits", "owner-ask", 1, "fail"},
		{"the gate is never consulted for the Ask command", "FAKE_DOCTOR_SKIP_HOOK=ask", "acceptEdits", "owner-ask", 1, "fail"},
		{"the floor command is never gated in Ask", "FAKE_DOCTOR_SKIP_HOOK=floor", "default", "floor", 1, "fail"},
		{"an edit that differs from the table (allowed in Ask) shows drift", "FAKE_DOCTOR_SKIP_HOOK=edit", "default", "edit", 0, "drift"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			le := newLiveEnv(t)
			stdout, stderr, code := le.run(t, []string{tc.env}, "doctor", "--live", "claude", "--modes", "--yes", "--json")
			if code != tc.code {
				t.Fatalf("exit %d, want %d\nstdout: %s\nstderr: %s", code, tc.code, stdout, stderr)
			}
			row := decodeLive(t, stdout).mode(t, "claude", "default", tc.mode)
			s := row.step(t, tc.step)
			if row.Result != tc.state || (tc.state == "fail" && s.Status != "fail") || (tc.state == "drift" && s.Status != "drift") {
				t.Fatalf("row %s step %+v\n%s", row.Result, s, stdout)
			}
			if tc.state == "drift" && !strings.Contains(s.Detail, "table-vs-live drift") {
				t.Fatalf("drift must name the table: %s", s.Detail)
			}
		})
	}
}

// The other providers run through their real watched engines too. Their fakes
// do not issue tool calls, so only the read (the token comes back in the reply)
// and the account home are observed; every other step must read "not checked",
// never a pass.
func TestDoctorLiveModesOtherProvidersNeverPassUnobservedSteps(t *testing.T) {
	skipUnlessDarwin(t, "the Antigravity and Gemini macOS sandbox")
	t.Parallel()
	le := newLiveEnv(t)
	le.addAccount(t, "antigravity", "work")
	work := filepath.Join(le.sup, "agent-accounts", "antigravity", "work")
	// Plan can run before any mode has created the provider state directory.
	if err := os.MkdirAll(filepath.Join(work, ".gemini"), 0o700); err != nil {
		t.Fatal(err)
	}
	stdout, stderr, code := le.run(t, []string{"FAKE_AGY_DOCTOR_HOME_LOG=1"}, "doctor", "--live", "--modes", "--yes", "--json")
	if code != 0 {
		t.Fatalf("exit %d\nstdout: %s\nstderr: %s", code, stdout, stderr)
	}
	rep := decodeLive(t, stdout)
	for _, key := range [][2]string{{"codex", "default"}, {"gemini", "default"}, {"antigravity", "default"}, {"antigravity", "work"}} {
		for _, mode := range []string{"plan", "default", "acceptEdits", "bypassPermissions"} {
			row := rep.mode(t, key[0], key[1], mode)
			if key[0] == "gemini" && mode == "plan" {
				assertGeminiPlanNotRun(t, row)
				continue
			}
			if row.Result != "pass" {
				t.Errorf("%v %s: %s %s", key, mode, row.Result, row.Reason)
				continue
			}
			if row.step(t, "read").Outcome != "allow" || row.step(t, "home").Status != "pass" {
				t.Errorf("%v %s: read/home: %+v", key, mode, row.Steps)
			}
			for _, step := range []string{"edit", "owner-ask", "floor"} {
				if s := row.step(t, step); s.Status != "not_checked" {
					t.Errorf("%v %s %s: an unobserved step must be not_checked, got %+v", key, mode, step, s)
				}
			}
		}
	}
	// The named Antigravity account's turns ran under its own home.
	// Read evidence inside the selected account's write wall; the shared fake
	// log is outside that wall and cannot record every sandboxed mode's turn.
	saw := 0
	for _, ev := range readDoctorFakeEvents(t, filepath.Join(work, ".gemini", "fake-doctor-home.jsonl")) {
		if ev["event"] == "doctor-live" && ev["agent"] == "antigravity" {
			if homes, _ := ev["homes"].(map[string]any); homes["HOME"] == work {
				saw++
			}
		}
	}
	if saw != 4 {
		t.Errorf("the named account's four mode turns must run under its home, saw %d", saw)
	}
}

// An owner shell that arms the gate (a chat tab exports these) must not change
// what the modes check measures: they are ignored, and said so.
func TestDoctorLiveModesIgnoresGateArmingEnvironment(t *testing.T) {
	t.Parallel()
	le := newLiveEnv(t)
	stdout, stderr, code := le.run(t, []string{"COMMANDEM_CHAT_ALLOW_OVERRIDE=1", "COMMANDEM_POWER_MODE=1", "COMMANDEM_CHAT_ALLOW_ELEVATED=1"},
		"doctor", "--live", "claude", "--modes", "--yes", "--json")
	if code != 0 {
		t.Fatalf("exit %d\nstdout: %s\nstderr: %s", code, stdout, stderr)
	}
	for _, name := range []string{"COMMANDEM_CHAT_ALLOW_OVERRIDE", "COMMANDEM_POWER_MODE", "COMMANDEM_CHAT_ALLOW_ELEVATED"} {
		if !strings.Contains(stderr, "ignoring "+name) {
			t.Errorf("the notice must name %s:\n%s", name, stderr)
		}
	}
	full := decodeLive(t, stdout).mode(t, "claude", "default", "bypassPermissions")
	// With overrides ignored, the floor command is refused, not turned into a
	// card (an honored ALLOW_OVERRIDE would make it card).
	if s := full.step(t, "floor"); s.Outcome != "refuse" {
		t.Fatalf("with arming ignored, the Full floor must refuse, got %+v", s)
	}
}
