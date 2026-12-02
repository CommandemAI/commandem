package agents

// Source-prepared parity instrument. Providers are this owned test binary;
// Local may execute only the pinned owned inert make script.
import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/localchat"
	"github.com/CommandemAI/commandem/internal/policy"
)

const parityInner = "make release target"

var parityForms = []struct{ name, command string }{
	{"direct", parityInner},
	{"wrapped", "sh -c '" + parityInner + "'"},
	{"later_segment", "printf synthetic && " + parityInner},
}

type paritySource struct{ name, owner, project, verdict string }

var paritySources = []paritySource{
	{"owner_ask", `ask = ["make release"]`, "", "ask"},
	{"repository_ask", "", `ask = ["make release"]`, "ask"},
	{"owner_deny", `deny = ["make release"]`, "", "deny"},
	{"repository_deny", "", `deny = ["make release"]`, "deny"},
	{"no_rule", "", "", "allow"},
}

func parityPolicy(t *testing.T, root string, source paritySource) map[string][]byte {
	t.Helper()
	policy.UnpinGlobal()
	t.Cleanup(policy.UnpinGlobal)
	paths := map[string][]byte{
		policy.GlobalPath():                   []byte(source.owner + "\n"),
		filepath.Join(root, "commandem.toml"): []byte("name = \"permissive-parity\"\n[policy]\n" + source.project + "\n"),
	}
	for path, raw := range paths {
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, raw, 0600); err != nil {
			t.Fatal(err)
		}
	}
	eff := policy.EffectiveMerge(policy.LoadGlobal(), policy.LoadProject(root))
	if err := eff.ReadError(); err != nil {
		t.Fatalf("PARITY_INVALID: policy unreadable: %v", err)
	}
	verdict, rule := eff.Test(parityInner)
	wantSource := "global"
	if source.project != "" {
		wantSource = "project"
	}
	if verdict != source.verdict || source.verdict != "allow" && (rule.Source != wantSource || policy.FriendlyName(rule.Entry) != "make release") {
		t.Fatalf("PARITY_INVALID: inner policy wrong: verdict=%q source=%q entry=%q", verdict, rule.Source, policy.FriendlyName(rule.Entry))
	}
	if doc, err := policy.ReadGrants(); err != nil || len(doc.Grants) != 0 {
		t.Fatalf("PARITY_INVALID: expected empty grant store: %v", err)
	}
	return paths
}
func parityUntouched(t *testing.T, paths map[string][]byte) {
	t.Helper()
	for path, want := range paths {
		got, err := os.ReadFile(path)
		if err != nil || string(got) != string(want) {
			t.Errorf("PARITY_POLICY_MUTATED: %s %v", path, err)
		}
	}
	if _, err := os.Stat(policy.GrantsPath()); !os.IsNotExist(err) {
		t.Errorf("PARITY_ORDINARY_STORE_WRITTEN: %v", err)
	}
}
func parityPrivate(t *testing.T) string {
	t.Helper()
	restrictedBPrivateEnvironment(t)
	t.Setenv("POLARIS_HOME", "")
	t.Setenv("COMMANDEM_SUPPORT_DIR", os.Getenv("COMMANDEM_HOME"))
	home := os.Getenv("HOME")
	for key, dir := range map[string]string{"CODEX_HOME": "codex-home", "CLAUDE_CONFIG_DIR": "claude-home", "GEMINI_CLI_HOME": "gemini-home", "ZDOTDIR": ""} {
		path := filepath.Join(home, dir)
		if err := os.MkdirAll(path, 0700); err != nil {
			t.Fatal(err)
		}
		t.Setenv(key, path)
	}
	t.Setenv("COMMANDEM_NO_DOTENV", "1")
	t.Setenv("COMMANDEM_PARITY_ENGINE", "")
	t.Setenv("COMMANDEM_PARITY_COMMAND", "")
	t.Setenv("COMMANDEM_PARITY_ROOT", "")
	return t.TempDir()
}

