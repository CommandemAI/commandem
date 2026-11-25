package termreq

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/termshare"
)

var t0 = time.Date(2026, 11, 25, 11, 59, 0, 0, time.UTC)

func isolate(t *testing.T) string {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("COMMANDEM_HOME", filepath.Join(home, "s"))
	t.Setenv("COMMANDEM_SUPPORT_DIR", filepath.Join(home, "s"))
	t.Setenv("COMMANDEM_AGENT_RUN", "")
	t.Setenv("COMMANDEM_PLUGIN", "")
	return home
}

// A fake process table: this process (pid 100) under a shell (90) under the
// given ancestor commands, outermost last.
func tableOf(ancestors ...string) Table {
	t := Table{}
	pid := 100
	for i, cmd := range ancestors {
		t[pid] = Proc{PID: pid, PPID: pid - 10, Lstart: fmt.Sprintf("Tue Nov 25 10:0%d:00 2026", i), Command: cmd}
		pid -= 10
	}
	t[pid] = Proc{PID: pid, PPID: 1, Lstart: "Tue Nov 25 09:00:00 2026", Command: "/sbin/launchd"}
	return t
}

func testDeps(tbl Table) Deps {
	n := 0
	return Deps{
		Now:      func() time.Time { return t0 },
		NewID:    func() string { n++; return fmt.Sprintf("tr-%024x", n) },
		Table:    func() (Table, error) { return tbl, nil },
		Ledger:   func() []LedgerRow { return nil },
		Tab:      func(_, _, _ string) TabState { return TabState{} },
		Judge:    func(_, text string) Verdict { return Verdict{Verdict: "allow"} },
		StartPID: 100,
	}
}

func runInput(text string) Input {
	return Input{Kind: "run", Project: "App", Root: "/tmp/app", Label: "dev server", Text: text}
}

func wantRefusal(t *testing.T, r *Refusal, reason string) {
	t.Helper()
	if r == nil || r.Reason != reason {
		t.Fatalf("refusal = %+v, want reason %q", r, reason)
	}
}

func TestRunRefusedUnderAgentRunAndPlugin(t *testing.T) {
	isolate(t)
	d := testDeps(tableOf("/bin/zsh"))
	d.AgentRun = true
	_, r := Prepare(runInput("npm run dev"), d)
	wantRefusal(t, r, ReasonUnattended)
	d.AgentRun, d.Plugin = false, true
	_, r = Prepare(runInput("npm run dev"), d)
	wantRefusal(t, r, ReasonPlugin)
	d.Plugin = false
	if req, r := Prepare(runInput("npm run dev"), d); r != nil || req == nil {
		t.Fatalf("control: plain request refused: %+v", r)
	}
}

func TestRunRefusedInPlanModeFromProxyArgv(t *testing.T) {
	isolate(t)
	for _, argv := range []string{
		"/Users/o/go/bin/commandem chat --agent claude --mode plan App",
		"/Users/o/go/bin/commandem chat --mode=plan --agent claude App",
	} {
		_, r := Prepare(runInput("npm run dev"), testDeps(tableOf("/bin/zsh", "claude", argv)))
		wantRefusal(t, r, ReasonPlanMode)
	}
	req, r := Prepare(runInput("npm run dev"), testDeps(tableOf("/bin/zsh", "claude", "/Users/o/go/bin/commandem chat --agent claude --mode ask App")))
	if r != nil || req.AccessMode != "ask" {
		t.Fatalf("ask mode: req=%+v r=%+v", req, r)
	}
}

func TestUnattendedAncestorRefuses(t *testing.T) {
	isolate(t)
	for _, verb := range []string{"runner", "autopilot", "orchestrate", "conduct", "swarm"} {
		_, r := Prepare(runInput("npm run dev"), testDeps(tableOf("/bin/zsh", "claude", "/Users/o/go/bin/commandem "+verb+" App")))
		wantRefusal(t, r, ReasonUnattended)
	}
	// An unreadable process table fails closed.
	d := testDeps(nil)
	d.Table = func() (Table, error) { return nil, fmt.Errorf("ps failed") }
	_, r := Prepare(runInput("npm run dev"), d)
	wantRefusal(t, r, ReasonUnattended)
}

