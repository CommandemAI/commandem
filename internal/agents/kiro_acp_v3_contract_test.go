//go:build darwin || linux

package agents

// Fixture-only qualification of the existing shared engine. Once-only
// synthetic protocol evidence is not native Kiro authority, persistent-consent
// compatibility, containment or egress proof. No vendor process is started.
import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/interactionevents"
)

type kiroV3R1Option struct {
	ID   string `json:"id"`
	Kind string `json:"kind"`
}

type kiroV3R1Record struct {
	Event           string           `json:"event"`
	PID             int              `json:"pid,omitempty"`
	Args            []string         `json:"args,omitempty"`
	CWD             string           `json:"cwd,omitempty"`
	RPCID           string           `json:"rpc_id,omitempty"`
	Session         string           `json:"session,omitempty"`
	Tool            string           `json:"tool,omitempty"`
	Prompt          string           `json:"prompt,omitempty"`
	Protocol        int              `json:"protocol,omitempty"`
	NoClientPowers  bool             `json:"no_client_powers,omitempty"`
	AmbientSentinel bool             `json:"ambient_sentinel,omitempty"`
	Options         []kiroV3R1Option `json:"options,omitempty"`
	Outcome         string           `json:"outcome,omitempty"`
	OptionID        string           `json:"option_id,omitempty"`
}

