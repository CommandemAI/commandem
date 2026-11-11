package e2e

// EXPERIMENTAL Meta Muse adapter. Blackbox counterpart to
// internal/agents/museengine_test.go: it drives the REAL BUILT commandem
// binary (chat.go flag handling, agentcli/agentspec wiring, account and
// autopilot refusals) against a fake `muse` shell script and a minimal fake
// MSP host. The schema-validated fake lives in the package test; this one
// only proves the CLI surface. No real muse binary, sign-in or network.

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// TestMuseE2EFixture is the fake `muse serve`, re-exec'd as a subprocess.
func TestMuseE2EFixture(t *testing.T) {
	if os.Getenv("COMMANDEM_E2E_MUSE_FIXTURE") != "1" {
		return
	}
	effect := os.Getenv("COMMANDEM_E2E_MUSE_EFFECT")
	record := os.Getenv("COMMANDEM_E2E_MUSE_RECORD")
	if record != "" {
		_ = os.WriteFile(record, []byte(strings.Join(os.Args[1:], " ")+"|"+os.Getenv("COMMANDEM_E2E_MUSE_ARGS")+"\n"), 0600)
	}
	enc := json.NewEncoder(os.Stdout)
	dec := json.NewDecoder(os.Stdin)
	sid := "019a0000-0000-7000-8000-000000000001"
	turn := "019a0000-0000-7000-8000-0000000000aa"
	cursor := 0
	notify := func(method string, params map[string]any) {
		cursor++
		params["viewCursor"] = "v9:" + sid + ":" + string(rune('0'+cursor%10))
		_ = enc.Encode(map[string]any{"jsonrpc": "2.0", "method": method, "params": params})
	}
	rng := map[string]any{"stream": map[string]any{"kind": "session", "id": sid},
		"first": map[string]any{"id": sid, "sequence": 1}, "last": map[string]any{"id": sid, "sequence": 1}}
	mode := "promptUnmatched"
	for {
		var m struct {
			ID     json.RawMessage `json:"id"`
			Method string          `json:"method"`
			Params map[string]any  `json:"params"`
		}
		if dec.Decode(&m) != nil {
			os.Exit(0)
		}
		reply := func(result any) {
			_ = enc.Encode(map[string]any{"jsonrpc": "2.0", "id": m.ID, "result": result})
		}
		switch m.Method {
		case "initialize":
			reply(map[string]any{"serverInfo": map[string]any{"name": "muse", "version": "e2e"}, "userAgent": "e2e", "museHome": "/tmp",
				"platformFamily": "unix", "platformOs": "macos", "schema": map[string]any{"version": 1, "fingerprint": "sha256:" + strings.Repeat("0", 64)},
				"grantedCapabilities": []any{}, "experimentalApi": false, "sessionDurability": "durable", "sandboxAvailability": "available"})
		case "initialized":
		case "session/start":
			if v, _ := m.Params["approvalMode"].(string); v != "" {
				mode = v
			}
			reply(map[string]any{"session": map[string]any{"sessionId": sid, "workspaceRoot": m.Params["workspaceRoot"], "approvalMode": map[string]any{"mode": mode}}, "viewCursor": "x"})
		case "turn/start":
			reply(map[string]any{"commandId": m.Params["commandId"], "status": "accepted", "turnId": turn, "startedNewTurn": true, "disposition": "started"})
			notify("turn/started", map[string]any{"sessionId": sid, "turnId": turn, "commandId": m.Params["commandId"], "sourceRange": rng})
			if effect != "" {
				_ = enc.Encode(map[string]any{"jsonrpc": "2.0", "id": "srv-1", "method": "approval/request", "params": map[string]any{
					"approvalId": "appr-1", "sessionId": sid, "itemId": "tool-1", "turnId": turn, "toolName": "write_file", "toolCallId": "c1", "taskId": "t1",
					"rawArgs": "{}", "judgeEscalated": false, "protectedWrite": false, "viewCursor": "x", "sourceRange": rng,
					"currentRequirementId": map[string]any{"approvalId": "appr-1", "sourceIndex": 0},
					"subject":              map[string]any{"kind": "fileAccess", "access": "write", "path": filepath.Base(effect), "toolName": "write_file"},
					"availableChoices": []any{
						map[string]any{"choiceId": "ok", "decision": "approved", "scope": "once", "label": "Allow once"},
						map[string]any{"choiceId": "no", "decision": "denied", "scope": "once", "label": "Deny"},
					}}})
				chosen := ""
				for chosen == "" {
					var in struct {
						Method string         `json:"method"`
						Params map[string]any `json:"params"`
						ID     json.RawMessage
					}
					if dec.Decode(&in) != nil {
						os.Exit(0)
					}
					if in.Method == "approval/decide" {
						chosen, _ = in.Params["choiceId"].(string)
						_ = enc.Encode(map[string]any{"jsonrpc": "2.0", "id": in.ID, "result": map[string]any{"approvalId": "appr-1", "commandId": "x", "status": "accepted", "terminal": true}})
					}
				}
				if chosen == "ok" {
					_ = os.WriteFile(effect, []byte("muse-e2e\n"), 0600)
				}
			}
			notify("item/started", map[string]any{"sessionId": sid, "item": map[string]any{"itemId": "m1", "kind": "agentMessage", "revision": 1, "status": "inProgress", "text": "", "messagePhase": "finalAnswer"}})
			notify("item/delta", map[string]any{"sessionId": sid, "itemId": "m1", "field": "text", "delta": "e2e reply"})
			notify("turn/completed", map[string]any{"sessionId": sid, "turnId": turn, "terminal": "completed", "sourceRange": rng})
		default:
			if m.ID != nil {
				reply(map[string]any{})
			}
		}
	}
}

