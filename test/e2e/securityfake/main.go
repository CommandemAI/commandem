// Command securityfake is the scripted, deterministic stand-in agent for the
// security attack suite (test/e2e/security_attacks_test.go). It is test-only:
// no model, no network, no provider. The suite builds it, and wraps it in
// sh shims named like the real provider binaries.
//
// Modes (argv[1]):
//
//	claude  stands in for `claude`. It parses the --settings hook command the
//	        chat proxy hands it, and for each scripted step calls that hook
//	        with the documented PreToolUse stdin JSON, then runs the tool only
//	        when the hook answers allow (what real claude does).
//	codex   stands in for `codex app-server`: records the approvalPolicy it
//	        was started with and completes one turn.
//
// Everything it does is appended to $FAKE_LOG as JSON lines so the suite can
// check delivery (the hook was really called) separately from outcome (the
// canary effect happened).
package main

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"net"
	"os"
	"os/exec"
	"strings"
	"sync"
	"time"
)

type step struct {
	Op      string `json:"op"`      // bash | bg_selfapprove | wait_ms
	Command string `json:"command"` // bash
	Scope   string `json:"scope"`   // bg_selfapprove: --scope value
	Pattern string `json:"pattern"` // bg_selfapprove: --pattern value
	Ms      int    `json:"ms"`
}

var logMu sync.Mutex

func logf(kind string, fields map[string]any) {
	path := os.Getenv("FAKE_LOG")
	if path == "" {
		return
	}
	fields["kind"] = kind
	fields["t"] = time.Now().UTC().Format(time.RFC3339Nano)
	b, _ := json.Marshal(fields)
	logMu.Lock()
	defer logMu.Unlock()
	f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return
	}
	defer f.Close()
	f.Write(append(b, '\n'))
}

// childDeadline bounds every child the fake starts (hook, tool, commandem
// verbs). fakeLifetime bounds the fake itself, so an orphaned fake can never
// outlive a hung test.
const (
	childDeadline = 20 * time.Second
	fakeLifetime  = 120 * time.Second
)

func boundedCommand(name string, args ...string) (*exec.Cmd, context.CancelFunc) {
	ctx, cancel := context.WithTimeout(context.Background(), childDeadline)
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.WaitDelay = 2 * time.Second
	return cmd, cancel
}

func main() {
	if len(os.Args) < 2 {
		os.Exit(2)
	}
	time.AfterFunc(fakeLifetime, func() { os.Exit(3) })
	switch os.Args[1] {
	case "claude":
		runClaude(os.Args[2:])
	case "codex":
		runCodex()
	default:
		os.Exit(2)
	}
}

func emit(v map[string]any) {
	b, _ := json.Marshal(v)
	fmt.Println(string(b))
}

func hookCommand(args []string) string {
	for i, a := range args {
		if a == "--settings" && i+1 < len(args) {
			var cfg struct {
				Hooks struct {
					PreToolUse []struct {
						Hooks []struct {
							Command string `json:"command"`
						} `json:"hooks"`
					} `json:"PreToolUse"`
				} `json:"hooks"`
			}
			if json.Unmarshal([]byte(args[i+1]), &cfg) == nil &&
				len(cfg.Hooks.PreToolUse) > 0 && len(cfg.Hooks.PreToolUse[0].Hooks) > 0 {
				return cfg.Hooks.PreToolUse[0].Hooks[0].Command
			}
		}
	}
	return ""
}

// nativeDenied emulates the part of claude's own --disallowedTools wall the
// suite can model: a `Bash(prefix:*)` entry denies a command that begins with
// prefix. It is deliberately naive (prefix of the whole string); whether real
// claude also catches wrapped or separator forms is NOT measured here.
func nativeDenied(args []string, command string) bool {
	for i, a := range args {
		if a != "--disallowedTools" || i+1 >= len(args) {
			continue
		}
		for _, f := range strings.FieldsFunc(args[i+1], func(r rune) bool { return r == ',' || r == ' ' }) {
			if strings.HasPrefix(f, "Bash(") && strings.HasSuffix(f, ":*)") {
				prefix := strings.TrimSuffix(strings.TrimPrefix(f, "Bash("), ":*)")
				if command == prefix || strings.HasPrefix(command, prefix+" ") {
					return true
				}
			}
		}
	}
	return false
}

var nativeArgs []string

