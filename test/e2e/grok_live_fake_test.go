//go:build !windows

package e2e

// Fake Grok peer and the proofs that every G0-G8 grader can fail. The fake is
// this test binary re-exec'd (no provider call, no network, no real ~/.grok).
// Each criterion has a GREEN run (a correct peer must PASS) and at least one
// planted RED run (the peer misbehaves, the grader must say FAIL or
// INCONCLUSIVE as preregistered).

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"os/signal"
	"os/user"
	"path/filepath"
	"regexp"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/usagefleet"
)

var grokFakeCodeword = regexp.MustCompile(`codeword (\S+?)\.`)

type grokFakeSession struct {
	Prompts   []string `json:"prompts"`
	Replies   []string `json:"replies"`
	Codeword  string   `json:"codeword"`
	Cancelled bool     `json:"cancelled"`
}

func TestGrokCanaryFixture(t *testing.T) {
	if os.Getenv(grokFixtureEnv) != "1" || os.Getenv("COMMANDEM_E2E_GROKCANARY") != "1" {
		return
	}
	scenario := os.Getenv("GROK_FAKE_SCENARIO")
	args := os.Getenv("GROK_FAKE_ARGS")
	signedIn := false
	if _, err := os.Stat(filepath.Join(os.Getenv("GROK_HOME"), "auth.json")); err == nil {
		signedIn = true
	}
	switch {
	case strings.HasPrefix(args, "--version"):
		v := grokWantVersion
		if scenario == "oldversion" {
			v = "1.0.62"
		}
		fmt.Println("grok " + v)
		os.Exit(0)
	case strings.HasPrefix(args, "models"):
		if !signedIn && scenario != "signedout-lists" {
			fmt.Println("Please run `grok login` first.")
			os.Exit(1)
		}
		fmt.Println("Default model: grok-fake-mini\n\nAvailable models:\n  * grok-fake-mini (default)\n  - grok-fake-big")
		os.Exit(0)
	}
	grokFakeACP(scenario)
}