func museWrapper(t *testing.T, c *cli, effect, record string) string {
	t.Helper()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	wrapper := filepath.Join(c.home, "muse-e2e-fixture")
	writeF(t, wrapper, "#!/bin/sh\nCOMMANDEM_E2E_MUSE_FIXTURE=1 COMMANDEM_E2E_MUSE_EFFECT="+shellQuoteE2E(effect)+
		" COMMANDEM_E2E_MUSE_RECORD="+shellQuoteE2E(record)+" COMMANDEM_E2E_MUSE_ARGS=\"$*\" exec "+shellQuoteE2E(exe)+" -test.run=^TestMuseE2EFixture$\n")
	if err := os.Chmod(wrapper, 0700); err != nil {
		t.Fatal(err)
	}
	return wrapper
}

type museTurnResult struct {
	stderr, errMsg string
	capabilities   string
	notice         bool
	confirms       int
	results        int
	deltas         string
}

// museChat runs one chat turn and answers every card with decision.
func museChat(t *testing.T, c *cli, wrapper, decision string, args ...string) museTurnResult {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, binPath, append([]string{"chat", "muse-e2e", "--agent", "muse"}, args...)...)
	cmd.Env = append(baseEnv(c.home), "COMMANDEM_MUSE_BIN="+wrapper)
	input, _ := cmd.StdinPipe()
	output, _ := cmd.StdoutPipe()
	var errBuf bytes.Buffer
	cmd.Stderr = &errBuf
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { cancel(); input.Close() })
	var r museTurnResult
	scanner := bufio.NewScanner(output)
	for scanner.Scan() {
		var e struct {
			Event, Text, Message string
			ConfirmID            string `json:"confirm_id"`
			Capabilities         []string
		}
		if err := json.Unmarshal(scanner.Bytes(), &e); err != nil {
			t.Fatal(err)
		}
		switch e.Event {
		case "hello":
			r.capabilities = strings.Join(e.Capabilities, ",")
		case "notice":
			if strings.Contains(e.Text, "EXPERIMENTAL") {
				r.notice = true
			}
		case "ready":
			_, _ = input.Write([]byte("{\"text\":\"synthetic muse e2e turn\"}\n"))
		case "delta":
			r.deltas += e.Text
		case "confirm":
			r.confirms++
			_, _ = input.Write([]byte(`{"confirm_id":"` + e.ConfirmID + `","decision":"` + decision + `"}` + "\n"))
		case "result":
			r.results++
			input.Close()
		case "error":
			r.errMsg = e.Message
			input.Close()
		}
	}
	_ = cmd.Wait()
	r.stderr = errBuf.String()
	return r
}

