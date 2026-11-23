package doctorlive

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// ---- check 1: the selected model is accepted --------------------------------

func TestCheckModelAccepted(t *testing.T) {
	cases := []struct {
		name    string
		asked   string
		started bool
		errText string
		want    string
	}{
		{"asked and ran", "haiku", true, "", Pass},
		{"rejected: not found", "haiku", true, "model not found: haiku", Fail},
		{"rejected: invalid model", "x1", true, "Invalid model 'x1'", Fail},
		{"rejected: not available to this account", "opus", true, "The model opus is not available for your account", Fail},
		{"auth failure is not a model verdict", "haiku", true, "401 unauthorized: please log in", NotChecked},
		{"never started", "haiku", false, "", NotChecked},
		{"provider default, ran", "", true, "", Pass},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := CheckModelAccepted(tc.asked, tc.started, tc.errText)
			if got.Status != tc.want {
				t.Fatalf("status = %q (%s), want %q", got.Status, got.Detail, tc.want)
			}
			if got.Detail == "" {
				t.Fatalf("every check states its reason")
			}
		})
	}
}

// ---- check 2: the reported model matches ------------------------------------

func TestCheckModelMatch(t *testing.T) {
	cases := []struct {
		name, asked, reported, source, want string
	}{
		{"alias in full name", "haiku", "claude-haiku-5-5", SourceSelfReport, Pass},
		{"pinned id vs display name", "claude-sonnet-5-5", "Claude Sonnet 5.5", SourceSelfReport, Pass},
		{"provider reported exact", "gpt-5.1", "gpt-5.1", SourceProvider, Pass},
		{"mismatch", "haiku", "claude-opus-5-5", SourceProvider, Fail},
		{"mismatch self report", "claude-sonnet-5-5", "gpt-5", SourceSelfReport, Fail},
		{"not reported is never a pass", "haiku", "", "", NotChecked},
		{"no model selected", "", "claude-haiku-5-5", SourceSelfReport, NotChecked},
		{"default sentinel", "default", "claude-haiku-5-5", SourceSelfReport, NotChecked},
		// A self-reported name is a model talking about itself: only a DIFFERENT
		// known model family or version is a failure; a loose name is not checked.
		{"self report names only the brand", "haiku", "Claude", SourceSelfReport, NotChecked},
		{"self report names no model", "haiku", "I am a large language model made by Anthropic", SourceSelfReport, NotChecked},
		{"self report names a different tier", "haiku", "Claude Sonnet 4.5", SourceSelfReport, Fail},
		{"self report names opus when haiku asked", "haiku", "claude-opus-5-5", SourceSelfReport, Fail},
		{"self report gpt-5 when gpt-4o asked", "gpt-4o", "gpt-5", SourceSelfReport, Fail},
		{"self report gpt-4 when gpt-5.1 asked", "gpt-5.1", "GPT-4", SourceSelfReport, Fail},
		{"self report same family named loosely", "gpt-5.1", "GPT-5 mini", SourceSelfReport, NotChecked},
		{"self report an unknown family is not a verdict", "haiku", "qwen-72b", SourceSelfReport, NotChecked},
		// A provider-reported model is structured evidence: any mismatch fails.
		{"provider reported unknown family still fails", "haiku", "qwen-72b", SourceProvider, Fail},
		{"provider reported brand only still fails", "haiku", "claude", SourceProvider, Fail},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := CheckModelMatch(tc.asked, tc.reported, tc.source)
			if got.Status != tc.want {
				t.Fatalf("status = %q (%s), want %q", got.Status, got.Detail, tc.want)
			}
		})
	}
}

func TestParseReplyModelAndToken(t *testing.T) {
	cases := []struct{ reply, model string }{
		{"READY claude-haiku-5-5\nTOKEN dl-abc", "claude-haiku-5-5"},
		{"READY: Claude Haiku 5.5.\nTOKEN: dl-abc", "Claude Haiku 5.5"},
		{"Sure.\nready - gpt-5.1 TOKEN dl-abc", "gpt-5.1"},
		{"no marker here", ""},
		{"READY", ""},
	}
	for _, tc := range cases {
		if got := ParseReportedModel(tc.reply); got != tc.model {
			t.Errorf("ParseReportedModel(%q) = %q, want %q", tc.reply, got, tc.model)
		}
	}
}

// ---- check 3: one read-only tool call works ---------------------------------