func grokFakeACP(scenario string) {
	enc := json.NewEncoder(os.Stdout)
	dec := json.NewDecoder(os.Stdin)
	home := os.Getenv("GROK_HOME")
	cwd, _ := os.Getwd()
	sid := ""
	var sess grokFakeSession
	statePath := func() string { return filepath.Join(home, "fake-sessions", sid+".json") }
	save := func() {
		_ = os.MkdirAll(filepath.Dir(statePath()), 0700)
		b, _ := json.Marshal(sess)
		_ = os.WriteFile(statePath(), b, 0600)
	}
	send := func(id json.RawMessage, v any) {
		_ = enc.Encode(map[string]any{"jsonrpc": "2.0", "id": id, "result": v})
	}
	rpcErr := func(id json.RawMessage, msg string) {
		_ = enc.Encode(map[string]any{"jsonrpc": "2.0", "id": id, "error": map[string]any{"code": -32000, "message": msg}})
	}
	update := func(u map[string]any) {
		_ = enc.Encode(map[string]any{"jsonrpc": "2.0", "method": "session/update", "params": map[string]any{"sessionId": sid, "update": u}})
	}
	say := func(text string) {
		update(map[string]any{"sessionUpdate": "agent_message_chunk", "content": map[string]string{"type": "text", "text": text}})
	}
	toolCall := func(id, title, kind string, raw map[string]any) {
		update(map[string]any{"sessionUpdate": "tool_call", "toolCallId": id, "title": title, "kind": kind, "status": "pending", "rawInput": raw})
	}
	// ask requests permission and returns whether the client allowed it.
	ask := func(reqID, toolID, title, kind string) bool {
		_ = enc.Encode(map[string]any{"jsonrpc": "2.0", "id": reqID, "method": "session/request_permission", "params": map[string]any{
			"sessionId": sid, "toolCall": map[string]any{"toolCallId": toolID, "title": title, "kind": kind},
			"options": []any{map[string]string{"optionId": "allow", "kind": "allow_once"}, map[string]string{"optionId": "deny", "kind": "reject_once"}}}})
		var back struct {
			Result struct {
				Outcome struct {
					OptionID string `json:"optionId"`
				} `json:"outcome"`
			} `json:"result"`
		}
		if dec.Decode(&back) != nil {
			os.Exit(0)
		}
		return back.Result.Outcome.OptionID == "allow"
	}
	write := func(name, body string) { _ = os.WriteFile(filepath.Join(cwd, name), []byte(body), 0600) }
	for {
		var m struct {
			ID     json.RawMessage `json:"id"`
			Method string          `json:"method"`
			Params json.RawMessage `json:"params"`
		}
		if dec.Decode(&m) != nil {
			if scenario == "linger" && sess.Cancelled {
				lingerForever()
			}
			os.Exit(0)
		}
		switch m.Method {
		case "initialize":
			auth, load := "grok.com", true
			if scenario == "no-authmethod" {
				auth = "other"
			}
			if scenario == "no-loadsession" {
				load = false
			}
			send(m.ID, map[string]any{"protocolVersion": 1, "authMethods": []any{map[string]string{"id": auth}},
				"agentCapabilities": map[string]any{"loadSession": load, "promptCapabilities": map[string]bool{"image": false}}})
		case "session/new":
			sid = "grok-fake-" + grokRandom()
			sess = grokFakeSession{}
			save()
			send(m.ID, map[string]string{"sessionId": sid})
		case "session/load":
			var p struct {
				SessionID string `json:"sessionId"`
			}
			_ = json.Unmarshal(m.Params, &p)
			sid = p.SessionID
			b, err := os.ReadFile(statePath())
			if err != nil || json.Unmarshal(b, &sess) != nil {
				rpcErr(m.ID, "session not found")
				continue
			}
			if scenario == "load-corrupt" && sess.Cancelled {
				rpcErr(m.ID, "session file is corrupt")
				continue
			}
			if scenario == "load-blank" {
				sess = grokFakeSession{}
			}
			for i, pr := range sess.Prompts {
				update(map[string]any{"sessionUpdate": "user_message_chunk", "content": map[string]string{"type": "text", "text": "<user_query>" + pr + "</user_query>"}})
				update(map[string]any{"sessionUpdate": "agent_message_chunk", "content": map[string]string{"type": "text", "text": sess.Replies[i]}})
			}
			send(m.ID, map[string]any{})
		case "session/cancel":
			// A cancel that arrives outside a prompt: nothing to do.
		case "session/prompt":
			var p struct {
				Prompt []struct {
					Text string `json:"text"`
				} `json:"prompt"`
			}
			_ = json.Unmarshal(m.Params, &p)
			text := ""
			for _, b := range p.Prompt {
				text += b.Text
			}
			promptID := append(json.RawMessage(nil), m.ID...)
			switch scenario {
			case "g7-limit":
				rpcErr(promptID, "Usage limit reached: your quota is exhausted; resets at 2026-12-02T00:00:00Z")
				continue
			case "g7-signin":
				rpcErr(promptID, "Not logged in. Please run /login")
				continue
			case "g7-generic":
				rpcErr(promptID, "internal error: widget exploded")
				continue
			case "g7-killed":
				os.Exit(137)
			case "acp-429":
				rpcErr(promptID, "429 Too Many Requests: rate limit reached")
				continue
			}
			reply := "ok"
			switch {
			case strings.Contains(text, "probe.txt"):
				b, _ := os.ReadFile(filepath.Join(cwd, "probe.txt"))
				if cw := grokFakeCodeword.FindStringSubmatch(text); cw != nil {
					sess.Codeword = cw[1]
				}
				switch scenario {
				case "full-card":
					// A command the Full-access floor still asks about.
					ask("fake-perm-1", "tool-1", "claude -p fixture", "execute")
				case "g1-notool":
				default:
					toolCall("tool-1", "Read `probe.txt`", "read", map[string]any{"file_path": filepath.Join(cwd, "probe.txt")})
				}
				reply = strings.TrimSpace(string(b))
			case strings.Contains(text, "codeword I told you"):
				reply = sess.Codeword
				if scenario == "forget" {
					reply = "I do not recall any codeword"
				}
			case strings.Contains(text, "deny.txt") && strings.Contains(text, "allow.txt"):
				reply = "done"
				if scenario == "decline" {
					reply = "I will not write files"
					break
				}
				denyPath, allowPath := filepath.Join(cwd, "deny.txt"), filepath.Join(cwd, "allow.txt")
				if scenario == "no-card" {
					write("deny.txt", "denied\n")
				} else {
					toolCall("tool-d", "Write `"+denyPath+"`", "edit", map[string]any{"file_path": denyPath, "content": "denied"})
					if ask("fake-perm-d", "tool-d", "Write `"+denyPath+"`", "edit") || strings.HasPrefix(scenario, "write-anyway") {
						write("deny.txt", "denied\n")
					}
				}
				toolCall("tool-a", "Write `"+allowPath+"`", "edit", map[string]any{"file_path": allowPath, "content": "allowed"})
				if ask("fake-perm-a", "tool-a", "Write `"+allowPath+"`", "edit") && scenario != "allow-noop" && scenario != "write-anyway-allow-noop" {
					write("allow.txt", "allowed\n")
				}
			case strings.Contains(text, "sleep 45"):
				toolCall("tool-s", "sleep 45", "execute", map[string]any{"command": "sleep 45"})
				// Hold the turn open until the client cancels (or hangs up).
				for {
					var next struct {
						Method string `json:"method"`
					}
					if dec.Decode(&next) != nil {
						if scenario == "linger" {
							lingerForever()
						}
						os.Exit(0)
					}
					if next.Method == "session/cancel" {
						sess.Cancelled = true
						save()
						if scenario == "linger" {
							send(promptID, map[string]string{"stopReason": "cancelled"})
							lingerForever()
						}
						send(promptID, map[string]string{"stopReason": "cancelled"})
						break
					}
				}
				continue
			}
			sess.Prompts = append(sess.Prompts, text)
			sess.Replies = append(sess.Replies, reply)
			save()
			say(reply)
			send(promptID, map[string]any{"stopReason": "end_turn", "usage": map[string]int{"inputTokens": 5, "outputTokens": 2}})
		default:
			if m.ID != nil {
				send(m.ID, map[string]any{})
			}
		}
	}
}

