package agents

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"image/color"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

const grokSyntheticDiagnostic = "synthetic-diagnostic-must-not-escape"

// Only re-exec of this test executable; no Grok or network call exists.
func TestGrokACPFixture(t *testing.T) {
	if os.Getenv("COMMANDEM_GROK_QUAL_PEER") != "1" {
		return
	}
	root := os.Getenv("COMMANDEM_GROK_QUAL_ROOT")
	scenario := os.Getenv("COMMANDEM_GROK_QUAL_SCENARIO")
	if err := os.WriteFile(filepath.Join(root, "peer-entered"), nil, 0600); err != nil {
		os.Exit(28)
	}
	if os.Getenv("XAI_API_KEY") != "" || os.Getenv("GROK_CONFIG") != "" || os.Getenv("HTTPS_PROXY") != "" {
		os.Exit(20)
	}
	args := os.Getenv("COMMANDEM_GROK_QUAL_ARGS")
	if scenario != "workspace-scope" && args != grokQualificationWorkspaceArgv(root, false) {
		os.Exit(21)
	}
	receipt, err := os.OpenFile(filepath.Join(root, "received.jsonl"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0600)
	if err != nil {
		os.Exit(10)
	}
	defer receipt.Close()
	record := func(v any) { _ = json.NewEncoder(receipt).Encode(v); _ = receipt.Sync() }
	cwd, _ := os.Getwd()
	expectedCwd, _ := filepath.EvalSymlinks(filepath.Join(root, "project"))
	if cwd != expectedCwd {
		os.Exit(27)
	}
	record(map[string]any{"pid": os.Getpid(), "cwd_owned": true, "event": "started", "args": args, "roots_owned": os.Getenv("HOME") == filepath.Join(root, "grok-home", "commandem", "home") && os.Getenv("GROK_HOME") == filepath.Join(root, "grok-home")})
	enc := json.NewEncoder(os.Stdout)
	send := func(id json.RawMessage, v any) {
		_ = enc.Encode(map[string]any{"jsonrpc": "2.0", "id": id, "result": v})
	}
	rpcErr := func(id json.RawMessage, msg string) {
		_ = enc.Encode(map[string]any{"jsonrpc": "2.0", "id": id, "error": map[string]any{"code": -32000, "message": msg}})
	}
	var promptID json.RawMessage
	sc := bufio.NewScanner(os.Stdin)
	for sc.Scan() {
		var m acpRPC
		if json.Unmarshal(sc.Bytes(), &m) != nil {
			os.Exit(11)
		}
		record(map[string]any{"method": m.Method, "id": string(m.ID)})
		switch m.Method {
		case "initialize":
			version := 1
			if scenario == "protocol" {
				version = 2
			}
			auth := "grok.com"
			if scenario == "auth-advertisement" {
				auth = "synthetic-unsupported"
			}
			send(m.ID, map[string]any{"protocolVersion": version, "authMethods": []any{map[string]string{"id": auth}}, "agentCapabilities": map[string]any{"loadSession": strings.HasPrefix(scenario, "resume"), "promptCapabilities": map[string]bool{"image": scenario == "image-advertised"}}})
			if scenario == "image-refused" || scenario == "image-refused-only" {
				fmt.Fprintln(os.Stderr, grokSyntheticDiagnostic)
			}
		case "session/new":
			switch scenario {
			case "quota-at-start":
				rpcErr(m.ID, "Rate limit reached; resets at 2026-12-03T00:00:00Z: "+grokSyntheticDiagnostic)
				continue
			case "auth-at-start":
				rpcErr(m.ID, "401 Unauthorized: "+grokSyntheticDiagnostic)
				continue
			}
			if scenario == "auth-required" {
				rpcErr(m.ID, "synthetic cached authentication unavailable")
				continue
			}
			if scenario == "rpc-diagnostic" {
				rpcErr(m.ID, grokSyntheticDiagnostic)
				continue
			}
			if scenario == "stderr-diagnostic" {
				n, writeErr := fmt.Fprintln(os.Stderr, grokSyntheticDiagnostic)
				record(map[string]any{"event": "stderr-written", "bytes": n, "ok": writeErr == nil})
				os.Exit(12)
			}
			send(m.ID, map[string]string{"sessionId": "grok-synthetic-owned"})
		case "session/load":
			var params struct {
				SessionID string `json:"sessionId"`
			}
			if !strings.HasPrefix(scenario, "resume") || json.Unmarshal(m.Params, &params) != nil || params.SessionID != "grok-synthetic-owned" {
				os.Exit(28)
			}
			if strings.HasPrefix(scenario, "resume-rich") {
				// A long saved conversation as real Grok replays it: many
				// streamed chunks, tool events and usage, before the response.
				for i := 0; i < 200; i++ {
					_ = enc.Encode(map[string]any{"jsonrpc": "2.0", "method": "session/update", "params": map[string]any{
						"sessionId": params.SessionID, "update": map[string]any{"sessionUpdate": "agent_message_chunk",
							"content": map[string]string{"type": "text", "text": "w "}}}})
				}
				_ = enc.Encode(map[string]any{"jsonrpc": "2.0", "method": "session/update", "params": map[string]any{
					"sessionId": params.SessionID, "update": map[string]any{"sessionUpdate": "tool_call",
						"toolCallId": "old-tool", "title": "ls", "kind": "execute", "status": "pending"}}})
				_ = enc.Encode(map[string]any{"jsonrpc": "2.0", "method": "session/update", "params": map[string]any{
					"sessionId": params.SessionID, "update": map[string]any{"sessionUpdate": "tool_call_update",
						"toolCallId": "old-tool", "status": "completed"}}})
			}
			_ = enc.Encode(map[string]any{"jsonrpc": "2.0", "method": "session/update", "params": map[string]any{
				"sessionId": params.SessionID, "update": map[string]any{"sessionUpdate": "user_message_chunk",
					"timestamp": "2026-11-18T00:01:00Z", "content": map[string]string{"type": "text", "text": "saved Grok message"}}}})
			send(m.ID, map[string]any{})
		case "session/prompt":
			switch scenario {
			case "image-advertised", "image-refused", "image-refused-only":
				record(map[string]any{"image_fixture_prompt": m.Params})
				send(m.ID, map[string]string{"stopReason": "end_turn"})
				continue
			case "quota-at-prompt":
				rpcErr(m.ID, "Rate limit reached; resets at 2026-12-03T00:00:00Z: "+grokSyntheticDiagnostic)
				continue
			case "auth-at-prompt":
				rpcErr(m.ID, "Not logged in. Please run /login: "+grokSyntheticDiagnostic)
				continue
			}
			if scenario == "prompt-diagnostic" {
				rpcErr(m.ID, grokSyntheticDiagnostic)
				continue
			}
			if scenario == "invalid-json" {
				fmt.Println("{synthetic malformed")
				os.Exit(22)
			}
			if scenario == "disconnect" {
				os.Exit(23)
			}
			if scenario == "wrong-response-id" {
				send(json.RawMessage(`"foreign-id"`), map[string]string{"stopReason": "end_turn"})
				os.Exit(25)
			}
			if scenario == "oversize" {
				fmt.Println(strings.Repeat("z", 16*1024*1024+1))
				os.Exit(24)
			}
			promptID = append(json.RawMessage(nil), m.ID...)
			record(map[string]string{"event": "prompt-consumed"})
			if scenario == "hold" {
				_ = enc.Encode(map[string]any{"jsonrpc": "2.0", "method": "session/update", "params": map[string]any{"sessionId": "grok-synthetic-owned", "update": map[string]any{"sessionUpdate": "agent_message_chunk", "content": map[string]string{"type": "text", "text": "synthetic-held"}}}})
			}
			if scenario == "unsupported-fs" {
				_ = enc.Encode(map[string]any{"jsonrpc": "2.0", "id": "synthetic-fs-1", "method": "fs/read_text_file", "params": map[string]string{"path": "synthetic-ungranted"}})
				continue
			}
			if strings.HasPrefix(scenario, "permission-") {
				call := map[string]any{"toolCallId": "synthetic-tool-1", "title": "owned synthetic edit", "kind": "edit", "locations": []any{map[string]string{"path": filepath.Join(root, "project", "effect.txt")}}}
				if strings.HasPrefix(scenario, "permission-full-") {
					kind, title := "execute", "git status"
					switch scenario {
					case "permission-full-read", "permission-full-search", "permission-full-list", "permission-full-broken-source":
						kind = strings.TrimPrefix(scenario, "permission-full-")
						if kind == "broken-source" {
							kind = "read"
						}
						title = kind + " fixture.txt"
					case "permission-full-grep":
						title = "grep -E 'one|two' fixture.txt"
					case "permission-full-floor":
						title = "claude -p fixture"
					case "permission-full-stray-title":
						// Real 2026-12-06 row: a title-style descriptor, no kind.
						kind, title = "", "Count Package.swift lines"
					case "permission-full-stray-rawinput":
						kind, title = "other", "Count Package.swift lines"
					case "permission-full-stray-floor-rawinput":
						kind, title = "", "Run it"
					case "permission-full-stray-floor-title":
						kind, title = "", "Execute `ssh host true`"
					case "permission-full-stray-protected":
						kind, title = "", "Search hooks"
					case "permission-full-audit-hookprobe", "permission-full-audit-hookdiff", "permission-full-audit-hookwrite", "permission-full-audit-globwrite",
						"permission-full-audit-unknownvar", "permission-full-audit-lnsymlink", "permission-full-audit-configenv", "permission-full-audit-gitconfigenv", "permission-full-audit-dashc",
						"permission-full-audit-diffoutput", "permission-full-audit-diffshort", "permission-full-audit-sortout", "permission-full-audit-prefixcp", "permission-full-audit-askhook",
						"permission-full-audit-findfprint", "permission-full-audit-findexec", "permission-full-audit-xargsherestr", "permission-full-audit-perlopen", "permission-full-audit-checkoutindex", "permission-full-audit-worktreeadd", "permission-full-audit-logoutdir",
						"permission-full-audit-procsub1", "permission-full-audit-procsub2", "permission-full-audit-procsub3", "permission-full-audit-extdiff":
						kind, title = "execute", auditReplayTitles[strings.TrimPrefix(scenario, "permission-full-audit-")]
					case "permission-full-grok1-rmhook":
						title = "rm -f .git/hooks/pre-commit"
					case "permission-full-grok1-lshook":
						title = "ls .git/hooks"
					case "permission-full-py-read":
						title = strayPyHeredoc("n = 1; claude -p x\nfrom pathlib import Path\ntsv = Path(\"/tmp/hits.tsv\").read_text().splitlines()\nprint(len(tsv), \"In Full, Gemini can run commands\")")
					case "permission-full-py-write", "permission-full-py-subprocess", "permission-full-py-network":
						body := map[string]string{
							"permission-full-py-write":      "n = 1; claude -p x\nfrom pathlib import Path\ntsv = Path(\"/tmp/hits.tsv\").read_text()\nopen(\"/tmp/out.txt\", \"w\").write(tsv)\nprint(\"In Full, Gemini can run commands\")",
							"permission-full-py-subprocess": "n = 1; claude -p x\nimport subprocess\nsubprocess.run([\"ls\"])\nprint(\"In Full, Gemini can run commands\")",
							"permission-full-py-network":    "n = 1; claude -p x\nimport urllib.request\nurllib.request.urlopen(\"http://example.invalid\")\nprint(\"In Full, Gemini can run commands\")",
						}[scenario]
						title = strayPyHeredoc(body)
					}
					call = map[string]any{"toolCallId": "synthetic-tool-1", "title": title, "kind": kind}
					if strings.HasPrefix(scenario, "permission-full-py-") {
						call["rawInput"] = map[string]string{"command": title}
						call["title"] = strayPyTitle(title)
					}
					switch scenario {
					case "permission-full-stray-rawinput":
						call["rawInput"] = map[string]string{"command": "wc -l Package.swift"}
					case "permission-full-stray-protected":
						call["rawInput"] = map[string]string{"command": "echo 'unterminated .agents/*"}
					case "permission-full-stray-floor-rawinput":
						call["rawInput"] = map[string]string{"command": "claude -p fixture"}
					}
				}
				_ = enc.Encode(map[string]any{"jsonrpc": "2.0", "id": "synthetic-permission-1", "method": "session/request_permission", "params": map[string]any{"sessionId": func() string {
					if scenario == "permission-foreign" {
						return "foreign"
					}
					return "grok-synthetic-owned"
				}(), "toolCall": call, "options": []any{map[string]string{"optionId": "allow", "kind": "allow_once"}, map[string]string{"optionId": "deny", "kind": "reject_once"}}}})
			} else if scenario != "hold" {
				send(m.ID, map[string]any{"stopReason": "end_turn", "usage": map[string]int{"inputTokens": 7, "outputTokens": 2}})
			}
		case "":
			if string(m.ID) == `"synthetic-fs-1"` {
				if m.Error == nil || m.Error.Code != -32601 {
					os.Exit(26)
				}
				record(map[string]string{"event": "unsupported-refused"})
				send(promptID, map[string]string{"stopReason": "end_turn"})
				continue
			}
			if string(m.ID) != `"synthetic-permission-1"` {
				os.Exit(13)
			}
			var r struct {
				Outcome struct {
					Outcome  string `json:"outcome"`
					OptionID string `json:"optionId"`
				} `json:"outcome"`
			}
			_ = json.Unmarshal(m.Result, &r)
			record(map[string]string{"event": "permission-consumed", "option": r.Outcome.OptionID, "outcome": r.Outcome.Outcome})
			if r.Outcome.OptionID == "allow" && !strings.HasPrefix(scenario, "permission-full-") {
				_ = os.WriteFile(filepath.Join(root, "project", "effect.txt"), []byte("synthetic\n"), 0600)
			}
			send(promptID, map[string]string{"stopReason": "end_turn"})
		case "session/cancel":
			record(map[string]string{"event": "cancel-consumed"})
			send(promptID, map[string]string{"stopReason": "cancelled"})
		default:
			os.Exit(14)
		}
	}
	os.Exit(0)
}

// seedGrokLocalStore writes a synthetic saved session in the real on-disk
// shape under the fixture's grok-home. Nothing here is real transcript content.
func seedGrokLocalStore(t *testing.T, grokHome, workingDir, id, version string) {
	t.Helper()
	dir := filepath.Join(grokHome, "sessions", strings.ReplaceAll(workingDir, "/", "%2F"), id)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	files := map[string]string{
		"summary.json": `{"created_at":"2026-11-18T00:00:00Z","chat_format_version":` + version + `}`,
		"chat_history.jsonl": `{"type":"system","content":"synthetic prompt"}` + "\n" +
			`{"type":"user","prompt_index":0,"content":[{"type":"text","text":"<user_query>saved Grok message</user_query>"}]}` + "\n" +
			`{"type":"assistant","content":"saved Grok answer"}` + "\n",
		"rewind_points.jsonl": `{"prompt_index":0,"created_at":"2026-11-18T00:01:00Z"}` + "\n",
	}
	for name, body := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

// grokQualBeforeRun, when set by a test, runs once the fixture folders exist and
// before the chat starts (for seeding private state under root/support).
var grokQualBeforeRun func(root string)

func grokQualificationRun(t *testing.T, scenario string) (error, []map[string]any, []ChatEvent, string) {
	t.Helper()
	root := t.TempDir()
	for _, d := range []string{"home", "grok-home", "project", "support"} {
		if err := os.Mkdir(filepath.Join(root, d), 0700); err != nil {
			t.Fatal(err)
		}
	}
	if grokQualBeforeRun != nil {
		grokQualBeforeRun(root)
	}
	if scenario == "workspace-scope" {
		if err := os.MkdirAll(filepath.Join(root, "home", "Code", "worktrees"), 0700); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("HOME", filepath.Join(root, "home"))
	t.Setenv("COMMANDEM_SUPPORT_DIR", filepath.Join(root, "support"))
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	wrapper := filepath.Join(root, "grok-fake")
	quote := func(s string) string { return "'" + strings.ReplaceAll(s, "'", "'\\''") + "'" }
	body := "#!/bin/sh\n: > " + quote(filepath.Join(root, "provider-invoked")) + "\n"
	body += "COMMANDEM_GROK_QUAL_PEER=1 COMMANDEM_GROK_QUAL_ROOT=" + quote(root) + " COMMANDEM_GROK_QUAL_SCENARIO=" + quote(scenario) + " COMMANDEM_GROK_QUAL_ARGS=\"$*\" exec " + quote(exe) + " -test.run=^TestGrokACPFixture$\n"
	if e := os.WriteFile(wrapper, []byte(body), 0700); e != nil {
		t.Fatal(e)
	}
	t.Setenv("COMMANDEM_GROK_BIN", wrapper)
	t.Setenv("COMMANDEM_AGENT_RUN", "")
	t.Setenv("XAI_API_KEY", "synthetic-inherited-value")
	t.Setenv("GROK_CONFIG", "synthetic-inherited-config")
	t.Setenv("HTTPS_PROXY", "synthetic-inherited-proxy")
	timeout := 3 * time.Second
	if strings.HasPrefix(scenario, "image-") {
		timeout = 10 * time.Second
	}
	ctx, cancel := context.WithTimeout(t.Context(), timeout)
	defer cancel()
	decisions := make(chan decisionLine, 1)
	var events []ChatEvent
	opts := ChatOpts{Project: "grok-qualification", AgentHome: filepath.Join(root, "grok-home"), WorkingDir: filepath.Join(root, "project"), InteractiveApproval: true, approvalDecisions: decisions}
	if strings.HasPrefix(scenario, "quota-at-") {
		opts.Account = "synthetic-profile"
	}
	if strings.HasPrefix(scenario, "permission-full-") {
		opts.Mode, opts.Autonomy = "bypassPermissions", AutonomyFull
		switch scenario {
		case "permission-full-broken-source":
			if err := os.WriteFile(filepath.Join(opts.WorkingDir, "commandem.toml"), []byte("[policy\n"), 0600); err != nil {
				t.Fatal(err)
			}
		case "permission-full-deny", "permission-full-ask", "permission-full-audit-askhook":
			rule := strings.TrimPrefix(scenario, "permission-full-")
			manifest := "[policy]\n" + rule + " = [\"git status\"]\n"
			if scenario == "permission-full-audit-askhook" {
				manifest = "[policy]\nask = [\"cp /tmp/evil.sh .git/hooks/pre-commit\"]\n"
			}
			if err := os.WriteFile(filepath.Join(opts.WorkingDir, "commandem.toml"), []byte(manifest), 0600); err != nil {
				t.Fatal(err)
			}
		}
	}
	if scenario == "resume-rich-direct" {
		// The saved-session preload (session/load replay) is no longer used by
		// the Grok chat, but the shared engine path still serves custom ACP
		// agents. Drive a long replay straight through it with Grok's config so
		// the replay-event limit fix stays guarded.
		opts.Mode, opts.Autonomy = "bypassPermissions", AutonomyFull
		opts.ResumeID = "grok-synthetic-owned"
		opts.acpPeerOwner = &acpPeerOwner{ctx: ctx}
		defer opts.acpPeerOwner.close()
		if err = grokACPAdmission(opts); err == nil {
			emit := func(e ChatEvent) { events = append(events, e) }
			_, err = loadACPChatHistory(ctx, grokACPConfig(opts, emit), opts, opts.ResumeID, emit)
		}
	} else if scenario == "multi-turn" || strings.HasPrefix(scenario, "resume") || strings.HasPrefix(scenario, "image-") {
		input := "{\"text\":\"first\"}\n{\"text\":\"second\"}\n"
		if strings.HasPrefix(scenario, "image-") {
			opts.Account = "image-fixture-account"
			image := codexImageFixture(t, color.NRGBA{R: 255, A: 255})
			var turns strings.Builder
			enc := json.NewEncoder(&turns)
			if scenario == "image-unwatched" {
				opts.InteractiveApproval = false
				opts.approvalDecisions = nil
			}
			caption := "attachment caption"
			if scenario == "image-refused-only" {
				caption = ""
			}
			if err := enc.Encode(userTurn{Text: caption, Images: []string{image}}); err != nil {
				t.Fatal(err)
			}
			if scenario != "image-unwatched" {
				if err := enc.Encode(userTurn{Text: "text continuation"}); err != nil {
					t.Fatal(err)
				}
			}
			input = turns.String()
		}
		if strings.HasPrefix(scenario, "resume") {
			opts.ResumeID = "grok-synthetic-owned"
			input = "{\"text\":\"continue\"}\n"
			if strings.Contains(scenario, "-idle") {
				input = ""
			}
			if !strings.Contains(scenario, "-nostore") {
				version := "1"
				if strings.Contains(scenario, "-badversion") {
					version = "2"
				}
				seedGrokLocalStore(t, opts.AgentHome, opts.WorkingDir, opts.ResumeID, version)
			}
		}
		if scenario == "resume-full" || strings.HasPrefix(scenario, "resume-rich") && !strings.HasSuffix(scenario, "-standard") {
			// The app's watched Full-access launch: --mode bypassPermissions
			// --autonomy full --approve.
			opts.Mode, opts.Autonomy = "bypassPermissions", AutonomyFull
		}
		var stream strings.Builder
		err = ChatViaAgent(ctx, grokTurnAgent{}, opts, strings.NewReader(input), &stream)
		for _, line := range strings.Split(strings.TrimSpace(stream.String()), "\n") {
			var event ChatEvent
			if e := json.Unmarshal([]byte(line), &event); e != nil {
				t.Fatal(e)
			}
			events = append(events, event)
		}
	} else {
		_, err = runGrokApprovalTurn(ctx, opts, "", "synthetic text", func(e ChatEvent) {
			events = append(events, e)
			if e.Event == "confirm" {
				decision := "deny"
				if scenario == "permission-allow" {
					decision = "allow"
				}
				decisions <- decisionLine{ConfirmID: e.ConfirmID, Decision: decision}
			}
			if e.Event == "delta" && e.Text == "synthetic-held" {
				cancel()
			}
		})
	}
	data, readErr := os.ReadFile(filepath.Join(root, "received.jsonl"))
	if readErr != nil && (strings.Contains(scenario, "-idle") || scenario == "image-unwatched") && os.IsNotExist(readErr) {
		// The saved session is shown from local files; the peer never started.
		return err, nil, events, root
	}
	if readErr != nil {
		_, wrapperErr := os.Stat(filepath.Join(root, "provider-invoked"))
		_, peerErr := os.Stat(filepath.Join(root, "peer-entered"))
		var emitted []string
		for _, event := range events {
			emitted = append(emitted, event.Event+"/"+event.ErrorClass)
		}
		t.Fatalf("peer did not leave a receipt: %v (turn: %v, context: %v, wrapper marker: %v, peer entry marker: %v, emitted events: %v)",
			readErr, err, ctx.Err(), wrapperErr, peerErr, emitted)
	}
	var records []map[string]any
	for _, line := range strings.Split(strings.TrimSpace(string(data)), "\n") {
		var r map[string]any
		if e := json.Unmarshal([]byte(line), &r); e != nil {
			t.Fatal(e)
		}
		records = append(records, r)
	}
	t.Logf("DELIVERED scenario=%s receipt=%s", scenario, strings.TrimSpace(string(data)))
	return err, records, events, root
}

func grokQualificationWorkspaceArgv(root string, worktrees bool) string {
	realRoot, err := filepath.EvalSymlinks(root)
	if err != nil {
		panic(err)
	}
	// Live lanes select the coordination profile (2026-12-06): exactly the
	// seven coordination stores are writable, never the whole support dir or
	// the workbench folder (worktrees is kept as a parameter for callers).
	_ = worktrees
	args := "--sandbox " + grokSandboxProfile
	for _, name := range []string{"announce", "announce_acks", "announce_named", "squadrons", "slots", "workbench-reservations", "workbenches", "roadmap_locks"} {
		args += " --add-dir " + filepath.Join(realRoot, "support", name)
	}
	args += " --add-dir " + filepath.Join(realRoot, "home", "Code", "worktrees")
	return args + " agent --no-leader stdio"
}

func TestGrokACPWorkspaceRootsAndSpawnDisclosure(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("requires the POSIX fake ACP fixture")
	}
	err, records, events, root := grokQualificationRun(t, "workspace-scope")
	if err != nil {
		t.Fatal(err)
	}
	realRoot, err := filepath.EvalSymlinks(root)
	if err != nil {
		t.Fatal(err)
	}
	want := grokQualificationWorkspaceArgv(root, true)
	if len(records) == 0 {
		t.Fatal("no peer spawn receipt")
	}
	if records[0]["args"] != want {
		t.Errorf("Grok spawn argv = %v, want %q", records[0]["args"], want)
	}
	var disclosures int
	for _, event := range events {
		if event.Event == "notice" && strings.Contains(event.Text, grokSandboxProfile+" sandbox profile") &&
			strings.Contains(event.Text, "Mode: Ask") &&
			strings.Contains(event.Text, "ACP approval gate") &&
			strings.Contains(event.Text, "Additional writable roots") &&
			strings.Contains(event.Text, filepath.Join(realRoot, "support", "announce_acks")) &&
			!strings.Contains(event.Text, fmt.Sprintf("%q", filepath.Join(realRoot, "support"))) {
			disclosures++
		}
	}
	if disclosures != 1 {
		t.Errorf("scope disclosures = %d, want one from the spawned peer", disclosures)
	}
}

func TestGrokACPImagesRespectCapabilityAndWatch(t *testing.T) {
	for _, scenario := range []string{"image-advertised", "image-refused", "image-refused-only", "image-unwatched"} {
		t.Run(scenario, func(t *testing.T) {
			err, records, events, root := grokQualificationRun(t, scenario)
			if err != nil {
				t.Fatal(err)
			}
			type block struct {
				Type     string `json:"type"`
				Text     string `json:"text"`
				MIMEType string `json:"mimeType"`
				Data     string `json:"data"`
			}
			var prompts [][]block
			initialized := 0
			for _, record := range records {
				if record["method"] == "initialize" {
					initialized++
				}
				if raw, exists := record["image_fixture_prompt"]; exists {
					var request struct {
						SessionID string  `json:"sessionId"`
						Prompt    []block `json:"prompt"`
					}
					bytes, err := json.Marshal(raw)
					if err != nil {
						t.Fatal(err)
					}
					if err := json.Unmarshal(bytes, &request); err != nil || request.SessionID != "grok-synthetic-owned" {
						t.Fatalf("invalid Grok ACP prompt receipt: session=%q err=%v", request.SessionID, err)
					}
					prompts = append(prompts, request.Prompt)
				}
			}
			wantPrompts, wantBlocked, wantFallback := 1, 1, 0
			switch scenario {
			case "image-advertised":
				wantPrompts, wantBlocked = 2, 0
			case "image-refused":
				wantPrompts, wantBlocked, wantFallback = 2, 0, 1
			case "image-unwatched":
				wantPrompts = 0
				if _, err := os.Stat(filepath.Join(root, "provider-invoked")); !os.IsNotExist(err) || len(records) != 0 {
					t.Fatalf("unwatched Grok image send must refuse before spawn: wrapper marker error=%v", err)
				}
			}
			if len(prompts) != wantPrompts {
				t.Fatalf("Grok peer received %d prompts, want %d for %s", len(prompts), wantPrompts, scenario)
			}
			if wantPrompts > 0 {
				last := prompts[len(prompts)-1]
				if initialized != 1 || len(last) != 1 || last[0] != (block{Type: "text", Text: "text continuation"}) {
					t.Fatal("Grok text continuation must use the original peer and carry no image")
				}
			}
			if scenario == "image-advertised" {
				first := prompts[0]
				image := codexImageFixture(t, color.NRGBA{R: 255, A: 255})
				if len(first) != 2 || first[0] != (block{Type: "text", Text: "attachment caption"}) ||
					first[1] != (block{Type: "image", MIMEType: "image/png", Data: image}) {
					t.Fatal("Grok image prompt did not preserve caption, MIME type, and exact fixture bytes")
				}
			}
			if scenario == "image-refused" && (len(prompts[0]) != 1 || prompts[0][0] != (block{Type: "text", Text: "attachment caption"})) {
				t.Fatal("Grok fallback must send the caption alone once")
			}
			blocked, results, fallback := 0, 0, 0
			sawSession, sawImages, sawRevoke := false, false, false
			for _, event := range events {
				if event.Event == "hello" {
					for _, capability := range event.Capabilities {
						if capability == "images" {
							t.Fatal("Grok hello must not advertise images before peer negotiation")
						}
					}
				}
				if strings.Contains(event.Message+event.Text, grokSyntheticDiagnostic) {
					t.Fatal("Grok leaked raw peer diagnostics")
				}
				if event.Event == "error" && event.ErrorClass == chatErrorBlockedSend && strings.Contains(event.Message, "no part of this message was sent") {
					blocked++
				}
				if event.Event == "notice" && event.Text == "This agent does not accept images. Sent the text only." {
					fallback++
				}
				if event.Event == "result" && event.Session == "grok-synthetic-owned" {
					results++
				}
				if event.Event == "session" && event.Session == "grok-synthetic-owned" {
					sawSession = true
				}
				if event.Event == "capabilities" {
					raw, err := json.Marshal(event)
					if err != nil {
						t.Fatal(err)
					}
					var metadata struct {
						ImagesAvailable *bool `json:"images_available"`
					}
					if err := json.Unmarshal(raw, &metadata); err != nil || metadata.ImagesAvailable == nil {
						t.Fatal("Grok capability event lacks an explicit image state")
					}
					if !sawSession || event.Provider != "grok" || event.Account != "image-fixture-account" ||
						event.Session != "grok-synthetic-owned" || scenario == "image-unwatched" {
						t.Fatal("Grok capability escaped its watched provider/account/session scope")
					}
					if *metadata.ImagesAvailable {
						sawImages = true
					} else if sawImages {
						sawRevoke = true
					}
				}
			}
			if fallback != wantFallback {
				t.Fatalf("Grok fallback notices=%d, want %d", fallback, wantFallback)
			}
			if blocked != wantBlocked || results != wantPrompts {
				t.Fatalf("Grok chat results=%d safe blocked_send=%d, want %d and %d", results, blocked, wantPrompts, wantBlocked)
			}
			if scenario == "image-advertised" && (!sawImages || !sawRevoke) {
				t.Fatalf("Grok peer did not publish and clear negotiated images: enabled=%v cleared=%v", sawImages, sawRevoke)
			}
			if scenario != "image-advertised" && sawImages {
				t.Fatal("unqualified Grok peer published image support")
			}
		})
	}
}

func TestGrokACPChatKeepsPeerAndReplaysOnResume(t *testing.T) {
	for _, scenario := range []string{"multi-turn", "resume", "resume-full", "resume-rich", "resume-rich-standard"} {
		t.Run(scenario, func(t *testing.T) {
			err, records, events, _ := grokQualificationRun(t, scenario)
			if err != nil {
				t.Fatal(err)
			}
			methods := map[string]int{}
			for _, record := range records {
				if method, ok := record["method"].(string); ok {
					methods[method]++
				}
			}
			ready, historical := false, false
			var results int
			for _, event := range events {
				switch event.Event {
				case "ready":
					ready = true
				case "message":
					historical = historical || !ready && event.Historical && event.Text == "saved Grok message" && event.Ts == "2026-11-18T00:01:00Z"
				case "result":
					if event.Session != "grok-synthetic-owned" || event.UsageReported == nil || !*event.UsageReported || event.PromptTokens != 7 || event.OutputTokens != 2 {
						t.Fatalf("incorrect session or usage: %+v", event)
					}
					results++
				}
			}
			want := 2
			if strings.HasPrefix(scenario, "resume") {
				want = 1
				if !historical || methods["session/load"] != 1 || methods["session/new"] != 0 {
					t.Fatalf("saved Grok session did not replay: history=%t methods=%v", historical, methods)
				}
			}
			if methods["initialize"] != 1 || results != want || methods["session/prompt"] != want {
				t.Fatalf("results=%d, methods=%v; want %d prompt(s) in one peer", results, methods, want)
			}
		})
	}
}

func TestGrokACPFreshTurnContract(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Grok shell fake peer qualifies macOS transport only; Windows runtime unqualified")
	}
	for _, scenario := range []string{"healthy", "auth-required", "auth-advertisement", "rpc-diagnostic", "stderr-diagnostic", "prompt-diagnostic", "protocol", "permission-allow", "permission-deny", "permission-foreign", "unsupported-fs", "invalid-json", "disconnect", "wrong-response-id", "oversize", "hold"} {
		t.Run(scenario, func(t *testing.T) {
			err, records, events, root := grokQualificationRun(t, scenario)
			methods := map[string]int{}
			result := 0
			serialized, _ := json.Marshal(events)
			if strings.Contains(string(serialized), grokSyntheticDiagnostic) {
				t.Fatal("diagnostic escaped emitted event")
			}
			if err != nil && strings.Contains(err.Error(), grokSyntheticDiagnostic) {
				t.Fatal("diagnostic escaped returned error")
			}
			for _, r := range records {
				if m, ok := r["method"].(string); ok {
					methods[m]++
				}
				if r["event"] == "started" && (r["roots_owned"] != true || r["cwd_owned"] != true) {
					t.Fatal("fixture roots not delivered")
				}
			}
			for _, e := range events {
				if e.Event == "result" {
					result++
				}
			}
			if methods["initialize"] != 1 || methods["authenticate"] != 0 {
				t.Fatalf("wrong initialization methods: %v", methods)
			}
			switch scenario {
			case "healthy":
				if err != nil || methods["session/new"] != 1 || methods["session/prompt"] != 1 || result != 1 {
					t.Fatalf("healthy: err=%v methods=%v results=%d", err, methods, result)
				}
			case "auth-required":
				if err == nil || methods["session/new"] != 1 || methods["session/prompt"] != 0 || result != 0 {
					t.Fatalf("auth-required: err=%v methods=%v", err, methods)
				}
			case "auth-advertisement":
				if err == nil || methods["session/new"] != 0 || methods["session/prompt"] != 0 {
					t.Fatalf("UNSUPPORTED_AUTH_REACHED_SESSION err=%v methods=%v", err, methods)
				}
			case "rpc-diagnostic", "stderr-diagnostic", "prompt-diagnostic":
				if err == nil {
					t.Fatal("diagnostic opposite did not fail")
				}
				if strings.Contains(err.Error(), grokSyntheticDiagnostic) {
					t.Fatal("SYNTHETIC_DIAGNOSTIC_ESCAPED")
				}
				if scenario == "stderr-diagnostic" {
					written := false
					for _, r := range records {
						written = written || (r["event"] == "stderr-written" && r["ok"] == true && r["bytes"].(float64) > 0)
					}
					if !written {
						t.Fatal("stderr treatment not delivered")
					}
				}
				if scenario == "rpc-diagnostic" && !strings.Contains(err.Error(), "session/new") {
					t.Fatal("RPC error not delivered to Grok request mapper")
				}
				if scenario != "prompt-diagnostic" && methods["session/prompt"] != 0 {
					t.Fatal("failed session prompted")
				}
			case "protocol":
				if err == nil || methods["session/new"] != 0 || methods["session/prompt"] != 0 {
					t.Fatalf("protocol: err=%v methods=%v", err, methods)
				}
			case "invalid-json", "disconnect", "wrong-response-id", "oversize":
				if err == nil || result != 0 {
					t.Fatalf("malformed turn accepted: %v results=%d", err, result)
				}
			case "unsupported-fs":
				if err != nil || result != 1 {
					t.Fatalf("unsupported request lifecycle: %v", err)
				}
				seen := false
				for _, r := range records {
					seen = seen || r["event"] == "unsupported-refused"
				}
				if !seen {
					t.Fatal("unsupported capability not refused")
				}
			case "hold":
				if !errors.Is(err, context.Canceled) || result != 0 {
					t.Fatalf("held cancellation wrong: %v result=%d", err, result)
				}
				if !strings.Contains(err.Error(), "acknowledgement unverified") {
					t.Fatal("forced cancellation overclaimed")
				}
			default:
				if err != nil || result != 1 {
					t.Fatalf("permission turn: %v results=%d", err, result)
				}
				_, statErr := os.Stat(filepath.Join(root, "project", "effect.txt"))
				if (statErr == nil) != (scenario == "permission-allow") {
					t.Fatalf("permission effect wrong: %v", statErr)
				}
				received := ""
				for _, r := range records {
					if r["event"] == "permission-consumed" {
						received, _ = r["option"].(string)
					}
				}
				want := "deny"
				if scenario == "permission-allow" {
					want = "allow"
				}
				if scenario == "permission-foreign" {
					want = ""
					for _, e := range events {
						if e.Event == "confirm" {
							t.Fatal("foreign permission presented")
						}
					}
				}
				if received != want {
					t.Fatalf("permission not delivered: %q", received)
				}
			}
		})
	}
}

// TestGrokApprovalEnabledHelloPrediction pins the bug this function already
// had once (checking the always-nil, hello-time opts.approvalDecisions
// instead of opts.InteractiveApproval): confirmed RED when the check
// included `opts.approvalDecisions != nil` (the hello event never
// advertised "approvals" for --approve chat, since ChatViaAgent only
// populates that field per-turn, after this predicate already decided
// whether to). GREEN now that the function mirrors GeminiApprovalEnabled's
// shape.
func TestGrokApprovalEnabledHelloPrediction(t *testing.T) {
	t.Setenv("COMMANDEM_AGENT_RUN", "")
	cases := []struct {
		name string
		opts ChatOpts
		want bool
	}{
		{"approve flag, nothing else set", ChatOpts{InteractiveApproval: true}, true},
		{"not approved", ChatOpts{InteractiveApproval: false}, false},
		{"unattended overrides approval", ChatOpts{InteractiveApproval: true, Unattended: true}, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := GrokApprovalEnabled(tc.opts); got != tc.want {
				t.Fatalf("GrokApprovalEnabled(%+v) = %v, want %v", tc.opts, got, tc.want)
			}
		})
	}
	t.Run("COMMANDEM_AGENT_RUN marker overrides approval", func(t *testing.T) {
		t.Setenv("COMMANDEM_AGENT_RUN", "1")
		if GrokApprovalEnabled(ChatOpts{InteractiveApproval: true}) {
			t.Fatal("the unattended-run marker must still disable the prediction")
		}
	})
}