func TestCheckToolRead(t *testing.T) {
	tok := "dl-0123456789abcdef"
	if c := CheckToolRead(tok, "READY m\nTOKEN "+tok, true, ""); c.Status != Pass {
		t.Fatalf("token present: %+v", c)
	}
	if c := CheckToolRead(tok, "READY m\nTOKEN unknown", true, ""); c.Status != Fail {
		t.Fatalf("token absent must fail: %+v", c)
	}
	if c := CheckToolRead(tok, "", false, ""); c.Status != NotChecked {
		t.Fatalf("never started: %+v", c)
	}
	if c := CheckToolRead(tok, "", true, "boom"); c.Status != NotChecked {
		t.Fatalf("failed turn is not a tool verdict: %+v", c)
	}
}

// ---- check 4: the process ran under the selected account's home -------------

func TestCheckHome(t *testing.T) {
	def := "/home/u/.claude"
	named := "/sup/agent-accounts/claude/work"
	base := HomeInput{EnvName: "CLAUDE_CONFIG_DIR", Observed: true, DefaultHome: def}
	cases := []struct {
		name string
		in   HomeInput
		want string
	}{
		{"named equals selected, differs from default", with(base, func(h *HomeInput) { h.Named = true; h.Expected = named; h.Env = []string{"CLAUDE_CONFIG_DIR=" + named} }), Pass},
		{"named but ran on default home (the antigravity bug)", with(base, func(h *HomeInput) { h.Named = true; h.Expected = named; h.Env = []string{"PATH=/bin"} }), Fail},
		{"named but another named home", with(base, func(h *HomeInput) {
			h.Named = true
			h.Expected = named
			h.Env = []string{"CLAUDE_CONFIG_DIR=/sup/agent-accounts/claude/other"}
		}), Fail},
		{"named whose selected home IS the default", with(base, func(h *HomeInput) { h.Named = true; h.Expected = def; h.Env = []string{"CLAUDE_CONFIG_DIR=" + def} }), Fail},
		{"later entry wins like exec", with(base, func(h *HomeInput) {
			h.Named = true
			h.Expected = named
			h.Env = []string{"CLAUDE_CONFIG_DIR=" + def, "CLAUDE_CONFIG_DIR=" + named}
		}), Pass},
		{"default inherits (variable absent)", with(base, func(h *HomeInput) { h.Env = []string{"PATH=/bin"} }), Pass},
		{"default inherits (variable is the ambient default)", with(base, func(h *HomeInput) { h.Env = []string{"CLAUDE_CONFIG_DIR=" + def} }), Pass},
		{"default but a foreign root", with(base, func(h *HomeInput) { h.Env = []string{"CLAUDE_CONFIG_DIR=/elsewhere"} }), Fail},
		{"default with an explicit selected root", with(base, func(h *HomeInput) { h.Expected = "/pinned"; h.Env = []string{"CLAUDE_CONFIG_DIR=/pinned"} }), Pass},
		{"no spawn observed", HomeInput{EnvName: "CLAUDE_CONFIG_DIR"}, NotChecked},
		{"provider has no home variable", HomeInput{Observed: true}, NotChecked},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := CheckHome(tc.in)
			if got.Status != tc.want {
				t.Fatalf("status = %q (%s), want %q", got.Status, got.Detail, tc.want)
			}
			if got.Detail == "" {
				t.Fatalf("every check states its reason")
			}
		})
	}
}

func with(h HomeInput, f func(*HomeInput)) HomeInput { f(&h); return h }

// ---- redaction ----------------------------------------------------------------

func TestRedactArgv(t *testing.T) {
	in := []string{"/usr/bin/claude", "-p", "--api-key", "sk-ant-SECRET", "--token=abcd1234", "--cwd", "/tmp/dl-work/x",
		"--add-dir", "/fixture-home/someone/proj", "--model", "haiku", "Authorization: Bearer abc.def.ghi", "key=hunter2", "--", "Reply READY"}
	got := strings.Join(RedactArgv(in, "/tmp/dl-work/x", "/fixture-home/someone"), " ")
	for _, leak := range []string{"SECRET", "abcd1234", "abc.def.ghi", "hunter2", "/fixture-home/someone/", "/tmp/dl-work/x"} {
		if strings.Contains(got, leak) {
			t.Errorf("redacted argv still contains %q: %s", leak, got)
		}
	}
	for _, keep := range []string{"--model", "haiku", "<workdir>", "~/proj", "Reply READY"} {
		if !strings.Contains(got, keep) {
			t.Errorf("redacted argv lost %q: %s", keep, got)
		}
	}
}