func TestPolicyDenyRefusesNamingRule(t *testing.T) {
	isolate(t)
	d := testDeps(tableOf("/bin/zsh"))
	d.Judge = Judge // the real floor
	_, r := Prepare(runInput("git push origin main"), d)
	wantRefusal(t, r, ReasonPolicyDeny)
	if !strings.Contains(r.Detail, "git push") {
		t.Fatalf("refusal does not name the rule: %q", r.Detail)
	}
	// A deny rule cannot hide behind a separator or a wrapper assignment.
	for _, text := range []string{"ls && git push", "ls; git push", "FOO=1 git push", "echo hi | git push"} {
		_, r := Prepare(runInput(text), d)
		wantRefusal(t, r, ReasonPolicyDeny)
	}
	if req, r := Prepare(runInput("go test ./..."), d); r != nil || req.Policy.Verdict != "allow" {
		t.Fatalf("control: %+v %+v", req, r)
	}
}

func TestRejectsMultilineControlBidiZeroWidth(t *testing.T) {
	isolate(t)
	d := testDeps(tableOf("/bin/zsh"))
	cases := map[string]string{
		"ls\nrm x":                        ReasonMultiline,
		"ls\x1b[2J":                       ReasonControlChars,
		"ls\r":                            ReasonControlChars,
		"ls\x00":                          ReasonControlChars,
		"ls" + string(rune(0x202e)) + "x": ReasonControlChars, // bidi override
		"ls" + string(rune(0x2067)) + "x": ReasonControlChars, // bidi isolate
		"ls" + string(rune(0x200b)) + "x": ReasonControlChars, // zero width space
		"ls" + string(rune(0xfeff)) + "x": ReasonControlChars, // BOM
		"ls\n\x1b":                        ReasonControlChars, // control wins over multiline
		"ls\u009bx":                       ReasonControlChars, // C1
		strings.Repeat("a", 2049):         ReasonTooLong,
	}
	for text, want := range cases {
		_, r := Prepare(runInput(text), d)
		if r == nil || r.Reason != want {
			t.Errorf("%q: refusal %+v, want %s", text, r, want)
		}
	}
	// Tab is allowed; a trailing newline and a leading "$ " are normalized.
	for _, text := range []string{"ls\t-la", "ls -la\n", "$ ls -la"} {
		if req, r := Prepare(runInput(text), d); r != nil {
			t.Errorf("%q refused: %+v", text, r)
		} else if strings.Contains(req.Text, "\n") || strings.HasPrefix(req.Text, "$ ") {
			t.Errorf("%q not normalized: %q", text, req.Text)
		}
	}
	// Type is capped at 1 KiB.
	in := Input{Kind: "type", Project: "App", Root: "/tmp/app", Tab: strings.Repeat("a", 24), Text: strings.Repeat("a", 1025)}
	_, r := Prepare(in, d)
	wantRefusal(t, r, ReasonTooLong)
}

func TestTypeRequiresSharedRunningTab(t *testing.T) {
	isolate(t)
	tab := strings.Repeat("ab", 12)
	in := Input{Kind: "type", Project: "App", Root: "/tmp/app", Tab: tab, Text: "yes"}
	d := testDeps(tableOf("/bin/zsh"))
	for name, tc := range map[string]struct {
		st   TabState
		want string
	}{
		"gone":        {TabState{}, ReasonTabGone},
		"not running": {TabState{Found: true}, ReasonTabGone},
		"not shared":  {TabState{Found: true, Running: true, Origin: "owner"}, ReasonNotShared},
	} {
		d.Tab = func(_, _, _ string) TabState { return tc.st }
		_, r := Prepare(in, d)
		if r == nil || r.Reason != tc.want {
			t.Errorf("%s: %+v want %s", name, r, tc.want)
		}
	}
	d.Tab = func(_, _, _ string) TabState { return TabState{Found: true, Running: true, Shared: true} }
	if req, r := Prepare(in, d); r != nil || req.Tab != tab {
		t.Fatalf("shared running tab refused: %+v", r)
	}
	// A bad tab id never reaches a path.
	bad := in
	bad.Tab = "../../etc/passwd"
	_, r := Prepare(bad, d)
	wantRefusal(t, r, ReasonTabGone)
	// Restricted projects never take typed input.
	in.Restricted = true
	_, r = Prepare(in, d)
	wantRefusal(t, r, ReasonRestrictedProj)
	// Enter only applies to type.
	in.Restricted, in.Enter = false, true
	if req, _ := Prepare(in, d); !req.Enter {
		t.Fatal("type --enter lost")
	}
	ri := runInput("ls")
	ri.Enter = true
	if req, _ := Prepare(ri, d); req.Enter {
		t.Fatal("run must not carry enter")
	}
}