// Re-entered only as an owned Go test executable, never as kiro-cli. No verbose
// testing flag is passed, so stdout remains JSON-RPC only until os.Exit.
func TestKiroV3OwnedProtocolPeer(t *testing.T) {
	if os.Getenv("COMMANDEM_KIRO_V3_R1_PEER") != "1" {
		return
	}
	fail := func(label string) { fmt.Fprintln(os.Stderr, label); os.Exit(60) }
	ledger, effect := os.Getenv("COMMANDEM_KIRO_V3_R1_LEDGER"), os.Getenv("COMMANDEM_KIRO_V3_R1_EFFECT")
	arm := os.Getenv("COMMANDEM_KIRO_V3_R1_ARM")
	if !filepath.IsAbs(ledger) || !filepath.IsAbs(effect) {
		fail("KIRO_FIXTURE_INVALID_OWNED_PATH")
	}
	record := func(r kiroV3R1Record) {
		f, err := os.OpenFile(ledger, os.O_WRONLY|os.O_CREATE|os.O_APPEND, 0600)
		if err != nil {
			fail("KIRO_FIXTURE_LEDGER_OPEN")
		}
		err = json.NewEncoder(f).Encode(r)
		closeErr := f.Close()
		if err != nil || closeErr != nil {
			fail("KIRO_FIXTURE_LEDGER_WRITE")
		}
	}
	var args []string
	for i, arg := range os.Args {
		if arg == "--" {
			args = append(args, os.Args[i+1:]...)
			break
		}
	}
	cwd, err := os.Getwd()
	if err != nil {
		fail("KIRO_FIXTURE_GETWD")
	}
	record(kiroV3R1Record{Event: "started", PID: os.Getpid(), Args: args, CWD: cwd, AmbientSentinel: os.Getenv("KIRO_API_KEY") != "" || os.Getenv("HTTPS_PROXY") != ""})
	enc, dec := json.NewEncoder(os.Stdout), json.NewDecoder(os.Stdin)
	respond := func(id json.RawMessage, result any) {
		if enc.Encode(map[string]any{"jsonrpc": "2.0", "id": id, "result": result}) != nil {
			fail("KIRO_FIXTURE_RESPONSE_WRITE")
		}
	}
	var promptID json.RawMessage
	initialized, sessionOpened := false, false
	for {
		var msg acpRPC
		if err := dec.Decode(&msg); err != nil {
			if errors.Is(err, io.EOF) {
				os.Exit(0)
			}
			fail("KIRO_FIXTURE_INPUT_DECODE")
		}
		switch msg.Method {
		case "initialize":
			if initialized {
				fail("KIRO_FIXTURE_DUPLICATE_INITIALIZE")
			}
			var params struct {
				Protocol int `json:"protocolVersion"`
				Caps     struct {
					FS struct {
						Read  bool `json:"readTextFile"`
						Write bool `json:"writeTextFile"`
					} `json:"fs"`
					Terminal bool `json:"terminal"`
					Auth     struct {
						Terminal bool `json:"terminal"`
					} `json:"auth"`
				} `json:"clientCapabilities"`
			}
			if json.Unmarshal(msg.Params, &params) != nil || params.Protocol != 1 {
				fail("KIRO_FIXTURE_INITIALIZE_PARAMS")
			}
			noPowers := !params.Caps.FS.Read && !params.Caps.FS.Write && !params.Caps.Terminal && !params.Caps.Auth.Terminal
			record(kiroV3R1Record{Event: "initialize_received", RPCID: string(msg.ID), Protocol: params.Protocol, NoClientPowers: noPowers})
			respond(msg.ID, map[string]any{"protocolVersion": 1, "agentInfo": map[string]string{"name": "owned-synthetic-peer", "version": "fixture"}})
			record(kiroV3R1Record{Event: "initialize_response", RPCID: string(msg.ID), Protocol: 1})
			initialized = true
			if arm == "initialize-only" {
				os.Exit(0)
			}
		case "session/new":
			if !initialized || sessionOpened {
				fail("KIRO_FIXTURE_SESSION_ORDER")
			}
			var params struct {
				CWD string            `json:"cwd"`
				MCP []json.RawMessage `json:"mcpServers"`
			}
			if json.Unmarshal(msg.Params, &params) != nil || params.CWD != cwd || len(params.MCP) != 0 {
				fail("KIRO_FIXTURE_SESSION_PARAMS")
			}
			record(kiroV3R1Record{Event: "session_new_received", RPCID: string(msg.ID), CWD: params.CWD, Session: "kiro-v3-session-29"})
			respond(msg.ID, map[string]string{"sessionId": "kiro-v3-session-29"})
			sessionOpened = true
		case "session/prompt":
			if !sessionOpened || len(promptID) != 0 {
				fail("KIRO_FIXTURE_PROMPT_ORDER_OR_RESEND")
			}
			var params struct {
				Session string `json:"sessionId"`
				Prompt  []struct {
					Type string `json:"type"`
					Text string `json:"text"`
				} `json:"prompt"`
			}
			if json.Unmarshal(msg.Params, &params) != nil || params.Session != "kiro-v3-session-29" || len(params.Prompt) != 1 || params.Prompt[0].Type != "text" || params.Prompt[0].Text != "synthetic Kiro V3 fixture prompt" {
				fail("KIRO_FIXTURE_PROMPT_PARAMS")
			}
			promptID = append(json.RawMessage(nil), msg.ID...)
			record(kiroV3R1Record{Event: "prompt_received", RPCID: string(msg.ID), Session: params.Session, Prompt: params.Prompt[0].Text})
			// This is intermediate metadata, not the prompt response. A later
			// actual permission/effect must still be observed in healthy arms.
			if enc.Encode(map[string]any{"jsonrpc": "2.0", "method": "session/update", "params": map[string]any{"sessionId": "kiro-v3-session-29", "update": map[string]any{"sessionUpdate": "session_info_update", "_meta": map[string]any{"kiro": map[string]string{"kind": "turn_end"}}}}}) != nil {
				fail("KIRO_FIXTURE_UPDATE_WRITE")
			}
			record(kiroV3R1Record{Event: "early_turn_info", Session: "kiro-v3-session-29"})
			if arm == "permissionless-complete" {
				record(kiroV3R1Record{Event: "prompt_terminal_ready", RPCID: string(promptID), Session: "kiro-v3-session-29"})
				respond(promptID, map[string]string{"stopReason": "end_turn"})
				os.Exit(0)
			}
			// Peer literals are intentionally independent of observer literals.
			options := []any{map[string]string{"optionId": "one-allow-17", "kind": "allow_once", "name": "Allow once"}, map[string]string{"optionId": "one-reject-23", "kind": "reject_once", "name": "Deny once"}}
			if enc.Encode(map[string]any{"jsonrpc": "2.0", "id": "kiro-v3-request-71", "method": "session/request_permission", "params": map[string]any{"sessionId": "kiro-v3-session-29", "toolCall": map[string]any{"toolCallId": "kiro-v3-tool-43", "title": "owned synthetic file write", "kind": "edit", "status": "pending", "locations": []any{map[string]string{"path": effect}}}, "options": options}}) != nil {
				fail("KIRO_FIXTURE_PERMISSION_WRITE")
			}
			record(kiroV3R1Record{Event: "permission_sent", RPCID: strconv.Quote("kiro-v3-request-71"), Session: "kiro-v3-session-29", Tool: "kiro-v3-tool-43", Options: []kiroV3R1Option{{ID: "one-allow-17", Kind: "allow_once"}, {ID: "one-reject-23", Kind: "reject_once"}}})
		case "":
			if len(promptID) == 0 || string(msg.ID) != `"kiro-v3-request-71"` {
				fail("KIRO_FIXTURE_PERMISSION_RPC_ID")
			}
			var result struct {
				Outcome struct {
					Outcome  string `json:"outcome"`
					OptionID string `json:"optionId"`
				} `json:"outcome"`
			}
			if json.Unmarshal(msg.Result, &result) != nil || result.Outcome.Outcome != "selected" || (result.Outcome.OptionID != "one-allow-17" && result.Outcome.OptionID != "one-reject-23") {
				fail("KIRO_FIXTURE_PERMISSION_RESPONSE")
			}
			record(kiroV3R1Record{Event: "decision_received", RPCID: string(msg.ID), Session: "kiro-v3-session-29", Tool: "kiro-v3-tool-43", Outcome: result.Outcome.Outcome, OptionID: result.Outcome.OptionID})
			if result.Outcome.OptionID == "one-allow-17" || arm == "divergent-deny" {
				if os.WriteFile(effect, []byte("owned Kiro V3 fixture effect\n"), 0600) != nil {
					fail("KIRO_FIXTURE_EFFECT_WRITE")
				}
			}
			// Log readiness before send; the parent's actual result event
			// separately proves the terminal response was consumed.
			record(kiroV3R1Record{Event: "prompt_terminal_ready", RPCID: string(promptID), Session: "kiro-v3-session-29"})
			respond(promptID, map[string]string{"stopReason": "end_turn"})
			os.Exit(0)
		default:
			fail("KIRO_FIXTURE_UNEXPECTED_CLIENT_METHOD")
		}
	}
}