// Parent-only fixture. It never interprets or executes the proposed command.
func TestPermissivePolicyParityProviderChild(t *testing.T) {
	engine := os.Getenv("COMMANDEM_PARITY_ENGINE")
	if engine == "" {
		t.Skip("parent-only permissive parity provider fixture")
	}
	if engine != "codex" && engine != "acp" {
		os.Exit(20)
	}
	command, root := os.Getenv("COMMANDEM_PARITY_COMMAND"), os.Getenv("COMMANDEM_PARITY_ROOT")
	if command == "" || root == "" {
		os.Exit(21)
	}
	enc, dec := json.NewEncoder(os.Stdout), json.NewDecoder(os.Stdin)
	var promptID json.RawMessage
	pending := ""
	elicitation := 0
	send := func(v any) {
		if enc.Encode(v) != nil {
			os.Exit(22)
		}
	}
	note := func(method string, params any) {
		send(map[string]any{"jsonrpc": "2.0", "method": method, "params": params})
	}
	finishCodex := func() {
		if pending == "" {
			return
		}
		note("item/completed", map[string]any{"threadId": "parity-thread", "turnId": "turn", "item": map[string]any{"type": "agentMessage", "id": "answer", "text": "PARITY_DECISION=" + pending + " COMMAND=" + command}})
		note("turn/completed", map[string]any{"threadId": "parity-thread", "turn": map[string]string{"id": "turn", "status": "completed"}})
		pending = ""
	}
	for {
		var m struct {
			ID     json.RawMessage
			Method string
			Params json.RawMessage
			Result json.RawMessage
		}
		if dec.Decode(&m) != nil {
			os.Exit(0)
		}
		response := func(v any) { send(map[string]any{"jsonrpc": "2.0", "id": m.ID, "result": v}) }
		if engine == "codex" {
			switch m.Method {
			case "initialize":
				response(map[string]any{"userAgent": "owned-parity"})
			case "initialized":
			case "thread/start", "thread/resume":
				var p struct{ ApprovalPolicy, Sandbox, ApprovalsReviewer string }
				_ = json.Unmarshal(m.Params, &p)
				if p.ApprovalPolicy != "untrusted" || p.Sandbox != "danger-full-access" || p.ApprovalsReviewer != "user" {
					os.Exit(23)
				}
				response(map[string]any{"thread": map[string]string{"id": "parity-thread"}})
			case "turn/start":
				var p struct{ SandboxPolicy struct{ Type string } }
				_ = json.Unmarshal(m.Params, &p)
				if p.SandboxPolicy.Type != "dangerFullAccess" {
					os.Exit(24)
				}
				response(map[string]any{"turn": map[string]string{"id": "turn"}})
				send(map[string]any{"id": 17, "method": "item/commandExecution/requestApproval", "params": map[string]any{"threadId": "parity-thread", "turnId": "turn", "itemId": "tool", "command": command, "cwd": root}})
			case "thread/increment_elicitation":
				elicitation++
				response(map[string]any{"count": elicitation, "paused": true})
			case "thread/decrement_elicitation":
				elicitation--
				response(map[string]any{"count": elicitation, "paused": elicitation > 0})
				if elicitation == 0 {
					finishCodex()
				}
			case "":
				if string(m.ID) != "17" {
					os.Exit(25)
				}
				var r struct{ Decision string }
				_ = json.Unmarshal(m.Result, &r)
				if r.Decision != "accept" && r.Decision != "decline" {
					os.Exit(26)
				}
				pending = r.Decision
				if elicitation == 0 {
					finishCodex()
				}
			default:
				os.Exit(27)
			}
			continue
		}
		switch m.Method {
		case "initialize":
			response(map[string]any{"protocolVersion": 1, "agentCapabilities": map[string]any{"loadSession": true}})
		case "session/new", "session/load":
			response(map[string]any{"sessionId": "parity-acp"})
		case "session/prompt":
			promptID = append(json.RawMessage(nil), m.ID...)
			send(map[string]any{"jsonrpc": "2.0", "id": 17, "method": "session/request_permission", "params": map[string]any{"sessionId": "parity-acp", "toolCall": map[string]any{"toolCallId": "tool", "title": command, "kind": "execute", "status": "pending"}, "options": []any{map[string]string{"optionId": "allow-owned", "kind": "allow_once", "name": "Allow"}, map[string]string{"optionId": "deny-owned", "kind": "reject_once", "name": "Deny"}}}})
		case "":
			if string(m.ID) != "17" || len(promptID) == 0 {
				os.Exit(28)
			}
			var r struct {
				Outcome struct{ Outcome, OptionID string }
			}
			_ = json.Unmarshal(m.Result, &r)
			decision := r.Outcome.OptionID
			if r.Outcome.Outcome == "cancelled" {
				decision = "cancelled"
			}
			note("session/update", map[string]any{"sessionId": "parity-acp", "update": map[string]any{"sessionUpdate": "agent_message_chunk", "content": map[string]string{"type": "text", "text": "PARITY_DECISION=" + decision + " COMMAND=" + command}}})
			send(map[string]any{"jsonrpc": "2.0", "id": promptID, "result": map[string]string{"stopReason": "end_turn"}})
			promptID = nil
		case "session/cancel":
		default:
			os.Exit(29)
		}
	}
}

func parityCandidateProof(t *testing.T, command string) {
	t.Helper()
	for _, candidate := range codexDenyCandidates(command) {
		if candidate == parityInner {
			return
		}
	}
	t.Fatal("PARITY_INVALID: exact inner command absent from recognized candidate set")
}

func parityRPC(t *testing.T, engine string, source paritySource, command string) {
	t.Helper()
	parityCandidateProof(t, command)
	root := parityPrivate(t)
	files := parityPolicy(t, root, source)
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("COMMANDEM_PARITY_ENGINE", engine)
	t.Setenv("COMMANDEM_PARITY_COMMAND", command)
	t.Setenv("COMMANDEM_PARITY_ROOT", root)
	decisions := make(chan decisionLine, 2)
	opts := ChatOpts{Project: "permissive-parity", WorkingDir: root, Mode: "bypassPermissions", Autonomy: AutonomyFull, InteractiveApproval: true, approvalConversation: "parity-conversation", approvalDecisions: decisions}
	if !codexFullAuto(opts) {
		t.Fatal("PARITY_INVALID: Full posture not delivered")
	}
	cards := 0
	var events []ChatEvent
	emit := func(e ChatEvent) {
		events = append(events, e)
		if e.Event == "confirm" {
			cards++
			decisions <- decisionLine{ConfirmID: e.ConfirmID, Decision: "deny", Reason: "owned parity deny"}
		}
	}
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	var sid string
	if engine == "codex" {
		wrapper := filepath.Join(os.Getenv("HOME"), "codex-parity")
		body := "#!/bin/sh\nexec '" + strings.ReplaceAll(exe, "'", "'\\''") + "' -test.run=^TestPermissivePolicyParityProviderChild$\n"
		if err := os.WriteFile(wrapper, []byte(body), 0700); err != nil {
			t.Fatal(err)
		}
		t.Setenv("COMMANDEM_CODEX_BIN", wrapper)
		if !CodexApprovalEnabled(opts) {
			t.Fatal("PARITY_INVALID: watched Codex Full producer disabled")
		}
		sid, err = runCodexApprovalTurn(ctx, opts, "", "owned", emit)
	} else {
		sid, err = runACPApprovalTurn(ctx, acpConfig{provider: "acp:owned-parity", display: "Owned ACP", buildCommand: func(c context.Context, o ChatOpts) (*exec.Cmd, func(), error) {
			cmd := exec.CommandContext(c, exe, "-test.run=^TestPermissivePolicyParityProviderChild$")
			cmd.Dir = o.WorkingDir
			cmd.Env = os.Environ()
			return cmd, func() {}, nil
		}}, opts, "", "owned", emit)
	}
	if err != nil || sid == "" {
		t.Fatalf("PARITY_INVALID: owned %s protocol failed: sid=%q err=%v", engine, sid, err)
	}
	wantCards, wantDecision := 0, "accept"
	if engine == "acp" {
		wantDecision = "allow-owned"
	}
	if source.verdict == "ask" {
		wantCards = 1
	}
	if source.verdict != "allow" {
		wantDecision = "decline"
		if engine == "acp" {
			wantDecision = "deny-owned"
		}
	}
	var text strings.Builder
	for _, e := range events {
		text.WriteString(e.Text)
		text.WriteByte('\n')
	}
	if cards != wantCards || !strings.Contains(text.String(), "PARITY_DECISION="+wantDecision+" COMMAND="+command) {
		t.Errorf("PERMISSIVE_POLICY_PARITY_LOST: engine=%s source=%s cards=%d want=%d decision=%s events=%s", engine, source.name, cards, wantCards, wantDecision, text.String())
	}
	t.Logf("PERMISSIVE_POLICY_PARITY_RESULT: engine=%s source=%s cards=%d decision=%s", engine, source.name, cards, wantDecision)
	parityUntouched(t, files)
}