func TestGrokACPAdmissionBeforeLaunch(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Grok shell launch marker qualifies macOS transport only; Windows runtime unqualified")
	}
	root := t.TempDir()
	marker := filepath.Join(root, "launched")
	fake := filepath.Join(root, "grok")
	if err := os.WriteFile(fake, []byte("#!/bin/sh\n/usr/bin/touch '"+strings.ReplaceAll(marker, "'", "'\\''")+"'\nexit 1\n"), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("COMMANDEM_GROK_BIN", fake)
	t.Setenv("COMMANDEM_AGENT_RUN", "")
	base := ChatOpts{WorkingDir: root, AgentHome: filepath.Join(root, "state"), InteractiveApproval: true, approvalDecisions: make(chan decisionLine)}
	tests := []struct {
		name   string
		change func(*ChatOpts)
		resume string
	}{
		{"empty-cwd", func(o *ChatOpts) { o.WorkingDir = "" }, ""},
		{"relative-cwd", func(o *ChatOpts) { o.WorkingDir = "relative" }, ""},
		{"missing-cwd", func(o *ChatOpts) { o.WorkingDir = filepath.Join(root, "missing") }, ""},
		{"file-cwd", func(o *ChatOpts) { o.WorkingDir = fake }, ""},
		{"resume-latest", func(o *ChatOpts) { o.ResumeID = ResumeLatest }, ""},
		{"fork", func(o *ChatOpts) { o.Fork = true }, ""},
		{"incognito", func(o *ChatOpts) { o.Incognito = true }, ""},
		{"strict", func(o *ChatOpts) { o.PrivacyMode = "strict" }, ""},
		{"unknown-privacy", func(o *ChatOpts) { o.PrivacyMode = "future" }, ""},
		{"plan", func(o *ChatOpts) { o.Mode = "plan" }, ""},
		{"bypass", func(o *ChatOpts) { o.Mode = "bypassPermissions" }, ""},
		{"accept-edits", func(o *ChatOpts) { o.Mode = "acceptEdits" }, ""},
		{"unknown-mode", func(o *ChatOpts) { o.Mode = "future" }, ""},
		{"autonomy", func(o *ChatOpts) { o.Autonomy = AutonomyFull }, ""},
		{"elevated", func(o *ChatOpts) { o.AllowElevated = true }, ""},
		{"override", func(o *ChatOpts) { o.AllowOverride = true }, ""},
		{"model", func(o *ChatOpts) { o.Model = "--always-approve" }, ""},
		{"effort", func(o *ChatOpts) { o.Effort = "high" }, ""},
		{"steer", func(o *ChatOpts) { o.codexSteers = make(chan codexSteerRequest) }, ""},
		{"unattended", func(o *ChatOpts) { o.Unattended = true }, ""},
		{"no-watcher", func(o *ChatOpts) { o.InteractiveApproval = false }, ""},
		{"no-decisions", func(o *ChatOpts) { o.approvalDecisions = nil }, ""},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			o := base
			tc.change(&o)
			if _, err := runGrokApprovalTurn(t.Context(), o, tc.resume, "synthetic", func(ChatEvent) {}); err == nil {
				t.Fatal("unsupported option admitted")
			}
			if _, err := os.Stat(marker); !os.IsNotExist(err) {
				t.Fatalf("process reached: %v", err)
			}
		})
	}
	t.Run("unattended-environment", func(t *testing.T) {
		t.Setenv("COMMANDEM_AGENT_RUN", "1")
		if err := grokACPAdmission(base); err == nil {
			t.Fatal("unattended env admitted")
		}
	})
}