func TestPendingAndRateCaps(t *testing.T) {
	isolate(t)
	stage := func(project, lane string, at time.Time) *Refusal {
		d := testDeps(tableOf("/bin/zsh"))
		d.Lane = lane
		d.Now = func() time.Time { return at }
		in := runInput("npm run dev")
		in.Project = project
		req, r := Prepare(in, d)
		if r != nil {
			t.Fatalf("prepare: %+v", r)
		}
		req.ID = newID()
		return Stage(req, at, false)
	}
	// One per lane per 10 seconds.
	if r := stage("App", "lane-1", t0); r != nil {
		t.Fatalf("first: %+v", r)
	}
	wantRefusal(t, stage("App", "lane-1", t0.Add(5*time.Second)), ReasonRateLimited)
	if r := stage("App", "lane-1", t0.Add(11*time.Second)); r != nil {
		t.Fatalf("after interval: %+v", r)
	}
	// Four pending per project.
	for i := 2; i <= 4; i++ {
		if r := stage("App", fmt.Sprintf("lane-%d", i), t0.Add(12*time.Second)); r != nil && i < 3 {
			t.Fatalf("lane %d: %+v", i, r)
		}
	}
	wantRefusal(t, stage("App", "lane-9", t0.Add(13*time.Second)), ReasonRateLimited)
	// Another project is unaffected until 32 pending in total.
	for i := 0; i < 8; i++ {
		for p := 0; p < 8; p++ {
			_ = stage(fmt.Sprintf("P%d", p), fmt.Sprintf("l-%d-%d", p, i), t0.Add(time.Duration(20+i)*time.Second))
		}
	}
	n := 0
	for _, e := range List(t0.Add(30 * time.Second)) {
		if e.Status.Outcome == "pending" {
			n++
		}
	}
	if n != MaxPendingTotal {
		t.Fatalf("%d pending, want exactly the total cap %d", n, MaxPendingTotal)
	}
	wantRefusal(t, stage("Other", "fresh-lane", t0.Add(31*time.Second)), ReasonRateLimited)
	// A resolved request frees its slot.
	entries := List(t0.Add(30 * time.Second))
	writeOutcome(t, entries[0].Request.ID, "denied", t0.Add(25*time.Second))
	if r := stage("Other", "fresh-lane-2", t0.Add(32*time.Second)); r != nil {
		t.Fatalf("slot not freed: %+v", r)
	}
}

