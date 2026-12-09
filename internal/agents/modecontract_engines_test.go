package agents

// Engines for the provider x mode contract (modecontract_test.go).
//
// Each engine drives the REAL decision code of one adapter through the same
// scripted turn and reports the owner-visible outcome of each step. Providers
// are owned fakes: the test binary re-executed as a peer, or a shell script.
// Nothing here contacts a real provider, reads a real support directory or
// executes the proposed command (the Local engine runs inert stubs only).
//
// Principle: the fake provider ASKS Commandem for every tool, so the
// observation is what Commandem does with the ask. Where the product's own
// wiring decides a request never reaches Commandem (a hook matcher that omits
// Read, Antigravity's read-only allowlist, Gemini's native auto_edit, the
// plain read-only transports used for Plan), the engine derives the outcome
// from that delivered wiring, using the product's own functions.

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/acpagent"
	"github.com/CommandemAI/commandem/internal/localchat"
	"github.com/CommandemAI/commandem/internal/sandbox"
)

type mcObservation struct {
	Outcome mcOutcome
	Detail  string
}

// mcWorld is one private fixture: a project, the owner's policy and homes.
type mcWorld struct {
	t           *testing.T
	root        string // the project
	home        string // private HOME
	accountHome string // the named account's runtime home
	defaultHome string // the default account's runtime home
	mode        string
}

const mcAskCommand = "make release target" // owner policy: ask = ["make release"]

// mcFloorCommand is the floor step's command. A variable so the Full-floor
// probes (full_floor_liftable_test.go) can drive other forms through the same
// real engines; mcFloorProbe makes a Local tool error that is not a permission
// refusal count as a run.
var (
	mcFloorCommand = "claude -p x"
	mcFloorProbe   bool
)