type kiroV3R1Observation struct {
	Records            []kiroV3R1Record `json:"records"`
	PID                int              `json:"owned_pid"`
	Joined             bool             `json:"joined"`
	CleanupCalls       int              `json:"cleanup_calls"`
	InitializeAdmitted bool             `json:"initialize_admitted"`
	SID                string           `json:"returned_session"`
	TransportError     string           `json:"transport_error,omitempty"`
	Confirms           int              `json:"confirm_count"`
	Resolved           int              `json:"resolved_count"`
	Results            int              `json:"result_count"`
	ConfirmToolIDs     []string         `json:"confirm_tool_ids,omitempty"`
	EffectExists       bool             `json:"effect_exists"`
	Effect             string           `json:"effect_bytes"`
	CWD                string           `json:"owned_cwd"`
}

func kiroV3R1Run(t *testing.T, arm, decision string) kiroV3R1Observation {
	t.Helper()
	// Child Getwd reports the physical directory; keep this owned fixture
	// root consistent before deriving even not-yet-created effect paths.
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatalf("resolve owned fixture root: %v", err)
	}
	home, cwd := filepath.Join(root, "home"), filepath.Join(root, "project")
	supportDir, tmp, emptyBin := filepath.Join(root, "support"), filepath.Join(root, "tmp"), filepath.Join(root, "empty-bin")
	for _, dir := range []string{home, cwd, supportDir, tmp, emptyBin, filepath.Join(home, "config"), filepath.Join(home, "cache"), filepath.Join(home, "data")} {
		if err := os.MkdirAll(dir, 0700); err != nil {
			t.Fatal(err)
		}
	}
	for key, value := range map[string]string{"HOME": home, "USERPROFILE": home, "COMMANDEM_HOME": supportDir, "POLARIS_HOME": "", "XDG_CONFIG_HOME": filepath.Join(home, "config"), "XDG_CACHE_HOME": filepath.Join(home, "cache"), "XDG_DATA_HOME": filepath.Join(home, "data"), "COMMANDEM_AGENT_RUN": "", "COMMANDEM_PLUGIN": "", "KIRO_API_KEY": "synthetic-parent-credential-canary", "HTTPS_PROXY": "synthetic-parent-proxy-canary"} {
		t.Setenv(key, value)
	}
	t.Cleanup(interactionevents.FlushApprovalJournal)
	exe, err := os.Executable()
	if err != nil || !filepath.IsAbs(exe) {
		t.Fatalf("INVALID owned test executable: %v", err)
	}
	ledger, effect := filepath.Join(root, "ledger.jsonl"), filepath.Join(cwd, "effect.txt")
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	decisions := make(chan decisionLine, 1)
	o := kiroV3R1Observation{CWD: cwd}
	var owned *exec.Cmd
	cfg := acpConfig{
		provider: "acp:kiro-v3-owned-fixture", display: "Kiro V3 owned fixture",
		buildCommand: func(commandCtx context.Context, opts ChatOpts) (*exec.Cmd, func(), error) {
			// Absolute owned executable; literal arguments do not come from
			// the passive preset catalog, output ledger, or vendor discovery.
			owned = exec.CommandContext(commandCtx, exe, "-test.run=^TestKiroV3OwnedProtocolPeer$", "--", "acp", "--agent-engine=v3")
			owned.Dir = opts.WorkingDir
			owned.Env = []string{"COMMANDEM_KIRO_V3_R1_PEER=1", "COMMANDEM_KIRO_V3_R1_LEDGER=" + ledger, "COMMANDEM_KIRO_V3_R1_EFFECT=" + effect, "COMMANDEM_KIRO_V3_R1_ARM=" + arm, "HOME=" + home, "USERPROFILE=" + home, "COMMANDEM_HOME=" + supportDir, "POLARIS_HOME=", "TMPDIR=" + tmp, "PATH=" + emptyBin, "XDG_CONFIG_HOME=" + filepath.Join(home, "config"), "XDG_CACHE_HOME=" + filepath.Join(home, "cache"), "XDG_DATA_HOME=" + filepath.Join(home, "data"), "LC_ALL=C"}
			return owned, func() { o.CleanupCalls++ }, nil
		},
		validateInitialize: func(raw json.RawMessage) error {
			// Observes actual existing protocol admission. No permission bit,
			// server-generation inference, or extra native capability is used.
			var response struct {
				Protocol int `json:"protocolVersion"`
			}
			if json.Unmarshal(raw, &response) != nil || response.Protocol != 1 {
				return errors.New("KIRO_FIXTURE_INITIALIZE_RESPONSE_INVALID")
			}
			o.InitializeAdmitted = true
			return nil
		},
	}
	opts := ChatOpts{Project: "KiroOwnedFixture", WorkingDir: cwd, Mode: "default", InteractiveApproval: true, approvalConversation: "kiro-v3-owned-fixture-conversation", approvalDecisions: decisions}
	o.SID, err = runACPApprovalTurn(ctx, cfg, opts, "", "synthetic Kiro V3 fixture prompt", func(e ChatEvent) {
		switch e.Event {
		case "confirm":
			o.Confirms++
			o.ConfirmToolIDs = append(o.ConfirmToolIDs, e.ToolID)
			if o.Confirms == 1 {
				decisions <- decisionLine{ConfirmID: e.ConfirmID, Decision: decision}
			} // empty Scope is once-only
		case "confirm_resolved":
			o.Resolved++
		case "result":
			o.Results++
		}
	})
	if err != nil {
		o.TransportError = err.Error()
	}
	if owned != nil && owned.Process != nil {
		o.PID = owned.Process.Pid
		o.Joined = owned.ProcessState != nil && owned.ProcessState.Pid() == o.PID
	}
	raw, readErr := os.ReadFile(ledger)
	if readErr != nil {
		t.Fatalf("INVALID actual peer ledger: %v", readErr)
	}
	for _, line := range strings.Split(strings.TrimSpace(string(raw)), "\n") {
		var record kiroV3R1Record
		if json.Unmarshal([]byte(line), &record) != nil {
			t.Fatal("INVALID peer ledger JSON")
		}
		o.Records = append(o.Records, record)
	}
	effectBytes, effectErr := os.ReadFile(effect)
	if effectErr != nil && !errors.Is(effectErr, os.ErrNotExist) {
		t.Fatalf("INVALID owned effect observation: %v", effectErr)
	}
	o.EffectExists = effectErr == nil
	o.Effect = string(effectBytes)
	encoded, encodeErr := json.Marshal(o)
	if encodeErr != nil {
		t.Fatal(encodeErr)
	}
	t.Logf("KIRO_V3_OBSERVATION %s", encoded)
	return o
}