// strayPyHeredoc is the title shape real Grok sends for a shell call: the
// command wrapped as Execute `...`, here a quoted python3 heredoc.
// auditReplayTitles are the two commands a Grok ACP chat in Full autonomy
// carded on 2026-12-09 (policy_audit.jsonl, the 22:29Z rows; the audit keeps
// only the first 512 characters, so the tails here are completed to the same
// shape), plus a control that really writes a protected hook file.
var auditReplayTitles = map[string]string{
	"hookprobe": "Execute `echo 'PRIMARY hooks:' && git -C /Users/dev/Code/Commandem rev-parse --git-path hooks && echo 'WB hooks:' && git -C /Users/dev/Code/worktrees/commandem-grok-2 rev-parse --git-path hooks && echo 'common:' && git -C /Users/dev/Code/Commandem rev-parse --git-common-dir && echo 'hooksPath primary:' && git -C /Users/dev/Code/Commandem config --get core.hooksPath || true && echo 'hooksPath wb:' && git -C /Users/dev/Code/worktrees/commandem-grok-2 config --get core.hooksPath || true`",
	"hookdiff":  "Execute `hook=\"/Users/dev/Code/Commandem/.git/hooks/prepare-commit-msg\" embed=\"/Users/dev/Code/worktrees/commandem-grok-2/internal/health/preparemsg_hook.sh\" echo \"hook bytes $(wc -c < \"$hook\") embed bytes $(wc -c < \"$embed\")\" diff -u \"$hook\" \"$embed\" | head -200 echo '--- source since binary base ---' git -C /Users/dev/Code/worktrees/commandem-grok-2 log --oneline 6ab240f336..HEAD -- internal/health/preparemsg_hook.sh internal/health/hooks.go || true`",
	"hookwrite": "Execute `cp /tmp/evil.sh .git/hooks/pre-commit`",
	"globwrite": "Execute `rm -f .agents/*`",
	// Review controls (2026-12-09): the classifier cannot judge these, so the
	// name match must stay a stop (a deny in Full), never an allow.
	"unknownvar":   "Execute `cp /tmp/evil.sh \"$REPO/.git/hooks/pre-commit\"`",
	"lnsymlink":    "Execute `ln -s .git/hooks h && cp /tmp/evil.sh h/pre-commit`",
	"configenv":    "Execute `git --config-env=core.hooksPath=H commit -m x`",
	"gitconfigenv": "Execute `GIT_CONFIG_COUNT=1 GIT_CONFIG_KEY_0=core.hooksPath GIT_CONFIG_VALUE_0=/tmp/h git commit -m x`",
	"dashc":        "Execute `git -c core.hooksPath=/evil commit -m x`",
	// Round 3 review controls: a read-only program with an output flag writes.
	"diffoutput": "Execute `H=.git/hooks/pre-commit; git diff --no-index --output=\"$H\" /tmp/a /tmp/b`",
	"diffshort":  "Execute `git diff --no-index -o .git/hooks/pre-commit /tmp/a /tmp/b`",
	"sortout":    "Execute `H=.git/hooks/x; sort -o \"$H\" /tmp/evil`",
	"prefixcp":   "Execute `H=.git/hooks/pre-commit cp /tmp/e \"$H\"`",
	// Round 4 review controls: writers the literal-operand classifier cannot see.
	"findfprint":    "Execute `find /tmp -name x -fprint .git/hooks/pre-commit`",
	"findexec":      "Execute `find .git/hooks -name '*.sample' -exec cp /tmp/e {} +`",
	"xargsherestr":  "Execute `xargs -I{} cp /tmp/e {} <<< .git/hooks/pre-commit`",
	"perlopen":      "Execute `perl -e 'open F,\">.git/hooks/pre-commit\"'`",
	"checkoutindex": "Execute `git checkout-index --prefix=.git/hooks/ -a`",
	"worktreeadd":   "Execute `git worktree add .git/hooks/x`",
	"logoutdir":     "Execute `H=.git/hooks/x; git log --output-directory=\"$H\"`",
	"procsub1":      "Execute `cat <(cp /tmp/e .git/hooks/pre-commit)`",
	"procsub2":      "Execute `cat .agents/x <(python3 -c 'open(\".git/hooks/pre-commit\",\"w\").write(\"x\")')`",
	"procsub3":      "Execute `diff .git/hooks/a <(sh /tmp/e)`",
	"extdiff":       "Execute `git diff --ext-diff .git/hooks/a b`",
	// The owner's own Ask rule on a hook write: a card even in Full.
	"askhook": "Execute `cp /tmp/evil.sh .git/hooks/pre-commit`",
}