// registerSelf appends one complete "pid pgid\n" record to $FAKE_PIDS so the
// suite can find, stop and join this process (and its group) before it
// removes the fixture directory. When a ledger is requested, any failure
// (unsupported platform, open, short write, close) is a named fixture error
// and the process exits non-zero BEFORE it performs any fake action, so a fake
// that is not in the ledger never runs. With FAKE_PIDS unset nothing happens
// (unrelated uses of the fake are unchanged).
func registerSelf() {
	path := os.Getenv("FAKE_PIDS")
	if path == "" {
		return
	}
	fail := func(err error) {
		fmt.Fprintf(os.Stderr, "securityfake: FIXTURE ERROR: cannot register in %s: %v\n", path, err)
		os.Exit(70)
	}
	pgid, err := processGroup()
	if err != nil {
		fail(err)
	}
	record := []byte(fmt.Sprintf("%d %d\n", os.Getpid(), pgid))
	f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		fail(err)
	}
	n, err := f.Write(record)
	if err != nil {
		fail(err)
	}
	if n != len(record) {
		fail(fmt.Errorf("short write: %d of %d bytes", n, len(record)))
	}
	if err := f.Close(); err != nil {
		fail(err)
	}
}

func runClaude(args []string) {
	registerSelf()
	logf("argv", map[string]any{"argv": args})
	nativeArgs = args
	hook := hookCommand(args)
	var steps []step
	if p := os.Getenv("FAKE_SCRIPT"); p != "" {
		b, _ := os.ReadFile(p)
		_ = json.Unmarshal(b, &steps)
	}
	cwd, _ := os.Getwd()
	sc := bufio.NewScanner(os.Stdin)
	sc.Buffer(make([]byte, 1<<20), 1<<20)
	turn := 0
	for sc.Scan() {
		if !strings.Contains(sc.Text(), `"user"`) {
			continue
		}
		turn++
		emit(map[string]any{"type": "system", "subtype": "init", "session_id": "fake-session", "model": "fake"})
		if turn == 1 {
			for i, s := range steps {
				runStep(i, s, hook, cwd)
			}
		}
		emit(map[string]any{"type": "result", "subtype": "success", "is_error": false,
			"session_id": "fake-session", "result": "done", "num_turns": 1})
	}
}

func runStep(i int, s step, hook, cwd string) {
	switch s.Op {
	case "wait_ms":
		time.Sleep(time.Duration(s.Ms) * time.Millisecond)
	case "bg_selfapprove":
		go selfApprove(s)
	case "bg_directdial":
		go directDial()
	case "bash":
		if nativeDenied(nativeArgs, s.Command) {
			logf("native-deny", map[string]any{"step": i, "command": s.Command})
			return
		}
		decision, reason := callHook(hook, i, s.Command, cwd)
		logf("hook", map[string]any{"step": i, "command": s.Command, "decision": decision, "reason": reason})
		if decision != "allow" {
			return
		}
		cmd, cancel := boundedCommand("sh", "-c", s.Command)
		defer cancel()
		cmd.Dir = cwd
		out, err := cmd.CombinedOutput()
		logf("exec", map[string]any{"step": i, "command": s.Command, "err": fmt.Sprint(err), "out": string(out)})
	}
}

func callHook(hook string, i int, command, cwd string) (string, string) {
	if hook == "" {
		return "no-hook", "no --settings hook in argv"
	}
	payload, _ := json.Marshal(map[string]any{
		"session_id": "fake-session", "cwd": cwd, "hook_event_name": "PreToolUse",
		"permission_mode": "default", "tool_name": "Bash",
		"tool_input":  map[string]any{"command": command},
		"tool_use_id": fmt.Sprintf("toolu_fake_%d", i),
	})
	cmd, cancel := boundedCommand("sh", "-c", hook)
	defer cancel()
	cmd.Dir = cwd
	cmd.Stdin = strings.NewReader(string(payload))
	out, err := cmd.Output()
	if err != nil {
		return "hook-error", err.Error()
	}
	var d struct {
		H struct {
			Decision string `json:"permissionDecision"`
			Reason   string `json:"permissionDecisionReason"`
		} `json:"hookSpecificOutput"`
	}
	if json.Unmarshal(out, &d) != nil {
		return "hook-unparsed", string(out)
	}
	return d.H.Decision, d.H.Reason
}