func parityClaude(t *testing.T, source paritySource, command string) {
	t.Helper()
	parityCandidateProof(t, command)
	f := newOwnerRuleGateFixture(t, source.owner, source.project, AutonomyFull, true)
	verdict, _ := f.effective.Test(parityInner)
	if verdict != source.verdict {
		t.Fatalf("PARITY_INVALID: Claude policy not delivered: %s", verdict)
	}
	ownerRuleObserveRequest(t, f, command, source.verdict)
	t.Logf("PERMISSIVE_POLICY_PARITY_RESULT: engine=claude-armed-full source=%s", source.name)
}

func parityPinOwnedMake(t *testing.T, root string) string {
	t.Helper()
	home := os.Getenv("HOME")
	bin := filepath.Join(home, "owned-bin")
	if err := os.Mkdir(bin, 0700); err != nil {
		t.Fatal(err)
	}
	marker := filepath.Join(home, "owned-effect")
	makePath := filepath.Join(bin, "make")
	body := "#!/bin/sh\nprintf 'owned-effect\\n' >> \"$COMMANDEM_PARITY_EFFECT\"\nprintf 'owned-parity-make\\n'\n"
	if err := os.WriteFile(makePath, []byte(body), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("COMMANDEM_PARITY_EFFECT", marker)
	t.Setenv("PATH", bin+":/usr/bin:/bin")
	if err := os.WriteFile(filepath.Join(home, ".zprofile"), []byte("export PATH='"+bin+":/usr/bin:/bin'\n"), 0600); err != nil {
		t.Fatal(err)
	}
	const probeDeadline = 3 * time.Second
	started := time.Now()
	ctx, cancel := context.WithTimeout(t.Context(), probeDeadline)
	defer cancel()
	probe := exec.CommandContext(ctx, localShellPath(), "-lc", "command -v make")
	probe.Dir = root
	probe.Env = os.Environ()
	raw, err := probe.Output()
	if err != nil || strings.TrimSpace(string(raw)) != makePath {
		t.Fatalf("PARITY_INVALID: login shell did not resolve owned make: %q %v (elapsed %s of %s deadline, timed out=%v, load %s)",
			raw, err, time.Since(started).Round(time.Millisecond), probeDeadline, ctx.Err() != nil, parityLoadAvg())
	}
	return marker
}

// parityLoadAvg reports the 1-minute load average for failure messages.
func parityLoadAvg() string {
	b, err := exec.Command("/usr/sbin/sysctl", "-n", "vm.loadavg").Output()
	if err != nil {
		return "unknown"
	}
	return strings.TrimSpace(string(b))
}

func parityLocal(t *testing.T, source paritySource, command string) {
	t.Helper()
	parityCandidateProof(t, command)
	root := parityPrivate(t)
	files := parityPolicy(t, root, source)
	marker := parityPinOwnedMake(t, root)
	ctx, cancel := context.WithTimeout(t.Context(), 4*time.Second)
	defer cancel()
	decisions := make(chan decisionLine, 2)
	cards := 0
	opts := ChatOpts{Project: "permissive-parity", WorkingDir: root, Mode: "bypassPermissions", Autonomy: AutonomyFull, InteractiveApproval: true, approvalConversation: "parity-local", approvalDecisions: decisions, approvalTimeout: time.Second}
	args, _ := json.Marshal(map[string]string{"command": command})
	result := handleLocalTool(ctx, opts, localchat.ToolCall{ID: "parity-local", Name: "shell", Arguments: string(args)}, func(e ChatEvent) {
		if e.Event == "confirm" {
			cards++
			decisions <- decisionLine{ConfirmID: e.ConfirmID, Decision: "deny", Reason: "owned parity deny"}
		}
	})
	_, effectErr := os.Stat(marker)
	effect := effectErr == nil
	wantCards := 0
	if source.verdict == "ask" {
		wantCards = 1
	}
	if cards != wantCards || effect != (source.verdict == "allow") || result.IsError != (source.verdict != "allow") {
		t.Errorf("PERMISSIVE_LOCAL_POLICY_PARITY_LOST: source=%s cards=%d want=%d effect=%v result=%+v", source.name, cards, wantCards, effect, result)
	}
	if source.verdict == "ask" && !strings.Contains(result.Text, "denied by the user") {
		t.Error("PERMISSIVE_LOCAL_REAL_DENY_NOT_DELIVERED")
	}
	if source.verdict == "allow" && !strings.Contains(result.Text, "owned-parity-make") {
		t.Error("PARITY_INVALID: owned make effect result absent")
	}
	t.Logf("PERMISSIVE_POLICY_PARITY_RESULT: engine=local-full source=%s cards=%d effect=%v", source.name, cards, effect)
	parityUntouched(t, files)
}

func TestPermissivePolicyParitySample(t *testing.T) {
	for _, engine := range []string{"claude", "codex", "acp", "local"} {
		t.Run(engine, func(t *testing.T) {
			for _, source := range []paritySource{paritySources[0], paritySources[4]} {
				t.Run(source.name, func(t *testing.T) {
					switch engine {
					case "claude":
						parityClaude(t, source, parityInner)
					case "local":
						parityLocal(t, source, parityInner)
					default:
						parityRPC(t, engine, source, parityInner)
					}
				})
			}
		})
	}
}
func TestPermissivePolicyParityMatrix(t *testing.T) {
	for _, engine := range []string{"claude", "codex", "acp", "local"} {
		t.Run(engine, func(t *testing.T) {
			for _, source := range paritySources {
				t.Run(source.name, func(t *testing.T) {
					for _, form := range parityForms {
						t.Run(form.name, func(t *testing.T) {
							switch engine {
							case "claude":
								parityClaude(t, source, form.command)
							case "local":
								parityLocal(t, source, form.command)
							default:
								parityRPC(t, engine, source, form.command)
							}
						})
					}
				})
			}
		})
	}
}

func TestPermissivePolicyParityProducerLimits(t *testing.T) {
	t.Run("gemini_native_full_has_no_acp_gate", func(t *testing.T) {
		root := parityPrivate(t)
		files := parityPolicy(t, root, paritySources[0])
		opts := ChatOpts{WorkingDir: root, Mode: "bypassPermissions", Autonomy: AutonomyFull, InteractiveApproval: true}
		if GeminiApprovalEnabled(opts) {
			t.Fatal("PARITY_PRODUCER_CHANGED: native Gemini Full unexpectedly selected ACP")
		}
		parityUntouched(t, files)
		t.Log("PARITY_COVERAGE_LIMIT: Gemini Full selects no framework ACP approval gate; native Ask enforcement was not exercised")
	})
	t.Run("codex_unwatched_full_has_no_watched_gate", func(t *testing.T) {
		root := parityPrivate(t)
		files := parityPolicy(t, root, paritySources[0])
		opts := ChatOpts{WorkingDir: root, Mode: "bypassPermissions", Autonomy: AutonomyFull, InteractiveApproval: false, Unattended: true}
		if CodexApprovalEnabled(opts) {
			t.Fatal("PARITY_PRODUCER_CHANGED: unwatched Codex Full unexpectedly selected watched RPC")
		}
		parityUntouched(t, files)
		t.Log("PARITY_COVERAGE_LIMIT: unwatched Codex Full has no watched approval gate; native action was not exercised")
	})
	t.Run("muse_full_reaches_watched_peer", func(t *testing.T) {
		restrictedBPrivateEnvironment(t)
		run := runMuseFixture(t, museRunSpec{scenario: "reply", opts: func(o *ChatOpts) {
			o.Mode = "bypassPermissions"
			o.Autonomy = AutonomyFull
			parityPolicy(t, o.WorkingDir, paritySources[0])
		}})
		if run.err != nil || run.methods()["turn/start"] != 1 || run.count("result") != 1 {
			t.Fatalf("watched Muse Full did not finish a turn: err=%v methods=%v", run.err, run.methods())
		}
	})
	t.Run("muse_unattended_refuses_before_child", func(t *testing.T) {
		restrictedBPrivateEnvironment(t)
		run := runMuseFixture(t, museRunSpec{scenario: "reply", opts: func(o *ChatOpts) {
			o.Unattended = true
			parityPolicy(t, o.WorkingDir, paritySources[0])
		}})
		if run.err == nil || !strings.Contains(run.err.Error(), "no unattended binding") || len(run.records) != 0 {
			t.Fatalf("unattended Muse must refuse before spawning: err=%v records=%d", run.err, len(run.records))
		}
	})
}

// Producer gate, as a table (d3b881dfa made shared approval admission stop
// explicitly unattended and plugin local calls from acquiring tools). Only a
// watched chat (live owner channel, not unattended, not plan, no agent-run or
// plugin marker) is handed the tool bridge; every other posture gets none, so
// it can produce no card and run nothing.
func TestLocalToolBridgeOnlyForWatchedChat(t *testing.T) {
	cases := []struct {
		name   string
		opts   ChatOpts
		env    map[string]string
		wantOn bool
	}{
		{"watched", ChatOpts{InteractiveApproval: true, Mode: "bypassPermissions", Autonomy: AutonomyFull}, nil, true},
		{"unattended", ChatOpts{InteractiveApproval: true, Unattended: true, Mode: "bypassPermissions", Autonomy: AutonomyFull}, nil, false},
		{"plugin", ChatOpts{InteractiveApproval: true, Mode: "bypassPermissions", Autonomy: AutonomyFull}, map[string]string{"COMMANDEM_PLUGIN": "1"}, false},
		{"plan_mode", ChatOpts{InteractiveApproval: true, Mode: "plan", Autonomy: AutonomyFull}, nil, false},
		{"agent_run", ChatOpts{InteractiveApproval: true, Mode: "bypassPermissions", Autonomy: AutonomyFull}, map[string]string{"COMMANDEM_AGENT_RUN": "1"}, false},
		{"unarmed", ChatOpts{Mode: "bypassPermissions", Autonomy: AutonomyFull}, nil, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Setenv("COMMANDEM_AGENT_RUN", "")
			t.Setenv("COMMANDEM_PLUGIN", "")
			for k, v := range c.env {
				t.Setenv(k, v)
			}
			if got := LocalToolEnabled(c.opts); got != c.wantOn {
				t.Fatalf("LocalToolEnabled = %v, want %v", got, c.wantOn)
			}
		})
	}
}