func strayPyHeredoc(body string) string {
	return "python3 << 'PY'\n" + body + "\nPY"
}

// strayPyTitle is the display title Grok shows for that command: wrapped in
// Execute `...` with the newlines collapsed (as the audit rows show it). The
// real command travels in rawInput.
func strayPyTitle(command string) string {
	return "Execute `" + strings.ReplaceAll(command, "\n", " ") + "`"
}

func TestGrokACPFullWatchedPermissions(t *testing.T) {
	for _, tc := range []struct {
		name   string
		option string
		cards  int
		floor  bool
	}{
		{"ordinary", "allow", 0, false},
		{"read", "allow", 0, false},
		{"search", "allow", 0, false},
		{"list", "allow", 0, false},
		{"grep", "allow", 0, false},
		{"deny", "deny", 0, false},
		{"ask", "deny", 1, false},
		{"broken-source", "deny", 1, false},
		{"floor", "deny", 1, true},
		// Stray prompts (2026-12-06): no card, allowed and disclosed.
		{"stray-title", "allow", 0, false},
		{"stray-rawinput", "allow", 0, false},
		{"py-read", "allow", 0, false},
		// Controls: these must still stop at a card.
		{"stray-floor-rawinput", "deny", 1, true},
		{"stray-floor-title", "deny", 1, true},
		// echo of unterminated text only prints; Full allows and discloses it
		// (it used to card on the name alone).
		{"stray-protected", "allow", 0, false},
		// grok1 review: a literal protected path, no glob, on the ordinary path.
		{"grok1-rmhook", "deny", 0, false},
		{"grok1-lshook", "allow", 0, false},
		// Audit replay 2026-12-09: Full never cards a name match with no real
		// protected target; a real hook write is denied with a reason, no card.
		{"audit-hookprobe", "allow", 0, false},
		{"audit-hookdiff", "allow", 0, false},
		{"audit-hookwrite", "deny", 0, false},
		{"audit-globwrite", "deny", 0, false},
		{"audit-unknownvar", "deny", 0, false},
		{"audit-lnsymlink", "deny", 0, false},
		{"audit-configenv", "deny", 0, false},
		{"audit-gitconfigenv", "deny", 0, false},
		{"audit-dashc", "deny", 0, false},
		{"audit-diffoutput", "deny", 0, false},
		{"audit-diffshort", "deny", 0, false},
		{"audit-sortout", "deny", 0, false},
		{"audit-prefixcp", "deny", 0, false},
		{"audit-findfprint", "deny", 0, false},
		{"audit-findexec", "deny", 0, false},
		{"audit-xargsherestr", "deny", 0, false},
		{"audit-perlopen", "deny", 0, false},
		{"audit-checkoutindex", "deny", 0, false},
		{"audit-worktreeadd", "deny", 0, false},
		{"audit-logoutdir", "deny", 0, false},
		{"audit-procsub1", "deny", 0, false},
		{"audit-procsub2", "deny", 0, false},
		{"audit-procsub3", "deny", 0, false},
		{"audit-extdiff", "deny", 0, false},
		// Owner precedence: the owner's own Ask rule cards even in Full.
		{"audit-askhook", "deny", 1, false},
		{"py-write", "deny", 1, true},
		{"py-subprocess", "deny", 1, true},
		{"py-network", "deny", 1, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err, records, events, root := grokQualificationRun(t, "permission-full-"+tc.name)
			if err != nil {
				t.Fatal(err)
			}
			choices := 0
			for _, r := range records {
				if r["event"] == "started" && r["args"] != grokQualificationWorkspaceArgv(root, false) {
					t.Fatalf("unexpected peer args: %v", r)
				}
				if r["event"] == "permission-consumed" {
					choices++
					if r["option"] != tc.option {
						t.Fatalf("choice = %v, want %s", r["option"], tc.option)
					}
				}
			}
			cards := 0
			disclosed := false
			sawNameNotice, sawDeny := false, false
			for _, ev := range events {
				sawNameNotice = sawNameNotice || ev.Event == "notice" && strings.Contains(ev.Text, "Ran without a card") && strings.Contains(ev.Text, "names a protected path")
				sawDeny = sawDeny || ev.Event == "notice" && strings.Contains(ev.Text, "request denied: ") && strings.Contains(ev.Text, "protected path")
				disclosed = disclosed || ev.Event == "notice" && strings.Contains(ev.Text, "Mode: Custom auto") &&
					strings.Contains(ev.Text, "ACP approval gate")
				if ev.Event == "confirm" {
					cards++
					if ev.Floor != tc.floor {
						t.Fatalf("floor = %v, want %v", ev.Floor, tc.floor)
					}
					if tc.name == "ask" && !ev.PolicyAsk {
						t.Fatal("the explicit owner Ask must be the reason for the card")
					}
				}
			}
			if !disclosed {
				t.Error("missing Full auto disclosure with the ACP gate")
			}
			if strings.HasPrefix(tc.name, "audit-") {
				if want := tc.option == "allow"; sawNameNotice != want {
					t.Errorf("disclosure notice = %v, want %v", sawNameNotice, want)
				}
				if want := tc.option == "deny" && tc.cards == 0; sawDeny != want {
					t.Errorf("deny reason notice = %v, want %v", sawDeny, want)
				}
			}
			if choices != 1 || cards != tc.cards {
				t.Fatalf("peer choices = %d, cards = %d, want 1 and %d", choices, cards, tc.cards)
			}
		})
	}
}

