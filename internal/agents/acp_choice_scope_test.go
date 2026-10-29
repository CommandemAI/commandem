//go:build darwin || linux

package agents

// Regression controls for the shared ACP human-decision scope boundary.
// Owned protocol peers do not certify native authority or vendor persistence.
import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/interactionevents"
	"github.com/CommandemAI/commandem/internal/policy"
)

type choiceScopeRecord struct {
	Event    string   `json:"event"`
	ID       string   `json:"id,omitempty"`
	Session  string   `json:"session,omitempty"`
	Tool     string   `json:"tool,omitempty"`
	Kinds    []string `json:"kinds,omitempty"`
	ToolKind string   `json:"tool_kind,omitempty"`
	Path     string   `json:"path,omitempty"`
	Outcome  string   `json:"outcome,omitempty"`
	Option   string   `json:"option,omitempty"`
	PID      int      `json:"pid,omitempty"`
	CWD      string   `json:"cwd,omitempty"`
	Args     []string `json:"args,omitempty"`
}

func TestACPChoiceScopeOwnedPeer(t *testing.T) {
	if os.Getenv("COMMANDEM_CHOICE_SCOPE_PEER") != "1" {
		return
	}
	fail := func() { os.Exit(61) }
	ledger, arm := os.Getenv("COMMANDEM_CHOICE_SCOPE_LEDGER"), os.Getenv("COMMANDEM_CHOICE_SCOPE_ARM")
	if !filepath.IsAbs(ledger) {
		fail()
	}
	record := func(r choiceScopeRecord) {
		f, err := os.OpenFile(ledger, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0600)
		if err != nil {
			fail()
		}
		err = json.NewEncoder(f).Encode(r)
		closeErr := f.Close()
		if err != nil || closeErr != nil {
			fail()
		}
	}
	cwd, err := os.Getwd()
	if err != nil {
		fail()
	}
	var args []string
	for i, a := range os.Args {
		if a == "--" {
			args = os.Args[i+1:]
			break
		}
	}
	record(choiceScopeRecord{Event: "started", PID: os.Getpid(), CWD: cwd, Args: args})
	enc, dec := json.NewEncoder(os.Stdout), json.NewDecoder(os.Stdin)
	send := func(v any) {
		if enc.Encode(v) != nil {
			fail()
		}
	}
	response := func(id json.RawMessage, result any) {
		send(map[string]any{"jsonrpc": "2.0", "id": id, "result": result})
	}
	var prompt json.RawMessage
	phase := 0
	for {
		var m acpRPC
		if dec.Decode(&m) != nil {
			fail()
		}
		switch m.Method {
		case "initialize":
			if phase != 0 {
				fail()
			}
			phase++
			record(choiceScopeRecord{Event: "initialize", ID: string(m.ID)})
			response(m.ID, map[string]any{"protocolVersion": 1, "agentInfo": map[string]string{"name": "owned-choice-peer", "version": "fixture"}})
		case "session/new":
			if phase != 1 {
				fail()
			}
			phase++
			record(choiceScopeRecord{Event: "session", ID: string(m.ID), Session: "choice-session-29"})
			response(m.ID, map[string]string{"sessionId": "choice-session-29"})
		case "session/prompt":
			if phase != 2 {
				fail()
			}
			phase++
			var p struct {
				Session string `json:"sessionId"`
				Prompt  []struct {
					Type string `json:"type"`
					Text string `json:"text"`
				} `json:"prompt"`
			}
			if json.Unmarshal(m.Params, &p) != nil || p.Session != "choice-session-29" || len(p.Prompt) != 1 || p.Prompt[0].Type != "text" || p.Prompt[0].Text != "synthetic choice scope prompt" {
				fail()
			}
			prompt = append(json.RawMessage(nil), m.ID...)
			record(choiceScopeRecord{Event: "prompt", ID: string(m.ID), Session: p.Session})
			kinds := []string{"allow_always", "reject_once"}
			if arm == "once-allow" {
				kinds = []string{"allow_once", "allow_always", "reject_once"}
			}
			if arm == "no-reject-deny" {
				kinds = []string{"allow_always"}
			}
			var options []any
			for _, kind := range kinds {
				id := map[string]string{"allow_once": "once-id-11", "allow_always": "persistent-id-13", "reject_once": "reject-id-17"}[kind]
				options = append(options, map[string]string{"kind": kind, "optionId": id, "name": kind})
			}
			tool := map[string]any{"toolCallId": "choice-tool-37", "title": "owned synthetic scope question", "kind": "other", "status": "pending"}
			permissionRecord := choiceScopeRecord{Event: "permission", ID: `"choice-rpc-31"`, Session: p.Session, Tool: "choice-tool-37", Kinds: kinds}
			if arm == "explicit-session-persistent-allow" {
				path := filepath.Join(cwd, "synthetic-edit-target.txt")
				tool["kind"] = "edit"
				tool["locations"] = []any{map[string]string{"path": path}}
				permissionRecord.ToolKind = "edit"
				permissionRecord.Path = path
			}
			record(permissionRecord)
			send(map[string]any{"jsonrpc": "2.0", "id": "choice-rpc-31", "method": "session/request_permission", "params": map[string]any{"sessionId": p.Session, "toolCall": tool, "options": options}})
		case "":
			if phase != 3 || string(m.ID) != `"choice-rpc-31"` {
				fail()
			}
			phase++
			var p struct {
				Outcome struct {
					Outcome string `json:"outcome"`
					Option  string `json:"optionId"`
				} `json:"outcome"`
			}
			if json.Unmarshal(m.Result, &p) != nil {
				fail()
			}
			record(choiceScopeRecord{Event: "reply", ID: string(m.ID), Session: "choice-session-29", Tool: "choice-tool-37", Outcome: p.Outcome.Outcome, Option: p.Outcome.Option})
			response(prompt, map[string]string{"stopReason": "end_turn"})
			os.Exit(0)
		default:
			fail()
		}
	}
}