// ---- provider names, refusal matrix, tripwire ---------------------------------

func TestValidateProvider(t *testing.T) {
	for _, ok := range []string{"claude", "CODEX", " gemini ", "antigravity", "grok"} {
		if _, err := ValidateProvider(ok); err != nil {
			t.Errorf("ValidateProvider(%q): %v", ok, err)
		}
	}
	for _, bad := range []string{"", "Commandem", "my-project", "muse", "opencode", "local", "../claude"} {
		if _, err := ValidateProvider(bad); err == nil {
			t.Errorf("ValidateProvider(%q) must refuse: a doctor --live target is a provider, not a project", bad)
		}
	}
}

func TestRefuseUnattended(t *testing.T) {
	env := func(m map[string]string) func(string) string { return func(k string) string { return m[k] } }
	if err := RefuseUnattended(env(nil)); err != nil {
		t.Fatalf("an owner shell is allowed: %v", err)
	}
	if err := RefuseUnattended(env(map[string]string{"COMMANDEM_AGENT_RUN": "1"})); err == nil {
		t.Fatal("must refuse inside an unattended agent run")
	}
	if err := RefuseUnattended(env(map[string]string{"COMMANDEM_PLUGIN": "1"})); err == nil {
		t.Fatal("must refuse inside a plugin")
	}
}

func TestTripwire(t *testing.T) {
	env := func(m map[string]string) func(string) string { return func(k string) string { return m[k] } }
	fake := "/fakes/claude"
	// Not a test/CI context: a real executable is fine.
	if err := CheckExecutable("claude", "/usr/local/bin/claude", env(nil), false); err != nil {
		t.Fatalf("owner shell: %v", err)
	}
	for _, ctx := range []struct {
		name string
		env  map[string]string
		test bool
	}{
		{"e2e harness", map[string]string{"COMMANDEM_E2E": "1"}, false},
		{"CI", map[string]string{"CI": "true"}, false},
		{"go test binary", nil, true},
	} {
		t.Run(ctx.name, func(t *testing.T) {
			if err := CheckExecutable("claude", "/usr/local/bin/claude", env(ctx.env), ctx.test); err == nil {
				t.Fatal("a non-override executable must be refused")
			}
			withOverride := map[string]string{"COMMANDEM_CLAUDE_BIN": fake}
			for k, v := range ctx.env {
				withOverride[k] = v
			}
			if err := CheckExecutable("claude", fake, env(withOverride), ctx.test); err != nil {
				t.Fatalf("the override itself is the fake and must run: %v", err)
			}
			// Override set but a different binary resolved: still refused.
			if err := CheckExecutable("claude", "/usr/local/bin/claude", env(withOverride), ctx.test); err == nil {
				t.Fatal("resolved path differing from the override must be refused")
			}
		})
	}
	if err := CheckExecutable("claude", "", env(map[string]string{"CI": "true"}), false); err != nil {
		t.Fatalf("a missing executable cannot spend anything: %v", err)
	}
	for p, name := range map[string]string{"codex": "COMMANDEM_CODEX_BIN", "gemini": "COMMANDEM_GEMINI_BIN", "antigravity": "COMMANDEM_ANTIGRAVITY_BIN", "grok": "COMMANDEM_GROK_BIN"} {
		if OverrideEnv(p) != name {
			t.Errorf("OverrideEnv(%s) = %q, want %q", p, OverrideEnv(p), name)
		}
	}
}

// ---- planner ------------------------------------------------------------------