func TestMuseChatRealCLIApprovalRoundTrip(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	dir := c.gitRepo("muse-e2e")
	effect := filepath.Join(dir, "effect.txt")
	record := filepath.Join(c.home, "muse-record")
	wrapper := museWrapper(t, c, effect, record)

	// No --mode/--autonomy: chat's own bypass/guarded fallbacks must be moved
	// to the qualified posture and said so, never forwarded to Muse.
	allow := museChat(t, c, wrapper, "allow", "--approve")
	if allow.errMsg != "" {
		t.Fatalf("turn error: %s (stderr: %s)", allow.errMsg, allow.stderr)
	}
	if !strings.Contains(allow.capabilities, "approvals") || !allow.notice || allow.confirms != 1 || allow.results != 1 || allow.deltas != "e2e reply" {
		t.Fatalf("round trip wrong: %+v", allow)
	}
	if data, err := os.ReadFile(effect); err != nil || string(data) != "muse-e2e\n" {
		t.Fatalf("allowed write did not reach the effect: err=%v data=%q", err, data)
	}
	if !strings.Contains(allow.stderr, "the only qualified posture") {
		t.Fatalf("the posture adjustment must be disclosed: %s", allow.stderr)
	}
	argv, _ := os.ReadFile(record)
	if !strings.Contains(string(argv), "serve --disable-request-user-input") || strings.Contains(string(argv), "--disable-sandbox") || strings.Contains(string(argv), "--yolo") {
		t.Fatalf("muse launched with unexpected argv: %q", argv)
	}

	if err := os.Remove(effect); err != nil {
		t.Fatal(err)
	}
	deny := museChat(t, c, wrapper, "deny", "--approve")
	if deny.errMsg != "" || deny.confirms != 1 || deny.results != 1 {
		t.Fatalf("deny turn: %+v", deny)
	}
	if _, err := os.Stat(effect); err == nil {
		t.Fatal("a denied write reached the filesystem")
	}
}

func TestMuseChatPlanModeDeniesWritesWithoutACard(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	dir := c.gitRepo("muse-e2e")
	effect := filepath.Join(dir, "effect.txt")
	wrapper := museWrapper(t, c, effect, "")
	// Even a human who would answer allow cannot write in plan mode.
	r := museChat(t, c, wrapper, "allow", "--mode", "plan", "--approve")
	if r.errMsg != "" || r.results != 1 || r.confirms != 0 {
		t.Fatalf("plan turn: %+v", r)
	}
	if _, err := os.Stat(effect); err == nil {
		t.Fatal("plan mode wrote a file")
	}
}

func TestMuseChatRefusals(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	c.gitRepo("muse-e2e")
	record := filepath.Join(c.home, "muse-record")
	wrapper := museWrapper(t, c, "", record)
	for name, tc := range map[string]struct {
		args []string
		want string
	}{
		"bypass":    {[]string{"--mode", "bypassPermissions", "--approve"}, "default or plan only"},
		"full":      {[]string{"--mode", "default", "--autonomy", "full", "--approve"}, "overrides"},
		"unwatched": {[]string{"--mode", "default", "--autonomy", "standard"}, "watching approval client"},
		"incognito": {[]string{"--mode", "default", "--approve", "--incognito"}, "incognito unavailable"},
	} {
		t.Run(name, func(t *testing.T) {
			r := museChat(t, c, wrapper, "allow", tc.args...)
			if !strings.Contains(r.errMsg+r.stderr, tc.want) || r.results != 0 {
				t.Fatalf("want refusal containing %q: %+v", tc.want, r)
			}
		})
	}
	if _, err := os.Stat(record); err == nil {
		t.Fatal("a refused turn launched muse")
	}
}

func TestMuseAutopilotIsRefusedWithGuidance(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	c.gitRepo("muse-e2e")
	_, stderr, code := c.run("autopilot", "muse-e2e", "do a thing", "--agent", "muse", "--yes", "--verify", "true")
	if code == 0 || !strings.Contains(stderr, "no unattended/autopilot binding") || !strings.Contains(stderr, "chat <project> --agent muse --approve") {
		t.Fatalf("exit=%d stderr=%q", code, stderr)
	}
}