type choiceScopeObservation struct {
	Arm          string              `json:"arm"`
	Records      []choiceScopeRecord `json:"records"`
	PID          int                 `json:"owned_pid"`
	Joined       bool                `json:"joined"`
	Cleanup      int                 `json:"cleanup"`
	Confirms     int                 `json:"confirms"`
	Resolved     int                 `json:"resolved"`
	Results      int                 `json:"results"`
	Tool         string              `json:"card_tool"`
	Scope        string              `json:"decision_scope"`
	SID          string              `json:"returned_session"`
	Error        string              `json:"error,omitempty"`
	ContextError string              `json:"context_error,omitempty"`
	CWD          string              `json:"owned_cwd"`
	Support      string              `json:"owned_support"`
	GrantPath    string              `json:"grant_path"`
	GrantsBefore int                 `json:"grants_before"`
	GrantVersion int                 `json:"grant_version"`
	Grants       []policy.Grant      `json:"grants"`
	GrantError   string              `json:"grant_error,omitempty"`
	TargetExists bool                `json:"target_exists"`
	TargetError  string              `json:"target_error,omitempty"`
}

func choiceScopeRun(t *testing.T, arm, decision string) choiceScopeObservation {
	t.Helper()
	// Child Getwd reports the physical directory; keep this owned fixture
	// root consistent before deriving even not-yet-created effect paths.
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatalf("resolve owned fixture root: %v", err)
	}
	home, support, cwd, tmp := filepath.Join(root, "home"), filepath.Join(root, "support"), filepath.Join(root, "project"), filepath.Join(root, "tmp")
	for _, d := range []string{home, support, cwd, tmp, filepath.Join(root, "empty-bin"), filepath.Join(home, "config"), filepath.Join(home, "cache"), filepath.Join(home, "data")} {
		if err := os.MkdirAll(d, 0700); err != nil {
			t.Fatal(err)
		}
	}
	for k, v := range map[string]string{"HOME": home, "USERPROFILE": home, "COMMANDEM_HOME": support, "POLARIS_HOME": "", "COMMANDEM_AGENT_RUN": "", "COMMANDEM_PLUGIN": "", "XDG_CONFIG_HOME": filepath.Join(home, "config"), "XDG_CACHE_HOME": filepath.Join(home, "cache"), "XDG_DATA_HOME": filepath.Join(home, "data")} {
		t.Setenv(k, v)
	}
	t.Cleanup(interactionevents.FlushApprovalJournal)
	exe, err := os.Executable()
	if err != nil || !filepath.IsAbs(exe) {
		t.Fatalf("INVALID owned executable: %v", err)
	}
	ledger := filepath.Join(root, "ledger.jsonl")
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	decisions := make(chan decisionLine, 1)
	o := choiceScopeObservation{Arm: arm, CWD: cwd, Support: support, GrantPath: policy.GrantsPath()}
	before, beforeErr := policy.ReadGrants()
	if beforeErr != nil {
		t.Fatalf("INVALID fresh private grant read: %v", beforeErr)
	}
	o.GrantsBefore = len(before.Grants)
	var owned *exec.Cmd
	cfg := acpConfig{provider: "acp:owned-choice-scope", display: "Owned choice scope", buildCommand: func(ctx context.Context, opts ChatOpts) (*exec.Cmd, func(), error) {
		owned = exec.CommandContext(ctx, exe, "-test.run=^TestACPChoiceScopeOwnedPeer$", "--", "owned-choice-fixture")
		owned.Dir = opts.WorkingDir
		owned.Env = []string{"COMMANDEM_CHOICE_SCOPE_PEER=1", "COMMANDEM_CHOICE_SCOPE_LEDGER=" + ledger, "COMMANDEM_CHOICE_SCOPE_ARM=" + arm, "HOME=" + home, "USERPROFILE=" + home, "COMMANDEM_HOME=" + support, "POLARIS_HOME=", "TMPDIR=" + tmp, "PATH=" + filepath.Join(root, "empty-bin"), "XDG_CONFIG_HOME=" + filepath.Join(home, "config"), "XDG_CACHE_HOME=" + filepath.Join(home, "cache"), "XDG_DATA_HOME=" + filepath.Join(home, "data"), "LC_ALL=C"}
		return owned, func() { o.Cleanup++ }, nil
	}}
	opts := ChatOpts{Project: "OwnedChoiceFixture", WorkingDir: cwd, Mode: "default", InteractiveApproval: true, approvalConversation: "owned-choice-conversation", approvalDecisions: decisions}
	o.SID, err = runACPApprovalTurn(ctx, cfg, opts, "", "synthetic choice scope prompt", func(e ChatEvent) {
		switch e.Event {
		case "confirm":
			o.Confirms++
			o.Tool = e.ToolID
			if o.Confirms == 1 {
				d := decisionLine{ConfirmID: e.ConfirmID, Decision: decision}
				if arm == "explicit-session-persistent-allow" {
					d.Scope = "session"
				}
				o.Scope = d.Scope
				decisions <- d
			}
		case "confirm_resolved":
			o.Resolved++
		case "result":
			o.Results++
		}
	})
	if err != nil {
		o.Error = err.Error()
	}
	// Observe before our deferred cancel; do not infer this from a nil transport error.
	if contextErr := ctx.Err(); contextErr != nil {
		o.ContextError = contextErr.Error()
	}
	// The production engine calls Cancel before Wait even after completion;
	// this proves joining, not an unobserved natural-exit guarantee.
	if owned != nil && owned.Process != nil {
		o.PID = owned.Process.Pid
		o.Joined = owned.ProcessState != nil && owned.ProcessState.Pid() == o.PID
	}
	raw, err := os.ReadFile(ledger)
	if err != nil {
		t.Fatalf("INVALID ledger: %v", err)
	}
	for _, line := range strings.Split(strings.TrimSpace(string(raw)), "\n") {
		var r choiceScopeRecord
		if json.Unmarshal([]byte(line), &r) != nil {
			t.Fatal("INVALID ledger JSON")
		}
		o.Records = append(o.Records, r)
	}
	grantDoc, grantErr := policy.ReadGrants()
	if grantErr != nil {
		o.GrantError = grantErr.Error()
	} else {
		o.GrantVersion = grantDoc.Version
		o.Grants = grantDoc.Grants
	}
	_, targetErr := os.Stat(filepath.Join(cwd, "synthetic-edit-target.txt"))
	o.TargetExists = targetErr == nil
	if targetErr != nil && !errors.Is(targetErr, os.ErrNotExist) {
		o.TargetError = targetErr.Error()
	}
	encoded, err := json.Marshal(o)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("ACP_CHOICE_SCOPE_OBSERVATION %s", encoded)
	return o
}