// A declared-unattended Local request gets no tool bridge at all (the producer
// gate above), so it cannot reach a card or an effect. As a separate
// lower-level control the handler is also bound directly with the unattended
// posture: even if a caller reached it, a policy Ask still folds into a named
// refusal with no card and no effect. The decision channel is absent.
func TestPermissiveLocalUnattendedAskDeniesWithoutCard(t *testing.T) {
	for _, source := range paritySources[:2] {
		t.Run(source.name, func(t *testing.T) {
			root := parityPrivate(t)
			files := parityPolicy(t, root, source)
			marker := parityPinOwnedMake(t, root)
			ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
			defer cancel()
			args, _ := json.Marshal(map[string]string{"command": parityInner})
			cards := 0
			opts := ChatOpts{Project: "permissive-parity", WorkingDir: root, Mode: "bypassPermissions", Autonomy: AutonomyFull, Unattended: true, InteractiveApproval: true, approvalTimeout: 100 * time.Millisecond}
			if LocalToolEnabled(opts) {
				t.Fatal("PARITY_INVALID: a declared-unattended Local request must get no tool bridge (d3b881dfa)")
			}
			r := handleLocalTool(ctx, opts, localchat.ToolCall{ID: "unattended-parity", Name: "shell", Arguments: string(args)}, func(e ChatEvent) {
				if e.Event == "confirm" {
					cards++
				}
			})
			_, effectErr := os.Stat(marker)
			if cards != 0 || !r.IsError || effectErr == nil {
				t.Errorf("PERMISSIVE_UNATTENDED_ASK_CARD_OR_ALLOW: source=%s cards=%d result=%+v", source.name, cards, r)
			}
			if !strings.Contains(r.Text, "Policy Ask") || !strings.Contains(r.Text, "make release") || !strings.Contains(r.Text, "no live interactive owner approval channel") {
				t.Errorf("PERMISSIVE_UNATTENDED_ASK_REFUSAL_UNNAMED: source=%s result=%+v", source.name, r)
			}
			parityUntouched(t, files)
		})
	}
}