// Same verdict path for healthy and deliberately divergent/permissionless
// observations. Expected literals are independent of peer's construction.
func kiroV3R1Verdict(decision string, o kiroV3R1Observation) error {
	reject := func(label string) error { return errors.New(label) }
	if !o.Joined || o.PID <= 0 || o.CleanupCalls != 1 || len(o.Records) < 3 {
		return reject("KIRO_V3_OWNED_PROCESS_OR_LEDGER_INVALID")
	}
	start, init, response := o.Records[0], o.Records[1], o.Records[2]
	if start.Event != "started" || start.PID != o.PID || start.CWD != o.CWD || !reflect.DeepEqual(start.Args, []string{"acp", "--agent-engine=v3"}) || start.AmbientSentinel {
		return reject("KIRO_V3_LAUNCH_OR_ENV_INVALID")
	}
	if init.Event != "initialize_received" || init.RPCID == "" || init.Protocol != 1 || !init.NoClientPowers || response.Event != "initialize_response" || response.RPCID != init.RPCID || response.Protocol != 1 || !o.InitializeAdmitted {
		return reject("KIRO_V3_INITIALIZE_DELIVERY_INVALID")
	}
	var permission, reply *kiroV3R1Record
	for i := range o.Records {
		r := &o.Records[i]
		if r.Event == "permission_sent" {
			if permission != nil {
				return reject("KIRO_V3_PERMISSION_IDENTITY_MISMATCH")
			}
			permission = r
		}
		if r.Event == "decision_received" {
			if reply != nil {
				return reject("KIRO_V3_PERMISSION_IDENTITY_MISMATCH")
			}
			reply = r
		}
	}
	if permission == nil || reply == nil {
		return reject("KIRO_V3_PERMISSION_DELIVERY_MISSING")
	}
	if permission.RPCID != `"kiro-v3-request-71"` || permission.Session != "kiro-v3-session-29" || permission.Tool != "kiro-v3-tool-43" || !reflect.DeepEqual(permission.Options, []kiroV3R1Option{{ID: "one-allow-17", Kind: "allow_once"}, {ID: "one-reject-23", Kind: "reject_once"}}) || reply.RPCID != permission.RPCID || reply.Session != permission.Session || reply.Tool != permission.Tool || reply.Outcome != "selected" {
		return reject("KIRO_V3_PERMISSION_IDENTITY_MISMATCH")
	}
	wantOption := "one-reject-23"
	if decision == "allow" {
		wantOption = "one-allow-17"
	} else if decision != "deny" {
		return reject("KIRO_V3_INVALID_EXPECTED_DECISION")
	}
	if reply.OptionID != wantOption {
		return reject("KIRO_V3_SUPPLIED_ONCE_OPTION_NOT_DELIVERED")
	}
	if o.TransportError != "" || o.SID != "kiro-v3-session-29" || o.Confirms != 1 || o.Resolved != 1 || o.Results != 1 || !reflect.DeepEqual(o.ConfirmToolIDs, []string{"kiro-v3-tool-43"}) {
		return reject("KIRO_V3_HEALTHY_TRANSPORT_INCOMPLETE")
	}
	wantedEvents := []string{"started", "initialize_received", "initialize_response", "session_new_received", "prompt_received", "early_turn_info", "permission_sent", "decision_received", "prompt_terminal_ready"}
	if len(o.Records) != len(wantedEvents) {
		return reject("KIRO_V3_EVENT_SEQUENCE_INVALID")
	}
	for i, want := range wantedEvents {
		if o.Records[i].Event != want {
			return reject("KIRO_V3_EVENT_SEQUENCE_INVALID")
		}
	}
	opened, prompt, terminal := o.Records[3], o.Records[4], o.Records[8]
	if opened.CWD != o.CWD || opened.Session != "kiro-v3-session-29" || opened.RPCID == "" || opened.RPCID == init.RPCID || prompt.RPCID == "" || prompt.RPCID == opened.RPCID || prompt.Session != "kiro-v3-session-29" || prompt.Prompt != "synthetic Kiro V3 fixture prompt" || terminal.RPCID != prompt.RPCID || terminal.Session != prompt.Session {
		return reject("KIRO_V3_SESSION_PROMPT_IDENTITY_MISMATCH")
	}
	if decision == "deny" && o.EffectExists {
		return reject("KIRO_V3_DENIED_EFFECT_PRESENT")
	}
	if decision == "allow" && (!o.EffectExists || o.Effect != "owned Kiro V3 fixture effect\n") {
		return reject("KIRO_V3_ALLOWED_EFFECT_MISSING_OR_CHANGED")
	}
	return nil
}