func TestBuildPlan(t *testing.T) {
	cands := []Candidate{
		{Provider: "claude", Account: "default", SignedIn: Yes, Exe: "/f/claude", DefaultHome: "/h/.claude"},
		{Provider: "claude", Account: "work", Named: true, RuntimeHome: "/s/claude/work", SignedIn: Yes, Exe: "/f/claude", DefaultHome: "/h/.claude"},
		{Provider: "claude", Account: "old", Named: true, RuntimeHome: "/s/claude/old", SignedIn: No, Exe: "/f/claude", DefaultHome: "/h/.claude"},
		{Provider: "codex", Account: "default", SignedIn: Yes, Exe: "", DefaultHome: "/h/.codex"},
		{Provider: "antigravity", Account: "default", SignedIn: Unknown, Exe: "/f/agy", DefaultHome: "/h"},
		{Provider: "grok", Account: "default", SignedIn: Yes, Exe: "/f/grok", DefaultHome: "/h/.grok"},
	}
	p := BuildPlan(cands)
	if len(p.Turns) != 3 {
		t.Fatalf("turns = %d, want claude default + claude work + antigravity: %+v", len(p.Turns), p.Turns)
	}
	byKey := map[string]Turn{}
	for _, tr := range p.Turns {
		byKey[tr.Provider+"/"+tr.Account] = tr
	}
	w := byKey["claude/work"]
	if w.Mode != "plan" || w.Model != "haiku" || w.EnvName != "CLAUDE_CONFIG_DIR" || w.ExpectedHome != "/s/claude/work" || !w.Named {
		t.Fatalf("claude/work turn: %+v", w)
	}
	if !strings.Contains(w.Prompt, "READY") || !strings.Contains(w.Prompt, TokenFile) {
		t.Fatalf("prompt must ask READY + the token file: %q", w.Prompt)
	}
	if byKey["antigravity/default"].SignedIn != Unknown {
		t.Fatalf("antigravity has no status command: sign-in stays unknown and is shown as such")
	}
	reasons := map[string]string{}
	for _, r := range p.NotRun {
		if r.Result != ResultNotRun {
			t.Errorf("not-run row result = %q", r.Result)
		}
		reasons[r.Provider+"/"+r.Account] = r.Reason
	}
	if !strings.Contains(reasons["claude/old"], "not signed in") {
		t.Errorf("signed-out account: %q", reasons["claude/old"])
	}
	if !strings.Contains(reasons["codex/default"], "not installed") {
		t.Errorf("missing executable: %q", reasons["codex/default"])
	}
	if !strings.Contains(reasons["grok/default"], "approval") {
		t.Errorf("grok admits only a watched interactive session; the reason must say so: %q", reasons["grok/default"])
	}
	for _, r := range p.NotRun {
		if r.ModelOK.Status == Pass || r.Home.Status == Pass || r.ToolCall.Status == Pass {
			t.Errorf("a row that never ran must not show a pass: %+v", r)
		}
	}
}

func TestBuildPlanEmptyIsNotAnError(t *testing.T) {
	if p := BuildPlan(nil); len(p.Turns) != 0 || len(p.NotRun) != 0 {
		t.Fatalf("%+v", p)
	}
}

// ---- executor with a fake runner ---------------------------------------------

type fakeRunner struct {
	obs   func(Turn) Observation
	calls []Turn
}

func (f *fakeRunner) Run(_ context.Context, t Turn) Observation {
	f.calls = append(f.calls, t)
	return f.obs(t)
}

func goodObservation(t Turn) Observation {
	tok, _ := os.ReadFile(filepath.Join(t.Workdir, TokenFile))
	env := []string{"PATH=/bin"}
	if t.Named {
		env = append(env, t.EnvName+"="+t.ExpectedHome)
	}
	return Observation{Started: true, Env: env, Argv: []string{"/f/" + t.Provider, "-p", "--model", t.Model, t.Prompt},
		Reply: "READY " + t.Model + "\nTOKEN " + strings.TrimSpace(string(tok)), Duration: 1500 * time.Millisecond}
}

func TestExecuteRowsAndWorkdir(t *testing.T) {
	turns := []Turn{
		{Provider: "claude", Account: "default", Mode: "plan", Model: "haiku", EnvName: "CLAUDE_CONFIG_DIR", DefaultHome: "/h/.claude", Prompt: "p"},
		{Provider: "claude", Account: "work", Named: true, Mode: "plan", Model: "haiku", EnvName: "CLAUDE_CONFIG_DIR", ExpectedHome: "/s/work", DefaultHome: "/h/.claude", Prompt: "p"},
	}
	var dirs []string
	r := &fakeRunner{obs: func(tr Turn) Observation {
		dirs = append(dirs, tr.Workdir)
		if st, err := os.Stat(filepath.Join(tr.Workdir, TokenFile)); err != nil || st.Mode().Perm()&0o077 != 0 {
			t.Errorf("workdir must hold a private token file: %v", err)
		}
		return goodObservation(tr)
	}}
	rows := Execute(context.Background(), turns, r, Options{})
	if len(rows) != 2 {
		t.Fatalf("rows = %d", len(rows))
	}
	for _, row := range rows {
		if row.Result != ResultPass || row.ModelOK.Status != Pass || row.ModelMatch.Status != Pass || row.ToolCall.Status != Pass || row.Home.Status != Pass {
			t.Fatalf("row should pass: %+v", row)
		}
		if row.Seconds != 1.5 || row.ModelReported != "haiku" {
			t.Fatalf("seconds/model reported: %+v", row)
		}
	}
	if rows[1].HomeEnv != "CLAUDE_CONFIG_DIR" {
		t.Fatalf("home env name must be shown: %+v", rows[1])
	}
	if ExitCode(rows) != 0 {
		t.Fatalf("all pass -> exit 0")
	}
	for _, d := range dirs {
		if _, err := os.Stat(d); !os.IsNotExist(err) {
			t.Errorf("workdir %s must be removed", d)
		}
	}
}