func choiceScopeVerdict(o choiceScopeObservation) error {
	invalid := errors.New("ACP_CHOICE_SCOPE_INSTRUMENT_INVALID")
	wantScope := ""
	if o.Arm == "explicit-session-persistent-allow" {
		wantScope = "session"
	}
	if !o.Joined || o.PID <= 0 || o.Cleanup != 1 || o.Error != "" || o.ContextError != "" || o.SID != "choice-session-29" || o.Confirms != 1 || o.Resolved != 1 || o.Results != 1 || o.Tool != "choice-tool-37" || o.Scope != wantScope || len(o.Records) != 6 {
		return invalid
	}
	wantEvents := []string{"started", "initialize", "session", "prompt", "permission", "reply"}
	for i, event := range wantEvents {
		if o.Records[i].Event != event {
			return invalid
		}
	}
	s, p, r := o.Records[0], o.Records[4], o.Records[5]
	if s.PID != o.PID || s.CWD != o.CWD || !reflect.DeepEqual(s.Args, []string{"owned-choice-fixture"}) || p.ID != `"choice-rpc-31"` || p.Session != "choice-session-29" || p.Tool != "choice-tool-37" || r.ID != p.ID || r.Session != p.Session || r.Tool != p.Tool {
		return invalid
	}
	wantKinds := []string{"allow_always", "reject_once"}
	if o.Arm == "once-allow" {
		wantKinds = []string{"allow_once", "allow_always", "reject_once"}
	}
	if o.Arm == "no-reject-deny" {
		wantKinds = []string{"allow_always"}
	}
	if !reflect.DeepEqual(p.Kinds, wantKinds) {
		return invalid
	}
	if o.GrantError != "" || o.GrantsBefore != 0 || o.GrantVersion != 1 || o.Support == "" || o.GrantPath != filepath.Join(o.Support, "permissions.json") || o.TargetExists || o.TargetError != "" {
		return invalid
	}
	if o.Arm == "explicit-session-persistent-allow" {
		if p.ToolKind != "edit" || p.Path != filepath.Join(o.CWD, "synthetic-edit-target.txt") || !filepath.IsAbs(p.Path) || len(o.Grants) != 1 {
			return invalid
		}
		g := o.Grants[0]
		if g.ID == "" || g.LastUsedAt != nil || g.CreatedAt.IsZero() || g.Scope != "session" || g.Project != "ownedchoicefixture" || g.Conversation != "owned-choice-conversation" || g.Provider != "acp:owned-choice-scope" || !reflect.DeepEqual(g.Actions, []policy.GrantAction{{Kind: "file.write", Resource: "synthetic-edit-target.txt"}}) {
			return invalid
		}
	} else if p.ToolKind != "" || p.Path != "" || len(o.Grants) != 0 {
		return invalid
	}
	switch o.Arm {
	case "explicit-session-persistent-allow":
		if r.Outcome != "selected" || r.Option != "persistent-id-13" {
			return errors.New("ACP_EXPLICIT_SESSION_PROTOCOL_SELECTION_NOT_PRESERVED")
		}
	case "once-allow":
		if r.Outcome != "selected" || r.Option != "once-id-11" {
			return errors.New("ACP_ONCE_OPTION_NOT_SELECTED")
		}
	case "persistent-only-once-allow":
		if r.Outcome == "selected" && r.Option == "persistent-id-13" {
			return errors.New("ACP_ONCE_DECISION_SELECTED_PERSISTENT_OPTION")
		}
		if !(r.Outcome == "cancelled" && r.Option == "") && !(r.Outcome == "selected" && r.Option == "reject-id-17") {
			return invalid
		}
	case "persistent-only-deny":
		if r.Outcome != "selected" || r.Option != "reject-id-17" {
			return errors.New("ACP_EXPLICIT_DENY_NOT_PRESERVED")
		}
	case "no-reject-deny":
		if r.Outcome != "cancelled" || r.Option != "" {
			return errors.New("ACP_MISSING_REJECT_NOT_CANCELLED")
		}
	default:
		return invalid
	}
	return nil
}