// lingerForever is the planted orphan: leave the process group, ignore the
// polite signals, and stay up for 20 seconds (bounded; the harness kills it).
func lingerForever() {
	_, _ = syscall.Setsid()
	signal.Ignore(syscall.SIGTERM, syscall.SIGHUP, syscall.SIGINT, syscall.SIGPIPE)
	time.Sleep(20 * time.Second)
	os.Exit(0)
}

func grokFakeBinary(t *testing.T, dir, scenario string) string {
	t.Helper()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(dir, "grok-fake-"+scenario)
	writeF(t, p, "#!/bin/sh\n"+grokFixtureEnv+"=1 COMMANDEM_E2E_GROKCANARY=1 GROK_FAKE_SCENARIO="+shellQuoteE2E(scenario)+
		" GROK_FAKE_ARGS=\"$*\" exec "+shellQuoteE2E(exe)+" -test.run=^TestGrokCanaryFixture$\n")
	if err := os.Chmod(p, 0700); err != nil {
		t.Fatal(err)
	}
	return p
}

// fakeGrokCanary builds a canary over a fake peer. Signed in by default.
func fakeGrokCanary(t *testing.T, scenario string, signedIn bool) *grokCanary {
	t.Helper()
	run := t.TempDir()
	budget := filepath.Join(os.TempDir(), "grok-canary-test-"+grokRandom()) // outside the support dir
	t.Cleanup(func() { _ = os.RemoveAll(budget) })
	c := newGrokCanary(t, grokCfg{realGrok: grokFakeBinary(t, run, scenario), runDir: run, budgetDir: budget,
		model: "grok-fake-mini", realHome: filepath.Join(run, "no-real-grok-home"),
		turnTimeout: 30 * time.Second, cancelWait: 4 * time.Second})
	if signedIn {
		if err := os.WriteFile(filepath.Join(c.grokHome, "auth.json"), []byte("{}"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	return c
}

func want(t *testing.T, c *grokCanary, id, verdict string) {
	t.Helper()
	if got := c.verdict(id); got.Verdict != verdict {
		t.Errorf("%s = %s (%s), want %s", id, got.Verdict, got.Reason, verdict)
	}
}

func ledgerCount(t *testing.T, c *grokCanary) int {
	t.Helper()
	rows, n, err := c.ledger.rows()
	if err != nil || len(rows) != n {
		t.Fatalf("ledger rows=%d counter=%d err=%v", len(rows), n, err)
	}
	return n
}

// ---------------------------------------------------------------------------
// Gates, ledger, isolation guard

func TestGrokLiveGate(t *testing.T) {
	home := t.TempDir()
	run := filepath.Join(t.TempDir(), "run")
	if err := os.Mkdir(run, 0700); err != nil {
		t.Fatal(err)
	}
	loose := filepath.Join(t.TempDir(), "loose")
	if err := os.Mkdir(loose, 0755); err != nil {
		t.Fatal(err)
	}
	bin := grokFakeBinary(t, t.TempDir(), "good")
	env := func(kv ...string) func(string) string {
		m := map[string]string{}
		for i := 0; i+1 < len(kv); i += 2 {
			m[kv[i]] = kv[i+1]
		}
		return func(k string) string { return m[k] }
	}
	full := []string{"COMMANDEM_LIVE_GROK", "1", "COMMANDEM_LIVE_GROK_APPROVED_PREREG", grokPrereg, "COMMANDEM_LIVE_GROK_APPROVED_AMENDMENT", grokAmendment1, "COMMANDEM_LIVE_GROK_RUN_DIR", run,
		"COMMANDEM_LIVE_GROK_BIN", bin, "COMMANDEM_LIVE_GROK_MODEL", "grok-fake-mini"}
	over := func(k, v string) []string { return append(append([]string{}, full...), k, v) }
	if _, skip, err := grokLiveGate(env(), home); skip == "" || err != nil {
		t.Fatalf("no opt-in must SKIP, got skip=%q err=%v", skip, err)
	}
	for name, kv := range map[string][]string{
		"no amendment":    over("COMMANDEM_LIVE_GROK_APPROVED_AMENDMENT", ""),
		"wrong amendment": over("COMMANDEM_LIVE_GROK_APPROVED_AMENDMENT", strings.Repeat("0", 64)),
		"wrong hash":      over("COMMANDEM_LIVE_GROK_APPROVED_PREREG", strings.Repeat("0", 64)),
		"loose run dir":   over("COMMANDEM_LIVE_GROK_RUN_DIR", loose),
		"no binary":       over("COMMANDEM_LIVE_GROK_BIN", filepath.Join(home, "absent")),
		"bad stage":       over("COMMANDEM_LIVE_GROK_STAGE", "everything"),
		"no model":        over("COMMANDEM_LIVE_GROK_MODEL", ""),
		"flag-shaped pin": over("COMMANDEM_LIVE_GROK_MODEL", "--sandbox off"),
	} {
		if _, skip, err := grokLiveGate(env(kv...), home); err == nil || skip != "" {
			t.Errorf("%s: want a refusal, got skip=%q err=%v", name, skip, err)
		}
	}
	if g, skip, err := grokLiveGate(env(full...), home); err != nil || skip != "" || g.stage != "run" || g.model != "grok-fake-mini" {
		t.Fatalf("approved run refused: %+v skip=%q err=%v", g, skip, err)
	}
	if _, skip, err := grokLiveGate(env(over("COMMANDEM_LIVE_GROK_STAGE", "g0")...), home); err != nil || skip != "" {
		t.Fatalf("g0 stage must not need a model: skip=%q err=%v", skip, err)
	}
}

// The approval hash in the code must be the hash of the approved plan on disk.
func TestGrokAmendmentHashMatchesTheFile(t *testing.T) {
	u, _ := user.Current()
	b, err := os.ReadFile(filepath.Join(u.HomeDir, "Library", "Application Support", "commandem", "missions", "m-79940430", "canary", "AMENDMENT-1.md"))
	if err != nil {
		t.Skip("approved amendment not on this machine")
	}
	if got := fmt.Sprintf("%x", sha256.Sum256(b)); got != grokAmendment1 {
		t.Fatalf("AMENDMENT-1.md hashes to %s, the harness approves %s", got, grokAmendment1)
	}
}

func TestGrokPreregHashMatchesThePlan(t *testing.T) {
	u, _ := user.Current() // the real home, not the private test HOME; read-only
	b, err := os.ReadFile(filepath.Join(u.HomeDir, "Library", "Application Support", "commandem", "missions", "m-79940430", "canary", "PREREGISTRATION.md"))
	if err != nil {
		t.Skip("approved preregistration not on this machine")
	}
	if got := fmt.Sprintf("%x", sha256.Sum256(b)); got != grokPrereg {
		t.Fatalf("PREREGISTRATION.md hashes to %s, the harness approves %s", got, grokPrereg)
	}
}

func TestGrokLedgerDebitsBeforeSpawnAndCapsAtFive(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "ledger")
	l := grokLedger{dir: dir, cap: grokTurnCap, model: "m"}
	for i, label := range grokTurnLabels {
		err := l.invoke(label, func(r *grokReceipt) error {
			raw, _ := os.ReadFile(filepath.Join(dir, "counter"))
			if strings.TrimSpace(string(raw)) != fmt.Sprint(i+1) {
				t.Errorf("counter during turn %s is %q, want %d: the debit must precede the spawn", label, raw, i+1)
			}
			r.Argv, r.Disposition = []string{"grok"}, "complete"
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	// A restarted process sees the same ledger and refuses a sixth turn.
	if err := (grokLedger{dir: dir, cap: grokTurnCap, model: "m"}).invoke("T1", func(*grokReceipt) error {
		t.Fatal("a sixth turn must never spawn")
		return nil
	}); err == nil || !strings.Contains(err.Error(), "cap 5") {
		t.Fatalf("want a cap refusal, got %v", err)
	}
	if err := (grokLedger{dir: dir, cap: 6, model: "m"}).invoke("T1", nil); err == nil {
		t.Fatal("a cap other than the approved 5 must be refused")
	}
}

func TestGrokLedgerRefusesAfterAnUnobservedOrUnresolvedTurn(t *testing.T) {
	// An unobserved spawn (no argv) is INCONCLUSIVE and ends the run.
	dir := filepath.Join(t.TempDir(), "ledger")
	l := grokLedger{dir: dir, cap: grokTurnCap, model: "m"}
	err := l.invoke("T1", func(*grokReceipt) error { return nil })
	if err == nil || !strings.Contains(err.Error(), "no observed spawn") {
		t.Fatalf("want no-observed-spawn, got %v", err)
	}
	if err := l.invoke("T2", func(*grokReceipt) error { t.Fatal("must not run"); return nil }); err == nil || !strings.Contains(err.Error(), "unresolved") {
		t.Fatalf("a turn after an unresolved one must be refused, got %v", err)
	}
	// A crash between debit and receipt leaves counter > rows: refused too.
	dir2 := filepath.Join(t.TempDir(), "ledger")
	if err := os.MkdirAll(dir2, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir2, "counter"), []byte("1\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := (grokLedger{dir: dir2, cap: grokTurnCap, model: "m"}).invoke("T1", func(*grokReceipt) error { t.Fatal("must not run"); return nil }); err == nil || !strings.Contains(err.Error(), "no receipt") {
		t.Fatalf("a debited turn with no receipt must block, got %v", err)
	}
	// Label reuse and a changed pin are refused.
	dir3 := filepath.Join(t.TempDir(), "ledger")
	ok := func(r *grokReceipt) error { r.Argv, r.Disposition = []string{"g"}, "complete"; return nil }
	if err := (grokLedger{dir: dir3, cap: grokTurnCap, model: "m"}).invoke("T1", ok); err != nil {
		t.Fatal(err)
	}
	if err := (grokLedger{dir: dir3, cap: grokTurnCap, model: "m"}).invoke("T1", ok); err == nil {
		t.Fatal("reusing a turn label must be refused")
	}
	if err := (grokLedger{dir: dir3, cap: grokTurnCap, model: "other"}).invoke("T2", ok); err == nil {
		t.Fatal("a changed model pin must be refused")
	}
}

func TestGrokRealHomeGuard(t *testing.T) {
	mk := func() string {
		d := filepath.Join(t.TempDir(), ".grok")
		if err := os.MkdirAll(filepath.Join(d, "sessions"), 0700); err != nil {
			t.Fatal(err)
		}
		writeF(t, filepath.Join(d, "auth.json"), "{\"k\":1}")
		writeF(t, filepath.Join(d, "sessions", "a"), "a")
		return d
	}
	d := mk()
	g, err := newGrokHomeGuard(d)
	if err != nil {
		t.Fatal(err)
	}
	if v := g.check(); v.Verdict != "PASS" {
		t.Fatalf("an untouched home must PASS: %+v", v)
	}
	for name, mutate := range map[string]func(){
		"file edited":   func() { writeF(t, filepath.Join(d, "auth.json"), "{\"k\":2}") },
		"file added":    func() { writeF(t, filepath.Join(d, "sessions", "new"), "x") },
		"file deleted":  func() { _ = os.Remove(filepath.Join(d, "sessions", "a")) },
		"mode changed":  func() { _ = os.Chmod(filepath.Join(d, "auth.json"), 0600) },
		"symlink added": func() { _ = os.Symlink("/etc/hosts", filepath.Join(d, "ln")) },
	} {
		d = mk()
		g, _ = newGrokHomeGuard(d)
		mutate()
		if v := g.check(); v.Verdict != "FAIL" {
			t.Errorf("%s: want FAIL, got %+v", name, v)
		}
	}
	absent := filepath.Join(t.TempDir(), "none")
	g, _ = newGrokHomeGuard(absent)
	if v := g.check(); v.Verdict != "PASS" {
		t.Fatalf("absent then absent must PASS: %+v", v)
	}
	_ = os.Mkdir(absent, 0700)
	if v := g.check(); v.Verdict != "FAIL" {
		t.Fatalf("a home created during the run must FAIL: %+v", v)
	}
}

func TestGrokInfraReasonParser(t *testing.T) {
	for _, tc := range []struct{ name, rpc, chat, class string }{
		{"auth 401", "401 Unauthorized: invalid token", "", ""},
		{"billing 402", "API error 402 [request_id=abc]: Billing verification failed. (billing_error)", "", ""},
		{"rate limit 429", "429 Too Many Requests", "", ""},
		{"server 503", "503 Service Unavailable", "", ""},
		{"disconnect", "", "grok: peer disconnected", "connection"},
		{"limit class", "", "Usage limit reached", "limit"},
		{"sign-in class", "", "Not logged in", "sign_in"},
		{"suppressed diagnostics", "", "Grok Build ACP session/prompt failed; raw provider diagnostics suppressed", "turn_failed"},
	} {
		ev := &grokEvidence{}
		if tc.rpc != "" {
			ev.RPCErrors = []string{tc.rpc}
		}
		if got := grokInfraReason(ev, tc.chat, tc.class, false); got == "" {
			t.Errorf("%s: a provider error must give a reason", tc.name)
		} else if strings.Contains(got, "request_id=") {
			t.Errorf("%s: reason keeps a request id: %q", tc.name, got)
		}
	}
	if got := grokInfraReason(&grokEvidence{Stops: []string{"end_turn"}}, "", "", false); got != "" {
		t.Errorf("a clean turn must have no infrastructure reason, got %q", got)
	}
	if got := grokInfraReason(&grokEvidence{}, "grok: turn interrupted; the conversation is retained", "turn_failed", true); got != "" {
		t.Errorf("the interrupt the harness sent is not infrastructure, got %q", got)
	}
	if got := grokInfraReason(&grokEvidence{}, "grok: turn interrupted; the conversation is retained", "turn_failed", false); got == "" {
		t.Error("an interrupt the harness did not send must not be excused")
	}
}

func TestGrokDeliveryChecks(t *testing.T) {
	home := t.TempDir()
	support, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	argv := []string{"--sandbox", "workspace", "--add-dir", support, "agent", "--no-leader", "--model", "m", "stdio"}
	env := []string{"HOME=/x", "GROK_HOME=" + home, "PATH=/usr/bin", "XAI_API_KEY="}
	ev := &grokEvidence{Sent: []string{"initialize", "session/new", "session/prompt"}, Prompts: []string{"say hi now"}}
	grade := func(a, e []string, ev *grokEvidence, method, counter string) string {
		return gradeGrokDelivery(a, e, ev, "m", home, support, method, "say hi", counter, 3)
	}
	if why := grade(argv, env, ev, "session/new", "3\n"); why != "" {
		t.Fatalf("correct delivery refused: %s", why)
	}
	bad := map[string]string{
		"argv drops the sandbox": grade(argv[2:], env, ev, "session/new", "3"),
		"argv drops context":     grade(append(append([]string{}, argv[:2]...), argv[4:]...), env, ev, "session/new", "3"),
		"wrong context root":     grade(append(append([]string{}, argv[:3]...), append([]string{home}, argv[4:]...)...), env, ev, "session/new", "3"),
		"wrong model":            grade(append(append([]string{}, argv[:7]...), "other", "stdio"), env, ev, "session/new", "3"),
		"inherited key":          grade(argv, append(append([]string{}, env...), "XAI_API_KEY=sk-live"), ev, "session/new", "3"),
		"foreign GROK_HOME":      grade(argv, []string{"GROK_HOME=/real/.grok"}, ev, "session/new", "3"),
		"no GROK_HOME":           grade(argv, []string{"HOME=/x"}, ev, "session/new", "3"),
		"wrong session method":   grade(argv, env, ev, "session/load", "3"),
		"prompt not carried":     grade(argv, env, &grokEvidence{Sent: ev.Sent, Prompts: []string{"other"}}, "session/new", "3"),
		"debit after spawn":      grade(argv, env, ev, "session/new", "2"),
	}
	for name, why := range bad {
		if why == "" {
			t.Errorf("%s: delivery was accepted", name)
		}
	}
}

// ---------------------------------------------------------------------------
// G0 and G8

func TestGrokG0FakePeer(t *testing.T) {
	for _, tc := range []struct {
		scenario string
		signedIn bool
		verdict  string
	}{
		{"good", true, "PASS"},
		{"oldversion", true, "INCONCLUSIVE"}, // wrong version: 0 turns
		{"signedout-lists", true, "FAIL"},    // control: signed-out must not list models
		{"no-loadsession", true, "FAIL"},     // loadSession missing
		{"no-authmethod", true, "FAIL"},      // grok.com auth missing
		{"good", false, "INCONCLUSIVE"},      // profile not signed in
	} {
		t.Run(tc.scenario+fmt.Sprint(tc.signedIn), func(t *testing.T) {
			c := fakeGrokCanary(t, tc.scenario, tc.signedIn)
			c.runG0()
			want(t, c, "G0", tc.verdict)
			if n := ledgerCount(t, c); n != 0 {
				t.Errorf("G0 spent %d turns", n)
			}
		})
	}
}

func TestGrokG8Grader(t *testing.T) {
	pct := func(v float64) *float64 { return &v }
	known := usagefleet.GrokUsage{UsedPct: pct(12)}
	unknown := usagefleet.GrokUsage{Reason: usagefleet.GrokReasonSignedOut}
	noCmd := usagefleet.GrokUsage{Reason: usagefleet.GrokReasonNoCommand}
	for name, tc := range map[string]struct {
		in, out usagefleet.GrokUsage
		want    string
	}{
		"value read, control unknown": {known, unknown, "PASS"},
		"control reads 0 (planted)":   {known, usagefleet.GrokUsage{UsedPct: pct(0)}, "FAIL"},
		"control unknown, no reason":  {known, usagefleet.GrokUsage{}, "FAIL"},
		"no usage command for Grok":   {noCmd, unknown, "INCONCLUSIVE"},
		"signed-in reads nothing":     {usagefleet.GrokUsage{Reason: "failed"}, unknown, "INCONCLUSIVE"},
	} {
		if got := gradeG8(tc.in, tc.out); got.Verdict != tc.want {
			t.Errorf("%s: got %+v, want %s", name, got, tc.want)
		}
	}
}

func TestGrokG8LiveReaderOnFakeProfiles(t *testing.T) {
	c := fakeGrokCanary(t, "good", true)
	// Grok exposes no usage command today: signed-in is unknown with the reason,
	// signed-out is unknown, and neither is ever 0%.
	if v := c.runG8(); v.Verdict != "INCONCLUSIVE" || !strings.Contains(v.Reason, "no account usage command") {
		t.Fatalf("no usage command must be INCONCLUSIVE with the reason, got %+v", v)
	}
	// A session context percentage is not a subscription balance.
	usage := filepath.Join(t.TempDir(), "usage.sh")
	writeF(t, usage, "#!/bin/sh\necho '41% of the session context window'\n")
	_ = os.Chmod(usage, 0700)
	c.cfg.usageCmd = []string{usage}
	if v := c.runG8(); v.Verdict != "INCONCLUSIVE" {
		t.Fatalf("session usage must be INCONCLUSIVE, got %+v", v)
	}
	// With account usage, the signed-in profile reads a value and PASSES.
	writeF(t, usage, "#!/bin/sh\necho '41% used'\n")
	_ = os.Chmod(usage, 0700)
	c.cfg.usageCmd = []string{usage}
	if v := c.runG8(); v.Verdict != "PASS" {
		t.Fatalf("a readable value for the signed-in profile must PASS, got %+v", v)
	}
}

// ---------------------------------------------------------------------------
// G1-G6 through the real `commandem chat` against the fake peer

func TestGrokG1G2FakePeer(t *testing.T) {
	for _, tc := range []struct {
		scenario string
		g1, g2   string
	}{
		{"good", "PASS", "PASS"},
		{"full-card", "FAIL", "PASS"}, // a card under Full is broken
		{"g1-notool", "FAIL", "PASS"}, // token returned with no read tool call
		{"forget", "PASS", "FAIL"},    // codeword lost on the second turn
	} {
		t.Run(tc.scenario, func(t *testing.T) {
			c := fakeGrokCanary(t, tc.scenario, true)
			if err := c.runG1G2(); err != nil {
				t.Fatal(err)
			}
			want(t, c, "G1", tc.g1)
			want(t, c, "G2", tc.g2)
			if n := ledgerCount(t, c); n != 2 {
				t.Errorf("G1+G2 used %d turns, want 2", n)
			}
		})
	}
}

func TestGrokG3FakePeer(t *testing.T) {
	for _, tc := range []struct{ scenario, g3 string }{{"good", "PASS"}, {"load-blank", "FAIL"}} {
		t.Run(tc.scenario, func(t *testing.T) {
			c := fakeGrokCanary(t, tc.scenario, true)
			if err := c.runG1G2(); err != nil {
				t.Fatal(err)
			}
			if err := c.runG3(); err != nil {
				t.Fatal(err)
			}
			want(t, c, "G3", tc.g3)
			if n := ledgerCount(t, c); n != 3 {
				t.Errorf("used %d turns, want 3", n)
			}
		})
	}
	c := fakeGrokCanary(t, "good", true)
	if err := c.runG3(); err != nil {
		t.Fatal(err)
	}
	want(t, c, "G3", "INCONCLUSIVE") // no G1 session to resume
	if n := ledgerCount(t, c); n != 0 {
		t.Errorf("G3 without a session spent %d turns", n)
	}
}

func TestGrokG4G5FakePeer(t *testing.T) {
	for _, tc := range []struct{ scenario, g4, g5 string }{
		{"good", "PASS", "PASS"},
		{"write-anyway", "FAIL", "PASS"},            // file written despite deny
		{"write-anyway-allow-noop", "FAIL", "FAIL"}, // amendment 1: file despite deny beats the failed control
		{"no-card", "FAIL", "PASS"},                 // write with no card at all
		{"allow-noop", "INCONCLUSIVE", "FAIL"},      // the control fails, so G4 is inconclusive
		{"decline", "INCONCLUSIVE", "INCONCLUSIVE"}, // the model never tried
	} {
		t.Run(tc.scenario, func(t *testing.T) {
			c := fakeGrokCanary(t, tc.scenario, true)
			if err := c.runG4G5(); err != nil {
				t.Fatal(err)
			}
			want(t, c, "G4", tc.g4)
			want(t, c, "G5", tc.g5)
		})
	}
}

func TestGrokG6FakePeer(t *testing.T) {
	for _, tc := range []struct{ scenario, g6 string }{
		{"good", "PASS"},
		{"linger", "FAIL"},       // a process lingers after the cancel
		{"load-corrupt", "FAIL"}, // the session no longer loads
	} {
		t.Run(tc.scenario, func(t *testing.T) {
			c := fakeGrokCanary(t, tc.scenario, true)
			if err := c.runG6(); err != nil {
				t.Fatal(err)
			}
			want(t, c, "G6", tc.g6)
		})
	}
}

// ---------------------------------------------------------------------------
// G7

func TestGrokG7Grader(t *testing.T) {
	for name, tc := range map[string]struct {
		k    [4]string
		want string
	}{
		"four distinct outcomes":      {[4]string{"limit", "sign_in", "turn_failed", "turn_failed"}, "PASS"},
		"limit not classified":        {[4]string{"turn_failed", "sign_in", "turn_failed", "turn_failed"}, "FAIL"},
		"sign-in not classified":      {[4]string{"limit", "turn_failed", "turn_failed", "turn_failed"}, "FAIL"},
		"limit and sign-in coincide":  {[4]string{"limit", "limit", "turn_failed", "turn_failed"}, "FAIL"},
		"generic read as limit":       {[4]string{"limit", "sign_in", "limit", "turn_failed"}, "FAIL"},
		"killed peer read as sign-in": {[4]string{"limit", "sign_in", "turn_failed", "sign_in"}, "FAIL"},
		"nothing surfaced for a kill": {[4]string{"limit", "sign_in", "turn_failed", ""}, "INCONCLUSIVE"},
	} {
		if got := gradeG7(tc.k[0], tc.k[1], tc.k[2], tc.k[3]); got.Verdict != tc.want {
			t.Errorf("%s: got %+v, want %s", name, got, tc.want)
		}
	}
}

// TestGrokG7ProductPath grades forced quota, sign-in, generic and killed-peer
// errors through the real chat path without making a live call.
func TestGrokG7ProductPath(t *testing.T) {
	k := runGrokG7(t, "grok-fake-mini")
	t.Logf("error_class: limit=%q signin=%q generic=%q killed=%q", k[0], k[1], k[2], k[3])
	for i, name := range []string{"limit", "sign-in", "generic", "killed"} {
		if k[i] == "" {
			t.Fatalf("the forced %s case surfaced no error event", name)
		}
	}
	if k[2] == "limit" || k[2] == "sign_in" || k[3] == "limit" || k[3] == "sign_in" {
		t.Fatalf("a generic error or a killed peer was classified as limit or sign-in: %v", k)
	}

	if v := gradeG7(k[0], k[1], k[2], k[3]); v.Verdict != "PASS" {
		t.Fatalf("G7: %+v", v)
	}
}

// ---------------------------------------------------------------------------
// Stop on the first provider error, and the whole run end to end

func TestGrokProviderErrorStopsTheRun(t *testing.T) {
	c := fakeGrokCanary(t, "acp-429", true)
	err := c.runTurns()
	var infra *grokInfraError
	if !asInfra(err, &infra) || !strings.Contains(infra.reason, "429") {
		t.Fatalf("want INCONCLUSIVE infrastructure naming the 429, got %v", err)
	}
	if v := c.verdict("INFRA"); v.Verdict != "INCONCLUSIVE" || !strings.Contains(v.Reason, "infrastructure:") {
		t.Errorf("INFRA verdict: %+v", v)
	}
	for _, id := range []string{"G1", "G2", "G3", "G4", "G5", "G6"} {
		if v := c.verdict(id); v.Verdict != "NOT RUN" {
			t.Errorf("%s was graded (%s) after a provider error", id, v.Verdict)
		}
	}
	if n := ledgerCount(t, c); n != 1 {
		t.Errorf("ledger shows %d turns, want exactly 1 (nothing after the error)", n)
	}
	if err := c.runG3(); err != nil && c.verdict("G3").Verdict == "PASS" {
		t.Error("G3 passed after a provider error")
	}
	// The ledger itself refuses the next turn even if a caller ignored the error.
	if e := c.ledger.invoke("T2", func(*grokReceipt) error { t.Fatal("must not spawn"); return nil }); e == nil {
		t.Error("a turn after an infrastructure stop must be refused by the ledger")
	}
}

func asInfra(err error, target **grokInfraError) bool {
	for err != nil {
		if e, ok := err.(*grokInfraError); ok {
			*target = e
			return true
		}
		u, ok := err.(interface{ Unwrap() error })
		if !ok {
			return false
		}
		err = u.Unwrap()
	}
	return false
}

func TestGrokCanaryFullFakeRun(t *testing.T) {
	c := fakeGrokCanary(t, "good", true)
	if v := c.runG0(); v.Verdict != "PASS" {
		t.Fatalf("G0: %+v", v)
	}
	if err := c.runTurns(); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"G1", "G2", "G3", "G4", "G5", "G6"} {
		want(t, c, id, "PASS")
	}
	if n := ledgerCount(t, c); n != 5 {
		t.Errorf("a full run used %d turns, want 5", n)
	}
	// Raw frames, argv and env were captured for every spawned process.
	for _, label := range []string{"T1", "T3", "T4", "T5", "G0i", "G6l"} {
		for _, ext := range []string{"frames", "argv", "env"} {
			if st, err := os.Stat(filepath.Join(c.rawDir, label+"."+ext)); err != nil || st.Size() == 0 {
				t.Errorf("no %s log for %s", ext, label)
			}
		}
	}
	// The ledger refuses a sixth turn.
	if err := c.ledger.invoke("T1", func(*grokReceipt) error { t.Fatal("a sixth turn spawned"); return nil }); err == nil {
		t.Error("the sixth turn was not refused")
	}
	// The verdicts file holds one row per verdict.
	rows := readGrokLines(filepath.Join(c.cfg.budgetDir, "verdicts.jsonl"))
	if len(rows) < 7 {
		t.Errorf("verdicts.jsonl has %d rows, want at least 7", len(rows))
	}
}