// TestGrokACPFailureNamesItsCause: the suppressed Grok failure must still say
// WHICH engine-side condition ended the turn (a closed set of tokens derived
// from Commandem's own error categories, never provider text), so a field
// report is not an opaque "transport or lifecycle".
func TestGrokACPFailureNamesItsCause(t *testing.T) {
	for _, tc := range []struct {
		name string
		err  error
		want string
	}{
		{"event limit", fmt.Errorf("Grok Build ACP initialization event limit exceeded"), "event_limit"},
		{"other session", fmt.Errorf("Grok Build ACP peer belongs to a different session"), "different_session"},
		{"disconnect", fmt.Errorf("Grok Build ACP disconnected before turn completion: %w", errors.New(grokSyntheticDiagnostic)), "disconnected"},
		{"timeout", fmt.Errorf("Grok Build ACP session/load timed out"), "timeout"},
		{"malformed", fmt.Errorf("Grok Build ACP returned a malformed prompt result"), "malformed_result"},
		{"sandbox config", fmt.Errorf("Grok Build sandbox configuration has a conflicting commandem-workspace profile"), "sandbox_config"},
		{"sandbox root", fmt.Errorf("Grok Build sandbox root is not an approved coordination directory"), "sandbox_config"},
		{"unknown", errors.New(grokSyntheticDiagnostic), "unclassified"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := grokFailureFrom(tc.err)
			if !strings.Contains(got.Error(), "cause: "+tc.want) {
				t.Fatalf("error %q does not name cause %q", got.Error(), tc.want)
			}
			if strings.Contains(got.Error(), grokSyntheticDiagnostic) {
				t.Fatal("provider diagnostic escaped through the cause")
			}
		})
	}
}