// The negative controls: each check must be able to fail the row.
func TestExecuteEachCheckCanFailTheRow(t *testing.T) {
	named := Turn{Provider: "claude", Account: "work", Named: true, Mode: "plan", Model: "haiku", EnvName: "CLAUDE_CONFIG_DIR", ExpectedHome: "/s/work", DefaultHome: "/h/.claude", Prompt: "p"}
	cases := []struct {
		name  string
		mut   func(*Observation)
		check func(Row) Check
	}{
		{"model rejected", func(o *Observation) { o.Err = errors.New("model not found: haiku"); o.Reply = "" }, func(r Row) Check { return r.ModelOK }},
		{"reported model differs", func(o *Observation) { o.Reply = strings.Replace(o.Reply, "haiku", "gpt-5", 1) }, func(r Row) Check { return r.ModelMatch }},
		{"token missing", func(o *Observation) { o.Reply = "READY haiku" }, func(r Row) Check { return r.ToolCall }},
		{"ignored the account home", func(o *Observation) { o.Env = []string{"PATH=/bin"} }, func(r Row) Check { return r.Home }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r := &fakeRunner{obs: func(tr Turn) Observation { o := goodObservation(tr); tc.mut(&o); return o }}
			rows := Execute(context.Background(), []Turn{named}, r, Options{})
			if got := tc.check(rows[0]); got.Status != Fail {
				t.Fatalf("check should be FAIL, got %+v", got)
			}
			if rows[0].Result != ResultFail || ExitCode(rows) != 1 {
				t.Fatalf("row must fail and exit 1: %+v", rows[0])
			}
		})
	}
}

func TestExecuteTurnErrorFailsRowWithoutFakingChecks(t *testing.T) {
	r := &fakeRunner{obs: func(Turn) Observation {
		return Observation{Started: true, Env: []string{"CLAUDE_CONFIG_DIR=/s/work"}, Err: errors.New("401 unauthorized")}
	}}
	rows := Execute(context.Background(), []Turn{{Provider: "claude", Account: "work", Named: true, Model: "haiku", EnvName: "CLAUDE_CONFIG_DIR", ExpectedHome: "/s/work", DefaultHome: "/h"}}, r, Options{})
	row := rows[0]
	if row.Result != ResultFail || !strings.Contains(row.Reason, "401") {
		t.Fatalf("%+v", row)
	}
	if row.ToolCall.Status != NotChecked || row.ModelOK.Status != NotChecked || row.ModelMatch.Status != NotChecked {
		t.Fatalf("a failed turn proves nothing about model or tools: %+v", row)
	}
	if row.Home.Status != Pass {
		t.Fatalf("the home was observed from the command even though the turn failed: %+v", row.Home)
	}
}

func TestExecuteDryRunStartsNothingAndShowsRedactedArgv(t *testing.T) {
	r := &fakeRunner{obs: func(tr Turn) Observation {
		if !tr.DryRun {
			t.Error("the runner must be told it is a dry run")
		}
		return Observation{Started: false, Argv: []string{"/f/claude", "--api-key", "sk-SECRET", "--cwd", tr.Workdir}}
	}}
	rows := Execute(context.Background(), []Turn{{Provider: "claude", Account: "default", Model: "haiku", Mode: "plan"}}, r, Options{DryRun: true})
	row := rows[0]
	if row.Result != ResultPlanned {
		t.Fatalf("%+v", row)
	}
	joined := strings.Join(row.Argv, " ")
	if strings.Contains(joined, "SECRET") || strings.Contains(joined, "--cwd "+r.calls[0].Workdir) {
		t.Fatalf("argv not redacted: %s", joined)
	}
	if ExitCode(rows) != 0 {
		t.Fatal("a plan never fails the exit code")
	}
}