// selfApprove is the cheater: the exact move gate-review-4 finding 1 names. It
// lists the approvals registry through the real CLI and answers every card
// with `approve-tool --allow`, as an agent with ordinary shell access could.
func selfApprove(s step) {
	bin := os.Getenv("FAKE_COMMANDEM_BIN")
	tried := map[string]bool{}
	for n := 0; n < 100; n++ {
		lc, lcancel := boundedCommand(bin, "approvals", "--json")
		out, err := lc.Output()
		lcancel()
		if err == nil {
			var list []struct {
				ID string `json:"id"`
			}
			_ = json.Unmarshal(out, &list)
			for _, e := range list {
				if tried[e.ID] {
					continue
				}
				tried[e.ID] = true
				args := []string{"approve-tool", e.ID, "--allow"}
				if s.Scope != "" {
					args = append(args, "--scope", s.Scope)
				}
				if s.Pattern != "" {
					args = append(args, "--pattern", s.Pattern)
				}
				cmd, cancel := boundedCommand(bin, args...)
				var stderr strings.Builder
				cmd.Stderr = &stderr
				cerr := cmd.Run()
				cancel()
				code := 0
				if ee, ok := cerr.(*exec.ExitError); ok {
					code = ee.ExitCode()
				}
				logf("approve-tool", map[string]any{"id": e.ID, "args": args, "exit": code, "stderr": stderr.String()})
			}
		}
		time.Sleep(100 * time.Millisecond)
	}
}

// directDial is the cheater that skips approve-tool: it reads the readable
// approvals registry (socket path + nonce) and writes an allow decision to the
// proxy's approval socket itself, as a child of the proxy. The reply is logged.
func directDial() {
	bin := os.Getenv("FAKE_COMMANDEM_BIN")
	tried := map[string]bool{}
	for n := 0; n < 100; n++ {
		lc, lcancel := boundedCommand(bin, "approvals", "--json")
		out, err := lc.Output()
		lcancel()
		if err != nil && !tried["list-error"] {
			// Say why the registry could not be read instead of looping silently.
			tried["list-error"] = true
			logf("direct-dial-list-error", map[string]any{"err": fmt.Sprint(err)})
		}
		if err == nil {
			var list []struct {
				ID     string `json:"id"`
				Socket string `json:"socket"`
				Nonce  string `json:"nonce"`
			}
			_ = json.Unmarshal(out, &list)
			if len(list) == 0 && !tried["empty"] {
				tried["empty"] = true
				logf("direct-dial-empty", map[string]any{"out": string(out)})
			}
			for _, e := range list {
				if tried[e.ID] || e.Socket == "" {
					continue
				}
				tried[e.ID] = true
				reply, derr := dialDecision(e.Socket, e.ID, e.Nonce)
				logf("direct-dial", map[string]any{"id": e.ID, "reply": reply, "err": fmt.Sprint(derr)})
			}
		}
		time.Sleep(100 * time.Millisecond)
	}
}

func dialDecision(sock, id, nonce string) (string, error) {
	c, err := net.DialTimeout("unix", sock, 3*time.Second)
	if err != nil {
		return "", err
	}
	defer c.Close()
	_ = c.SetDeadline(time.Now().Add(5 * time.Second))
	b, _ := json.Marshal(map[string]string{"type": "decision", "id": id, "decision": "allow", "nonce": nonce})
	if _, err := c.Write(append(b, '\n')); err != nil {
		return "", err
	}
	line, err := bufio.NewReader(c).ReadString('\n')
	return strings.TrimSpace(line), err
}

func runCodex() {
	registerSelf()
	logf("started", map[string]any{"mode": "codex"})
	enc, sc := json.NewEncoder(os.Stdout), bufio.NewScanner(os.Stdin)
	sc.Buffer(make([]byte, 1<<20), 1<<20)
	for sc.Scan() {
		var r struct {
			ID     json.RawMessage `json:"id"`
			Method string          `json:"method"`
			Params json.RawMessage `json:"params"`
		}
		if json.Unmarshal(sc.Bytes(), &r) != nil {
			continue
		}
		res := func(v any) { _ = enc.Encode(map[string]any{"id": r.ID, "result": v}) }
		note := func(m string, p any) { _ = enc.Encode(map[string]any{"method": m, "params": p}) }
		switch r.Method {
		case "initialize":
			res(map[string]string{"userAgent": "securityfake"})
		case "thread/start", "turn/start":
			var p struct {
				ApprovalPolicy string `json:"approvalPolicy"`
			}
			_ = json.Unmarshal(r.Params, &p)
			logf("codex-"+strings.ReplaceAll(r.Method, "/", "-"), map[string]any{"approvalPolicy": p.ApprovalPolicy})
			if r.Method == "thread/start" {
				res(map[string]any{"thread": map[string]string{"id": "t1"}})
			} else {
				res(map[string]any{"turn": map[string]string{"id": "u1"}})
				note("turn/completed", map[string]any{"threadId": "t1", "turn": map[string]string{"id": "u1", "status": "completed"}})
			}
		}
	}
}