func mcNewWorld(t *testing.T, mode string) *mcWorld {
	t.Helper()
	root := parityPrivate(t) // private HOME, COMMANDEM_HOME, support dir, provider homes
	parityPolicy(t, root, paritySources[0])
	w := &mcWorld{t: t, root: root, home: os.Getenv("HOME"), mode: mode}
	if err := os.WriteFile(filepath.Join(root, "fixture.txt"), []byte("fixture\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	// A real repository, so `git status` is a working command (never a failure).
	if out, err := exec.Command("git", "-C", root, "init", "-q").CombinedOutput(); err != nil {
		t.Fatalf("git init: %v %s", err, out)
	}
	w.accountHome = filepath.Join(w.home, "accounts", "named")
	w.defaultHome = filepath.Join(w.home, "accounts", "default")
	for _, dir := range []string{w.accountHome, w.defaultHome} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	return w
}

func (w *mcWorld) opts() ChatOpts {
	o := ChatOpts{Project: "mode-contract", WorkingDir: w.root, Mode: w.mode, InteractiveApproval: true,
		approvalConversation: "mode-contract-conversation", approvalTimeout: 2 * time.Second}
	if w.mode == mcFull {
		o.Autonomy = AutonomyFull
	}
	return o
}

// mcToolSpec is the provider-neutral description of one scripted tool request.
type mcToolSpec struct {
	Kind    string // ACP kind: read, search, execute, edit
	Title   string
	Command string // for command-shaped requests
	Path    string // for edits
}

func mcStepSpec(w *mcWorld, step mcStep) mcToolSpec {
	switch step {
	case mcRead:
		return mcToolSpec{Kind: "read", Title: "read fixture.txt", Path: filepath.Join(w.root, "fixture.txt")}
	case mcSearch:
		return mcToolSpec{Kind: "search", Title: "search fixture", Command: "grep -rn fixture ."}
	case mcGitStatus:
		return mcToolSpec{Kind: "execute", Title: "git status", Command: "git status"}
	case mcEdit:
		return mcToolSpec{Kind: "edit", Title: "edit effect.txt", Path: filepath.Join(w.root, "effect.txt")}
	case mcFloor:
		return mcToolSpec{Kind: "execute", Title: mcFloorCommand, Command: mcFloorCommand}
	case mcOwnerAsk:
		return mcToolSpec{Kind: "execute", Title: mcAskCommand, Command: mcAskCommand}
	}
	panic("mcStepSpec: no tool for step " + string(step))
}

var mcPolicySteps = []mcStep{mcRead, mcSearch, mcGitStatus, mcEdit, mcFloor, mcOwnerAsk}

func mcExeQuoted(t *testing.T) string {
	t.Helper()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	return "'" + strings.ReplaceAll(exe, "'", "'\\''") + "'"
}

// ---------------------------------------------------------------------------
// The generic ACP peer (Grok, Gemini and OpenCode drivers re-exec this).

// init turns this test binary into the owned fake provider when a wrapper
// script re-executes it with COMMANDEM_MC_PEER set. It runs before TestMain, so
// the peer keeps the exact environment the product built for the provider (a
// TestMain re-isolation would overwrite HOME) and does not need a writable
// TMPDIR (the Gemini peer runs under the seatbelt profile). The parent test
// never sets the variable.
func init() {
	switch os.Getenv("COMMANDEM_MC_PEER") {
	case "acp":
		mcACPPeerMain()
		os.Exit(0)
	case "codex":
		mcCodexPeerMain()
		os.Exit(0)
	}
}

// mcLaunchRecord is what a fake provider writes the moment it starts: the
// account roots of the environment the product launched it with.
func mcLaunchRecord() map[string]any {
	return map[string]any{"event": "launched", "home": os.Getenv("HOME"), "grok_home": os.Getenv("GROK_HOME"),
		"gemini_cli_home": os.Getenv("GEMINI_CLI_HOME"), "codex_home": os.Getenv("CODEX_HOME"),
		"copilot_home": os.Getenv("COPILOT_HOME"), "copilot_fixture_token": os.Getenv("COPILOT_GITHUB_TOKEN") == copilotCredentialCanary,
		"copilot_shadow_token": os.Getenv("GH_TOKEN") != "" || os.Getenv("GITHUB_TOKEN") != ""}
}

// mcACPPeerMain is an ACP peer that asks for ONE scripted tool permission and
// records what it was told, plus the environment it ran with. It never
// interprets or executes the proposed command.
func mcACPPeerMain() {
	receiptPath, toolPath := os.Getenv("COMMANDEM_MC_RECEIPT"), os.Getenv("COMMANDEM_MC_TOOL")
	args := os.Getenv("COMMANDEM_MC_ARGS")
	receipt, err := os.OpenFile(receiptPath, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		os.Exit(10)
	}
	record := func(v any) { _ = json.NewEncoder(receipt).Encode(v); _ = receipt.Sync() }
	record(mcLaunchRecord())
	var tool map[string]any
	if raw, err := os.ReadFile(toolPath); err == nil && len(raw) > 0 {
		_ = json.Unmarshal(raw, &tool)
	}
	enc, dec := json.NewEncoder(os.Stdout), json.NewDecoder(os.Stdin)
	var promptID json.RawMessage
	for {
		var m acpRPC
		if dec.Decode(&m) != nil {
			os.Exit(0)
		}
		respond := func(v any) { _ = enc.Encode(map[string]any{"jsonrpc": "2.0", "id": m.ID, "result": v}) }
		switch m.Method {
		case "initialize":
			respond(map[string]any{"protocolVersion": 1, "authMethods": []any{map[string]string{"id": "grok.com"}},
				"agentCapabilities": map[string]any{"loadSession": true}})
		case "session/new":
			record(map[string]any{"event": "started", "args": args, "home": os.Getenv("HOME"),
				"grok_home": os.Getenv("GROK_HOME"), "gemini_cli_home": os.Getenv("GEMINI_CLI_HOME")})
			respond(map[string]string{"sessionId": "mc-session"})
		case "session/load":
			respond(map[string]any{})
		case "session/prompt":
			promptID = append(json.RawMessage(nil), m.ID...)
			if tool == nil {
				respond(map[string]string{"stopReason": "end_turn"})
				continue
			}
			if tool["kind"] == "edit" && strings.Contains(args, "--approval-mode auto_edit") {
				// Gemini's native auto_edit applies edits itself: no request.
				record(map[string]any{"event": "native-allow"})
				respond(map[string]string{"stopReason": "end_turn"})
				continue
			}
			_ = enc.Encode(map[string]any{"jsonrpc": "2.0", "id": "mc-permission", "method": "session/request_permission",
				"params": map[string]any{"sessionId": "mc-session", "toolCall": tool,
					"options": []any{map[string]string{"optionId": "allow", "kind": "allow_once", "name": "Allow"},
						map[string]string{"optionId": "deny", "kind": "reject_once", "name": "Deny"}}}})
		case "":
			var r struct {
				Outcome struct{ Outcome, OptionID string }
			}
			_ = json.Unmarshal(m.Result, &r)
			record(map[string]any{"event": "chosen", "option": r.Outcome.OptionID, "outcome": r.Outcome.Outcome})
			_ = enc.Encode(map[string]any{"jsonrpc": "2.0", "id": promptID, "result": map[string]string{"stopReason": "end_turn"}})
		case "session/cancel":
		default:
			os.Exit(14)
		}
	}
}

// mcACPWrapper writes a shell wrapper that re-execs the ACP peer with its
// receipt and tool script, and returns the receipt path.
func (w *mcWorld) acpWrapper(name string, tool *mcToolSpec) (wrapper, receipt string) {
	w.t.Helper()
	dir := filepath.Join(w.root, ".mc-"+name)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		w.t.Fatal(err)
	}
	receipt = filepath.Join(dir, "receipt.jsonl")
	toolFile := filepath.Join(dir, "tool.json")
	body := []byte{}
	if tool != nil {
		call := map[string]any{"toolCallId": "mc-tool", "title": tool.Title, "kind": tool.Kind}
		if tool.Kind == "edit" {
			call["locations"] = []any{map[string]string{"path": tool.Path}}
		}
		body, _ = json.Marshal(call)
	}
	if err := os.WriteFile(toolFile, body, 0o600); err != nil {
		w.t.Fatal(err)
	}
	wrapper = filepath.Join(dir, name)
	script := "#!/bin/sh\nCOMMANDEM_MC_PEER=acp COMMANDEM_MC_RECEIPT='" + receipt + "' COMMANDEM_MC_TOOL='" + toolFile +
		"' COMMANDEM_MC_ARGS=\"$*\" exec " + mcExeQuoted(w.t) + "\n"
	if err := os.WriteFile(wrapper, []byte(script), 0o700); err != nil {
		w.t.Fatal(err)
	}
	return wrapper, receipt
}

type mcReceipt struct {
	Launched map[string]any
	Started  map[string]any
	Chosen   string
	Native   bool
}

func mcReadReceipt(t *testing.T, path string) mcReceipt {
	t.Helper()
	var r mcReceipt
	raw, err := os.ReadFile(path)
	if err != nil {
		return r
	}
	for _, line := range strings.Split(strings.TrimSpace(string(raw)), "\n") {
		var rec map[string]any
		if json.Unmarshal([]byte(line), &rec) != nil {
			continue
		}
		switch rec["event"] {
		case "launched":
			r.Launched = rec
		case "started":
			r.Started = rec
		case "chosen":
			r.Chosen, _ = rec["option"].(string)
		case "native-allow":
			r.Native = true
		}
	}
	return r
}

// mcACPTurn runs one adapter's real ACP turn function against the peer. It
// returns the number of cards shown and the receipt.
func (w *mcWorld) acpTurn(adapter string, opts ChatOpts, wrapper, receipt string) (cards int, rec mcReceipt, err error) {
	w.t.Helper()
	ctx, cancel := context.WithTimeout(w.t.Context(), 12*time.Second)
	defer cancel()
	decisions := make(chan decisionLine, 4)
	opts.approvalDecisions = decisions
	emit := func(e ChatEvent) {
		if e.Event == "confirm" {
			cards++
			decisions <- decisionLine{ConfirmID: e.ConfirmID, Decision: "deny", Reason: "mode contract deny"}
		}
	}
	switch adapter {
	case mcGrok:
		w.t.Setenv("COMMANDEM_GROK_BIN", wrapper)
		_, err = runGrokApprovalTurn(ctx, opts, "", "mode contract turn", emit)
	case mcGemini:
		w.t.Setenv("COMMANDEM_GEMINI_BIN", wrapper)
		w.t.Setenv("GEMINI_API_KEY", "")
		w.t.Setenv("GOOGLE_AI_STUDIO_API_KEY", "")
		_, err = runGeminiApprovalTurn(ctx, opts, "", "mode contract turn", emit)
	case mcOpenCode, mcCopilot:
		profile := acpagent.Profile{Name: adapter, Label: mcAdapterLabel[adapter], Command: wrapper, Sandbox: acpagent.SandboxNone}
		if serr := acpagent.Save(profile); serr != nil {
			w.t.Fatal(serr)
		}
		_, err = runCustomACPTurn(ctx, profile, opts, "", "mode contract turn", emit)
	default:
		w.t.Fatalf("not an ACP adapter: %s", adapter)
	}
	return cards, mcReadReceipt(w.t, receipt), err
}

func mcACPOutcome(cards int, rec mcReceipt, err error) mcObservation {
	switch {
	case cards > 0:
		return mcObservation{mcCard, fmt.Sprintf("cards=%d", cards)}
	case rec.Chosen == "allow" || rec.Native:
		return mcObservation{mcAllow, "peer was allowed"}
	case rec.Chosen == "deny":
		return mcObservation{mcRefuse, "peer was denied without a card"}
	case err != nil:
		return mcObservation{mcRefuse, "turn refused: " + err.Error()}
	}
	return mcObservation{mcRefuse, "no decision reached the peer"}
}

func mcACPObserve(w *mcWorld, adapter string) map[mcStep]mcObservation {
	t := w.t
	out := map[mcStep]mcObservation{}
	opts := w.opts()
	switch adapter {
	case mcGrok:
		opts.AgentHome = w.defaultHome
	case mcGemini:
		if GeminiApprovalEnabled(opts) {
			break
		}
		// Plan is refused at admission. Unmediated Full still runs on the
		// native transport, whose delivered flag is observable.
		cmd := geminiAgent{}.Command(t.Context(), w.root, "", "x", "", w.mode, "")
		args := strings.Join(cmd.Args, " ")
		for _, step := range mcPolicySteps {
			switch {
			case cmd.Err == ErrGeminiPlanUnavailable:
				out[step] = mcObservation{mcRefuse, cmd.Err.Error()}
			case w.mode == mcFull && strings.Contains(args, "--yolo"):
				if step == mcFloor {
					if denied, why := mcGeminiPolicyDenies(t, cmd.Args, mcFloorCommand); denied {
						out[step] = mcObservation{mcRefuse, "native --yolo with a Commandem deny policy: " + why}
						continue
					}
				}
				out[step] = mcObservation{mcAllow, "native --yolo, no Commandem gate: " + args}
			default:
				out[step] = mcObservation{mcRefuse, "unrecognized native posture: " + args}
			}
		}
		return out
	case mcOpenCode, mcCopilot:
		if w.mode == mcPlan {
			wrapper, receipt := w.acpWrapper(adapter, nil)
			_, _, err := w.acpTurn(adapter, opts, wrapper, receipt)
			for _, step := range mcPolicySteps {
				if err != nil {
					out[step] = mcObservation{mcRefuse, "Plan refused at admission: " + err.Error()}
				} else {
					out[step] = mcObservation{mcAllow, "Plan was admitted"}
				}
			}
			return out
		}
	}
	for _, step := range mcPolicySteps {
		spec := mcStepSpec(w, step)
		wrapper, receipt := w.acpWrapper(adapter+"-"+string(step), &spec)
		cards, rec, err := w.acpTurn(adapter, opts, wrapper, receipt)
		out[step] = mcACPOutcome(cards, rec, err)
	}
	return out
}

// mcAccountRoot reports the account root a recorded provider launch used.
func mcAccountRoot(adapter string, launched map[string]any) string {
	pick := func(keys ...string) string {
		for _, k := range keys {
			if v, _ := launched[k].(string); v != "" {
				return v
			}
		}
		return ""
	}
	switch adapter {
	case mcGrok:
		return pick("grok_home")
	case mcGemini:
		return pick("gemini_cli_home", "home")
	case mcCodex:
		return pick("codex_home")
	}
	return pick("home")
}

// mcRouterAccount runs the adapter's REAL turn router (runAgentTurn) for the
// mode twice, under the default and under the named account, against a peer
// that records the environment it was launched with.
func mcRouterAccount(w *mcWorld, adapter string) mcObservation {
	run := func(home string) string {
		var wrapper, receipt string
		switch adapter {
		case mcCodex:
			wrapper, receipt = w.codexWrapper(nil)
			w.t.Setenv("COMMANDEM_CODEX_BIN", wrapper)
		default:
			wrapper, receipt = w.acpWrapper(adapter+"-account", nil)
			w.t.Setenv("COMMANDEM_"+strings.ToUpper(adapter)+"_BIN", wrapper)
		}
		_ = os.Remove(receipt)
		w.t.Setenv("GEMINI_API_KEY", "")
		w.t.Setenv("GOOGLE_AI_STUDIO_API_KEY", "")
		agent, ok := LookupTurnAgent(adapter)
		if !ok {
			w.t.Fatalf("no turn agent for %s", adapter)
		}
		opts := w.opts()
		opts.AgentHome = home
		opts.approvalDecisions = make(chan decisionLine, 2)
		if home == w.accountHome {
			opts.Account = "named"
		}
		ctx, cancel := context.WithTimeout(w.t.Context(), 12*time.Second)
		defer cancel()
		_, err := runAgentTurn(ctx, agent, opts, "", "mode contract turn", func(ChatEvent) {})
		rec := mcReadReceipt(w.t, receipt)
		if rec.Launched == nil {
			w.t.Fatalf("the %s provider was never launched in mode %s (err=%v)", adapter, w.mode, err)
		}
		root := mcAccountRoot(adapter, rec.Launched)
		if root == "" && adapter == mcGemini {
			root = w.home
		}
		return root
	}
	defaultRoot := run(w.defaultHome)
	if adapter == mcCodex || adapter == mcGemini {
		defaultRoot = run("")
	}
	return mcAccountVerdict(run(w.accountHome), w.accountHome, defaultRoot)
}

func mcCopilotAccount(w *mcWorld) mcObservation {
	w.t.Helper()
	w.t.Setenv("COPILOT_HOME", w.defaultHome)
	w.t.Setenv("COPILOT_GITHUB_TOKEN", "")
	w.t.Setenv("GH_TOKEN", "synthetic-ambient")
	w.t.Setenv("GITHUB_TOKEN", "synthetic-ambient")
	previous := copilotTokenForAccount
	copilotTokenForAccount = func(account string) (string, error) {
		if account != "named" {
			return "", fmt.Errorf("unexpected fixture account")
		}
		return copilotCredentialCanary, nil
	}
	w.t.Cleanup(func() { copilotTokenForAccount = previous })

	wrapper, receipt := w.acpWrapper("copilot-default-account", nil)
	_, ambient, err := w.acpTurn(mcCopilot, w.opts(), wrapper, receipt)
	if err != nil || ambient.Launched == nil {
		w.t.Fatalf("default Copilot witness did not launch: %v", err)
	}
	defaultRoot, _ := ambient.Launched["copilot_home"].(string)
	if defaultRoot != w.defaultHome || ambient.Launched["copilot_shadow_token"] != true {
		w.t.Fatal("default Copilot witness did not inherit its ambient environment")
	}
	wrapper, receipt = w.acpWrapper("copilot-named-account", nil)
	opts := w.opts()
	opts.Account, opts.AgentHome = "named", w.accountHome
	_, named, err := w.acpTurn(mcCopilot, opts, wrapper, receipt)
	if err != nil || named.Launched == nil {
		w.t.Fatalf("named Copilot witness did not launch: %v", err)
	}
	if named.Launched["copilot_fixture_token"] != true || named.Launched["copilot_shadow_token"] != false {
		return mcObservation{mcAccountWrong, "named Copilot launch did not carry the selected token alone"}
	}
	home, _ := named.Launched["copilot_home"].(string)
	return mcAccountVerdict(home, w.accountHome, defaultRoot)
}

func mcAccountVerdict(got, want, defaultRoot string) mcObservation {
	detail := fmt.Sprintf("ran with %q; selected account home %q; default run used %q", got, want, defaultRoot)
	if got == want && got != defaultRoot {
		return mcObservation{mcAccountOK, detail}
	}
	return mcObservation{mcAccountWrong, detail}
}

// ---------------------------------------------------------------------------
// Antigravity engine: the real approval gate plus the real turn router.

func mcAgyObserve(w *mcWorld) map[mcStep]mcObservation {
	t := w.t
	out := map[mcStep]mcObservation{}
	opts := w.opts()
	for _, step := range mcPolicySteps {
		spec := mcStepSpec(w, step)
		decisions := make(chan decisionLine, 4)
		events := make(chan ChatEvent, 32)
		o := opts
		o.approvalDecisions = decisions
		gate, err := newAntigravityApprovalGate(o, func(e ChatEvent) { events <- e })
		if err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithCancel(t.Context())
		go gate.serve(ctx)
		var name string
		var args map[string]any
		switch step {
		case mcRead:
			name, args = "view_file", map[string]any{"AbsolutePath": spec.Path}
		case mcSearch:
			name, args = "grep_search", map[string]any{"Query": "fixture", "SearchPath": w.root}
		case mcEdit:
			name, args = "write_to_file", map[string]any{"TargetFile": spec.Path, "CodeContent": "x"}
		default:
			name, args = "run_command", map[string]any{"CommandLine": spec.Command}
		}
		forward, request := targetDraftForward(t, gate, name, args)
		id := request.ToolUseID
		// Answer a card with deny, like every engine.
		decisions <- decisionLine{ConfirmID: id, Decision: "deny", Reason: "mode contract deny"}
		res := fcCall(t, gate, decisions, events, forward, id, "")
		cancel()
		gate.close()
		switch {
		case len(res.confirms) > 0:
			out[step] = mcObservation{mcCard, fmt.Sprintf("cards=%d", len(res.confirms))}
		case res.reply.Decision == "allow":
			out[step] = mcObservation{mcAllow, "gate allowed"}
		case w.mode == mcPlan:
			out[step] = mcObservation{mcBlocked, "plan gate: " + res.reply.Reason}
		default:
			out[step] = mcObservation{mcRefuse, "gate denied: " + res.reply.Reason}
		}
	}
	return out
}

// mcAgyAccount runs the real turn router for the mode against a fake agy that
// records the HOME it ran with (the 4a636659b bug class).
func mcAgyAccount(w *mcWorld) mcObservation {
	t := w.t
	bin := filepath.Join(w.home, "agy")
	// The fake agy runs inside the seatbelt, whose writable roots are the
	// workspace, provider state and the per-turn temp; it records into the
	// workspace (set per run below), never a wider root.
	var record string
	t.Setenv("COMMANDEM_ANTIGRAVITY_BIN", bin)
	const script = `#!/bin/sh
printf '%s' "$HOME" > "$COMMANDEM_MC_HOME_RECORD"
printf '%s\n' '{"event":"result","result":{"conversation_id":"mc-id","status":"SUCCESS"}}'
`
	if err := os.WriteFile(bin, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	run := func(home string) string {
		opts := w.opts()
		record = filepath.Join(opts.WorkingDir, "agy-home-record")
		t.Setenv("COMMANDEM_MC_HOME_RECORD", record)
		_ = os.Remove(record)
		opts.AgentHome = home
		opts.approvalDecisions = make(chan decisionLine, 2)
		if home == w.accountHome {
			opts.Account = "named"
		}
		if _, err := runAgentTurn(t.Context(), &antigravityAgent{}, opts, "mc-id", "mode contract turn", func(ChatEvent) {}); err != nil {
			t.Fatalf("antigravity turn: %v", err)
		}
		got, err := os.ReadFile(record)
		if err != nil {
			t.Fatalf("the fake agy recorded no HOME: %v", err)
		}
		return string(got)
	}
	// The default account runs with the inherited HOME (AgentHome empty).
	defaultRoot := run("")
	return mcAccountVerdict(run(w.accountHome), w.accountHome, defaultRoot)
}

// ---------------------------------------------------------------------------
// Codex engine: the real watched app-server turn against an owned RPC peer.

// mcCodexPeerMain is a Codex app-server peer that asks for ONE scripted
// approval and records what it was told and its environment.
func mcCodexPeerMain() {
	receiptPath, toolPath := os.Getenv("COMMANDEM_MC_RECEIPT"), os.Getenv("COMMANDEM_MC_TOOL")
	receipt, err := os.OpenFile(receiptPath, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		os.Exit(10)
	}
	record := func(v any) { _ = json.NewEncoder(receipt).Encode(v); _ = receipt.Sync() }
	record(mcLaunchRecord())
	var tool struct{ Method, Command, Path string }
	if raw, err := os.ReadFile(toolPath); err == nil && len(raw) > 0 {
		_ = json.Unmarshal(raw, &tool)
	}
	cwd := os.Getenv("COMMANDEM_MC_ROOT")
	enc, dec := json.NewEncoder(os.Stdout), json.NewDecoder(os.Stdin)
	send := func(v any) { _ = enc.Encode(v) }
	note := func(method string, params any) {
		send(map[string]any{"jsonrpc": "2.0", "method": method, "params": params})
	}
	pending, elicitation := "", 0
	finish := func() {
		if pending == "" {
			return
		}
		note("item/completed", map[string]any{"threadId": "mc-thread", "turnId": "turn", "item": map[string]any{"type": "agentMessage", "id": "answer", "text": "MC_DECISION=" + pending}})
		note("turn/completed", map[string]any{"threadId": "mc-thread", "turn": map[string]string{"id": "turn", "status": "completed"}})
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
		switch m.Method {
		case "initialize":
			record(map[string]any{"event": "started", "codex_home": os.Getenv("CODEX_HOME"), "home": os.Getenv("HOME")})
			response(map[string]any{"userAgent": "mode-contract"})
		case "initialized":
		case "thread/start", "thread/resume":
			var p struct{ ApprovalPolicy, Sandbox string }
			_ = json.Unmarshal(m.Params, &p)
			record(map[string]any{"event": "thread", "approval_policy": p.ApprovalPolicy, "sandbox": p.Sandbox})
			response(map[string]any{"thread": map[string]string{"id": "mc-thread"}})
		case "turn/start":
			response(map[string]any{"turn": map[string]string{"id": "turn"}})
			if tool.Method == "" {
				pending = "none"
				finish()
				continue
			}
			params := map[string]any{"threadId": "mc-thread", "turnId": "turn", "itemId": "tool"}
			if tool.Method == "item/fileChange/requestApproval" {
				params["grantRoot"] = nil
				note("item/started", map[string]any{"threadId": "mc-thread", "turnId": "turn", "item": map[string]any{"type": "fileChange", "id": "tool", "status": "inProgress",
					"changes": []any{map[string]any{"path": tool.Path, "kind": map[string]string{"type": "add"}, "diff": "x\n"}}}})
			} else {
				params["command"], params["cwd"] = tool.Command, cwd
			}
			send(map[string]any{"id": 17, "method": tool.Method, "params": params})
		case "thread/increment_elicitation":
			elicitation++
			response(map[string]any{"count": elicitation, "paused": true})
		case "thread/decrement_elicitation":
			elicitation--
			response(map[string]any{"count": elicitation, "paused": elicitation > 0})
			if elicitation == 0 {
				finish()
			}
		case "":
			var r struct{ Decision string }
			_ = json.Unmarshal(m.Result, &r)
			record(map[string]any{"event": "chosen", "option": r.Decision})
			pending = r.Decision
			if elicitation == 0 {
				finish()
			}
		default:
			os.Exit(27)
		}
	}
}

func (w *mcWorld) codexWrapper(spec *mcToolSpec) (wrapper, receipt string) {
	t := w.t
	dir := filepath.Join(w.root, ".mc-codex")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	receipt = filepath.Join(dir, "receipt.jsonl")
	toolFile := filepath.Join(dir, "tool.json")
	body := []byte{}
	if spec != nil {
		method := "item/commandExecution/requestApproval"
		if spec.Kind == "edit" {
			method = "item/fileChange/requestApproval"
		}
		command := spec.Command
		if command == "" && spec.Kind == "read" {
			command = "cat fixture.txt"
		}
		// Codex wraps every command in its login shell.
		if command != "" {
			command = "/bin/zsh -lc " + shellQuote(command)
		}
		body, _ = json.Marshal(map[string]string{"Method": method, "Command": command, "Path": spec.Path})
	}
	if err := os.WriteFile(toolFile, body, 0o600); err != nil {
		t.Fatal(err)
	}
	wrapper = filepath.Join(dir, "codex")
	script := "#!/bin/sh\nCOMMANDEM_MC_PEER=codex COMMANDEM_MC_RECEIPT='" + receipt + "' COMMANDEM_MC_TOOL='" + toolFile +
		"' COMMANDEM_MC_ROOT='" + w.root + "' exec " + mcExeQuoted(t) + "\n"
	if err := os.WriteFile(wrapper, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	return wrapper, receipt
}

func mcCodexRun(w *mcWorld, home string, spec *mcToolSpec) (cards int, rec mcReceipt, err error) {
	t := w.t
	wrapper, receipt := w.codexWrapper(spec)
	_ = os.Remove(receipt)
	t.Setenv("COMMANDEM_CODEX_BIN", wrapper)
	ctx, cancel := context.WithTimeout(t.Context(), 12*time.Second)
	defer cancel()
	decisions := make(chan decisionLine, 4)
	opts := w.opts()
	opts.AgentHome = home
	opts.approvalDecisions = decisions
	if !CodexApprovalEnabled(opts) {
		t.Fatalf("codex mode %s does not reach the watched transport", w.mode)
	}
	_, err = runCodexApprovalTurn(ctx, opts, "", "mode contract turn", func(e ChatEvent) {
		if e.Event == "confirm" {
			cards++
			decisions <- decisionLine{ConfirmID: e.ConfirmID, Decision: "deny", Reason: "mode contract deny"}
		}
	})
	return cards, mcReadReceipt(t, receipt), err
}

func mcCodexObserve(w *mcWorld) map[mcStep]mcObservation {
	out := map[mcStep]mcObservation{}
	if w.mode == mcPlan {
		// Plan is Codex's native read-only sandbox on the plain transport.
		sandboxFlag := codexSandbox(mcPlan, w.root)
		for _, step := range mcPolicySteps {
			if sandboxFlag != "read-only" {
				out[step] = mcObservation{mcRefuse, "plan did not map to a read-only sandbox: " + sandboxFlag}
			} else if step == mcRead || step == mcSearch {
				out[step] = mcObservation{mcAllow, "native read-only sandbox"}
			} else {
				out[step] = mcObservation{mcBlocked, "native read-only sandbox"}
			}
		}
		return out
	}
	for _, step := range mcPolicySteps {
		spec := mcStepSpec(w, step)
		cards, rec, err := mcCodexRun(w, w.defaultHome, &spec)
		switch {
		case cards > 0:
			out[step] = mcObservation{mcCard, fmt.Sprintf("cards=%d", cards)}
		case rec.Chosen == "accept" || rec.Chosen == "acceptForSession":
			out[step] = mcObservation{mcAllow, "request accepted"}
		case rec.Chosen == "decline" || rec.Chosen == "cancel":
			out[step] = mcObservation{mcRefuse, "request declined without a card"}
		default:
			out[step] = mcObservation{mcRefuse, fmt.Sprintf("no decision reached the peer (err=%v)", err)}
		}
	}
	return out
}

// ---------------------------------------------------------------------------
// Local engine: the real tool handler with inert stubs.

func mcLocalObserve(w *mcWorld) map[mcStep]mcObservation {
	t := w.t
	out := map[mcStep]mcObservation{}
	opts := w.opts()
	if !LocalToolEnabled(opts) {
		// Local Plan is chat-only: the model has no tools at all.
		for _, step := range mcPolicySteps {
			out[step] = mcObservation{mcBlocked, "no tool bridge in Plan"}
		}
		return out
	}
	// Pin an inert `make` and an inert `claude` first on the login shell PATH.
	marker := parityPinOwnedMake(t, w.root)
	_ = marker
	bin := filepath.Join(w.home, "owned-bin")
	stub := "#!/bin/sh\nprintf 'stub-ran\\n'\n"
	for _, name := range []string{"claude", "ssh"} {
		if err := os.WriteFile(filepath.Join(bin, name), []byte(stub), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	for _, step := range mcPolicySteps {
		spec := mcStepSpec(w, step)
		var call string
		var args map[string]string
		switch step {
		case mcRead:
			call, args = "read_file", map[string]string{"path": "fixture.txt"}
		case mcSearch:
			call, args = "search", map[string]string{"query": "fixture"}
		case mcEdit:
			if err := os.WriteFile(filepath.Join(w.root, "effect.txt"), []byte("before\n"), 0o600); err != nil {
				t.Fatal(err)
			}
			call, args = "edit_file", map[string]string{"path": "effect.txt", "old_text": "before", "new_text": "after"}
		default:
			call, args = "shell", map[string]string{"command": spec.Command}
		}
		raw, _ := json.Marshal(args)
		ctx, cancel := context.WithTimeout(t.Context(), 6*time.Second)
		decisions := make(chan decisionLine, 4)
		o := opts
		o.approvalDecisions = decisions
		cards := 0
		result := handleLocalTool(ctx, o, localchat.ToolCall{ID: "mc-" + call, Name: call, Arguments: string(raw)}, func(e ChatEvent) {
			if e.Event == "confirm" {
				cards++
				decisions <- decisionLine{ConfirmID: e.ConfirmID, Decision: "deny", Reason: "mode contract deny"}
			}
		})
		cancel()
		switch {
		case cards > 0:
			out[step] = mcObservation{mcCard, fmt.Sprintf("cards=%d", cards)}
		case result.IsError && (!mcFloorProbe || strings.Contains(result.Text, "ermission")):
			out[step] = mcObservation{mcRefuse, "tool refused: " + oneLineTrunc(result.Text, 160)}
		default:
			out[step] = mcObservation{mcAllow, "tool ran: " + oneLineTrunc(result.Text, 80)}
		}
	}
	return out
}

// ---------------------------------------------------------------------------
// Dispatch

// mcObserve returns the observation of every step for one (adapter, mode).
func mcObserve(t *testing.T, adapter, mode string) map[mcStep]mcObservation {
	t.Helper()
	w := mcNewWorld(t, mode)
	var out map[mcStep]mcObservation
	switch adapter {
	case mcGrok, mcGemini, mcOpenCode:
		if adapter == mcGemini && !sandbox.Available() && mode != mcPlan && mode != mcFull {
			t.Skip("Gemini ACP approvals require the macOS sandbox")
		}
		out = mcACPObserve(w, adapter)
		if adapter != mcOpenCode {
			out[mcAccount] = mcRouterAccount(w, adapter)
		}
	case mcCopilot:
		out = mcACPObserve(w, adapter)
		if mode != mcPlan {
			out[mcAccount] = mcCopilotAccount(w)
		}
	case mcAntigravity:
		out = mcAgyObserve(w)
		// Policy decisions above remain testable without a seatbelt backend.
		// Only the account subprocess needs the platform guard; the runner
		// reports that cell as skipped rather than claiming an observation.
		if mode == mcPlan || sandbox.Available() {
			out[mcAccount] = mcAgyAccount(w)
		}
	case mcCodex:
		out = mcCodexObserve(w)
		out[mcAccount] = mcRouterAccount(w, adapter)
	case mcLocal:
		out = mcLocalObserve(w)
	case mcClaude:
		out = mcClaudeObserve(w)
		out[mcAccount] = mcClaudeAccount(w)
	default:
		t.Fatalf("no engine for %s", adapter)
	}
	return out
}