func writeOutcome(t *testing.T, id, outcome string, at time.Time) {
	t.Helper()
	body, _ := json.Marshal(map[string]any{"schema_version": 1, "id": id, "outcome": outcome,
		"decided_at": at.UTC().Format(time.RFC3339), "source": "macos_app"})
	if err := os.WriteFile(outcomePath(id), body, 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestExpiryDecidedAtRead(t *testing.T) {
	isolate(t)
	d := testDeps(tableOf("/bin/zsh"))
	req, _ := Prepare(runInput("npm run dev"), d)
	if r := Stage(req, t0, false); r != nil {
		t.Fatal(r)
	}
	if got := Status(req, t0.Add(9*time.Minute)).Outcome; got != "pending" {
		t.Fatalf("9 min: %s", got)
	}
	// Nothing was rewritten on disk; read time alone decides.
	if got := Status(req, t0.Add(11*time.Minute)).Outcome; got != "expired" {
		t.Fatalf("11 min: %s", got)
	}
	// An allow decided after expiry does not revive it.
	writeOutcome(t, req.ID, "allowed", t0.Add(11*time.Minute))
	if got := Status(req, t0.Add(12*time.Minute)).Outcome; got != "expired" {
		t.Fatalf("late allow: %s", got)
	}
	// An allow decided in time stands, even read after expiry.
	writeOutcome(t, req.ID, "allowed", t0.Add(time.Minute))
	if got := Status(req, t0.Add(12*time.Minute)).Outcome; got != "allowed" {
		t.Fatalf("timely allow: %s", got)
	}
	// A garbage outcome file is quarantined and ignored.
	if err := os.WriteFile(outcomePath(req.ID), []byte("{nope"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := Status(req, t0.Add(time.Minute)).Outcome; got != "pending" {
		t.Fatalf("garbage outcome: %s", got)
	}
	if _, err := os.Stat(outcomePath(req.ID) + ".corrupt"); err != nil {
		t.Fatalf("not quarantined: %v", err)
	}
}

func TestWaitReturnsAppOutcome(t *testing.T) {
	isolate(t)
	golden, err := os.ReadFile(filepath.Join("..", "..", "contract", "terminal-request-outcome-golden.json"))
	if err != nil {
		t.Fatal(err)
	}
	var g struct {
		ID  string `json:"id"`
		Tab string `json:"tab"`
	}
	_ = json.Unmarshal(golden, &g)
	d := testDeps(tableOf("/bin/zsh"))
	d.NewID = func() string { return g.ID }
	req, _ := Prepare(runInput("npm run dev"), d)
	if r := Stage(req, t0, false); r != nil {
		t.Fatal(r)
	}
	// No outcome yet: the wait runs out and says pending.
	if got := Wait(req, d, 300*time.Millisecond); got.Outcome != "pending" {
		t.Fatalf("no outcome yet: %+v", got)
	}
	go func() {
		time.Sleep(250 * time.Millisecond)
		_ = os.WriteFile(outcomePath(req.ID), golden, 0o600)
	}()
	got := Wait(req, d, 5*time.Second)
	if g.Tab == "" || got.Outcome != "allowed" || got.Tab != g.Tab || AllowReason(req) != "owner_click" {
		t.Fatalf("wait = %+v", got)
	}
	// A tab that is not a session id is dropped, never echoed to the agent.
	bad := strings.Replace(string(golden), `"tab": "`+g.Tab+`"`, `"tab": "ts-1"`, 1)
	_ = os.WriteFile(outcomePath(req.ID), []byte(bad), 0o600)
	if got := Status(req, t0); got.Outcome != "allowed" || got.Tab != "" {
		t.Fatalf("a non-session tab leaked: %+v", got)
	}
}

func TestDryRunStagesNothing(t *testing.T) {
	isolate(t)
	d := testDeps(tableOf("/bin/zsh"))
	req, _ := Prepare(runInput("npm run dev"), d)
	if r := Stage(req, t0, true); r != nil {
		t.Fatal(r)
	}
	if _, err := os.Stat(Dir()); !os.IsNotExist(err) {
		t.Fatalf("dry run created %s: %v", Dir(), err)
	}
	if r := Stage(req, t0, false); r != nil {
		t.Fatal(r)
	}
	if _, err := os.Stat(requestPath(req.ID)); err != nil {
		t.Fatal(err)
	}
	// 0600 file in a 0700 directory.
	st, _ := os.Stat(requestPath(req.ID))
	ds, _ := os.Stat(Dir())
	if st.Mode().Perm() != 0o600 || ds.Mode().Perm() != 0o700 {
		t.Fatalf("modes %v %v", st.Mode().Perm(), ds.Mode().Perm())
	}
}

func TestCheckActions(t *testing.T) {
	isolate(t)
	tab := strings.Repeat("c", 24)
	state := func(prompt string, bp bool) TabLookup {
		return func(_, _, _ string) TabState {
			return TabState{Found: true, Running: true, Origin: "owner", Prompt: prompt, BracketedPaste: bp}
		}
	}
	verdict := func(v string) func(string, string) Verdict {
		return func(_, _ string) Verdict { return Verdict{Verdict: v, Entry: "Bash(x:*)", Source: "floor"} }
	}
	cases := []struct {
		name    string
		text    string
		source  string
		tab     string
		look    TabLookup
		verdict string
		want    string
		reason  string
	}{
		{"single allowed at prompt runs", "go test ./...", "chat", tab, state(PromptAt, false), "allow", ActionRun, ""},
		{"dollar prefix is normalized", "$ go test", "chat", tab, state(PromptAt, false), "allow", ActionRun, ""},
		{"saved source runs", "go test", "saved", tab, state(PromptAt, false), "allow", ActionRun, ""},
		{"repo source pastes", "go test", "repo", tab, state(PromptAt, false), "allow", ActionPaste, ReasonSourceRepo},
		{"policy ask pastes", "npm publish", "chat", tab, state(PromptAt, false), "ask", ActionPaste, ReasonPolicyAsk},
		{"policy deny blocks", "git push", "chat", tab, state(PromptAt, false), "deny", ActionBlocked, ReasonPolicyDeny},
		{"command running pastes", "ls", "chat", tab, state(PromptRunning, false), "allow", ActionPaste, ReasonNotAtPrompt},
		{"prompt unknown pastes", "ls", "chat", tab, state(PromptUnknown, false), "allow", ActionPaste, ReasonNotAtPrompt},
		{"no tab pastes", "ls", "chat", "", nil, "allow", ActionPaste, ReasonNotAtPrompt},
		{"tab gone blocks", "ls", "chat", tab, func(_, _, _ string) TabState { return TabState{} }, "allow", ActionBlocked, ReasonTabGone},
		{"multiline with bracketed paste pastes", "ls\npwd", "chat", tab, state(PromptAt, true), "allow", ActionPaste, ReasonMultiline},
		{"multiline without bracketed paste blocks", "ls\npwd", "chat", tab, state(PromptAt, false), "allow", ActionBlocked, ReasonMultiline},
		{"multiline with no tab blocks", "ls\npwd", "chat", "", nil, "allow", ActionBlocked, ReasonMultiline},
		{"control character blocks", "ls\x1b[201~rm -rf x", "chat", tab, state(PromptAt, true), "allow", ActionBlocked, ReasonControlChars},
		{"bidi blocks", "ls " + string(rune(0x202e)) + "", "chat", tab, state(PromptAt, false), "allow", ActionBlocked, ReasonControlChars},
		{"too long blocks", strings.Repeat("a", 2049), "chat", tab, state(PromptAt, false), "allow", ActionBlocked, ReasonTooLong},
		{"bad tab id blocks", "ls", "chat", "../x", state(PromptAt, false), "allow", ActionBlocked, ReasonTabGone},
	}
	for _, c := range cases {
		d := testDeps(nil)
		d.Judge = verdict(c.verdict)
		if c.look != nil {
			d.Tab = c.look
		}
		got := Check(CheckInput{Project: "App", Root: "/tmp/app", Text: c.text, Source: c.source, Tab: c.tab}, d)
		if got.Action != c.want {
			t.Errorf("%s: action %s (%v), want %s", c.name, got.Action, got.Reasons, c.want)
			continue
		}
		if c.reason != "" && !contains(got.Reasons, c.reason) {
			t.Errorf("%s: reasons %v lack %s", c.name, got.Reasons, c.reason)
		}
		if c.want == ActionRun && len(got.Reasons) != 0 {
			t.Errorf("%s: run with reasons %v", c.name, got.Reasons)
		}
		for _, r := range got.Reasons {
			if !contains(termshare.CheckReasons, r) {
				t.Errorf("%s: reason %q is not in terminal_check_reasons", c.name, r)
			}
		}
		if got.Reasons == nil {
			t.Errorf("%s: reasons must encode as [] not null", c.name)
		}
	}
}

func contains(l []string, s string) bool {
	for _, v := range l {
		if v == s {
			return true
		}
	}
	return false
}

func TestCheckRevalidatesForgedRequest(t *testing.T) {
	isolate(t)
	d := testDeps(nil)
	d.Judge = Judge // real floor
	now := t0
	forge := func(mut func(*Request)) *Request {
		r := &Request{SchemaVersion: 1, ID: "tr-" + strings.Repeat("a", 24), Kind: "run", Project: "App",
			WorkingDirectory: "/tmp/elsewhere", Label: "x", Text: "ls", Policy: Verdict{Verdict: "allow"},
			Requester: Requester{Verified: true}, AccessMode: "full",
			CreatedAt: now.Format(time.RFC3339), ExpiresAt: now.Add(TTL).Format(time.RFC3339)}
		mut(r)
		return r
	}
	// The file claims policy allow; the live policy says deny.
	got := CheckRequest(forge(func(r *Request) { r.Text = "git push origin main" }), "App", "/tmp/app", false, d)
	if got.Action != ActionBlocked || !contains(got.Reasons, ReasonPolicyDeny) || got.AutoAllowEligible {
		t.Fatalf("deny not caught: %+v", got)
	}
	for name, mut := range map[string]func(*Request){
		"control":       func(r *Request) { r.Text = "ls\x1b[2J" },
		"multiline":     func(r *Request) { r.Text = "ls\nrm -rf x" },
		"bad id":        func(r *Request) { r.ID = "../../x" },
		"bad kind":      func(r *Request) { r.Kind = "exec" },
		"other project": func(r *Request) { r.Project = "Other" },
		"no label":      func(r *Request) { r.Label = "" },
		"expired":       func(r *Request) { r.ExpiresAt = now.Add(-time.Minute).Format(time.RFC3339) },
		"bidi label":    func(r *Request) { r.Label = "a" + string(rune(0x202e)) + "b" },
	} {
		if got := CheckRequest(forge(mut), "App", "/tmp/app", false, d); got.Action != ActionBlocked || got.AutoAllowEligible {
			t.Errorf("%s: %+v", name, got)
		}
	}
	// The honest request: run, eligible (the app still verifies the requester).
	ok := CheckRequest(forge(func(*Request) {}), "App", "/tmp/app", false, d)
	if ok.Action != ActionRun || !ok.AutoAllowEligible {
		t.Fatalf("honest request: %+v", ok)
	}
	// A restricted project never auto-allows; a policy ask never auto-allows.
	if got := CheckRequest(forge(func(*Request) {}), "App", "/tmp/app", true, d); got.AutoAllowEligible {
		t.Fatalf("restricted eligible: %+v", got)
	}
	d.Judge = func(_, _ string) Verdict {
		return Verdict{Verdict: "ask", Entry: "Bash(npm publish:*)", Source: "global"}
	}
	if got := CheckRequest(forge(func(*Request) {}), "App", "/tmp/app", false, d); got.Action != ActionRun || got.AutoAllowEligible {
		t.Fatalf("ask eligible: %+v", got)
	}
	// Type into an owner tab is never eligible; into an agent tab at a prompt it is.
	d.Judge = func(_, _ string) Verdict { return Verdict{Verdict: "allow"} }
	tab := strings.Repeat("d", 24)
	typed := func(r *Request) { r.Kind, r.Tab, r.Label = "type", tab, "" }
	d.Tab = func(_, _, _ string) TabState {
		return TabState{Found: true, Running: true, Shared: true, Origin: "owner", Prompt: PromptAt}
	}
	if got := CheckRequest(forge(typed), "App", "/tmp/app", false, d); got.Action != ActionRun || got.AutoAllowEligible {
		t.Fatalf("owner tab: %+v", got)
	}
	d.Tab = func(_, _, _ string) TabState {
		return TabState{Found: true, Running: true, Shared: true, Origin: "agent", Prompt: PromptAt}
	}
	if got := CheckRequest(forge(typed), "App", "/tmp/app", false, d); got.Action != ActionRun || !got.AutoAllowEligible {
		t.Fatalf("agent tab: %+v", got)
	}
	d.Tab = func(_, _, _ string) TabState {
		return TabState{Found: true, Running: true, Shared: false, Origin: "owner", Prompt: PromptAt}
	}
	if got := CheckRequest(forge(typed), "App", "/tmp/app", false, d); got.Action != ActionBlocked || !contains(got.Reasons, ReasonNotShared) {
		t.Fatalf("unshared tab: %+v", got)
	}
}

func TestVerifiedOnlyWithLedgerMatch(t *testing.T) {
	isolate(t)
	chat := "/Users/o/go/bin/commandem chat --agent claude --mode full App"
	tbl := tableOf("/bin/zsh", "claude", chat)
	proxy := tbl[80]
	if proxy.Command != chat {
		t.Fatalf("fixture: %+v", proxy)
	}
	row := LedgerRow{PID: 80, Lstart: proxy.Lstart, Project: "App"}
	prepare := func(rows []LedgerRow, project string) *Request {
		d := testDeps(tbl)
		d.Ledger = func() []LedgerRow { return rows }
		in := runInput("ls")
		in.Project = project
		req, r := Prepare(in, d)
		if r != nil {
			t.Fatal(r)
		}
		return req
	}
	req := prepare([]LedgerRow{row}, "App")
	if !req.Requester.Verified || req.AccessMode != "full" || req.Requester.ProxyPID != 80 || req.Requester.ProxyLstart != proxy.Lstart {
		t.Fatalf("matching row: %+v", req.Requester)
	}
	for name, rows := range map[string][]LedgerRow{
		"no ledger":     nil,
		"wrong pid":     {{PID: 81, Lstart: proxy.Lstart, Project: "App"}},
		"wrong lstart":  {{PID: 80, Lstart: "Tue Nov 25 10:59:00 2026", Project: "App"}},
		"wrong project": {{PID: 80, Lstart: proxy.Lstart, Project: "Other"}},
	} {
		if prepare(rows, "App").Requester.Verified {
			t.Errorf("%s verified", name)
		}
	}
	// The claimed environment never verifies anything: no proxy ancestor.
	d := testDeps(tableOf("/bin/zsh"))
	d.Ledger = func() []LedgerRow { return []LedgerRow{row} }
	d.Agent, d.Lane, d.ChatProj = "claude", "lane", "App"
	req, _ = Prepare(runInput("ls"), d)
	if req.Requester.Verified || req.AccessMode != "none" {
		t.Fatalf("env claim verified: %+v", req)
	}
}

func TestParseTable(t *testing.T) {
	out := "  1     0 Mon Nov 24 08:00:00 2026 /sbin/launchd\n 90  1 Tue Nov  5 09:00:01 2026 /Users/o/go/bin/commandem chat --mode ask App\nbad line\n"
	tbl := ParseTable(out)
	if len(tbl) != 2 || tbl[90].Lstart != "Tue Nov 5 09:00:01 2026" || !strings.HasSuffix(tbl[90].Command, "chat --mode ask App") {
		t.Fatalf("%+v", tbl)
	}
}

func TestStageRefusesNewerSchemaAndQuarantinesCorrupt(t *testing.T) {
	isolate(t)
	if err := os.MkdirAll(Dir(), 0o700); err != nil {
		t.Fatal(err)
	}
	id := "tr-" + strings.Repeat("b", 24)
	if err := os.WriteFile(requestPath(id), []byte(`{"schema_version":9,"id":"`+id+`"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(id); err == nil {
		t.Fatal("newer schema read")
	}
	bad := "tr-" + strings.Repeat("c", 24)
	_ = os.WriteFile(requestPath(bad), []byte("{"), 0o600)
	if _, err := Load(bad); err == nil {
		t.Fatal("corrupt read")
	}
	if _, err := os.Stat(requestPath(bad) + ".corrupt"); err != nil {
		t.Fatalf("not quarantined: %v", err)
	}
	if _, err := Load("../../x"); err == nil {
		t.Fatal("bad id accepted")
	}
}

func TestPruneDropsOldResolved(t *testing.T) {
	isolate(t)
	d := testDeps(tableOf("/bin/zsh"))
	req, _ := Prepare(runInput("ls"), d)
	if r := Stage(req, t0, false); r != nil {
		t.Fatal(r)
	}
	writeOutcome(t, req.ID, "denied", t0.Add(time.Minute))
	later := t0.Add(26 * time.Hour)
	d2 := testDeps(tableOf("/bin/zsh"))
	d2.Lane = "other"
	d2.NewID = newID
	next, _ := Prepare(runInput("ls"), d2)
	if r := Stage(next, later, false); r != nil {
		t.Fatal(r)
	}
	if _, err := os.Stat(requestPath(req.ID)); !os.IsNotExist(err) {
		t.Fatalf("old resolved request kept: %v", err)
	}
	if _, err := os.Stat(outcomePath(req.ID)); !os.IsNotExist(err) {
		t.Fatalf("old outcome kept: %v", err)
	}
}

func TestPromptFromMarks(t *testing.T) {
	dir := t.TempDir()
	write := func(rows ...string) string {
		p := filepath.Join(dir, "m")
		_ = os.WriteFile(p, []byte("#commandem-marks\t1\n"+strings.Join(rows, "\n")+"\n"), 0o600)
		return p
	}
	for want, rows := range map[string][]string{
		PromptAt:      {"A\t1", "B\t2"},
		PromptRunning: {"A\t1", "B\t2", "C\t3\t/x\tls"},
		PromptUnknown: {"A\t1", "C\t3\t/x\tls", "D\t4\t0"},
	} {
		if got := promptFromMarks(write(rows...)); got != want {
			t.Errorf("%v: %s want %s", rows, got, want)
		}
	}
	if promptFromMarks(filepath.Join(dir, "none")) != PromptUnknown {
		t.Error("missing file must be unknown")
	}
}

// No Go code anywhere may type into a terminal.
func TestNoStuffCommandInTermreq(t *testing.T) {
	ents, _ := os.ReadDir(".")
	for _, e := range ents {
		if strings.HasSuffix(e.Name(), "_test.go") || !strings.HasSuffix(e.Name(), ".go") {
			continue
		}
		raw, _ := os.ReadFile(e.Name())
		if strings.Contains(string(raw), `"stuff"`) || strings.Contains(string(raw), "-X stuff") {
			t.Errorf("%s writes keystrokes", e.Name())
		}
	}
}