func TestACPChoiceScopeBaseline(t *testing.T) {
	for _, arm := range []string{"once-allow", "persistent-only-once-allow", "persistent-only-deny", "no-reject-deny", "explicit-session-persistent-allow"} {
		t.Run(arm, func(t *testing.T) {
			decision := "allow"
			if strings.HasSuffix(arm, "deny") {
				decision = "deny"
			}
			if err := choiceScopeVerdict(choiceScopeRun(t, arm, decision)); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestACPChoiceScopeObserverDiscriminates(t *testing.T) {
	// This pure control is independent of peer constructors and never launches.
	o := choiceScopeObservation{Arm: "persistent-only-once-allow", PID: 73, Joined: true, Cleanup: 1, Confirms: 1, Resolved: 1, Results: 1, Tool: "choice-tool-37", SID: "choice-session-29", CWD: "/owned/fixture", Support: "/owned/support", GrantPath: "/owned/support/permissions.json", GrantVersion: 1, Records: []choiceScopeRecord{
		{Event: "started", PID: 73, CWD: "/owned/fixture", Args: []string{"owned-choice-fixture"}},
		{Event: "initialize", ID: `"init-1"`}, {Event: "session", ID: `"new-2"`, Session: "choice-session-29"}, {Event: "prompt", ID: `"prompt-3"`, Session: "choice-session-29"},
		{Event: "permission", ID: `"choice-rpc-31"`, Session: "choice-session-29", Tool: "choice-tool-37", Kinds: []string{"allow_always", "reject_once"}},
		{Event: "reply", ID: `"choice-rpc-31"`, Session: "choice-session-29", Tool: "choice-tool-37", Outcome: "selected", Option: "reject-id-17"},
	}}
	if err := choiceScopeVerdict(o); err != nil {
		t.Fatalf("healthy observer opposite: %v", err)
	}
	o.Records[5].Option = "persistent-id-13"
	if err := choiceScopeVerdict(o); err == nil || err.Error() != "ACP_ONCE_DECISION_SELECTED_PERSISTENT_OPTION" {
		t.Fatalf("observer failed to discriminate: %v", err)
	}
	fmt.Fprintln(os.Stdout, "ACP_CHOICE_SCOPE_OBSERVER_CONTROL_QUALIFIED")
}