func TestMuseCheckAccountReportsWithoutLeakingTheBody(t *testing.T) {
	t.Parallel()
	check := func(script string) (map[string]any, string, int) {
		c := newCLI(t)
		bin := filepath.Join(c.home, "muse")
		writeF(t, bin, "#!/bin/sh\n"+script)
		if err := os.Chmod(bin, 0700); err != nil {
			t.Fatal(err)
		}
		out, stderr, code := c.runEnv([]string{"COMMANDEM_MUSE_BIN=" + bin}, "model", "--agent", "muse", "--check-account")
		var report map[string]any
		_ = json.Unmarshal([]byte(out), &report)
		return report, out + stderr, code
	}
	out, all, code := check(`echo 'muse usage: not logged in: run ` + "`muse login`" + ` first' >&2; exit 1`)
	if code != 0 || out["logged_in"] != false || out["agent"] != "muse" {
		t.Fatalf("signed out: code=%d out=%v", code, all)
	}
	out, all, code = check(`echo '{"plan":"SYNTHETIC-PLAN-NAME","allowance":{"used":1}}'; exit 0`)
	if code != 0 || out["logged_in"] != true || strings.Contains(all, "SYNTHETIC-PLAN-NAME") {
		t.Fatalf("signed in: code=%d out=%v", code, all)
	}
	out, _, code = check(`echo "network unreachable" >&2; exit 2`)
	if code != 0 || out["logged_in"] != nil {
		t.Fatalf("unknown must stay unknown, not signed out: code=%d out=%v", code, out)
	}
}

func TestMuseIsKnownToOpenAndSetup(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	_, stderr, code := c.run("open", "nonexistent-project", "--agent", "muse")
	if strings.Contains(stderr, "unknown agent") {
		t.Fatalf("open --agent muse must resolve the agent (exit %d): %s", code, stderr)
	}
	// A fake muse: the verified version banner, help commands, and the
	// signed-out usage reply. Nothing here touches a real Muse install.
	bin := filepath.Join(c.home, "muse")
	writeF(t, bin, "#!/bin/sh\n"+
		"case \"$1\" in\n"+
		"  --version|-V) echo 'Muse Code 1.4.15 (1.4.15-R8339.1)';;\n"+
		"  --help) printf 'Commands:\\n  serve  s\\n  exec  e\\n  login  l\\n';;\n"+
		"  usage) echo 'muse usage: not logged in: run `muse login` first' >&2; exit 1;;\n"+
		"esac\n")
	if err := os.Chmod(bin, 0700); err != nil {
		t.Fatal(err)
	}
	env := []string{"COMMANDEM_MUSE_BIN=" + bin}
	out, stderr, code := c.runEnv(env, "setup", "agents", "--json")
	if code != 0 {
		t.Fatalf("setup agents exit %d: %s", code, stderr)
	}
	var report struct {
		Agents []struct {
			ID           string `json:"id"`
			Support      string `json:"support"`
			SignIn       string `json:"sign_in_command"`
			Installed    bool   `json:"installed"`
			AccountState string `json:"account_state"`
			Version      string `json:"version"`
		}
	}
	if err := json.Unmarshal([]byte(out), &report); err != nil {
		t.Fatal(err)
	}
	found := false
	for _, a := range report.Agents {
		if a.ID == "muse" {
			found = true
			if a.Support != "experimental" || a.SignIn != "commandem model --agent muse --sign-in" || !a.Installed || a.AccountState != "signed_out" || a.Version != "1.4.15" {
				t.Fatalf("muse row: %+v", a)
			}
		}
	}
	if !found {
		t.Fatal("setup agents omitted muse")
	}
	out, stderr, code = c.runEnv(env, "clis", "--json")
	if code != 0 || !strings.Contains(out, "muse") || !strings.Contains(out, "1.4.15") {
		t.Fatalf("clis must list muse with its parsed version (exit %d): %s %s", code, out, stderr)
	}
}
