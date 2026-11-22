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
	f, err := os.Open(le.log)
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
	Provider      string   `json:"provider"`
	Account       string   `json:"account"`
	Mode          string   `json:"mode"`
	ModelAsked    string   `json:"model_asked"`
	ModelReported string   `json:"model_reported"`
	ModelAccepted check    `json:"model_accepted"`
	ModelMatch    check    `json:"model_match"`
	ToolCall      check    `json:"tool_call"`
	Home          check    `json:"home"`
	Result        string   `json:"result"`
	Reason        string   `json:"reason"`
	Argv          []string `json:"argv"`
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
	} `json:"summary"`
	DryRun bool `json:"dry_run"`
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

func TestDoctorLiveDryRunListsTurnsAndStartsNothing(t *testing.T) {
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
	if !rep.DryRun || rep.Summary.Planned == 0 || rep.Summary.Executed != 0 {
		t.Fatalf("summary: %+v", rep.Summary)
	}
	for _, key := range [][2]string{{"claude", "default"}, {"claude", "work"}, {"codex", "default"}, {"gemini", "default"}, {"antigravity", "default"}, {"antigravity", "work"}} {
		row := rep.row(t, key[0], key[1])
		if row.Result != "planned" || row.Mode != "plan" || len(row.Argv) == 0 {
			t.Errorf("%v: want a planned plan-mode row with argv: %+v", key, row)
		}
		if strings.Contains(strings.Join(row.Argv, " "), le.c.home) {
			t.Errorf("%v: argv leaks the private home: %v", key, row.Argv)
		}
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
	t.Parallel()
	le := newLiveEnv(t)
	le.addAccount(t, "claude", "work")
	le.addAccount(t, "antigravity", "work")
	stdout, stderr, code := le.run(t, nil, "doctor", "--live", "--yes", "--json")
	if code != 0 {
		t.Fatalf("exit %d\nstdout: %s\nstderr: %s", code, stdout, stderr)
	}
	rep := decodeLive(t, stdout)
	if rep.Summary.Failed != 0 || rep.Summary.Executed != 6 || rep.Summary.Passed != 6 || rep.Summary.NotRun != 1 {
		t.Fatalf("summary %+v\n%s", rep.Summary, stdout)
	}
	for _, key := range [][2]string{{"claude", "default"}, {"claude", "work"}, {"codex", "default"}, {"gemini", "default"}, {"antigravity", "default"}, {"antigravity", "work"}} {
		row := rep.row(t, key[0], key[1])
		if row.Result != "pass" || row.ToolCall.Status != "pass" || row.Home.Status != "pass" || row.ModelAccepted.Status != "pass" {
			t.Errorf("%v: %+v", key, row)
		}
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
		case "antigravity":
			if homes["HOME"] == workAgy {
				sawAgyWork = true
			}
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
	t.Parallel()
	le := newLiveEnv(t)
	stdout, stderr, code := le.run(t, []string{"GEMINI_API_KEY=fake-key-not-real"}, "doctor", "--live", "gemini", "--yes", "--json")
	if code != 0 {
		t.Fatalf("exit %d\nstdout: %s\nstderr: %s", code, stdout, stderr)
	}
	row := decodeLive(t, stdout).row(t, "gemini", "default")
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