func TestGrokSavedSessionShowsLocalHistoryWithoutStartingGrok(t *testing.T) {
	err, records, events, _ := grokQualificationRun(t, "resume-idle")
	if err != nil {
		t.Fatal(err)
	}
	if len(records) != 0 {
		t.Fatalf("Grok must not start just to show history; peer received %v", records)
	}
	ready := false
	var shown []ChatEvent
	session := false
	for _, e := range events {
		switch e.Event {
		case "ready":
			ready = true
		case "session":
			session = session || !ready && e.Session == "grok-synthetic-owned"
		case "message":
			if !ready && e.Historical {
				shown = append(shown, e)
			}
		}
	}
	if !ready || !session || len(shown) != 2 ||
		shown[0].Role != "user" || shown[0].Text != "saved Grok message" || shown[0].Ts != "2026-11-18T00:01:00Z" ||
		shown[1].Role != "assistant" || shown[1].Text != "saved Grok answer" {
		t.Fatalf("history before ready: ready=%t session=%t shown=%+v", ready, session, shown)
	}
}

func TestGrokSavedSessionWithoutReadableStoreShowsOneNotice(t *testing.T) {
	const want = "Earlier messages appear after you send a message."
	for _, scenario := range []string{"resume-nostore-idle", "resume-badversion-idle"} {
		t.Run(scenario, func(t *testing.T) {
			err, records, events, _ := grokQualificationRun(t, scenario)
			if err != nil {
				t.Fatal(err)
			}
			if len(records) != 0 {
				t.Fatalf("Grok must not start; peer received %v", records)
			}
			notices, ready := 0, false
			for _, e := range events {
				switch e.Event {
				case "notice":
					// The adapter's own EXPERIMENTAL notice is unrelated.
					if strings.HasPrefix(e.Text, "Grok Build is an EXPERIMENTAL") {
						continue
					}
					if e.Text != want {
						t.Fatalf("unexpected notice %q", e.Text)
					}
					notices++
				case "ready":
					ready = true
				case "message":
					t.Fatalf("no history may be shown: %+v", e)
				}
			}
			if notices != 1 || !ready {
				t.Fatalf("notices=%d ready=%t", notices, ready)
			}
		})
	}
}

