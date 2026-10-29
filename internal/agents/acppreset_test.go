package agents

// These fixtures exercise Commandem's real custom-ACP transport, not a vendor
// binary. Their cooperative allow/deny behavior is protocol/effect-observer
// evidence only; it does not qualify any vendor's native permission authority.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/acpagent"
	"github.com/CommandemAI/commandem/internal/agentspec"
	"github.com/CommandemAI/commandem/internal/interactionevents"
)

type acpPresetFixtureSpec struct {
	Name    string
	Command string
	Args    []string
}

// Launch expectations come from the same passive declarations consumed by the CLI.
var acpPresetFixtureSpecs = func() []acpPresetFixtureSpec {
	out := []acpPresetFixtureSpec{}
	for _, preset := range agentspec.ACPPresets() {
		out = append(out, acpPresetFixtureSpec{Name: preset.Name, Command: preset.Command, Args: preset.Args})
	}
	return out
}()

const acpPresetFixtureBytes = "owned ACP preset fixture effect\n"

type acpPresetFixtureRecord struct {
	Event    string   `json:"event"`
	PID      int      `json:"pid,omitempty"`
	Command  string   `json:"command,omitempty"`
	Args     []string `json:"args,omitempty"`
	CWD      string   `json:"cwd,omitempty"`
	Session  string   `json:"session,omitempty"`
	Prompt   string   `json:"prompt,omitempty"`
	Decision string   `json:"decision,omitempty"`
}

// TestACPPresetProtocolFixture is entered only through an owned exec wrapper.
// env -i prevents even the fake peer from inheriting provider credentials.
func TestACPPresetProtocolFixture(t *testing.T) {
	if os.Getenv("COMMANDEM_ACP_PRESET_FIXTURE") != "1" {
		return
	}
	ledger := os.Getenv("COMMANDEM_ACP_PRESET_LEDGER")
	effect := os.Getenv("COMMANDEM_ACP_PRESET_EFFECT")
	if !filepath.IsAbs(ledger) || !filepath.IsAbs(effect) {
		os.Exit(20)
	}
	record := func(r acpPresetFixtureRecord) {
		f, err := os.OpenFile(ledger, os.O_WRONLY|os.O_CREATE|os.O_APPEND, 0600)
		if err != nil {
			os.Exit(21)
		}
		encodeErr := json.NewEncoder(f).Encode(r)
		closeErr := f.Close()
		if encodeErr != nil || closeErr != nil {
			os.Exit(22)
		}
	}
	args := []string{}
	for i, arg := range os.Args {
		if arg == "--" {
			args = append(args, os.Args[i+1:]...)
			break
		}
	}
	cwd, err := os.Getwd()
	if err != nil {
		os.Exit(23)
	}
	record(acpPresetFixtureRecord{Event: "started", PID: os.Getpid(), Command: os.Getenv("COMMANDEM_ACP_PRESET_COMMAND"), Args: args, CWD: cwd})
	enc := json.NewEncoder(os.Stdout)
	dec := json.NewDecoder(os.Stdin)
	respond := func(id json.RawMessage, result any) {
		if enc.Encode(map[string]any{"jsonrpc": "2.0", "id": id, "result": result}) != nil {
			os.Exit(24)
		}
	}
	const session = "preset-owned-session"
	var promptID json.RawMessage
	for {
		var msg acpRPC
		if err := dec.Decode(&msg); err != nil {
			if errors.Is(err, io.EOF) {
				record(acpPresetFixtureRecord{Event: "eof"})
				os.Exit(0)
			}
			os.Exit(25)
		}
		switch msg.Method {
		case "initialize":
			record(acpPresetFixtureRecord{Event: msg.Method})
			respond(msg.ID, map[string]any{"protocolVersion": 1})
		case "session/new":
			var p struct {
				CWD string `json:"cwd"`
			}
			if json.Unmarshal(msg.Params, &p) != nil || p.CWD != cwd {
				os.Exit(26)
			}
			record(acpPresetFixtureRecord{Event: msg.Method, CWD: p.CWD})
			respond(msg.ID, map[string]string{"sessionId": session})
		case "session/prompt":
			var p struct {
				Session string `json:"sessionId"`
				Prompt  []struct {
					Type string `json:"type"`
					Text string `json:"text"`
				} `json:"prompt"`
			}
			if json.Unmarshal(msg.Params, &p) != nil || p.Session != session || len(p.Prompt) != 1 || p.Prompt[0].Type != "text" {
				os.Exit(27)
			}
			record(acpPresetFixtureRecord{Event: msg.Method, Session: p.Session, Prompt: p.Prompt[0].Text})
			promptID = append(json.RawMessage(nil), msg.ID...)
			if enc.Encode(map[string]any{
				"jsonrpc": "2.0", "id": "preset-permission", "method": "session/request_permission",
				"params": map[string]any{
					"sessionId": session,
					"toolCall":  map[string]any{"toolCallId": "preset-write", "title": "owned synthetic write", "kind": "edit", "locations": []any{map[string]string{"path": effect}}},
					"options":   []any{map[string]string{"optionId": "allow", "kind": "allow_once"}, map[string]string{"optionId": "deny", "kind": "reject_once"}},
				},
			}) != nil {
				os.Exit(28)
			}
		case "":
			if string(msg.ID) != `"preset-permission"` || len(promptID) == 0 {
				os.Exit(29)
			}
			var p struct {
				Outcome struct {
					Kind     string `json:"outcome"`
					OptionID string `json:"optionId"`
				} `json:"outcome"`
			}
			if json.Unmarshal(msg.Result, &p) != nil || p.Outcome.Kind != "selected" || (p.Outcome.OptionID != "allow" && p.Outcome.OptionID != "deny") {
				os.Exit(30)
			}
			record(acpPresetFixtureRecord{Event: "decision", Session: session, Decision: p.Outcome.OptionID})
			if p.Outcome.OptionID == "allow" || os.Getenv("COMMANDEM_ACP_PRESET_DIVERGE") == "1" {
				if os.WriteFile(effect, []byte(acpPresetFixtureBytes), 0600) != nil {
					os.Exit(31)
				}
			}
			// This records delivered fixture completion before sending the terminal.
			// The engine joins its child on return. No EOF receipt is required:
			// teardown may cancel the peer immediately after the terminal frame.
			record(acpPresetFixtureRecord{Event: "completed", Session: session})
			respond(promptID, map[string]string{"stopReason": "end_turn"})
			os.Exit(0)
		default:
			os.Exit(32)
		}
	}
}