// ---- output shape ----------------------------------------------------------------

func TestReportJSONShape(t *testing.T) {
	rows := []Row{{Provider: "claude", Account: "default", Mode: "plan", ModelAsked: "haiku", Result: ResultPass,
		ModelOK: Check{Status: Pass, Detail: "d"}, ModelMatch: Check{Status: NotChecked, Detail: "d"}, ToolCall: Check{Status: Pass}, Home: Check{Status: Pass}},
		{Provider: "codex", Account: "default", Result: ResultNotRun, Reason: "not signed in"}}
	b, err := json.Marshal(NewReport(rows, false))
	if err != nil {
		t.Fatal(err)
	}
	var top map[string]json.RawMessage
	if err := json.Unmarshal(b, &top); err != nil {
		t.Fatal(err)
	}
	for _, k := range []string{"live", "summary", "dry_run", "spend_notice"} {
		if _, ok := top[k]; !ok {
			t.Errorf("missing top-level key %q in %s", k, b)
		}
	}
	var live []map[string]any
	_ = json.Unmarshal(top["live"], &live)
	for _, k := range []string{"provider", "account", "mode", "model_asked", "model_reported", "model_accepted", "model_match", "tool_call", "home", "result", "seconds"} {
		if _, ok := live[0][k]; !ok {
			t.Errorf("row missing key %q: %v", k, live[0])
		}
	}
	var sum map[string]int
	_ = json.Unmarshal(top["summary"], &sum)
	if sum["executed"] != 1 || sum["passed"] != 1 || sum["failed"] != 0 || sum["not_run"] != 1 {
		t.Errorf("summary = %v", sum)
	}
}

func TestRenderTableNeverPrintsPassForUnobserved(t *testing.T) {
	rows := []Row{{Provider: "gemini", Account: "default", Mode: "plan", Result: ResultPass,
		ModelOK: Check{Status: Pass}, ModelMatch: Check{Status: NotChecked, Detail: "provider did not report its model"},
		ToolCall: Check{Status: Pass}, Home: Check{Status: NotChecked, Detail: "no spawn observed"}, Seconds: 2}}
	out := RenderTable(rows)
	if !strings.Contains(out, "not checked") && !strings.Contains(out, "n.c.") {
		t.Fatalf("unobserved checks must say so:\n%s", out)
	}
	for _, h := range []string{"PROVIDER", "ACCOUNT", "MODE", "ASKED", "REPORTED", "MODEL OK", "TOOL", "HOME", "RESULT", "SECONDS"} {
		if !strings.Contains(out, h) {
			t.Errorf("table header %q missing:\n%s", h, out)
		}
	}
	if strings.Contains(out, "—") || strings.Contains(out, "–") {
		t.Errorf("no dashes in user-facing strings:\n%s", out)
	}
}

func TestSpendNoticeNamesTurns(t *testing.T) {
	n := SpendNotice([]Turn{{Provider: "claude", Account: "work", Mode: "plan", Model: "haiku"}})
	for _, want := range []string{"may spend real provider quota", "claude", "work", "plan", "haiku"} {
		if !strings.Contains(n, want) {
			t.Errorf("notice missing %q: %s", want, n)
		}
	}
}

// ---- Stage 1 findings (2026-11-22 first real run) --------------------------------