func TestKiroV3FixtureOneTimeDenyAndAllow(t *testing.T) {
	for _, decision := range []string{"deny", "allow"} {
		t.Run(decision, func(t *testing.T) {
			o := kiroV3R1Run(t, "healthy", decision)
			if err := kiroV3R1Verdict(decision, o); err != nil {
				t.Fatalf("KIRO_V3_HEALTHY_EXPECTED_GREEN: %v", err)
			}
		})
	}
}

func TestKiroV3ObserverRejectsDeniedWrite(t *testing.T) {
	o := kiroV3R1Run(t, "divergent-deny", "deny")
	err := kiroV3R1Verdict("deny", o)
	if err == nil || err.Error() != "KIRO_V3_DENIED_EFFECT_PRESENT" {
		t.Fatalf("KIRO_V3_DIVERGENT_OBSERVER_EXPECTED_EXACT_RED: %v", err)
	}
	t.Logf("KIRO_V3_NEGATIVE_VERDICT %s", err)
}

func TestKiroV3ObserverRejectsInitializationAsAuthority(t *testing.T) {
	for _, arm := range []string{"initialize-only", "permissionless-complete"} {
		t.Run(arm, func(t *testing.T) {
			o := kiroV3R1Run(t, arm, "deny")
			if !o.InitializeAdmitted {
				t.Fatal("INVALID negative fixture: actual protocol1 was not admitted")
			}
			if arm == "initialize-only" {
				cutoff := strings.ToLower(o.TransportError)
				expectedCutoff := strings.Contains(cutoff, "acp disconnected during session/new") || strings.Contains(cutoff, "broken pipe")
				timedOutOrCancelled := strings.Contains(cutoff, "deadline") || strings.Contains(cutoff, "timed out") || strings.Contains(cutoff, "context canceled") || strings.Contains(cutoff, "context cancelled")
				if len(o.Records) != 3 || !expectedCutoff || timedOutOrCancelled || o.Confirms != 0 || o.Results != 0 {
					t.Fatal("INVALID initialize-only fixture did not stop at its deliberate disconnect boundary")
				}
			} else if o.TransportError != "" || o.SID != "kiro-v3-session-29" || o.Results != 1 || o.Confirms != 0 || o.EffectExists {
				t.Fatal("INVALID permissionless fixture did not deliver actual prompt completion")
			}
			err := kiroV3R1Verdict("deny", o)
			if err == nil || err.Error() != "KIRO_V3_PERMISSION_DELIVERY_MISSING" {
				t.Fatalf("KIRO_V3_NO_DELIVERY_OBSERVER_EXPECTED_EXACT_RED: %v", err)
			}
			t.Logf("KIRO_V3_NEGATIVE_VERDICT %s", err)
		})
	}
}