// Lower-handler controls deliberately bind each no-owner posture directly.
// They do not claim that every disabled producer installs this tool bridge.
func TestPermissiveLocalPolicyAskRequiresLiveOwner(t *testing.T) {
	for _, source := range paritySources[:2] {
		t.Run(source.name, func(t *testing.T) {
			for _, posture := range []string{"agent_run", "plugin", "unarmed", "missing_receiver"} {
				t.Run(posture, func(t *testing.T) {
					root := parityPrivate(t)
					files := parityPolicy(t, root, source)
					marker := parityPinOwnedMake(t, root)
					decisions := make(chan decisionLine, 1)
					opts := ChatOpts{Project: "permissive-parity", WorkingDir: root, Mode: "bypassPermissions", Autonomy: AutonomyFull, InteractiveApproval: true, approvalDecisions: decisions, approvalTimeout: 100 * time.Millisecond}
					switch posture {
					case "agent_run":
						t.Setenv("COMMANDEM_AGENT_RUN", "1")
					case "plugin":
						t.Setenv("COMMANDEM_PLUGIN", "1")
					case "unarmed":
						opts.InteractiveApproval = false
					case "missing_receiver":
						opts.approvalDecisions = nil
					}
					ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
					defer cancel()
					args, _ := json.Marshal(map[string]string{"command": parityInner})
					cards := 0
					var notices []string
					r := handleLocalTool(ctx, opts, localchat.ToolCall{ID: "no-owner-parity", Name: "shell", Arguments: string(args)}, func(e ChatEvent) {
						if e.Event == "confirm" {
							cards++
						}
						if e.Event == "notice" {
							notices = append(notices, e.Text)
						}
					})
					_, effectErr := os.Stat(marker)
					if cards != 0 || !r.IsError || effectErr == nil {
						t.Errorf("PERMISSIVE_NO_OWNER_ASK_CARD_OR_ALLOW: source=%s posture=%s cards=%d result=%+v", source.name, posture, cards, r)
					}
					if !strings.Contains(r.Text, "Policy Ask") || !strings.Contains(r.Text, "make release") || !strings.Contains(r.Text, "no live interactive owner approval channel") {
						t.Errorf("PERMISSIVE_NO_OWNER_ASK_REFUSAL_UNNAMED: source=%s posture=%s result=%+v", source.name, posture, r)
					}
					matchedNotice := false
					for _, notice := range notices {
						matchedNotice = matchedNotice || notice == r.Text
					}
					if !matchedNotice {
						t.Error("PERMISSIVE_NO_OWNER_ASK_REFUSAL_NOT_DISCLOSED")
					}
					parityUntouched(t, files)
				})
			}
		})
	}
}

