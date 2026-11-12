package agents

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// TestCodexPersonaServerFixture is a fake `codex app-server` that RECORDS every
// request it receives (one JSON line each) into $PERSONA_CAPTURE, so a test can
// assert what the persona seam really put on the wire. It starts no model.
func TestCodexPersonaServerFixture(t *testing.T) {
	if os.Getenv("COMMANDEM_CODEX_PERSONA_FIXTURE") != "1" {
		return
	}
	capture := os.Getenv("PERSONA_CAPTURE")
	enc := json.NewEncoder(os.Stdout)
	dec := json.NewDecoder(os.Stdin)
	for {
		var raw json.RawMessage
		if dec.Decode(&raw) != nil {
			os.Exit(0)
		}
		f, _ := os.OpenFile(capture, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
		_, _ = f.Write(append(append([]byte{}, raw...), '\n'))
		_ = f.Close()
		var m struct {
			ID     json.RawMessage
			Method string
			Params struct {
				ThreadID string `json:"threadId"`
			}
		}
		_ = json.Unmarshal(raw, &m)
		reply := func(v any) { _ = enc.Encode(map[string]any{"id": m.ID, "result": v}) }
		switch m.Method {
		case "initialize":
			reply(map[string]any{"userAgent": "fixture"})
		case "thread/start":
			reply(map[string]any{"thread": map[string]string{"id": "thread-1"}})
		case "thread/resume":
			reply(map[string]any{"thread": map[string]string{"id": m.Params.ThreadID}})
		case "thread/inject_items":
			if os.Getenv("PERSONA_REJECT_INJECT") == "1" {
				_ = enc.Encode(map[string]any{"id": m.ID, "error": map[string]any{"code": -32601, "message": "no such method"}})
				continue
			}
			reply(map[string]any{})
		case "turn/start":
			reply(map[string]any{"turn": map[string]string{"id": "turn"}})
			tid := m.Params.ThreadID
			_ = enc.Encode(map[string]any{"method": "item/completed", "params": map[string]any{"threadId": tid, "turnId": "turn", "item": map[string]any{"type": "agentMessage", "id": "a", "text": "ok"}}})
			_ = enc.Encode(map[string]any{"method": "turn/completed", "params": map[string]any{"threadId": tid, "turn": map[string]string{"id": "turn", "status": "completed"}}})
		}
	}
}

func codexPersonaFixture(t *testing.T) (capture string) {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("CODEX_HOME", filepath.Join(home, ".codex"))
	t.Setenv("COMMANDEM_HOME", filepath.Join(home, "state"))
	t.Setenv("COMMANDEM_AGENT_RUN", "")
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	capture = filepath.Join(home, "capture.jsonl")
	t.Setenv("PERSONA_CAPTURE", capture)
	wrapper := filepath.Join(home, "codex")
	body := "#!/bin/sh\nCOMMANDEM_CODEX_PERSONA_FIXTURE=1 exec '" + strings.ReplaceAll(exe, "'", "'\\''") + "' -test.run=^TestCodexPersonaServerFixture$\n"
	if err := os.WriteFile(wrapper, []byte(body), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("COMMANDEM_CODEX_BIN", wrapper)
	return capture
}

type rpcLine struct {
	Method string `json:"method"`
	Params struct {
		ThreadID              string           `json:"threadId"`
		ApprovalPolicy        string           `json:"approvalPolicy"`
		DeveloperInstructions string           `json:"developerInstructions"`
		Config                map[string]any   `json:"config"`
		Items                 []map[string]any `json:"items"`
	} `json:"params"`
}

func readRPC(t *testing.T, path string) []rpcLine {
	t.Helper()
	b, _ := os.ReadFile(path)
	var out []rpcLine
	for _, l := range strings.Split(strings.TrimSpace(string(b)), "\n") {
		var r rpcLine
		if json.Unmarshal([]byte(l), &r) == nil && r.Method != "" {
			out = append(out, r)
		}
	}
	return out
}

func find(rs []rpcLine, method string) *rpcLine {
	for i := range rs {
		if rs[i].Method == method {
			return &rs[i]
		}
	}
	return nil
}

func codexTurn(t *testing.T, p *ChatPersona, resume string) []rpcLine {
	t.Helper()
	capture := os.Getenv("PERSONA_CAPTURE")
	_ = os.Remove(capture)
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	opts := ChatOpts{WorkingDir: t.TempDir(), Mode: "default", InteractiveApproval: true, Persona: p}
	if _, err := runCodexApprovalTurn(ctx, opts, resume, "hi", func(ChatEvent) {}); err != nil {
		t.Fatal(err)
	}
	return readRPC(t, capture)
}

func codexPersona(system string, caps ...string) *ChatPersona {
	return &ChatPersona{Slug: "reviewer", System: system, Capabilities: caps, LimitDeclared: len(caps) > 0, Tools: caps}
}

// New thread: instructions and the tool limit ride thread/start, with the
// stricter approval policy. Red control: no persona sends none of it.
func TestCodexAppServerNewThreadCarriesPersona(t *testing.T) {
	codexPersonaFixture(t)
	rs := codexTurn(t, codexPersona("Your codename is PELICAN-7.", "read", "grep"), "")
	start := find(rs, "thread/start")
	if start == nil {
		t.Fatal("no thread/start")
	}
	if start.Params.DeveloperInstructions != "Your codename is PELICAN-7." {
		t.Fatalf("developerInstructions = %q", start.Params.DeveloperInstructions)
	}
	feat, _ := start.Params.Config["features"].(map[string]any)
	if feat["shell_tool"] != false || start.Params.Config["web_search"] != "disabled" {
		t.Fatalf("tool limit missing from config: %v", start.Params.Config)
	}
	if start.Params.ApprovalPolicy != "untrusted" {
		t.Fatalf("persona turns must use untrusted, got %q", start.Params.ApprovalPolicy)
	}
	if find(rs, "thread/inject_items") != nil {
		t.Fatal("a new thread must not inject")
	}
}

func TestCodexAppServerNoPersonaSendsNothing(t *testing.T) {
	codexPersonaFixture(t)
	rs := codexTurn(t, nil, "")
	start := find(rs, "thread/start")
	if start == nil || start.Params.DeveloperInstructions != "" || start.Params.Config != nil || start.Params.ApprovalPolicy != "on-request" {
		t.Fatalf("no persona must leave the thread untouched: %+v", start)
	}
}

// Resume: developerInstructions is ignored by Codex, so it is never sent; the
// limit rides thread/resume; a CHANGED persona is appended with inject_items.
func TestCodexAppServerPersonaSwapUsesInjectItems(t *testing.T) {
	codexPersonaFixture(t)
	first := codexPersona("Your codename is PELICAN-7.", "read")
	codexTurn(t, first, "") // creates thread-1 and records the persona
	// Same persona on resume: nothing injected, no instruction field.
	rs := codexTurn(t, first, "thread-1")
	if find(rs, "thread/inject_items") != nil {
		t.Fatalf("unchanged persona must not inject: %+v", rs)
	}
	resume := find(rs, "thread/resume")
	if resume == nil || resume.Params.DeveloperInstructions != "" {
		t.Fatalf("resume must never carry developerInstructions: %+v", resume)
	}
	if resume.Params.Config == nil {
		t.Fatal("the tool limit must ride thread/resume too")
	}
	// A different persona: appended as a developer message before the turn.
	rs = codexTurn(t, codexPersona("Your codename is KESTREL-9.", "read"), "thread-1")
	inj := find(rs, "thread/inject_items")
	if inj == nil || len(inj.Params.Items) != 1 || inj.Params.Items[0]["role"] != "developer" {
		t.Fatalf("persona swap must inject a developer message: %+v", rs)
	}
	if b, _ := json.Marshal(inj.Params.Items[0]); !strings.Contains(string(b), "KESTREL-9") || strings.Contains(string(b), "PELICAN-7") {
		t.Fatalf("injected item text: %s", b)
	}
	// Ordering: inject precedes turn/start.
	var order []string
	for _, r := range rs {
		order = append(order, r.Method)
	}
	if strings.Index(strings.Join(order, ","), "thread/inject_items") > strings.Index(strings.Join(order, ","), "turn/start") {
		t.Fatalf("inject must precede the turn: %v", order)
	}
	// The swap is recorded, so the same persona again is no longer a change.
	if rs = codexTurn(t, codexPersona("Your codename is KESTREL-9.", "read"), "thread-1"); find(rs, "thread/inject_items") != nil {
		t.Fatal("recorded persona must not be re-injected")
	}
}

// A rejected inject refuses the turn: it must not run under the wrong persona.
func TestCodexAppServerRejectedInjectRefusesTheTurn(t *testing.T) {
	codexPersonaFixture(t)
	t.Setenv("PERSONA_REJECT_INJECT", "1")
	capture := os.Getenv("PERSONA_CAPTURE")
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	_, err := runCodexApprovalTurn(ctx, ChatOpts{WorkingDir: t.TempDir(), Mode: "default", InteractiveApproval: true,
		Persona: codexPersona("Your codename is KESTREL-9.")}, "thread-1", "hi", func(ChatEvent) {})
	if err == nil || !strings.Contains(err.Error(), "persona change") {
		t.Fatalf("err = %v", err)
	}
	if find(readRPC(t, capture), "turn/start") != nil {
		t.Fatal("the turn must not start after a rejected persona change")
	}
}

func TestCodexPersonaClearedOnResumeRetires(t *testing.T) {
	codexPersonaFixture(t)
	codexTurn(t, codexPersona("Your codename is PELICAN-7."), "")
	rs := codexTurn(t, nil, "thread-1")
	inj := find(rs, "thread/inject_items")
	if inj == nil {
		t.Fatal("clearing a persona on a thread that carries one must append a retire note")
	}
	if b, _ := json.Marshal(inj.Params.Items); !strings.Contains(string(b), "retired") {
		t.Fatalf("retire item: %s", b)
	}
}

func TestCodexPersonaLabels(t *testing.T) {
	watched := PersonaRoute{Watched: true}
	ins := PersonaDeliveryFor("codex", watched, codexPersona("x"))
	if ins.Enforcement != EnforcementInstructed || !strings.HasPrefix(ins.Label, "Persona: instructions only, not enforced.") || !strings.Contains(ins.Label, "untrusted") {
		t.Fatalf("instructions-only: %+v", ins)
	}
	lim := PersonaDeliveryFor("codex", watched, codexPersona("x", "read"))
	if lim.Enforcement != EnforcementPartial || !strings.Contains(lim.Label, "Image viewing, sub-agents") {
		t.Fatalf("limited must be partial and name what is not limited: %+v", lim)
	}
	swap := PersonaDeliveryFor("codex", PersonaRoute{Watched: true, Resuming: true, PriorHash: "other"}, codexPersona("x"))
	if !strings.Contains(swap.Label, "previous persona text stays in the history") {
		t.Fatalf("swap label: %s", swap.Label)
	}
	// MCP servers named in the Codex config are switched off by a limited persona.
	withMCP := PersonaDeliveryFor("codex", PersonaRoute{Watched: true, MCPServers: []string{"fk"}}, codexPersona("x", "read"))
	servers, _ := withMCP.ThreadConfig["mcp_servers"].(map[string]any)
	if _, ok := servers["fk"]; !ok {
		t.Fatalf("mcp server not disabled: %v", withMCP.ThreadConfig)
	}
	// Bash allowed: the shell tool is kept.
	keep := PersonaDeliveryFor("codex", watched, codexPersona("x", "read", "bash"))
	if _, has := keep.ThreadConfig["features"]; has {
		t.Fatalf("shell allowed but removed: %v", keep.ThreadConfig)
	}
}

func TestCodexConfiguredMCPServersReadsConfigToml(t *testing.T) {
	home := t.TempDir()
	if err := os.WriteFile(filepath.Join(home, "config.toml"), []byte("[mcp_servers.fk]\ncommand=\"x\"\n[mcp_servers.\"odd name\"]\ncommand=\"y\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	got := codexConfiguredMCPServers(home)
	if strings.Join(got, "|") != "fk|odd name" {
		t.Fatalf("got %v", got)
	}
	args := strings.Join(codexExecLimitArgs(codexPersona("x", "read"), got), " ")
	if !strings.Contains(args, `mcp_servers."odd name".enabled=false`) || !strings.Contains(args, "mcp_servers.fk.enabled=false") {
		t.Fatalf("exec args: %s", args)
	}
}

func TestTomlBasicString(t *testing.T) {
	if got := tomlBasicString("a \"b\"\n\\ \x01"); got != `"a \"b\"\n\\ \u0001"` {
		t.Fatalf("got %s", got)
	}
}

func TestPersonaRecordRoundTripAndCorruption(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	p := codexPersona("hello", "read")
	if _, ok := LookupPersonaRecord("codex", "s1"); ok {
		t.Fatal("empty store must have no record")
	}
	if err := SavePersonaRecord("codex", "s1", p); err != nil {
		t.Fatal(err)
	}
	r, ok := LookupPersonaRecord("codex", "s1")
	if !ok || r.Hash != personaHash(p) || r.Slug != "reviewer" {
		t.Fatalf("record = %+v ok=%v", r, ok)
	}
	if personaHash(p) == personaHash(codexPersona("hello", "read", "bash")) || personaHash(p) == personaHash(codexPersona("other", "read")) {
		t.Fatal("hash must change with instructions and with the tool limit")
	}
	if b, _ := os.ReadFile(personaRecordPath()); strings.Contains(string(b), "hello") {
		t.Fatal("the record must not contain persona text")
	}
	if err := os.WriteFile(personaRecordPath(), []byte("{not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, ok := LookupPersonaRecord("codex", "s1"); ok {
		t.Fatal("corrupt store must read empty")
	}
	if _, err := os.Stat(personaRecordPath() + ".corrupt"); err != nil {
		t.Fatalf("corrupt bytes must be quarantined: %v", err)
	}
}

// capturingCodexExec installs a fake `codex exec` that records its argv (one
// argument per line) and answers with a minimal event stream.
func capturingCodexExec(t *testing.T) (capture string) {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("CODEX_HOME", filepath.Join(home, ".codex"))
	t.Setenv("COMMANDEM_HOME", filepath.Join(home, "state"))
	t.Setenv("COMMANDEM_AGENT_RUN", "")
	capture = filepath.Join(home, "argv.txt")
	t.Setenv("PERSONA_CAPTURE", capture)
	bin := filepath.Join(home, "codex")
	script := `#!/bin/sh
for a in "$@"; do printf '%s\n' "$a"; done > "$PERSONA_CAPTURE"
echo '{"type":"thread.started","thread_id":"exec-thread-1"}'
echo '{"type":"item.completed","item":{"type":"agent_message","text":"ok"}}'
echo '{"type":"turn.completed","usage":{}}'
`
	if err := os.WriteFile(bin, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("COMMANDEM_CODEX_BIN", bin)
	return capture
}

func execTurn(t *testing.T, p *ChatPersona, resume string) (argv string, sid string, err error) {
	t.Helper()
	capture := os.Getenv("PERSONA_CAPTURE")
	_ = os.Remove(capture)
	sid, err = runAgentTurn(context.Background(), codexAgent{}, ChatOpts{WorkingDir: t.TempDir(), Project: "t", Mode: "default", Persona: p}, resume, "hello world", func(ChatEvent) {})
	b, _ := os.ReadFile(capture)
	return string(b), sid, err
}

// exec: the persona goes in at session creation through -c, limits ride the
// same turn, and everything precedes the "--" prompt separator.
func TestCodexExecPersonaAtCreationOnly(t *testing.T) {
	capturingCodexExec(t)
	p := codexPersona("Your codename is PELICAN-7.", "read")
	argv, sid, err := execTurn(t, p, "")
	if err != nil || sid != "exec-thread-1" {
		t.Fatalf("sid=%q err=%v", sid, err)
	}
	if !strings.Contains(argv, `developer_instructions="Your codename is PELICAN-7."`) ||
		!strings.Contains(argv, "features.shell_tool=false") || !strings.Contains(argv, `web_search="disabled"`) {
		t.Fatalf("persona/limit not in argv:\n%s", argv)
	}
	lines := strings.Split(strings.TrimSpace(argv), "\n")
	sep := -1
	for i, l := range lines {
		if l == "--" {
			sep = i
		}
	}
	if sep < 0 || lines[sep+1] != "hello world" {
		t.Fatalf("prompt must follow the separator:\n%s", argv)
	}
	for i, l := range lines {
		if strings.HasPrefix(l, "developer_instructions=") && i > sep {
			t.Fatal("persona flag landed after the prompt separator")
		}
	}
	// Resume with the SAME persona: no instructions (frozen in the session),
	// the limit again (verified live to be honored on resume).
	argv, _, err = execTurn(t, p, "exec-thread-1")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(argv, "developer_instructions") || !strings.Contains(argv, "features.shell_tool=false") {
		t.Fatalf("resume argv:\n%s", argv)
	}
}

// A persona CHANGE on an existing exec session is refused before any process
// starts. Red control: no persona, and a clear, leave the session alone.
func TestCodexExecPersonaChangeIsRefused(t *testing.T) {
	capture := capturingCodexExec(t)
	if _, _, err := execTurn(t, codexPersona("Your codename is PELICAN-7.", "read"), ""); err != nil {
		t.Fatal(err)
	}
	_ = os.Remove(capture)
	_, _, err := execTurn(t, codexPersona("Your codename is KESTREL-9.", "read"), "exec-thread-1")
	if err == nil || !strings.Contains(err.Error(), "cannot change the persona of an existing background session") {
		t.Fatalf("err = %v", err)
	}
	if _, statErr := os.Stat(capture); !os.IsNotExist(statErr) {
		t.Fatal("codex must not be started for a refused persona change")
	}
	// No persona on a resume: allowed, no persona args.
	argv, _, err := execTurn(t, nil, "exec-thread-1")
	if err != nil || strings.Contains(argv, "developer_instructions") || strings.Contains(argv, "features.") {
		t.Fatalf("cleared persona: err=%v\n%s", err, argv)
	}
	// A persona picked on an exec session that never had one is a change too.
	if _, _, err := execTurn(t, codexPersona("fresh", "read"), ""); err != nil { // new session w/o record seeds nothing special
		t.Fatal(err)
	}
	capturingCodexExec(t)
	if _, _, err := execTurn(t, codexPersona("late pick"), "older-session-without-record"); err == nil {
		t.Fatal("a persona on an existing session that did not carry it must be refused")
	}
}

func TestCodexExecNoPersonaSendsNoPersonaArgs(t *testing.T) {
	capturingCodexExec(t)
	argv, _, err := execTurn(t, nil, "")
	if err != nil || strings.Contains(argv, "developer_instructions") || strings.Contains(argv, "features.") || strings.Contains(argv, "web_search") {
		t.Fatalf("err=%v\n%s", err, argv)
	}
}

func TestCodexExecLabels(t *testing.T) {
	create := PersonaDeliveryFor("codex", PersonaRoute{}, codexPersona("x", "read"))
	if create.Enforcement != EnforcementPartial || !strings.Contains(create.Label, "set at session creation") {
		t.Fatalf("exec create: %+v", create)
	}
	refused := PersonaDeliveryFor("codex", PersonaRoute{Resuming: true, PriorHash: "other"}, codexPersona("x"))
	if refused.Refusal == "" || refused.Enforcement != EnforcementUnsupported || !strings.Contains(refused.Label, "cannot be changed afterwards") {
		t.Fatalf("exec change: %+v", refused)
	}
}