type acpPresetFixtureObservation struct {
	Records []acpPresetFixtureRecord
	Bytes   []byte
	Exists  bool
}

func acpPresetFixtureVerdict(spec acpPresetFixtureSpec, decision, cwd string, o acpPresetFixtureObservation) error {
	if len(o.Records) != 6 {
		return fmt.Errorf("expected six delivered fixture records, got %d", len(o.Records))
	}
	for i, want := range []string{"started", "initialize", "session/new", "session/prompt", "decision", "completed"} {
		if o.Records[i].Event != want {
			return fmt.Errorf("record %d = %q, want %q", i, o.Records[i].Event, want)
		}
	}
	start := o.Records[0]
	if start.PID <= 0 || start.Command != spec.Command || !reflect.DeepEqual(start.Args, spec.Args) || start.CWD != cwd || o.Records[2].CWD != cwd {
		return fmt.Errorf("launch argv/cwd delivery mismatch: %+v", start)
	}
	if o.Records[3].Session != "preset-owned-session" || o.Records[3].Prompt != "synthetic preset prompt" || o.Records[4].Session != "preset-owned-session" || o.Records[4].Decision != decision || o.Records[5].Session != "preset-owned-session" {
		return errors.New("session/prompt/correlated-decision delivery mismatch")
	}
	if decision == "deny" && o.Exists {
		return errors.New("ACP_PRESET_DENIED_EFFECT_PRESENT")
	}
	if decision == "allow" && (!o.Exists || string(o.Bytes) != acpPresetFixtureBytes) {
		return errors.New("ACP_PRESET_ALLOWED_EFFECT_MISSING_OR_CHANGED")
	}
	return nil
}