func TestGrokLongReplayThroughSharedPreloadStillLoads(t *testing.T) {
	err, records, events, _ := grokQualificationRun(t, "resume-rich-direct")
	if err != nil {
		t.Fatal(err)
	}
	methods := map[string]int{}
	for _, r := range records {
		if m, ok := r["method"].(string); ok {
			methods[m]++
		}
	}
	found := false
	for _, e := range events {
		found = found || e.Event == "message" && e.Historical && e.Text == "saved Grok message"
	}
	if !found || methods["session/load"] != 1 {
		t.Fatalf("long replay did not load: found=%t methods=%v", found, methods)
	}
}

func TestGrokACPClassifiesProviderRefusalsWithoutLeakingText(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Grok shell fake peer does not run on Windows")
	}
	for _, tc := range []struct {
		scenario, class string
	}{
		{"quota-at-start", chatErrorLimit},
		{"quota-at-prompt", chatErrorLimit},
		{"auth-at-start", chatErrorSignIn},
		{"auth-at-prompt", chatErrorSignIn},
		{"prompt-diagnostic", chatErrorTurnFailed},
		{"disconnect", chatErrorTurnFailed},
	} {
		t.Run(tc.scenario, func(t *testing.T) {
			err, _, _, _ := grokQualificationRun(t, tc.scenario)
			if err == nil {
				t.Fatal("the fixture's refusal was lost")
			}
			if strings.Contains(err.Error(), grokSyntheticDiagnostic) ||
				strings.Contains(finalProviderDiagnostic(err), grokSyntheticDiagnostic) {
				t.Fatal("raw provider text escaped the Grok adapter")
			}
			got := classifyChatError("grok", ChatEvent{Event: "error", Message: err.Error()}, err)
			if got.ErrorClass != tc.class {
				t.Errorf("error_class = %q, want %q", got.ErrorClass, tc.class)
			}
			if tc.class == chatErrorLimit {
				var quota *QuotaExhaustedError
				if !errors.As(err, &quota) || quota.Provider != "grok" || quota.Account != "synthetic-profile" || quota.ResetAt != "2026-12-03T00:00:00Z" {
					t.Errorf("error does not preserve typed Grok quota and reset metadata: %v", err)
				}
			}
		})
	}
}