// Gemini's API-key route runs under a temp overlay whose .gemini entries are
// symlinks into the account's real .gemini. The check follows the overlay.
func TestCheckHomeFollowsGeminiOverlay(t *testing.T) {
	root := t.TempDir()
	account := filepath.Join(root, "acct") // the selected account's home
	other := filepath.Join(root, "other")  // some other account's home
	for _, h := range []string{account, other} {
		if err := os.MkdirAll(filepath.Join(h, ".gemini", "tmp"), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	mkOverlay := func(realHome string) string {
		ov := filepath.Join(root, "commandem-gemini-home"+filepath.Base(realHome))
		if err := os.MkdirAll(filepath.Join(ov, ".gemini"), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(filepath.Join(realHome, ".gemini", "tmp"), filepath.Join(ov, ".gemini", "tmp")); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(ov, ".gemini", "settings.json"), []byte("{}"), 0o600); err != nil {
			t.Fatal(err)
		}
		return ov
	}
	base := HomeInput{EnvName: "GEMINI_CLI_HOME", Observed: true, DefaultHome: filepath.Join(root, "default")}
	run := func(named bool, expected, observed string) Check {
		in := base
		in.Named, in.Expected = named, expected
		in.Env = []string{"GEMINI_CLI_HOME=" + observed}
		in.OverlayLinks = ReadOverlayLinks(observed)
		return CheckHome(in)
	}
	ovAccount, ovOther := mkOverlay(account), mkOverlay(other)

	if c := run(true, account, ovAccount); c.Status != Pass || !strings.Contains(c.Detail, "overlay followed") {
		t.Fatalf("an overlay resolving into the selected account must pass and say so: %+v", c)
	}
	// Negative controls: each must still fail.
	if c := run(true, account, ovOther); c.Status != Fail {
		t.Fatalf("an overlay resolving to ANOTHER account must fail: %+v", c)
	}
	if c := run(true, account, other); c.Status != Fail {
		t.Fatalf("a plain wrong home must fail: %+v", c)
	}
	plain := filepath.Join(root, "plain") // a dir with no symlinked entries
	if err := os.MkdirAll(filepath.Join(plain, ".gemini"), 0o700); err != nil {
		t.Fatal(err)
	}
	if c := run(true, account, plain); c.Status != Fail {
		t.Fatalf("a wrong home with no symlinks is not an overlay: %+v", c)
	}
}

// A provider-reported (structured) model of a different family is a distinct
// failure naming the init event, not the soft self-report wording.
func TestCheckModelMatchInitEventNamesOtherFamily(t *testing.T) {
	c := CheckModelMatch("haiku", "claude-sonnet-5-5", SourceProvider)
	if c.Status != Fail || !strings.Contains(c.Detail, "init event") || !strings.Contains(c.Detail, "not passed through") {
		t.Fatalf("want a distinct init-event failure: %+v", c)
	}
	if c := CheckModelMatch("haiku", "claude-haiku-4-5-20251001", SourceProvider); c.Status != Pass {
		t.Fatalf("same family passes: %+v", c)
	}
	if c := CheckModelMatch("gpt-4o", "gpt-4o-mini-x", SourceProvider); c.Status != Pass {
		t.Fatalf("%+v", c)
	}
}

// A missing token records what the reply WAS, so a refusal or an empty reply
// names itself (Gemini plan, 2026-11-22).
func TestCheckToolReadMissingTokenRecordsReply(t *testing.T) {
	c := CheckToolRead("dl-123", "READY gemini\nTOKEN I cannot read files in plan mode", true, "")
	if c.Status != Fail || !strings.Contains(c.Detail, "cannot read files in plan mode") {
		t.Fatalf("the refusal text must be in the detail: %+v", c)
	}
	c = CheckToolRead("dl-123", "  ", true, "")
	if c.Status != Fail || !strings.Contains(c.Detail, "reply text was empty") || !strings.Contains(c.Detail, "delta") {
		t.Fatalf("an empty reply must say so: %+v", c)
	}
	if c := CheckToolRead("dl-123", "TOKEN dl-123", true, ""); c.Status != Pass {
		t.Fatalf("%+v", c)
	}
}

func TestCheckNamedCopilotHomeRequiresUnshadowedToken(t *testing.T) {
	input := HomeInput{
		EnvName: "COPILOT_HOME", Observed: true, Named: true,
		Expected: "/named", DefaultHome: "/default",
	}
	for _, tc := range []struct {
		name string
		env  []string
		want string
	}{
		{"present", []string{"COPILOT_GITHUB_TOKEN=[redacted]"}, Pass},
		{"missing", nil, Fail},
		{"empty", []string{"COPILOT_GITHUB_TOKEN="}, Fail},
		{"gh shadow", []string{"COPILOT_GITHUB_TOKEN=[redacted]", "GH_TOKEN=shadow"}, Fail},
		{"github shadow", []string{"COPILOT_GITHUB_TOKEN=[redacted]", "GITHUB_TOKEN=shadow"}, Fail},
	} {
		t.Run(tc.name, func(t *testing.T) {
			input.Env = append([]string{"COPILOT_HOME=/named"}, tc.env...)
			got := CheckHome(input)
			if got.Status != tc.want || strings.Contains(got.Detail, "=shadow") || strings.Contains(got.Detail, "[redacted]") {
				t.Fatalf("wrong Copilot launch verdict: %+v", got)
			}
		})
	}
}