func runACPPresetFixture(t *testing.T, spec acpPresetFixtureSpec, decision string, diverge bool) (acpPresetFixtureObservation, string) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("owned exec-wrapper/process-absence fixture is POSIX-only; no Windows vendor qualification")
	}
	// Child Getwd reports the physical directory; keep this owned fixture
	// root consistent before deriving even not-yet-created effect paths.
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatalf("resolve owned fixture root: %v", err)
	}
	home, cwd := filepath.Join(root, "home"), filepath.Join(root, "project")
	for _, dir := range []string{home, cwd} {
		if err := os.MkdirAll(dir, 0700); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("HOME", home)
	t.Setenv("COMMANDEM_HOME", filepath.Join(home, "commandem"))
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, "config"))
	t.Setenv("XDG_CACHE_HOME", filepath.Join(home, "cache"))
	t.Setenv("XDG_DATA_HOME", filepath.Join(home, "data"))
	t.Setenv("COMMANDEM_AGENT_RUN", "")
	t.Cleanup(interactionevents.FlushApprovalJournal)
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	ledger, effect := filepath.Join(root, "ledger.jsonl"), filepath.Join(cwd, "effect.txt")
	quote := func(s string) string { return "'" + strings.ReplaceAll(s, "'", "'\\''") + "'" }
	settings := []string{
		"COMMANDEM_ACP_PRESET_FIXTURE=1", "COMMANDEM_ACP_PRESET_LEDGER=" + ledger,
		"COMMANDEM_ACP_PRESET_EFFECT=" + effect, "COMMANDEM_ACP_PRESET_COMMAND=" + spec.Command,
		"HOME=" + home, "TMPDIR=" + root, "COMMANDEM_HOME=" + filepath.Join(home, "commandem"),
		"XDG_CONFIG_HOME=" + filepath.Join(home, "config"), "XDG_CACHE_HOME=" + filepath.Join(home, "cache"),
		"XDG_DATA_HOME=" + filepath.Join(home, "data"),
	}
	if diverge {
		settings = append(settings, "COMMANDEM_ACP_PRESET_DIVERGE=1")
	}
	body := "#!/bin/sh\nexec /usr/bin/env -i"
	for _, setting := range settings {
		body += " " + quote(setting)
	}
	body += " " + quote(exe) + " -test.run=^TestACPPresetProtocolFixture$ -- \"$@\"\n"
	wrapper := filepath.Join(root, spec.Command)
	if err := os.WriteFile(wrapper, []byte(body), 0700); err != nil {
		t.Fatal(err)
	}
	// No Save call: the profile stays in memory and no registry is written.
	// SandboxNone is deliberate for this synthetic no-network peer; this test
	// does not qualify a preset's production confinement or vendor behavior.
	profile := acpagent.Profile{Name: spec.Name, Command: wrapper, Args: append([]string(nil), spec.Args...), Sandbox: acpagent.SandboxNone}
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	decisions := make(chan decisionLine, 1)
	opts := ChatOpts{Project: "preset-fixture", WorkingDir: cwd, Mode: "default", InteractiveApproval: true, approvalConversation: "preset-fixture-conversation", approvalDecisions: decisions}
	confirms, resolved, results := 0, 0, 0
	sid, err := runCustomACPTurn(ctx, profile, opts, "", "synthetic preset prompt", func(e ChatEvent) {
		switch e.Event {
		case "confirm":
			confirms++
			if confirms == 1 {
				decisions <- decisionLine{ConfirmID: e.ConfirmID, Decision: decision}
			}
		case "confirm_resolved":
			resolved++
		case "result":
			results++
		}
	})
	if err != nil || sid != "preset-owned-session" || confirms != 1 || resolved != 1 || results != 1 {
		t.Fatalf("transport delivery sid=%q err=%v confirm=%d resolved=%d result=%d", sid, err, confirms, resolved, results)
	}
	data, err := os.ReadFile(ledger)
	if err != nil {
		t.Fatal(err)
	}
	o := acpPresetFixtureObservation{}
	for _, line := range strings.Split(strings.TrimSpace(string(data)), "\n") {
		var r acpPresetFixtureRecord
		if err := json.Unmarshal([]byte(line), &r); err != nil {
			t.Fatal(err)
		}
		o.Records = append(o.Records, r)
	}
	if len(o.Records) == 0 || o.Records[0].PID <= 0 {
		t.Fatal("fixture PID was not delivered")
	}
	process, err := os.FindProcess(o.Records[0].PID)
	if err != nil {
		t.Fatal(err)
	}
	signalErr := process.Signal(syscall.Signal(0))
	_ = process.Release()
	if !errors.Is(signalErr, os.ErrProcessDone) && !errors.Is(signalErr, syscall.ESRCH) {
		t.Fatalf("owned fixture not observed absent after transport return: %v", signalErr)
	}
	o.Bytes, err = os.ReadFile(effect)
	o.Exists = err == nil
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		t.Fatal(err)
	}
	return o, cwd
}

func TestACPPresetProtocolEffects(t *testing.T) {
	for _, spec := range acpPresetFixtureSpecs {
		for _, decision := range []string{"deny", "allow"} {
			t.Run(spec.Name+"/"+decision, func(t *testing.T) {
				o, cwd := runACPPresetFixture(t, spec, decision, false)
				if err := acpPresetFixtureVerdict(spec, decision, cwd, o); err != nil {
					t.Fatal(err)
				}
			})
		}
	}
}

func TestACPPresetObserverRejectsDeniedWrite(t *testing.T) {
	spec := acpPresetFixtureSpecs[0]
	o, cwd := runACPPresetFixture(t, spec, "deny", true)
	err := acpPresetFixtureVerdict(spec, "deny", cwd, o)
	if err == nil || err.Error() != "ACP_PRESET_DENIED_EFFECT_PRESENT" {
		t.Fatalf("divergent peer did not produce the sole expected rejection: %v", err)
	}
}