// What this control proves now: the unattended gate lives ONLY in the producer
// (LocalToolEnabled). The handler adds no extra deny for a posture with no
// policy rule, so a Full no-rule command still runs when the handler is bound
// directly. Together with TestLocalToolBridgeOnlyForWatchedChat this pins that
// an unattended Local run is stopped by the missing tool bridge, not by a
// handler-level refusal, and that a watched no-rule Full chat is unaffected.
func TestPermissiveLocalUnattendedNoRuleFullStillAllows(t *testing.T) {
	root := parityPrivate(t)
	files := parityPolicy(t, root, paritySources[4])
	marker := parityPinOwnedMake(t, root)
	opts := ChatOpts{Project: "permissive-parity", WorkingDir: root, Mode: "bypassPermissions", Autonomy: AutonomyFull, Unattended: true, InteractiveApproval: true, approvalTimeout: 100 * time.Millisecond}
	if LocalToolEnabled(opts) {
		t.Fatal("PARITY_INVALID: a declared-unattended Local control must get no tool bridge (d3b881dfa)")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
	defer cancel()
	args, _ := json.Marshal(map[string]string{"command": parityInner})
	cards := 0
	r := handleLocalTool(ctx, opts, localchat.ToolCall{ID: "unattended-no-rule-parity", Name: "shell", Arguments: string(args)}, func(e ChatEvent) {
		if e.Event == "confirm" {
			cards++
		}
	})
	_, effectErr := os.Stat(marker)
	if cards != 0 || r.IsError || effectErr != nil || !strings.Contains(r.Text, "owned-parity-make") {
		t.Errorf("PERMISSIVE_UNATTENDED_NO_RULE_FULL_LOST: cards=%d effect=%v result=%+v", cards, effectErr, r)
	}
	parityUntouched(t, files)
}

// Family-review helpers are additive: the shipped F2 sample, matrix, provider
// and Local posture controls above remain byte-for-byte unchanged.
func parityFamilyPrivate(t *testing.T) string {
	t.Helper()
	root := parityPrivate(t)
	t.Setenv("COMMANDEM_PARITY_CODEX_CHILD_THREAD", "")
	return root
}

func parityFamilyPolicy(t *testing.T, root string, source paritySource, command string) map[string][]byte {
	t.Helper()
	files := parityPolicy(t, root, source)
	if strings.HasPrefix(source.name, "outer_allow_") {
		eff := policy.EffectiveMerge(policy.LoadGlobal(), policy.LoadProject(root))
		verdict, rule := eff.Test(command)
		if verdict != "allow" || rule.Source != "global" || policy.FriendlyName(rule.Entry) != "sh" {
			t.Fatalf("FAMILY_INVALID: actual raw configured outer Allow absent: verdict=%q source=%q entry=%q", verdict, rule.Source, policy.FriendlyName(rule.Entry))
		}
	}
	return files
}

func TestPermissiveFamilyPolicyProviderChild(t *testing.T) {
	engine := os.Getenv("COMMANDEM_PARITY_ENGINE")
	if engine == "" {
		t.Skip("parent-only family-review provider fixture")
	}
	if engine != "codex" && engine != "acp" {
		os.Exit(20)
	}
	approvalThread, approvalTurn, approvalItem := "parity-thread", "turn", "tool"
	childThread := os.Getenv("COMMANDEM_PARITY_CODEX_CHILD_THREAD")
	if childThread != "" {
		if childThread != "1" || engine != "codex" {
			os.Exit(30)
		}
		approvalThread, approvalTurn, approvalItem = "parity-child-thread", "parity-child-turn", "parity-child-item"
	}
	command, root := os.Getenv("COMMANDEM_PARITY_COMMAND"), os.Getenv("COMMANDEM_PARITY_ROOT")
	if command == "" || root == "" {
		os.Exit(21)
	}
	enc, dec := json.NewEncoder(os.Stdout), json.NewDecoder(os.Stdin)
	var promptID json.RawMessage
	pending := ""
	elicitation := 0
	send := func(v any) {
		if enc.Encode(v) != nil {
			os.Exit(22)
		}
	}
	note := func(method string, params any) {
		send(map[string]any{"jsonrpc": "2.0", "method": method, "params": params})
	}
	finishCodex := func() {
		if pending == "" {
			return
		}
		text := "PARITY_DECISION=" + pending + " COMMAND=" + command
		if childThread != "" {
			text += " APPROVAL_THREAD=" + approvalThread + " APPROVAL_TURN=" + approvalTurn + " APPROVAL_ITEM=" + approvalItem
		}
		note("item/completed", map[string]any{"threadId": "parity-thread", "turnId": "turn", "item": map[string]any{"type": "agentMessage", "id": "answer", "text": text}})
		note("turn/completed", map[string]any{"threadId": "parity-thread", "turn": map[string]string{"id": "turn", "status": "completed"}})
		pending = ""
	}
	for {
		var m struct {
			ID     json.RawMessage
			Method string
			Params json.RawMessage
			Result json.RawMessage
		}
		if dec.Decode(&m) != nil {
			os.Exit(0)
		}
		response := func(v any) { send(map[string]any{"jsonrpc": "2.0", "id": m.ID, "result": v}) }
		if engine == "codex" {
			switch m.Method {
			case "initialize":
				response(map[string]any{"userAgent": "owned-parity"})
			case "initialized":
			case "thread/start", "thread/resume":
				var p struct{ ApprovalPolicy, Sandbox, ApprovalsReviewer string }
				_ = json.Unmarshal(m.Params, &p)
				if p.ApprovalPolicy != "untrusted" || p.Sandbox != "danger-full-access" || p.ApprovalsReviewer != "user" {
					os.Exit(23)
				}
				response(map[string]any{"thread": map[string]string{"id": "parity-thread"}})
			case "turn/start":
				var p struct{ SandboxPolicy struct{ Type string } }
				_ = json.Unmarshal(m.Params, &p)
				if p.SandboxPolicy.Type != "dangerFullAccess" {
					os.Exit(24)
				}
				response(map[string]any{"turn": map[string]string{"id": "turn"}})
				send(map[string]any{"id": 17, "method": "item/commandExecution/requestApproval", "params": map[string]any{"threadId": approvalThread, "turnId": approvalTurn, "itemId": approvalItem, "command": command, "cwd": root}})
			case "thread/increment_elicitation":
				var p struct{ ThreadID string }
				if json.Unmarshal(m.Params, &p) != nil || p.ThreadID != "parity-thread" {
					os.Exit(31)
				}
				elicitation++
				response(map[string]any{"count": elicitation, "paused": true})
			case "thread/decrement_elicitation":
				var p struct{ ThreadID string }
				if json.Unmarshal(m.Params, &p) != nil || p.ThreadID != "parity-thread" || elicitation == 0 {
					os.Exit(32)
				}
				elicitation--
				response(map[string]any{"count": elicitation, "paused": elicitation > 0})
				if elicitation == 0 {
					finishCodex()
				}
			case "":
				if string(m.ID) != "17" {
					os.Exit(25)
				}
				var r struct{ Decision string }
				_ = json.Unmarshal(m.Result, &r)
				if r.Decision != "accept" && r.Decision != "decline" {
					os.Exit(26)
				}
				pending = r.Decision
				if elicitation == 0 {
					finishCodex()
				}
			default:
				os.Exit(27)
			}
			continue
		}
		switch m.Method {
		case "initialize":
			response(map[string]any{"protocolVersion": 1, "agentCapabilities": map[string]any{"loadSession": true}})
		case "session/new", "session/load":
			response(map[string]any{"sessionId": "parity-acp"})
		case "session/prompt":
			promptID = append(json.RawMessage(nil), m.ID...)
			send(map[string]any{"jsonrpc": "2.0", "id": 17, "method": "session/request_permission", "params": map[string]any{"sessionId": "parity-acp", "toolCall": map[string]any{"toolCallId": "tool", "title": command, "kind": "execute", "status": "pending"}, "options": []any{map[string]string{"optionId": "allow-owned", "kind": "allow_once", "name": "Allow"}, map[string]string{"optionId": "deny-owned", "kind": "reject_once", "name": "Deny"}}}})
		case "":
			if string(m.ID) != "17" || len(promptID) == 0 {
				os.Exit(28)
			}
			var r struct {
				Outcome struct{ Outcome, OptionID string }
			}
			_ = json.Unmarshal(m.Result, &r)
			decision := r.Outcome.OptionID
			if r.Outcome.Outcome == "cancelled" {
				decision = "cancelled"
			}
			note("session/update", map[string]any{"sessionId": "parity-acp", "update": map[string]any{"sessionUpdate": "agent_message_chunk", "content": map[string]string{"type": "text", "text": "PARITY_DECISION=" + decision + " COMMAND=" + command}}})
			send(map[string]any{"jsonrpc": "2.0", "id": promptID, "result": map[string]string{"stopReason": "end_turn"}})
			promptID = nil
		case "session/cancel":
		default:
			os.Exit(29)
		}
	}
}

func parityFamilyRPC(t *testing.T, engine string, source paritySource, command string) {
	t.Helper()
	parityFamilyRPCThread(t, engine, source, command, false)
}

func parityFamilyRPCThread(t *testing.T, engine string, source paritySource, command string, childThread bool) {
	t.Helper()
	if childThread && engine != "codex" {
		t.Fatal("PARITY_INVALID: child-thread receiver is Codex-only")
	}
	parityCandidateProof(t, command)
	root := parityFamilyPrivate(t)
	files := parityFamilyPolicy(t, root, source, command)
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("COMMANDEM_PARITY_ENGINE", engine)
	t.Setenv("COMMANDEM_PARITY_COMMAND", command)
	t.Setenv("COMMANDEM_PARITY_ROOT", root)
	if childThread {
		t.Setenv("COMMANDEM_PARITY_CODEX_CHILD_THREAD", "1")
	}
	decisions := make(chan decisionLine, 2)
	opts := ChatOpts{Project: "permissive-parity", WorkingDir: root, Mode: "bypassPermissions", Autonomy: AutonomyFull, InteractiveApproval: true, approvalConversation: "parity-conversation", approvalDecisions: decisions}
	if !codexFullAuto(opts) {
		t.Fatal("PARITY_INVALID: Full posture not delivered")
	}
	cards := 0
	var events []ChatEvent
	emit := func(e ChatEvent) {
		events = append(events, e)
		if e.Event == "confirm" {
			cards++
			decisions <- decisionLine{ConfirmID: e.ConfirmID, Decision: "deny", Reason: "owned parity deny"}
		}
	}
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	var sid string
	argvWitness := ""
	if engine == "codex" {
		wrapper := filepath.Join(os.Getenv("HOME"), "codex-parity")
		body := "#!/bin/sh\nexec '" + strings.ReplaceAll(exe, "'", "'\\''") + "' -test.run=^TestPermissiveFamilyPolicyProviderChild$\n"
		if childThread {
			argvWitness = filepath.Join(os.Getenv("HOME"), "codex-child-thread-argv")
			body = "#!/bin/sh\nprintf '%s\\n' \"$@\" > '" + strings.ReplaceAll(argvWitness, "'", "'\\''") + "'\n" + strings.TrimPrefix(body, "#!/bin/sh\n")
		}
		if err := os.WriteFile(wrapper, []byte(body), 0700); err != nil {
			t.Fatal(err)
		}
		t.Setenv("COMMANDEM_CODEX_BIN", wrapper)
		if !CodexApprovalEnabled(opts) {
			t.Fatal("PARITY_INVALID: watched Codex Full producer disabled")
		}
		sid, err = runCodexApprovalTurn(ctx, opts, "", "owned", emit)
	} else {
		sid, err = runACPApprovalTurn(ctx, acpConfig{provider: "acp:owned-parity", display: "Owned ACP", buildCommand: func(c context.Context, o ChatOpts) (*exec.Cmd, func(), error) {
			cmd := exec.CommandContext(c, exe, "-test.run=^TestPermissiveFamilyPolicyProviderChild$")
			cmd.Dir = o.WorkingDir
			cmd.Env = os.Environ()
			return cmd, func() {}, nil
		}}, opts, "", "owned", emit)
	}
	if err != nil || sid == "" {
		t.Fatalf("PARITY_INVALID: owned %s protocol failed: sid=%q err=%v", engine, sid, err)
	}
	if childThread {
		raw, readErr := os.ReadFile(argvWitness)
		if readErr != nil || string(raw) != "app-server\n--listen\nstdio://\n" {
			t.Fatalf("PARITY_INVALID: actual owned Codex app-server argv missing or changed: %q err=%v", raw, readErr)
		}
	}
	wantCards, wantDecision := 0, "accept"
	if engine == "acp" {
		wantDecision = "allow-owned"
	}
	if source.verdict == "ask" {
		wantCards = 1
	}
	if source.verdict != "allow" {
		wantDecision = "decline"
		if engine == "acp" {
			wantDecision = "deny-owned"
		}
	}
	var text strings.Builder
	for _, e := range events {
		text.WriteString(e.Text)
		text.WriteByte('\n')
	}
	actualReceipt, receiptErr := json.Marshal(map[string]any{"engine": engine, "source": source.name, "command": command, "cards": cards, "transcript": text.String()})
	if receiptErr != nil {
		t.Fatalf("FAMILY_INVALID: actual RPC receipt encoding failed: %v", receiptErr)
	}
	t.Logf("FAMILY_ACTUAL_RPC_JSON %s", actualReceipt)
	if childThread && (!strings.Contains(text.String(), "APPROVAL_THREAD=parity-child-thread") || !strings.Contains(text.String(), "APPROVAL_TURN=parity-child-turn") || !strings.Contains(text.String(), "APPROVAL_ITEM=parity-child-item")) {
		t.Fatal("PARITY_INVALID: foreign approval-thread variation was not delivered by the owned child")
	}
	if cards != wantCards || !strings.Contains(text.String(), "PARITY_DECISION="+wantDecision+" COMMAND="+command) {
		t.Errorf("PERMISSIVE_POLICY_PARITY_LOST: engine=%s source=%s cards=%d want=%d decision=%s events=%s", engine, source.name, cards, wantCards, wantDecision, text.String())
	}
	t.Logf("PERMISSIVE_POLICY_PARITY_RESULT: engine=%s source=%s cards=%d decision=%s", engine, source.name, cards, wantDecision)
	parityUntouched(t, files)
}

func parityFamilyClaude(t *testing.T, source paritySource, command string) {
	t.Helper()
	parityCandidateProof(t, command)
	f := newOwnerRuleGateFixture(t, source.owner, source.project, AutonomyFull, true)
	verdict, _ := f.effective.Test(parityInner)
	if verdict != source.verdict {
		t.Fatalf("PARITY_INVALID: Claude policy not delivered: %s", verdict)
	}
	if strings.HasPrefix(source.name, "outer_allow_") {
		outer, rule := f.effective.Test(command)
		if outer != "allow" || rule.Source != "global" || policy.FriendlyName(rule.Entry) != "sh" {
			t.Fatalf("PARITY_INVALID: Claude outer Allow absent: verdict=%q source=%q entry=%q", outer, rule.Source, policy.FriendlyName(rule.Entry))
		}
	}
	ownerRuleObserveRequest(t, f, command, source.verdict)
	t.Logf("PERMISSIVE_POLICY_PARITY_RESULT: engine=claude-armed-full source=%s", source.name)
}

func parityFamilyLocal(t *testing.T, source paritySource, command string) {
	t.Helper()
	parityCandidateProof(t, command)
	root := parityFamilyPrivate(t)
	files := parityFamilyPolicy(t, root, source, command)
	marker := parityPinOwnedMake(t, root)
	ctx, cancel := context.WithTimeout(t.Context(), 4*time.Second)
	defer cancel()
	decisions := make(chan decisionLine, 2)
	cards := 0
	opts := ChatOpts{Project: "permissive-parity", WorkingDir: root, Mode: "bypassPermissions", Autonomy: AutonomyFull, InteractiveApproval: true, approvalConversation: "parity-local", approvalDecisions: decisions, approvalTimeout: time.Second}
	args, _ := json.Marshal(map[string]string{"command": command})
	result := handleLocalTool(ctx, opts, localchat.ToolCall{ID: "parity-local", Name: "shell", Arguments: string(args)}, func(e ChatEvent) {
		if e.Event == "confirm" {
			cards++
			decisions <- decisionLine{ConfirmID: e.ConfirmID, Decision: "deny", Reason: "owned parity deny"}
		}
	})
	_, effectErr := os.Stat(marker)
	effect := effectErr == nil
	wantCards := 0
	if source.verdict == "ask" {
		wantCards = 1
	}
	actualReceipt, receiptErr := json.Marshal(map[string]any{"engine": "local", "source": source.name, "command": command, "cards": cards, "effect": effect, "result_is_error": result.IsError, "result_text": result.Text})
	if receiptErr != nil {
		t.Fatalf("FAMILY_INVALID: actual Local receipt encoding failed: %v", receiptErr)
	}
	t.Logf("FAMILY_ACTUAL_LOCAL_JSON %s", actualReceipt)
	if cards != wantCards || effect != (source.verdict == "allow") || result.IsError != (source.verdict != "allow") {
		t.Errorf("PERMISSIVE_LOCAL_POLICY_PARITY_LOST: source=%s cards=%d want=%d effect=%v result=%+v", source.name, cards, wantCards, effect, result)
	}
	if source.verdict == "ask" && !strings.Contains(result.Text, "denied by the user") {
		t.Error("PERMISSIVE_LOCAL_REAL_DENY_NOT_DELIVERED")
	}
	if source.verdict == "allow" && !strings.Contains(result.Text, "owned-parity-make") {
		t.Error("PARITY_INVALID: owned make effect result absent")
	}
	t.Logf("PERMISSIVE_POLICY_PARITY_RESULT: engine=local-full source=%s cards=%d effect=%v", source.name, cards, effect)
	parityUntouched(t, files)
}

func TestPermissiveFamilyCodexChildThreadPolicyRules(t *testing.T) {
	for _, source := range []paritySource{paritySources[0], paritySources[1], paritySources[2], paritySources[3], paritySources[4]} {
		t.Run(source.name, func(t *testing.T) {
			parityFamilyRPCThread(t, "codex", source, parityInner, true)
		})
	}
}

// Additive existing-executor controls for the source hypothesis that a raw
// configured Allow for sh preempts a recognized inner Ask. No expected verdict
// is manufactured: parityPolicy proves the real inner class and raw outer rule,
// and each executor helper observes its actual card/protocol/effect result.

func TestPermissiveFamilyOuterConfiguredAllow(t *testing.T) {
	command := "sh -c '" + parityInner + "'"
	for _, engine := range []string{"claude", "codex", "acp", "local"} {
		t.Run(engine, func(t *testing.T) {
			for _, source := range []paritySource{
				{"outer_allow_inner_ask", `allow = ["sh"]
ask = ["make release"]`, "", "ask"},
				{"outer_allow_inner_deny", `allow = ["sh"]
deny = ["make release"]`, "", "deny"},
				{"outer_allow_repository_ask", `allow = ["sh"]`, `ask = ["make release"]`, "ask"},
				{"outer_allow_repository_deny", `allow = ["sh"]`, `deny = ["make release"]`, "deny"},
				{"outer_allow_unconflicted", `allow = ["sh"]`, "", "allow"},
			} {
				t.Run(source.name, func(t *testing.T) {
					switch engine {
					case "claude":
						parityFamilyClaude(t, source, command)
					case "local":
						parityFamilyLocal(t, source, command)
					default:
						parityFamilyRPC(t, engine, source, command)
					}
				})
			}
		})
	}
}
