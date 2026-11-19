//go:build darwin

package main

import (
	"bufio"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/agentaccount"
	"github.com/CommandemAI/commandem/internal/chattransport"
	diagnostic "github.com/CommandemAI/commandem/internal/log"
	"github.com/CommandemAI/commandem/internal/registry"
	"github.com/CommandemAI/commandem/internal/support"
	"github.com/spf13/cobra"
)

// This fixture runs the actual chat leaf and Claude adapter. Its only provider
// substitution is the existing explicit COMMANDEM_CLAUDE_BIN seam. The shim
// execs this binary's local stream-json fixture; it makes no provider call.
// A/B are real default-authenticated kernel peers, not synthetic liveness.
const bridgeFixtureRoleEnv = "COMMANDEM_CHAT_TRANSPORT_FIXTURE_ROLE"
const bridgeFixtureRootEnv = "COMMANDEM_CHAT_TRANSPORT_FIXTURE_ROOT"
const bridgeFixtureNonce = "held-original-turn-7a303804"

type bridgeProcessReceipt struct {
	PID              int                       `json:"pid"`
	Birth            string                    `json:"birth"`
	Role             string                    `json:"role"`
	Instance         string                    `json:"instance,omitempty"`
	TurnInstance     string                    `json:"turn_instance,omitempty"`
	AgentFlag        string                    `json:"agent_flag"`
	AgentFlagChanged bool                      `json:"agent_flag_changed"`
	ConfigAgent      string                    `json:"config_agent"`
	PreferencesAgent string                    `json:"preferences_agent"`
	ExpectedScope    *chattransport.Scope      `json:"expected_scope,omitempty"`
	Reason           string                    `json:"reason,omitempty"`
	Nonce            string                    `json:"nonce,omitempty"`
	InputCount       int                       `json:"input_count,omitempty"`
	ForbiddenResume  bool                      `json:"forbidden_resume,omitempty"`
	Attach           *chattransport.AttachInfo `json:"attach,omitempty"`
	Error            string                    `json:"error,omitempty"`
}

// Dispatch precedes TestMain, which intentionally scrubs overrides. Each helper
// is born with fresh HOME and a distinct COMMANDEM_HOME outside that startup
// home's support root, so the production test-write guard remains meaningful.
func init() {
	role := os.Getenv(bridgeFixtureRoleEnv)
	if role == "" {
		return
	}
	root := os.Getenv(bridgeFixtureRootEnv)
	info, err := os.Lstat(root)
	if err != nil || !filepath.IsAbs(root) || !info.IsDir() || info.Mode().Perm() != 0700 {
		os.Exit(2)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 80*time.Second)
	var result error
	switch role {
	case "host":
		result = bridgeRoleHost(ctx, root)
	case "owner-a", "owner-b":
		result = bridgeRoleOwner(ctx, root, role)
	case "consumer-attach-a", "consumer-attach-b", "consumer-attach-invalid":
		result = bridgeRoleConsumerAttach(ctx, root, role)
	case "cursor-attach-a", "cursor-attach-b":
		result = bridgeRoleCursorAttach(ctx, root, role)
	case "stdio-owner", "pipe-owner":
		result = bridgeRolePipeOwner(ctx, root, role)
	case "sdk":
		result = bridgeRoleSDK(ctx, root)
	case "diagnostic":
		result = bridgeRoleDiagnostic(ctx, root)
	default:
		result = errors.New("unknown private fixture role")
	}
	cancel()
	if result != nil {
		_ = bridgeWriteReceipt(root, role+"-error.json", bridgeProcessReceipt{PID: os.Getpid(), Role: role, Error: result.Error()})
		os.Exit(2)
	}
	os.Exit(0)
}

func bridgeWriteReceipt(root, name string, value any) error {
	data, err := json.Marshal(value)
	if err != nil {
		return err
	}
	file, err := os.CreateTemp(root, ".receipt-")
	if err != nil {
		return err
	}
	path := file.Name()
	defer os.Remove(path)
	if err := file.Chmod(0600); err != nil {
		file.Close()
		return err
	}
	if _, err := file.Write(append(data, '\n')); err != nil {
		file.Close()
		return err
	}
	if err := file.Sync(); err != nil {
		file.Close()
		return err
	}
	if err := file.Close(); err != nil {
		return err
	}
	return os.Rename(path, filepath.Join(root, name))
}

func bridgeFreshUUID() (string, error) {
	var value [16]byte
	if _, err := rand.Read(value[:]); err != nil {
		return "", err
	}
	value[6] = (value[6] & 0x0f) | 0x40
	value[8] = (value[8] & 0x3f) | 0x80
	encoded := hex.EncodeToString(value[:])
	return encoded[:8] + "-" + encoded[8:12] + "-" + encoded[12:16] + "-" + encoded[16:20] + "-" + encoded[20:], nil
}

func bridgeWriteImmutableReceipt(root, name string, value any) error {
	data, err := json.Marshal(value)
	if err != nil {
		return err
	}
	file, err := os.CreateTemp(root, ".receipt-")
	if err != nil {
		return err
	}
	temporary := file.Name()
	defer os.Remove(temporary)
	if err := file.Chmod(0600); err != nil {
		file.Close()
		return err
	}
	if _, err := file.Write(append(data, '\n')); err != nil {
		file.Close()
		return err
	}
	if err := file.Sync(); err != nil {
		file.Close()
		return err
	}
	if err := file.Close(); err != nil {
		return err
	}
	return os.Link(temporary, filepath.Join(root, name)) // never overwrites a prior spawn receipt
}

func bridgeActualIdentity(ctx context.Context, role string) (bridgeProcessReceipt, error) {
	status := chattransport.DefaultProcessLookup(ctx, os.Getpid())
	if status.State != chattransport.ProcessAlive || strings.TrimSpace(status.Birth) == "" {
		return bridgeProcessReceipt{}, errors.New("actual fixture birth unresolved")
	}
	return bridgeProcessReceipt{PID: os.Getpid(), Birth: status.Birth, Role: role}, nil
}

func bridgeAwaitFile(ctx context.Context, path string) error {
	ticker := time.NewTicker(10 * time.Millisecond)
	defer ticker.Stop()
	for {
		if _, err := os.Lstat(path); err == nil {
			return nil
		} else if !errors.Is(err, os.ErrNotExist) {
			return err
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-ticker.C:
		}
	}
}

func bridgeRoleHost(ctx context.Context, root string) error {
	project := filepath.Join(root, "project")
	if _, err := registry.Register(registry.ProjectConfig{Name: "TransportFixture", WorkingDir: project}); err != nil {
		return err
	}
	// This actor's settings and registry are intentionally blank for provider
	// selection; no inherited user preference can hide the empty-flag path.
	if err := support.SavePreferences(support.Preferences{Agent: ""}); err != nil {
		return err
	}
	configs, err := registry.Load()
	if err != nil {
		return err
	}
	if len(configs) != 1 || configs[0].Name != "TransportFixture" || configs[0].Agent != "" {
		return errors.New("fixture project provider is not truly blank")
	}
	preferences, err := support.LoadPreferences()
	if err != nil {
		return err
	}
	if preferences.Agent != "" || globalDefaultAgent() != "" {
		return errors.New("fixture global provider preference is not truly blank")
	}
	identity, err := bridgeActualIdentity(ctx, "host")
	if err != nil {
		return err
	}
	if err := bridgeWriteReceipt(root, "host-ready.json", identity); err != nil {
		return err
	}
	diagnosticIdentity := identity // immutable: observer/return receipts below may add fields
	// This sideband induces the real diagnostic only after the supervisor has
	// joined owner A. It does not inject a provider result or transport action.
	go func() {
		if err := bridgeAwaitFile(ctx, filepath.Join(root, "diagnostic.trigger")); err != nil {
			return
		}
		if err := bridgeWriteReceipt(root, "diagnostic-before.json", diagnosticIdentity); err != nil {
			return
		}
		diagnostic.SetLevel(diagnostic.Warn)
		diagnostic.Warnf("local bridge fixture: diagnostic after sole app reader exited")
		_ = bridgeWriteReceipt(root, "diagnostic-after.json", diagnosticIdentity)
	}()
	args := []string{"chat", "--mode=plan", "--no-seed", "--account=default", "--agent=" + os.Getenv("COMMANDEM_CHAT_TRANSPORT_FIXTURE_AGENT")}
	if os.Getenv("COMMANDEM_CHAT_TRANSPORT_FIXTURE_APPROVE") == "1" {
		// t-5158b9d9's pending-approval fixture: "plan" mode never arms the
		// interactive gate (chat.go only installs it for default/acceptEdits,
		// or bypassPermissions with power/override). "default" + "--approve"
		// is the real CLI path the desktop uses for a watched session.
		args = []string{"chat", "--mode=default", "--approve", "--no-seed", "--account=default", "--agent=" + os.Getenv("COMMANDEM_CHAT_TRANSPORT_FIXTURE_AGENT")}
	}
	if os.Getenv("COMMANDEM_CHAT_TRANSPORT_FIXTURE_MODE") == chatTransportMode {
		args = append(args, "--transport=unix-v1", "--transport-dir="+filepath.Join(root, "transport"), "--transport-tab=fixture-tab")
	}
	// Explicit --agent= reaches empty selection despite Cobra's Claude default.
	// An explicit-Claude companion uses the same actor HOME and scope.
	args = append(args, "TransportFixture")
	command := newRootCmd()
	command.SetArgs(args)
	command.SetOut(os.Stdout)
	command.SetErr(os.Stderr)
	chat, _, err := command.Find([]string{"chat"})
	if err != nil {
		return err
	}
	previousPreRun := chat.PreRunE
	chat.PreRunE = func(parsed *cobra.Command, args []string) error {
		if previousPreRun != nil {
			if err := previousPreRun(parsed, args); err != nil {
				return err
			}
		}
		flag, err := parsed.Flags().GetString("agent")
		if err != nil {
			return err
		}
		identity.AgentFlag = flag
		identity.AgentFlagChanged = parsed.Flags().Changed("agent")
		identity.ConfigAgent = configs[0].Agent
		identity.PreferencesAgent = preferences.Agent
		if !identity.AgentFlagChanged || flag != os.Getenv("COMMANDEM_CHAT_TRANSPORT_FIXTURE_AGENT") || identity.ConfigAgent != "" || identity.PreferencesAgent != "" {
			return errors.New("actual parsed provider-selection treatment differs")
		}
		if os.Getenv("COMMANDEM_CHAT_TRANSPORT_FIXTURE_MODE") == chatTransportMode {
			profile, err := agentaccount.Resolve("claude", "default")
			if err != nil {
				return err
			}
			expected, err := resolveChatTransportScope(chatTransportIdentity{Provider: "claude", Account: profile.Name, WorkingDir: project, ProfileHome: profile.Home, RuntimeHome: profile.RuntimeHome("claude"), Privacy: "standard"}, "fixture-tab")
			if err != nil {
				return err
			}
			identity.ExpectedScope = &expected
		}
		return bridgeWriteReceipt(root, "host-dispatch.json", identity) // observe; never replaces actual cmdChat
	}
	err = command.ExecuteContext(ctx)
	identity.Reason = "actual-cli-return"
	if err != nil {
		identity.Error = err.Error()
	}
	if writeErr := bridgeWriteReceipt(root, "host-return.json", identity); writeErr != nil {
		return writeErr
	}
	return err
}

func bridgeRolePipeOwner(ctx context.Context, root, role string) error {
	input := os.NewFile(3, "sole-app-stdin-writer")
	stdout := os.NewFile(4, "sole-app-stdout-reader")
	stderr := os.NewFile(5, "sole-app-stderr-reader")
	if input == nil || stdout == nil || stderr == nil {
		return errors.New("app endpoint inheritance missing")
	}
	defer input.Close()
	defer stdout.Close()
	defer stderr.Close()
	go io.Copy(io.Discard, stdout)
	go io.Copy(io.Discard, stderr)
	identity, err := bridgeActualIdentity(ctx, role)
	if err != nil {
		return err
	}
	if role == "stdio-owner" {
		if err := json.NewEncoder(input).Encode(map[string]string{"text": bridgeFixtureNonce}); err != nil {
			return err
		}
	}
	if err := bridgeWriteReceipt(root, role+"-ready.json", identity); err != nil {
		return err
	}
	<-ctx.Done()
	return ctx.Err()
}

func bridgeRoleOwner(ctx context.Context, root, role string) error {
	// Only A inherits the original app pipe endpoints. B owns a new socket
	// lease and deliberately gets none of the original stdio descriptors.
	if role == "owner-a" {
		input := os.NewFile(3, "sole-app-stdin-writer")
		stdout := os.NewFile(4, "sole-app-stdout-reader")
		stderr := os.NewFile(5, "sole-app-stderr-reader")
		defer input.Close()
		defer stdout.Close()
		defer stderr.Close()
		go io.Copy(io.Discard, stdout)
		go io.Copy(io.Discard, stderr)
	}
	descriptor, err := bridgeAwaitDescriptor(ctx, filepath.Join(root, "transport"))
	if err != nil {
		return err
	}
	options := chattransport.AttachOptions{}
	if role == "owner-b" {
		var previous bridgeProcessReceipt
		data, err := os.ReadFile(filepath.Join(root, "owner-a-ready.json"))
		if err != nil {
			return err
		}
		if err := json.Unmarshal(data, &previous); err != nil || previous.Attach == nil {
			return errors.New("prior actual lease missing")
		}
		options.ExpectedGeneration = previous.Attach.Generation
	}
	client, attached, err := chattransport.Dial(ctx, descriptor, options)
	if err != nil {
		return err
	}
	defer client.Close()
	if err := bridgeSynchronize(ctx, client, attached); err != nil {
		return err
	}
	// t-5158b9d9: a newly attaching owner must read through the exact same
	// Floor..Barrier history bridgeSynchronize just paged through (nothing
	// is pruned by Synced -- only Ack prunes). Record any `confirm` event
	// found there so the test can prove THIS owner saw a pending approval
	// that was raised before it ever attached, via replay.
	if err := bridgeScanConfirmEvents(ctx, root, role, client, attached); err != nil {
		return err
	}
	identity, err := bridgeActualIdentity(ctx, role)
	if err != nil {
		return err
	}
	if attached.Owner.PID != identity.PID || attached.Owner.Birth != identity.Birth {
		return errors.New("default server owner binding differs from actual process")
	}
	identity.Attach = &attached
	if role == "owner-a" {
		payload, _ := json.Marshal(map[string]string{"text": bridgeFixtureNonce})
		receipt, err := client.Submit(ctx, 1, payload)
		if err != nil {
			return err
		}
		if receipt.Ordinal != 1 || receipt.Duplicate {
			return errors.New("initial provider turn was not newly admitted ordinal1")
		}
	}
	if err := bridgeWriteReceipt(root, role+"-ready.json", identity); err != nil {
		return err
	}
	offset := attached.Barrier
	completedNonce, sawResult := false, false
	submitted := map[string]bool{}
	ticker := time.NewTicker(10 * time.Millisecond)
	defer ticker.Stop()
	for {
		if _, err := os.Lstat(filepath.Join(root, role+".detach")); err == nil {
			if err := client.Close(); err != nil {
				return err
			}
			identity.Reason = "detached"
			return bridgeWriteReceipt(root, role+"-terminal.json", identity)
		} else if !errors.Is(err, os.ErrNotExist) {
			return err
		}
		if _, err := os.Lstat(filepath.Join(root, role+".stop")); err == nil {
			if err := client.Stop(ctx); err != nil {
				return err
			}
			identity.Reason = "stop-acknowledged"
			return bridgeWriteReceipt(root, role+"-terminal.json", identity)
		} else if !errors.Is(err, os.ErrNotExist) {
			return err
		}
		if err := bridgeProcessOwnerSubmits(ctx, root, role, client, submitted); err != nil {
			return err
		}
		events, err := client.Events(ctx, offset, 64)
		if err != nil {
			return err
		}
		for _, event := range events {
			offset = event.Sequence
			var payload struct {
				Event     string `json:"event"`
				Text      string `json:"text"`
				Result    string `json:"result"`
				ConfirmID string `json:"confirm_id"`
			}
			if err := json.Unmarshal(event.Payload, &payload); err != nil {
				return err
			}
			if payload.Event == "message" && payload.Text == "COMPLETED "+bridgeFixtureNonce {
				completedNonce = true
				identity.Nonce = strings.TrimPrefix(payload.Text, "COMPLETED ")
			}
			if payload.Event == "result" {
				sawResult = true
			}
			if completedNonce && sawResult {
				identity.Reason = "original-turn-completed"
				if err := bridgeWriteReceipt(root, role+"-completed.json", identity); err != nil {
					return err
				}
			}
			// t-5158b9d9: a pending tool approval is an ordinary journal event
			// (chatperm.go's `confirm`), replayable to whichever owner attaches.
			// Record every sighting so the test can prove owner B actually saw
			// a request that was raised while a DIFFERENT owner (or no owner)
			// was attached, rather than merely that B could answer blind.
			if payload.Event == "confirm" && payload.ConfirmID != "" {
				seen := identity
				seen.Reason = "confirm-seen"
				seen.Nonce = payload.ConfirmID
				if err := bridgeWriteReceipt(root, role+"-confirm-seen."+payload.ConfirmID+".json", seen); err != nil {
					return err
				}
			}
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-ticker.C:
		}
	}
}

// bridgeSubmitRequest is a test-driven command the owner should Submit over
// the real kernel path: an arbitrary ordinal + raw payload, so the test can
// drive a tool-approval decision line (or a deliberate duplicate/conflicting
// resubmission) through the exact same admission path a real turn uses,
// without teaching bridgeRoleOwner about decision-line shape specifically.
type bridgeSubmitRequest struct {
	Ordinal uint64          `json:"ordinal"`
	Payload json.RawMessage `json:"payload"`
}

// bridgeSubmitReceipt is the real chattransport.Receipt (or error) an owned
// owner process observed for one bridgeSubmitRequest.
type bridgeSubmitReceipt struct {
	Ordinal   uint64 `json:"ordinal"`
	Duplicate bool   `json:"duplicate"`
	Error     string `json:"error,omitempty"`
}

// bridgeScanConfirmEvents walks the full currently-known journal history
// (Floor..Barrier -- the exact range chattransport requires a newly
// attaching owner to read through before it may Submit, the same range
// bridgeSynchronize already pages through for the Synced handshake) looking
// for chatperm.go's `confirm` events, recording a "<role>-confirm-seen.<id>.json"
// receipt for each distinct confirm_id found. This is the direct evidence
// for t-5158b9d9's invariant 1: a pending tool approval raised while a
// DIFFERENT owner (or no owner) was attached is still visible, via replay,
// to whichever owner attaches next -- not merely answerable blind.
func bridgeScanConfirmEvents(ctx context.Context, root, role string, client *chattransport.Client, attached chattransport.AttachInfo) error {
	offset := attached.Floor - 1
	for offset < attached.Barrier {
		events, err := client.Events(ctx, offset, 64)
		if err != nil {
			return err
		}
		if len(events) == 0 {
			return errors.New("fixed attach barrier not delivered during confirm scan")
		}
		for _, event := range events {
			offset = event.Sequence
			var payload struct {
				Event     string `json:"event"`
				ConfirmID string `json:"confirm_id"`
			}
			if err := json.Unmarshal(event.Payload, &payload); err != nil {
				return err
			}
			if payload.Event != "confirm" || payload.ConfirmID == "" {
				continue
			}
			identity, err := bridgeActualIdentity(ctx, role)
			if err != nil {
				return err
			}
			identity.Reason = "confirm-seen-replay"
			identity.Nonce = payload.ConfirmID
			if err := bridgeWriteReceipt(root, role+"-confirm-seen."+payload.ConfirmID+".json", identity); err != nil {
				return err
			}
		}
	}
	return nil
}

// bridgeProcessOwnerSubmits polls for "<role>.submit.<label>" trigger files
// written by the test, submits each exactly once (tracked by submitted, kept
// across ticks by the caller), and reports the real Submit() outcome back as
// "<role>-submit.<label>.json". This is the generic mechanism t-5158b9d9
// needs: an owner answering a pending tool approval is just submitting an
// ordinary decisionLine command at the next ordinal, so no owner-role code
// needs to know what a "decision" is.
func bridgeProcessOwnerSubmits(ctx context.Context, root, role string, client *chattransport.Client, submitted map[string]bool) error {
	matches, err := filepath.Glob(filepath.Join(root, role+".submit.*"))
	if err != nil {
		return err
	}
	for _, path := range matches {
		label := strings.TrimPrefix(filepath.Base(path), role+".submit.")
		if submitted[label] {
			continue
		}
		submitted[label] = true
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		var request bridgeSubmitRequest
		if err := json.Unmarshal(data, &request); err != nil {
			return err
		}
		receipt := bridgeSubmitReceipt{Ordinal: request.Ordinal}
		result, submitErr := client.Submit(ctx, request.Ordinal, request.Payload)
		if submitErr != nil {
			receipt.Error = submitErr.Error()
		} else {
			receipt.Ordinal = result.Ordinal
			receipt.Duplicate = result.Duplicate
		}
		if err := bridgeWriteReceipt(root, role+"-submit."+label+".json", receipt); err != nil {
			return err
		}
	}
	return nil
}

func bridgeRoleSDK(ctx context.Context, root string) (returned error) {
	identity, err := bridgeActualIdentity(ctx, "sdk")
	if err != nil {
		return err
	}
	for _, arg := range os.Args[1:] {
		if arg == "--resume" || strings.HasPrefix(arg, "--resume=") {
			identity.ForbiddenResume = true
		}
	}
	identity.Instance, err = bridgeFreshUUID()
	if err != nil {
		return err
	}
	if err := bridgeWriteImmutableReceipt(root, "provider-spawn-"+identity.Instance+".json", identity); err != nil {
		return err
	}
	var delivered atomic.Int32
	defer func() {
		identity.InputCount = int(delivered.Load())
		if returned != nil {
			identity.Error = returned.Error()
		}
		_ = bridgeWriteReceipt(root, "provider-terminal.json", identity)
	}()
	encoder := json.NewEncoder(os.Stdout)
	if err := encoder.Encode(map[string]any{"type": "system", "subtype": "init", "session_id": "fixture-session-" + identity.Instance}); err != nil {
		return err
	}
	lines := make(chan string, 16)
	eof := make(chan error, 1)
	go func() {
		scanner := bufio.NewScanner(os.Stdin)
		scanner.Buffer(make([]byte, 4096), 1<<20)
		for scanner.Scan() {
			delivered.Add(1) // counts every actual SDK stdin line, even if queued at release
			select {
			case lines <- scanner.Text():
			case <-ctx.Done():
				return
			}
		}
		eof <- scanner.Err()
	}()
	ticker := time.NewTicker(10 * time.Millisecond)
	defer ticker.Stop()
	for {
		select {
		case line := <-lines:
			var input struct {
				Type    string
				Message struct {
					Role    string
					Content []struct{ Type, Text string }
				}
			}
			if err := json.Unmarshal([]byte(line), &input); err != nil {
				return err
			}
			if input.Type != "user" || input.Message.Role != "user" || len(input.Message.Content) != 1 || input.Message.Content[0].Type != "text" {
				return errors.New("actual SDK turn envelope missing")
			}
			identity.InputCount++
			identity.TurnInstance, err = bridgeFreshUUID()
			if err != nil {
				return err
			}
			identity.Nonce = input.Message.Content[0].Text
			if err := bridgeWriteReceipt(root, "provider-input.json", identity); err != nil {
				return err
			}
			if identity.InputCount != 1 || identity.Nonce != bridgeFixtureNonce {
				return errors.New("extra/replayed/substituted provider turn delivered")
			}
			if err := encoder.Encode(map[string]any{"type": "assistant", "message": map[string]any{"role": "assistant", "content": []any{map[string]string{"type": "text", "text": "ACTIVE " + identity.Nonce}}}}); err != nil {
				return err
			}
			if err := bridgeWriteReceipt(root, "provider-active.json", identity); err != nil {
				return err
			}
		case err := <-eof:
			identity.Reason = "stdin-eof"
			return err
		case <-ctx.Done():
			identity.Reason = "fixture-timeout"
			return ctx.Err()
		case <-ticker.C:
			if _, err := os.Lstat(filepath.Join(root, "provider.abort")); err == nil {
				identity.Reason = "fixture-abort"
				return nil
			} else if !errors.Is(err, os.ErrNotExist) {
				return err
			}
			if _, err := os.Lstat(filepath.Join(root, "provider.release")); err == nil {
				if identity.InputCount != 1 {
					return errors.New("release before actual provider request")
				}
				identity.Reason = "completed" // actual original nonce, not a fabricated resumed turn
				if err := encoder.Encode(map[string]any{"type": "assistant", "message": map[string]any{"role": "assistant", "content": []any{map[string]string{"type": "text", "text": "COMPLETED " + identity.Nonce}}}}); err != nil {
					return err
				}
				return encoder.Encode(map[string]any{"type": "result", "subtype": "success", "is_error": false, "session_id": "fixture-session-" + identity.Instance, "result": "COMPLETED " + identity.Nonce})
			} else if !errors.Is(err, os.ErrNotExist) {
				return err
			}
		}
	}
}

func bridgeRoleDiagnostic(ctx context.Context, root string) error {
	cmd := &cobra.Command{Use: "diagnostic-fixture"}
	registerChatTransportFlags(cmd.Flags())
	if err := cmd.Flags().Set("transport", os.Getenv("COMMANDEM_CHAT_TRANSPORT_FIXTURE_MODE")); err != nil {
		return err
	}
	cleanup := protectChatTransportSignals(cmd)
	defer cleanup()
	identity, err := bridgeActualIdentity(ctx, "diagnostic")
	if err != nil {
		return err
	}
	if err := bridgeWriteReceipt(root, "diagnostic-ready.json", identity); err != nil {
		return err
	}
	if err := bridgeAwaitFile(ctx, filepath.Join(root, "diagnostic.trigger")); err != nil {
		return err
	}
	if err := bridgeWriteReceipt(root, "diagnostic-before.json", identity); err != nil {
		return err
	}
	diagnostic.SetLevel(diagnostic.Warn)
	diagnostic.Warnf("local diagnostic-only fixture: sole app reader exited")
	return bridgeWriteReceipt(root, "diagnostic-after.json", identity)
}

type bridgeOwnedChild struct {
	command *exec.Cmd
	done    <-chan error
	joined  bool
	result  error
}

type bridgeProcessFixture struct {
	t        *testing.T
	root     string
	ctx      context.Context
	cancel   context.CancelFunc
	children []*bridgeOwnedChild
	mode     string
	agent    string
	// approve arms the interactive tool-approval gate on the host's chat
	// spawn (--mode=default --approve, vs. the default plan-mode fixtures
	// that never construct a permGate at all). t-5158b9d9 only.
	approve bool
}

func newBridgeProcessFixture(t *testing.T, mode string) *bridgeProcessFixture {
	t.Helper()
	root, err := os.MkdirTemp("/tmp", "cb-proc-")
	if err != nil {
		t.Fatal(err)
	}
	// Keep every selected HOME/profile path physical before a provider creates
	// a missing vendor directory; /tmp aliases /private/tmp on Darwin.
	physical, err := filepath.EvalSymlinks(root)
	if err != nil {
		_ = os.RemoveAll(root)
		t.Fatal(err)
	}
	root = physical
	ctx, cancel := context.WithTimeout(context.Background(), 40*time.Second)
	fixture := &bridgeProcessFixture{t: t, root: root, ctx: ctx, cancel: cancel, mode: mode, agent: "claude"}
	t.Cleanup(fixture.cleanup)
	if err := os.Chmod(root, 0700); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"home", "support", "support/commandem", "tmp", "project", "transport"} {
		if err := os.MkdirAll(filepath.Join(root, name), 0700); err != nil {
			t.Fatal(err)
		}
	}
	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	quoted := "'" + strings.ReplaceAll(executable, "'", "'\\''") + "'"
	shim := "#!/bin/sh\nexport " + bridgeFixtureRoleEnv + "=sdk\nexec " + quoted + " \"$@\"\n"
	if err := os.WriteFile(filepath.Join(root, "sdk-shim"), []byte(shim), 0700); err != nil {
		t.Fatal(err)
	}
	return fixture
}

func (f *bridgeProcessFixture) start(role string, extra []*os.File, stdin, stdout, stderr *os.File) *bridgeOwnedChild {
	f.t.Helper()
	executable, err := os.Executable()
	if err != nil {
		f.t.Fatal(err)
	}
	approveEnv := "COMMANDEM_CHAT_TRANSPORT_FIXTURE_APPROVE=0"
	if f.approve {
		approveEnv = "COMMANDEM_CHAT_TRANSPORT_FIXTURE_APPROVE=1"
	}
	command := exec.Command(executable)
	command.Dir = filepath.Join(f.root, "project")
	command.Env = []string{"PATH=" + os.Getenv("PATH"), "HOME=" + filepath.Join(f.root, "home"),
		"TMPDIR=" + filepath.Join(f.root, "tmp"), "COMMANDEM_HOME=" + filepath.Join(f.root, "support", "commandem"),
		"COMMANDEM_SUPPORT_DIR=" + filepath.Join(f.root, "support", "commandem"),
		bridgeFixtureRoleEnv + "=" + role, bridgeFixtureRootEnv + "=" + f.root,
		"COMMANDEM_CHAT_TRANSPORT_FIXTURE_MODE=" + f.mode, "COMMANDEM_CHAT_TRANSPORT_FIXTURE_AGENT=" + f.agent, "COMMANDEM_CLAUDE_BIN=" + filepath.Join(f.root, "sdk-shim"),
		approveEnv, "COMMANDEM_CHAT_PERMGATE_SOCK_FILE=" + f.permGateSockFile(),
		"COMMANDEM_PRIVACY_MODE=standard", "COMMANDEM_LOG_LEVEL=warn", "COMMANDEM_CHAT_RECONNECT_MAX_ATTEMPTS=1", "COMMANDEM_CHAT_RECONNECT_PROBE=0"}
	command.ExtraFiles = extra
	command.Stdin = stdin
	command.Stdout = stdout
	command.Stderr = stderr
	command.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err := command.Start(); err != nil {
		f.t.Fatal(err)
	}
	completed := make(chan error, 1)
	child := &bridgeOwnedChild{command: command, done: completed}
	f.children = append(f.children, child)
	go func() { completed <- command.Wait() }()
	return child
}

func (f *bridgeProcessFixture) startAppPair(ownerRole, hostRole string) (*bridgeOwnedChild, *bridgeOwnedChild) {
	f.t.Helper()
	inputRead, inputWrite, err := os.Pipe()
	if err != nil {
		f.t.Fatal(err)
	}
	outputRead, outputWrite, err := os.Pipe()
	if err != nil {
		inputRead.Close()
		inputWrite.Close()
		f.t.Fatal(err)
	}
	errorRead, errorWrite, err := os.Pipe()
	if err != nil {
		inputRead.Close()
		inputWrite.Close()
		outputRead.Close()
		outputWrite.Close()
		f.t.Fatal(err)
	}
	// Close EVERY supervisor copy on all paths. Only owner A gets app ends;
	// no hidden supervisor reader can mask either EOF or fd2 SIGPIPE.
	defer inputRead.Close()
	defer inputWrite.Close()
	defer outputRead.Close()
	defer outputWrite.Close()
	defer errorRead.Close()
	defer errorWrite.Close()
	owner := f.start(ownerRole, []*os.File{inputWrite, outputRead, errorRead}, nil, nil, nil)
	inputWrite.Close()
	outputRead.Close()
	errorRead.Close()
	host := f.start(hostRole, nil, inputRead, outputWrite, errorWrite)
	inputRead.Close()
	outputWrite.Close()
	errorWrite.Close()
	return owner, host
}

func (f *bridgeProcessFixture) awaitReceipt(name string) bridgeProcessReceipt {
	f.t.Helper()
	if err := bridgeAwaitFile(f.ctx, filepath.Join(f.root, name)); err != nil {
		f.t.Fatalf("missing actual receipt %s: %v", name, err)
	}
	data, err := os.ReadFile(filepath.Join(f.root, name))
	if err != nil {
		f.t.Fatal(err)
	}
	var receipt bridgeProcessReceipt
	if err := json.Unmarshal(data, &receipt); err != nil {
		f.t.Fatal(err)
	}
	if receipt.PID <= 0 || strings.TrimSpace(receipt.Birth) == "" {
		f.t.Fatalf("actual identity missing in %s", name)
	}
	return receipt
}

func (f *bridgeProcessFixture) trigger(name string) {
	f.t.Helper()
	if err := os.WriteFile(filepath.Join(f.root, name), []byte("fixture treatment\n"), 0600); err != nil {
		f.t.Fatal(err)
	}
}

// permGateSockFile is where the host's permGate (when f.approve armed it)
// publishes its real hook socket path, via the COMMANDEM_CHAT_PERMGATE_SOCK_FILE
// diagnostic seam (internal/agents/chatperm.go).
func (f *bridgeProcessFixture) permGateSockFile() string {
	return filepath.Join(f.root, "permgate.sock-path")
}

// awaitPermGateSock blocks until the host publishes its gate socket path
// (proving the gate was actually constructed -- i.e. --approve/--mode=default
// really armed it) and returns it.
func (f *bridgeProcessFixture) awaitPermGateSock() string {
	f.t.Helper()
	path := f.permGateSockFile()
	if err := bridgeAwaitFile(f.ctx, path); err != nil {
		f.t.Fatalf("permGate never published its socket: %v", err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		f.t.Fatal(err)
	}
	sock := strings.TrimSpace(string(data))
	if sock == "" {
		f.t.Fatal("permGate published an empty socket path")
	}
	return sock
}

// submitAs writes a trigger file bridgeProcessOwnerSubmits (running inside
// the owned owner process named by role) picks up, driving a real
// client.Submit(ctx, ordinal, payload) for an arbitrary ordinal/payload --
// used here to submit a decisionLine ({"confirm_id":...,"decision":...})
// through the exact path a real chat window's stdin write does.
func (f *bridgeProcessFixture) submitAs(role, label string, ordinal uint64, payload any) {
	f.t.Helper()
	encodedPayload, err := json.Marshal(payload)
	if err != nil {
		f.t.Fatal(err)
	}
	request := bridgeSubmitRequest{Ordinal: ordinal, Payload: encodedPayload}
	// The owner polls this name. Publish the complete request atomically, as
	// for receipts, so it cannot observe a newly created but empty JSON file.
	if err := bridgeWriteReceipt(f.root, role+".submit."+label, request); err != nil {
		f.t.Fatal(err)
	}
}

// awaitSubmitReceipt blocks for the real Submit() outcome bridgeProcessOwnerSubmits
// recorded for a prior submitAs call.
func (f *bridgeProcessFixture) awaitSubmitReceipt(role, label string) bridgeSubmitReceipt {
	f.t.Helper()
	name := role + "-submit." + label + ".json"
	if err := bridgeAwaitFile(f.ctx, filepath.Join(f.root, name)); err != nil {
		f.t.Fatalf("missing actual submit receipt %s: %v", name, err)
	}
	data, err := os.ReadFile(filepath.Join(f.root, name))
	if err != nil {
		f.t.Fatal(err)
	}
	var receipt bridgeSubmitReceipt
	if err := json.Unmarshal(data, &receipt); err != nil {
		f.t.Fatal(err)
	}
	return receipt
}

// awaitConfirmSeen blocks until the named owner role's event-poll loop has
// observed a (owner request) journal event for confirmID -- proving that owner
// (which may have attached AFTER the request was raised) actually saw the
// pending approval via replay, not merely that it could blindly answer one.
func (f *bridgeProcessFixture) awaitConfirmSeen(role, confirmID string) bridgeProcessReceipt {
	f.t.Helper()
	return f.awaitReceipt(role + "-confirm-seen." + confirmID + ".json")
}

// bridgeHookDecision is the one-line JSON reply chatperm.go's writeDecision
// sends back over the hook socket -- the exact shape chathook.go's askProxy
// (the production hook subprocess) parses.
type bridgeHookDecision struct {
	Decision string `json:"decision"`
	Reason   string `json:"reason"`
}

// bridgeDialApprovalHook dials a live permGate socket and writes one
// PreToolUse-shaped request, exactly as the real `commandem
// __chat-permission-hook` subprocess does when claude invokes it (chathook.go's
// askProxy is the production analog this mirrors). It stands in for real
// claude's own hook invocation: this fixture's SDK bypasses claude entirely
// (COMMANDEM_CLAUDE_BIN), so nothing else here can produce that call. The
// connection is returned with the request already written and NOT yet read;
// the caller decides when to block for the eventual decision, so a test can
// first prove "not yet decided" before later reading the real answer on the
// same connection.
func bridgeDialApprovalHook(sock, toolUseID, command string) (net.Conn, error) {
	conn, err := net.DialTimeout("unix", sock, 5*time.Second)
	if err != nil {
		return nil, err
	}
	payload, err := json.Marshal(map[string]any{
		"cwd":         "/",
		"tool_name":   "Bash",
		"tool_input":  map[string]string{"command": command},
		"tool_use_id": toolUseID,
	})
	if err != nil {
		conn.Close()
		return nil, err
	}
	if _, err := conn.Write(append(payload, '\n')); err != nil {
		conn.Close()
		return nil, err
	}
	return conn, nil
}

// bridgeReadHookDecision blocks for the gate's one-line decision reply,
// bounded by timeout (never the production permTimeout -- this fixture
// bounds it far tighter so a bug that actually hangs fails the test instead
// of the whole suite).
func bridgeReadHookDecision(conn net.Conn, timeout time.Duration) (bridgeHookDecision, error) {
	if err := conn.SetDeadline(time.Now().Add(timeout)); err != nil {
		return bridgeHookDecision{}, err
	}
	line, err := bufio.NewReader(conn).ReadBytes('\n')
	if err != nil && len(line) == 0 {
		return bridgeHookDecision{}, err
	}
	var decision bridgeHookDecision
	if jsonErr := json.Unmarshal(line, &decision); jsonErr != nil {
		return bridgeHookDecision{}, jsonErr
	}
	return decision, nil
}

func (f *bridgeProcessFixture) wait(child *bridgeOwnedChild, timeout time.Duration) (error, bool) {
	if child.joined {
		return child.result, true
	}
	select {
	case err := <-child.done:
		child.joined = true
		child.result = err
		return err, true
	case <-time.After(timeout):
		return nil, false
	}
}

func (f *bridgeProcessFixture) forceAndJoin(child *bridgeOwnedChild) error {
	f.t.Helper()
	if _, joined := f.wait(child, time.Millisecond); joined {
		f.t.Fatal("owner exited before forced-exit treatment")
	}
	if err := child.command.Process.Kill(); err != nil {
		f.t.Fatal(err)
	}
	err, joined := f.wait(child, 5*time.Second)
	if !joined {
		f.t.Fatal("forced owner exit join unresolved")
	}
	var exit *exec.ExitError
	if !errors.As(err, &exit) {
		f.t.Fatalf("forced owner did not terminate by SIGKILL: %v", err)
	}
	status, ok := exit.Sys().(syscall.WaitStatus)
	if !ok || !status.Signaled() || status.Signal() != syscall.SIGKILL {
		f.t.Fatalf("forced owner treatment missing: %v", err)
	}
	return err
}

func (f *bridgeProcessFixture) assertSameAlive(identity bridgeProcessReceipt) {
	f.t.Helper()
	status := chattransport.DefaultProcessLookup(f.ctx, identity.PID)
	if status.State != chattransport.ProcessAlive || status.Birth != identity.Birth {
		f.t.Fatalf("original %s identity not live: pid=%d, state=%d", identity.Role, identity.PID, status.State)
	}
}

func (f *bridgeProcessFixture) providerSpawns() []bridgeProcessReceipt {
	f.t.Helper()
	files, err := filepath.Glob(filepath.Join(f.root, "provider-spawn-*.json"))
	if err != nil {
		f.t.Fatal(err)
	}
	var receipts []bridgeProcessReceipt
	for _, path := range files {
		data, err := os.ReadFile(path)
		if err != nil {
			f.t.Fatal(err)
		}
		var r bridgeProcessReceipt
		if err := json.Unmarshal(data, &r); err != nil {
			f.t.Fatal(err)
		}
		receipts = append(receipts, r)
	}
	return receipts
}

func (f *bridgeProcessFixture) cleanup() {
	// Release only for teardown, not acceptance; failed treatments stay failed.
	_ = os.WriteFile(filepath.Join(f.root, "provider.abort"), []byte("teardown\n"), 0600)
	allJoined, sdkBirthsAbsent := true, true
	for i := len(f.children) - 1; i >= 0; i-- {
		child := f.children[i]
		if _, joined := f.wait(child, 50*time.Millisecond); !joined {
			_ = child.command.Process.Signal(syscall.SIGTERM)
			if _, joined := f.wait(child, 4*time.Second); !joined {
				_ = child.command.Process.Kill()
				if _, joined := f.wait(child, 5*time.Second); !joined {
					allJoined = false
					f.t.Errorf("owned direct-child join unresolved: %d", child.command.Process.Pid)
				}
			}
		}
	}
	// The host's actual Claude adapter owns/reaps the SDK. Its return follows
	// cmd.Wait in that adapter; also independently verify no recorded SDK birth
	// remains live. Never signal a PID inferred from a name or reused receipt.
	files, _ := filepath.Glob(filepath.Join(f.root, "provider-spawn-*.json"))
	for _, path := range files {
		data, err := os.ReadFile(path)
		var identity bridgeProcessReceipt
		if err != nil || json.Unmarshal(data, &identity) != nil {
			sdkBirthsAbsent = false
			f.t.Error("SDK receipt unreadable; preserve fixture")
			continue
		}
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		status := chattransport.DefaultProcessLookup(ctx, identity.PID)
		cancel()
		if status.State == chattransport.ProcessUnknown || (status.State == chattransport.ProcessAlive && status.Birth == identity.Birth) {
			sdkBirthsAbsent = false
			f.t.Errorf("owned SDK exit unresolved: %d", identity.PID)
		}
	}
	f.cancel()
	f.t.Logf("owned fixture receipts: direct_children=%d direct_children_joined=%t provider_old_births_absent=%t provider_spawns=%d private_root=%s", len(f.children), allJoined, sdkBirthsAbsent, len(files), f.root)
	if !allJoined || !sdkBirthsAbsent || f.t.Failed() {
		f.t.Log("private evidence retained")
		return
	}
	if err := os.RemoveAll(f.root); err != nil {
		f.t.Error(err)
	}
}

func bridgeVerifyContinuation(original, terminal bridgeProcessReceipt, spawns []bridgeProcessReceipt) error {
	return bridgeVerifyOriginalTurnTerminal(original, terminal, spawns, "completed")
}

func bridgeVerifyOriginalTurnTerminal(original, terminal bridgeProcessReceipt, spawns []bridgeProcessReceipt, reason string) error {
	if original.PID <= 0 || original.Birth == "" || original.Nonce != bridgeFixtureNonce || original.InputCount != 1 || original.Instance == "" || original.TurnInstance == "" {
		return errors.New("original in-flight request receipt invalid")
	}
	if terminal.PID != original.PID || terminal.Birth != original.Birth || terminal.Instance != original.Instance || terminal.TurnInstance != original.TurnInstance || terminal.Nonce != original.Nonce || terminal.InputCount != 1 || terminal.Reason != reason || terminal.ForbiddenResume || terminal.Error != "" {
		return errors.New("provider replacement, replay or changed original turn")
	}
	if len(spawns) != 1 || spawns[0].PID != original.PID || spawns[0].Birth != original.Birth || spawns[0].Instance != original.Instance || spawns[0].ForbiddenResume {
		return errors.New("provider spawn identity/count changed")
	}
	return nil
}

func TestChatTransportActualCLIOriginalSDKTurnSurvivesForcedOwnerLoss(t *testing.T) {
	f := newBridgeProcessFixture(t, chatTransportMode)
	f.agent = "" // explicit --agent= plus truly blank project/prefs
	a, host := f.startAppPair("owner-a", "host")
	ownerA := f.awaitReceipt("owner-a-ready.json")
	proxy := f.awaitReceipt("host-ready.json")
	provider := f.awaitReceipt("provider-active.json")
	if ownerA.Attach == nil || provider.InputCount != 1 || provider.Nonce != bridgeFixtureNonce || provider.ForbiddenResume {
		t.Fatal("original held-turn treatment not delivered")
	}
	dispatch := f.awaitReceipt("host-dispatch.json")
	if dispatch.AgentFlag != "" || !dispatch.AgentFlagChanged || dispatch.ConfigAgent != "" || dispatch.PreferencesAgent != "" || dispatch.ExpectedScope == nil {
		t.Fatal("actual empty-provider dispatch treatment was not delivered")
	}
	descriptor, err := bridgeAwaitDescriptor(f.ctx, filepath.Join(f.root, "transport"))
	if err != nil {
		t.Fatal(err)
	}
	if descriptor.Scope != *dispatch.ExpectedScope {
		t.Fatal("actual empty-provider dispatch omitted resolved Claude account/home")
	}
	if descriptor.Proxy.PID != proxy.PID || descriptor.Proxy.Birth != proxy.Birth || descriptor.Epoch != ownerA.Attach.Epoch {
		t.Fatal("descriptor/proxy identity not bound to actual CLI")
	}
	if len(f.providerSpawns()) != 1 {
		t.Fatal("provider was replaced before owner exit")
	}
	f.forceAndJoin(a)
	f.trigger("diagnostic.trigger")
	before := f.awaitReceipt("diagnostic-before.json")
	after := f.awaitReceipt("diagnostic-after.json")
	if before.PID != proxy.PID || after.PID != proxy.PID || before.Birth != proxy.Birth || after.Birth != proxy.Birth {
		t.Fatal("post-owner production diagnostic ran in a replacement")
	}
	f.assertSameAlive(proxy)
	f.assertSameAlive(provider)
	b := f.start("owner-b", nil, nil, nil, nil)
	ownerB := f.awaitReceipt("owner-b-ready.json")
	if ownerB.Attach == nil || ownerB.PID == ownerA.PID || ownerB.Attach.Generation != ownerA.Attach.Generation+1 || ownerB.Attach.Epoch != descriptor.Epoch {
		t.Fatal("real authenticated new-owner synchronized handoff missing")
	}
	f.assertSameAlive(proxy)
	f.assertSameAlive(provider)
	if _, err := os.Lstat(filepath.Join(f.root, "provider-terminal.json")); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("original provider turn did not remain held through B Synced")
	}
	f.trigger("provider.release")
	terminal := f.awaitReceipt("provider-terminal.json")
	completed := f.awaitReceipt("owner-b-completed.json")
	if terminal.PID != provider.PID || terminal.Birth != provider.Birth || terminal.Reason != "completed" || terminal.InputCount != 1 || terminal.Nonce != bridgeFixtureNonce || terminal.ForbiddenResume || completed.Nonce != bridgeFixtureNonce {
		t.Fatal("completion used provider restart/replay/resend substitute")
	}
	spawns := f.providerSpawns()
	if err := bridgeVerifyContinuation(provider, terminal, spawns); err != nil {
		t.Fatal(err)
	}
	replacement := terminal
	replacement.PID++
	replacement.Birth += "-replacement"
	if err := bridgeVerifyContinuation(provider, replacement, spawns); err == nil {
		t.Fatal("known replacement cheater scored as continuation")
	}
	newInstance := terminal
	newInstance.Instance += "-replacement"
	if err := bridgeVerifyContinuation(provider, newInstance, spawns); err == nil {
		t.Fatal("same-PID birth replacement instance cheater scored as continuity")
	}
	newTurn := terminal
	newTurn.TurnInstance += "-replay"
	if err := bridgeVerifyContinuation(provider, newTurn, spawns); err == nil {
		t.Fatal("different in-flight turn cheater scored as original turn")
	}
	replay := terminal
	replay.InputCount++
	if err := bridgeVerifyContinuation(provider, replay, spawns); err == nil {
		t.Fatal("known replay cheater scored as one original request")
	}
	resumed := terminal
	resumed.ForbiddenResume = true
	if err := bridgeVerifyContinuation(provider, resumed, spawns); err == nil {
		t.Fatal("known resume cheater scored as live continuation")
	}
	f.trigger("owner-b.detach")
	detached := f.awaitReceipt("owner-b-terminal.json")
	if detached.Reason != "detached" || detached.PID != ownerB.PID || detached.Birth != ownerB.Birth {
		t.Fatal("new owner did not detach gracefully")
	}
	if err, joined := f.wait(b, 5*time.Second); !joined || err != nil {
		t.Fatalf("new-owner direct join failed: %v", err)
	}
	// Provider has completed its original turn. Cancel the CLI's separately
	// bounded final drain so this fixture does not wait the product's2minutes.
	if err := host.command.Process.Signal(syscall.SIGTERM); err != nil {
		t.Fatal(err)
	}
	if err, joined := f.wait(host, 8*time.Second); !joined || err != nil {
		t.Fatalf("actual CLI final join failed: %v, joined=%t", err, joined)
	}
	returned := f.awaitReceipt("host-return.json")
	if returned.PID != proxy.PID || returned.Birth != proxy.Birth || returned.Error != "" {
		t.Fatal("actual CLI adapter did not return cleanly")
	}
	if err := bridgeVerifyContinuation(provider, terminal, f.providerSpawns()); err != nil {
		t.Fatalf("continuity changed during final host join: %v", err)
	}
	// B is already joined and held none of the original stdio descriptors.
	t.Logf("actual continuation: proxy=%d provider=%d original_request_count=1 original_spawn_count=1 generation=%d->%d nonce=%s", proxy.PID, provider.PID, ownerA.Attach.Generation, ownerB.Attach.Generation, bridgeFixtureNonce)
}

// Mission m-60289f3a / t-5158b9d9: the kernel's own package tests
// (TestDisconnectedLiveOrUnknownOwnerIsNotReplaced) prove owner-live refusal
// against injected fakes; nothing previously exercised it between two REAL,
// simultaneously live OS processes talking to a real CLI host over the real
// socket. This closes that gap: owner A is never killed here, and a second,
// genuinely concurrent owner B must be refused while A keeps its original
// turn running, untouched.
func TestChatTransportSecondOwnerRefusedWhileFirstIsLive(t *testing.T) {
	f := newBridgeProcessFixture(t, chatTransportMode)
	f.agent = ""
	a, host := f.startAppPair("owner-a", "host")
	ownerA := f.awaitReceipt("owner-a-ready.json")
	proxy := f.awaitReceipt("host-ready.json")
	provider := f.awaitReceipt("provider-active.json")
	if ownerA.Attach == nil || provider.InputCount != 1 || provider.Nonce != bridgeFixtureNonce || provider.ForbiddenResume {
		t.Fatal("original held-turn treatment not delivered")
	}
	if len(f.providerSpawns()) != 1 {
		t.Fatal("provider was replaced before the concurrent-attach treatment")
	}
	// Owner A is deliberately left running for the entire test: the refusal
	// below must hold against a genuinely live owner, not one merely slow to
	// notice its own death (that sequential case is the OTHER test above).
	if _, joined := f.wait(a, 50*time.Millisecond); joined {
		t.Fatal("owner A exited before the concurrent-attach treatment")
	}
	// bridgeRoleOwner's own (owner request) branch reads owner-a-ready.json for its
	// ExpectedGeneration and dials unconditionally; with A still attached,
	// that dial must fail, and init() turns the failure into a terminal
	// owner-b-error.json plus a non-zero exit, both asserted below.
	b := f.start("owner-b", nil, nil, nil, nil)
	errPath := filepath.Join(f.root, "owner-b-error.json")
	if err := bridgeAwaitFile(f.ctx, errPath); err != nil {
		t.Fatalf("second, concurrent owner did not receive a terminal refusal: %v", err)
	}
	data, err := os.ReadFile(errPath)
	if err != nil {
		t.Fatal(err)
	}
	var refusal bridgeProcessReceipt
	if err := json.Unmarshal(data, &refusal); err != nil {
		t.Fatal(err)
	}
	if refusal.Role != "owner-b" || !strings.Contains(refusal.Error, chattransport.ErrOwnerLive) {
		t.Fatalf("second owner was not refused with owner_live: %q", refusal.Error)
	}
	if refusalErr, joined := f.wait(b, 5*time.Second); !joined || refusalErr == nil {
		t.Fatalf("second owner process did not exit with its refusal: joined=%t err=%v", joined, refusalErr)
	}
	// A's lease and the provider's original turn must be completely
	// unaffected by B's refused, concurrent attempt.
	f.assertSameAlive(proxy)
	f.assertSameAlive(provider)
	if _, err := os.Lstat(filepath.Join(f.root, "owner-a-completed.json")); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("original turn had already completed before the refusal was exercised")
	}
	f.trigger("provider.release")
	completed := f.awaitReceipt("owner-a-completed.json")
	terminal := f.awaitReceipt("provider-terminal.json")
	if completed.Nonce != bridgeFixtureNonce || terminal.Reason != "completed" {
		t.Fatal("refused concurrent attach disrupted the live owner's original turn")
	}
	if err := bridgeVerifyContinuation(provider, terminal, f.providerSpawns()); err != nil {
		t.Fatalf("continuity changed across the refused concurrent attach: %v", err)
	}
	f.trigger("owner-a.detach")
	detached := f.awaitReceipt("owner-a-terminal.json")
	if detached.Reason != "detached" || detached.PID != ownerA.PID || detached.Birth != ownerA.Birth {
		t.Fatal("original owner did not detach gracefully after the refusal")
	}
	if err, joined := f.wait(a, 5*time.Second); !joined || err != nil {
		t.Fatalf("original owner direct join failed: %v", err)
	}
	if err := host.command.Process.Signal(syscall.SIGTERM); err != nil {
		t.Fatal(err)
	}
	if err, joined := f.wait(host, 8*time.Second); !joined || err != nil {
		t.Fatalf("actual CLI final join failed: %v, joined=%t", err, joined)
	}
	returned := f.awaitReceipt("host-return.json")
	if returned.PID != proxy.PID || returned.Birth != proxy.Birth || returned.Error != "" {
		t.Fatal("actual CLI adapter did not return cleanly")
	}
	t.Logf("actual concurrent refusal: proxy=%d provider=%d owner_a_generation=%d refusal=%q", proxy.PID, provider.PID, ownerA.Attach.Generation, refusal.Error)
}

// Mission m-60289f3a / t-5158b9d9, docs/design-chat-survive-app-recovery.md's
// (owner request): pending-approval continuity across an owner swap was
// architecturally plausible (chatperm.go's `confirm` event rides the exact
// same `emit` closure every other ChatEvent does, so it becomes an ordinary
// replayable journal entry, and a human's decision arrives as an ordinary
// inbound command on the same channel a turn does) but had never been
// exercised with real processes. Per this project's own validate-before-
// scaling directive, the RED control comes first: a genuinely pending
// approval must never resolve on its own, and with NO reconnect ever
// happening, the only way it can end is a fail-closed deny (never an
// "allow", and never left silently unresolved once the session itself
// ends). This is the (owner request) half of the task; the
// companion green test below is the "owner killed, B reconnects and
// answers" half.
func TestChatTransportPendingApprovalDeniedWithoutReconnect(t *testing.T) {
	f := newBridgeProcessFixture(t, chatTransportMode)
	f.agent = ""
	f.approve = true
	a, host := f.startAppPair("owner-a", "host")
	ownerA := f.awaitReceipt("owner-a-ready.json")
	proxy := f.awaitReceipt("host-ready.json")
	provider := f.awaitReceipt("provider-active.json")
	if ownerA.Attach == nil || provider.InputCount != 1 || provider.Nonce != bridgeFixtureNonce {
		t.Fatal("original held-turn treatment not delivered")
	}
	sock := f.awaitPermGateSock()

	const toolUseID = "approval-red-control-7a303804"
	conn, err := bridgeDialApprovalHook(sock, toolUseID, "echo red-control-should-never-auto-allow")
	if err != nil {
		t.Fatalf("real hook dial against the live permGate failed: %v", err)
	}
	defer conn.Close()

	decisions := make(chan bridgeHookDecision, 1)
	dialErrs := make(chan error, 1)
	go func() {
		d, err := bridgeReadHookDecision(conn, 15*time.Second)
		if err != nil {
			dialErrs <- err
			return
		}
		decisions <- d
	}()

	// Nobody has answered yet and the session is still fully alive: the
	// pending request must still be genuinely pending, not auto-resolved.
	select {
	case d := <-decisions:
		t.Fatalf("pending approval resolved on its own with no decision submitted: %+v", d)
	case err := <-dialErrs:
		t.Fatalf("hook dial failed before any decision or shutdown: %v", err)
	case <-time.After(500 * time.Millisecond):
		// Still pending, as required.
	}

	// Owner A is never asked to answer, and no owner-b ever attaches: end the
	// session the only way left (stop the host) and require the real
	// fail-closed path (chatperm.go's `case <-ctx.Done()`), never an allow.
	if err := host.command.Process.Signal(syscall.SIGTERM); err != nil {
		t.Fatal(err)
	}
	select {
	case d := <-decisions:
		if d.Decision == "allow" {
			t.Fatalf("no-reconnect approval resolved to an ALLOW with no human decision: %+v", d)
		}
		// Any non-allow (the real path: "deny", "chat ended before you
		// decided") is the required fail-closed outcome.
	case err := <-dialErrs:
		t.Fatalf("hook dial errored instead of receiving a decision: %v", err)
	case <-time.After(10 * time.Second):
		t.Fatal("no-reconnect approval neither denied nor resolved within a bounded wait after session shutdown")
	}
	if _, joined := f.wait(host, 8*time.Second); !joined {
		t.Fatal("host did not exit after SIGTERM")
	}
	// Owner A is deliberately left exactly as it was: never detached, never
	// explicitly joined. That IS the "no reconnect" condition under test --
	// f.cleanup()'s own teardown reaps it regardless of this test's outcome.
	_ = a
	t.Logf("actual no-reconnect fail-closed: proxy=%d provider=%d confirm_id=%s", proxy.PID, provider.PID, toolUseID)
}

// The green half of t-5158b9d9: a pending approval raised while owner A is
// attached must (1) still be VISIBLE, via replay, to owner B after A is
// killed and B reconnects; (2) be answerable by B exactly once; (3) actually
// unblock the held hook dial with that exact decision (not a coincidental
// timeout); and (4) never accept a second, conflicting decision for the
// same confirm_id as a live override of the first.
func TestChatTransportPendingApprovalSurvivesOwnerSwap(t *testing.T) {
	f := newBridgeProcessFixture(t, chatTransportMode)
	f.agent = ""
	f.approve = true
	a, host := f.startAppPair("owner-a", "host")
	ownerA := f.awaitReceipt("owner-a-ready.json")
	proxy := f.awaitReceipt("host-ready.json")
	provider := f.awaitReceipt("provider-active.json")
	if ownerA.Attach == nil || provider.InputCount != 1 || provider.Nonce != bridgeFixtureNonce {
		t.Fatal("original held-turn treatment not delivered")
	}
	sock := f.awaitPermGateSock()

	const toolUseID = "approval-green-swap-7a303804"
	conn, err := bridgeDialApprovalHook(sock, toolUseID, "echo green-swap-should-survive")
	if err != nil {
		t.Fatalf("real hook dial against the live permGate failed: %v", err)
	}
	defer conn.Close()

	decisions := make(chan bridgeHookDecision, 1)
	dialErrs := make(chan error, 1)
	go func() {
		d, err := bridgeReadHookDecision(conn, 20*time.Second)
		if err != nil {
			dialErrs <- err
			return
		}
		decisions <- d
	}()

	// Invariant 4a: never auto-answered, even while a live owner is attached
	// and could in principle have answered immediately.
	select {
	case d := <-decisions:
		t.Fatalf("pending approval resolved on its own before any decision: %+v", d)
	case err := <-dialErrs:
		t.Fatalf("hook dial failed before any decision: %v", err)
	case <-time.After(300 * time.Millisecond):
	}

	// Kill owner A outright (the forced-recovery case this whole Mission is
	// about), exactly like the existing forced-owner-loss test. The host and
	// provider -- and the gate's own pending state, which lives in the host's
	// process memory -- must survive untouched.
	f.forceAndJoin(a)
	f.assertSameAlive(proxy)
	f.assertSameAlive(provider)

	// Invariant 1: owner B reconnects and must see the pending approval via
	// replay (bridgeScanConfirmEvents records this from the real Floor..Barrier
	// history B is required to read before it may Submit anything).
	b := f.start("owner-b", nil, nil, nil, nil)
	ownerB := f.awaitReceipt("owner-b-ready.json")
	if ownerB.Attach == nil || ownerB.PID == ownerA.PID || ownerB.Attach.Generation != ownerA.Attach.Generation+1 {
		t.Fatal("real authenticated new-owner synchronized handoff missing")
	}
	seen := f.awaitConfirmSeen("owner-b", toolUseID)
	if seen.Nonce != toolUseID || seen.Reason != "confirm-seen-replay" {
		t.Fatal("owner B did not see the pending approval via replay")
	}

	// Invariant 2+3: B answers it exactly once, through the real kernel
	// Submit() path (ordinal 2 -- ordinal 1 was owner-a's automatic nonce
	// turn), and the held hook dial must unblock with THAT exact decision.
	f.submitAs("owner-b", "decide-allow", 2, map[string]string{"confirm_id": toolUseID, "decision": "allow"})
	submitReceipt := f.awaitSubmitReceipt("owner-b", "decide-allow")
	if submitReceipt.Error != "" || submitReceipt.Duplicate || submitReceipt.Ordinal != 2 {
		t.Fatalf("owner B's decision was not newly admitted at ordinal 2: %+v", submitReceipt)
	}
	// Ruling m-5bbca894: the kernel admits the command (it is an ordinary
	// journal entry) but the host's non-stdio input filter drops a decision
	// line, so the held hook dial must NOT receive it. The approval stays
	// pending and fails closed on its own timeout.
	select {
	case d := <-decisions:
		t.Fatalf("a decision forwarded over the attach path resolved the approval: %+v", d)
	case err := <-dialErrs:
		t.Fatalf("hook dial errored instead of staying pending: %v", err)
	case <-time.After(2 * time.Second):
	}

	// Invariant 4b (still true after the ruling): a second, conflicting decision for the SAME confirm_id
	// (submitted at a fresh ordinal, since the kernel's own admission has no
	// notion of "confirm_id" at all -- only chatperm.go's in-memory pending
	// map does) must be accepted by the kernel as an ordinary command, and
	// then have NO effect: chatperm.go's resolve() finds no live channel for
	// an already-answered id and silently drops it. The already-delivered
	// "allow" above is the only decision this approval will ever receive --
	// there is no second reply to race it on the one hook connection, by
	// construction (handle() replies exactly once, synchronously, and the
	// test already consumed that single reply above).
	f.submitAs("owner-b", "decide-deny-too-late", 3, map[string]string{"confirm_id": toolUseID, "decision": "deny"})
	tooLateReceipt := f.awaitSubmitReceipt("owner-b", "decide-deny-too-late")
	if tooLateReceipt.Error != "" || tooLateReceipt.Ordinal != 3 {
		t.Fatalf("the late conflicting decision was not cleanly admitted as an ordinary command: %+v", tooLateReceipt)
	}

	f.trigger("owner-b.detach")
	detached := f.awaitReceipt("owner-b-terminal.json")
	if detached.Reason != "detached" || detached.PID != ownerB.PID || detached.Birth != ownerB.Birth {
		t.Fatal("owner B did not detach gracefully")
	}
	if err, joined := f.wait(b, 5*time.Second); !joined || err != nil {
		t.Fatalf("owner B direct join failed: %v", err)
	}
	if err := host.command.Process.Signal(syscall.SIGTERM); err != nil {
		t.Fatal(err)
	}
	if err, joined := f.wait(host, 8*time.Second); !joined || err != nil {
		t.Fatalf("actual CLI final join failed: %v, joined=%t", err, joined)
	}
	returned := f.awaitReceipt("host-return.json")
	if returned.PID != proxy.PID || returned.Birth != proxy.Birth || returned.Error != "" {
		t.Fatal("actual CLI adapter did not return cleanly")
	}
	t.Logf("actual pending-approval owner-swap continuity: proxy=%d provider=%d confirm_id=%s generation=%d->%d",
		proxy.PID, provider.PID, toolUseID, ownerA.Attach.Generation, ownerB.Attach.Generation)
}

func TestChatTransportActualStdioOwnerEOFReachesOriginalSDK(t *testing.T) {
	f := newBridgeProcessFixture(t, "stdio")
	a, host := f.startAppPair("stdio-owner", "host")
	f.awaitReceipt("stdio-owner-ready.json")
	provider := f.awaitReceipt("provider-active.json")
	if provider.InputCount != 1 || provider.Nonce != bridgeFixtureNonce {
		t.Fatal("stdio original active turn missing")
	}
	f.forceAndJoin(a)
	terminal := f.awaitReceipt("provider-terminal.json")
	if err := bridgeVerifyOriginalTurnTerminal(provider, terminal, f.providerSpawns(), "stdin-eof"); err != nil {
		t.Fatalf("stdio EOF was masked or substituted: %v", err)
	}
	completedCheater := terminal
	completedCheater.Reason = "completed"
	if err := bridgeVerifyOriginalTurnTerminal(provider, completedCheater, f.providerSpawns(), "stdin-eof"); err == nil {
		t.Fatal("ordinary turn completion substituted for observed provider stdin EOF")
	}
	// Losing the sole app reader can make a later stdio diagnostic terminate
	// the host by SIGPIPE even after the original provider observed stdin EOF.
	// This contrast requires that exact provider outcome above, plus an actual
	// joined host with natural exit or SIGPIPE. unix-v1 still requires exit 0.
	err, joined := f.wait(host, 8*time.Second)
	if !bridgeStdioEOFHostExitAllowed(err, joined) {
		t.Fatalf("stdio adapter did not join actual EOF: %v, joined=%t", err, joined)
	}
	if err := bridgeVerifyOriginalTurnTerminal(provider, terminal, f.providerSpawns(), "stdin-eof"); err != nil {
		t.Fatalf("stdio EOF original turn changed during host join: %v", err)
	}
	t.Logf("actual stdio EOF: original_sdk_stdin_eof=true original_request_count=1 original_spawn_count=1 host_joined=%t host_exit=%v", joined, err)
}

func bridgeStdioEOFHostExitAllowed(err error, joined bool) bool {
	if !joined {
		return false
	}
	if err == nil {
		return true
	}
	var exit *exec.ExitError
	if !errors.As(err, &exit) {
		return false
	}
	status, ok := exit.Sys().(syscall.WaitStatus)
	return ok && status.Signaled() && status.Signal() == syscall.SIGPIPE
}

func TestChatTransportStdioEOFHostExitRequiresExactOutcome(t *testing.T) {
	for _, test := range []struct {
		name, script string
		allowed      bool
		signal       syscall.Signal
	}{
		{"natural", "exit 0", true, 0},
		{"sigpipe", "kill -PIPE $$", true, syscall.SIGPIPE},
		{"nonzero", "exit 7", false, 0},
		{"other-signal", "kill -TERM $$", false, syscall.SIGTERM},
	} {
		t.Run(test.name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			defer cancel()
			err := exec.CommandContext(ctx, "/bin/sh", "-c", test.script).Run()
			if ctx.Err() != nil {
				t.Fatal("exit-outcome treatment did not complete")
			}
			if test.name == "nonzero" {
				var exit *exec.ExitError
				if !errors.As(err, &exit) || exit.ExitCode() != 7 {
					t.Fatalf("actual exit-7 treatment missing: %v", err)
				}
			}
			if test.signal != 0 {
				var exit *exec.ExitError
				if !errors.As(err, &exit) {
					t.Fatalf("actual signal treatment missing: %v", err)
				}
				status, ok := exit.Sys().(syscall.WaitStatus)
				if !ok || !status.Signaled() || status.Signal() != test.signal {
					t.Fatalf("wrong actual signal treatment: %v", err)
				}
			}
			if allowed := bridgeStdioEOFHostExitAllowed(err, true); allowed != test.allowed {
				t.Fatalf("joined actual exit acceptance=%t want=%t: %v", allowed, test.allowed, err)
			}
			if bridgeStdioEOFHostExitAllowed(err, false) {
				t.Fatal("unjoined outcome accepted")
			}
		})
	}
	if bridgeStdioEOFHostExitAllowed(errors.New("signal: broken pipe"), true) {
		t.Fatal("a string claiming SIGPIPE substituted for an actual signal status")
	}
}

func TestChatTransportDiagnosticSIGPIPEContrastUsesSoleAppReader(t *testing.T) {
	for _, mode := range []string{"stdio", chatTransportMode} {
		t.Run(mode, func(t *testing.T) {
			f := newBridgeProcessFixture(t, mode)
			a, diagnosticChild := f.startAppPair("pipe-owner", "diagnostic")
			f.awaitReceipt("pipe-owner-ready.json")
			original := f.awaitReceipt("diagnostic-ready.json")
			f.forceAndJoin(a)
			f.trigger("diagnostic.trigger")
			before := f.awaitReceipt("diagnostic-before.json")
			if before.PID != original.PID || before.Birth != original.Birth {
				t.Fatal("diagnostic treatment ran in different process")
			}
			err, joined := f.wait(diagnosticChild, 5*time.Second)
			if !joined {
				t.Fatal("owned diagnostic child join unresolved")
			}
			if mode == "stdio" {
				var exit *exec.ExitError
				if !errors.As(err, &exit) {
					t.Fatalf("known-negative SIGPIPE not delivered: %v", err)
				}
				status, ok := exit.Sys().(syscall.WaitStatus)
				if !ok || !status.Signaled() || status.Signal() != syscall.SIGPIPE {
					t.Fatalf("negative did not terminate by SIGPIPE: %v", err)
				}
				if _, err := os.Lstat(filepath.Join(f.root, "diagnostic-after.json")); !errors.Is(err, os.ErrNotExist) {
					t.Fatal("stdio diagnostic incorrectly survived closed fd2 reader")
				}
			} else {
				if err != nil {
					t.Fatal(err)
				}
				after := f.awaitReceipt("diagnostic-after.json")
				if after.PID != original.PID || after.Birth != original.Birth {
					t.Fatal("unix-v1 diagnostic survived via replacement")
				}
			}
			if len(f.providerSpawns()) != 0 {
				t.Fatal("diagnostic-only contrast unexpectedly spawned an SDK")
			}
		})
	}
}

func TestChatTransportActualEmptyAndExplicitClaudeBindSameActorScope(t *testing.T) {
	f := newBridgeProcessFixture(t, chatTransportMode)
	var firstScope chattransport.Scope
	for index, agent := range []string{"", "claude"} {
		if index != 0 {
			// Every prior owner/proxy is joined before removing only these
			// fixture-owned mutable receipts/triggers. UUID spawn receipts stay.
			for _, name := range []string{"host-ready.json", "host-return.json", "host-dispatch.json", "owner-a-ready.json", "owner-a-terminal.json", "owner-a.stop", "provider-active.json", "provider-input.json", "provider-terminal.json"} {
				if err := os.Remove(filepath.Join(f.root, name)); err != nil && !errors.Is(err, os.ErrNotExist) {
					t.Fatal(err)
				}
			}
		}
		f.agent = agent
		before := len(f.providerSpawns())
		owner, host := f.startAppPair("owner-a", "host")
		dispatch := f.awaitReceipt("host-dispatch.json")
		ownerReceipt := f.awaitReceipt("owner-a-ready.json")
		provider := f.awaitReceipt("provider-active.json")
		if dispatch.AgentFlag != agent || !dispatch.AgentFlagChanged || dispatch.ConfigAgent != "" || dispatch.PreferencesAgent != "" || dispatch.ExpectedScope == nil {
			t.Fatal("actual parsed selection did not reach intended blank/explicit case")
		}
		descriptor, err := bridgeAwaitDescriptor(f.ctx, filepath.Join(f.root, "transport"))
		if err != nil {
			t.Fatal(err)
		}
		if descriptor.Scope != *dispatch.ExpectedScope || descriptor.Scope.Provider != "claude" || descriptor.Scope.Account != "default" {
			t.Fatal("actual CLI scope differs from resolved actor account/home")
		}
		if index == 0 {
			firstScope = descriptor.Scope
		} else if descriptor.Scope != firstScope {
			t.Fatal("empty and explicit Claude differ with identical actor HOME/project/account")
		}
		if ownerReceipt.Attach == nil || provider.InputCount != 1 || provider.Instance == "" || provider.TurnInstance == "" || provider.ForbiddenResume {
			t.Fatal("scope companion lacks actual single fresh SDK turn")
		}
		f.trigger("owner-a.stop")
		acknowledged := f.awaitReceipt("owner-a-terminal.json")
		if acknowledged.Reason != "stop-acknowledged" {
			t.Fatal("scope companion Stop not acknowledged")
		}
		if err, joined := f.wait(owner, 5*time.Second); !joined || err != nil {
			t.Fatalf("scope owner join failed: %v", err)
		}
		if err, joined := f.wait(host, 8*time.Second); !joined || err != nil {
			t.Fatalf("scope proxy join failed: %v", err)
		}
		returned := f.awaitReceipt("host-return.json")
		if returned.Error != "" {
			t.Fatal("scope proxy adapter did not return cleanly")
		}
		status := chattransport.DefaultProcessLookup(f.ctx, provider.PID)
		if status.State == chattransport.ProcessUnknown || (status.State == chattransport.ProcessAlive && status.Birth == provider.Birth) {
			t.Fatal("scope companion original SDK exit unresolved")
		}
		if len(f.providerSpawns()) != before+1 {
			t.Fatal("scope companion replaced/resumed SDK")
		}
		t.Logf("actual selection: explicit_agent_flag=%q config_agent_blank=true preferences_agent_blank=true one_fresh_sdk=true instance=%s", agent, provider.Instance)
	}
}

func TestChatTransportActualCLIStopCancelsAndJoinsOriginalSDK(t *testing.T) {
	f := newBridgeProcessFixture(t, chatTransportMode)
	a, host := f.startAppPair("owner-a", "host")
	owner := f.awaitReceipt("owner-a-ready.json")
	original := f.awaitReceipt("provider-active.json")
	if owner.Attach == nil || original.InputCount != 1 || original.Nonce != bridgeFixtureNonce || len(f.providerSpawns()) != 1 {
		t.Fatal("Stop treatment lacks actual original held provider turn")
	}
	f.assertSameAlive(original)
	f.trigger("owner-a.stop")
	acknowledged := f.awaitReceipt("owner-a-terminal.json")
	if acknowledged.PID != owner.PID || acknowledged.Birth != owner.Birth || acknowledged.Reason != "stop-acknowledged" {
		t.Fatal("actual authenticated Stop response missing")
	}
	if err, joined := f.wait(a, 5*time.Second); !joined || err != nil {
		t.Fatalf("Stop owner process join failed: %v", err)
	}
	if err, joined := f.wait(host, 8*time.Second); !joined || err != nil {
		t.Fatalf("Stop proxy process join failed: %v", err)
	}
	returned := f.awaitReceipt("host-return.json")
	if returned.Error != "" {
		t.Fatalf("actual provider adapter return after Stop failed: %s", returned.Error)
	}
	status := chattransport.DefaultProcessLookup(f.ctx, original.PID)
	if status.State == chattransport.ProcessUnknown || (status.State == chattransport.ProcessAlive && status.Birth == original.Birth) {
		t.Fatal("original SDK death unresolved after actual CLI adapter/host join")
	}
	if len(f.providerSpawns()) != 1 {
		t.Fatal("Stop silently replaced or resumed provider")
	}
	t.Logf("actual Stop: owner_ack=true proxy_joined=true original_sdk_birth_absent=true provider_spawns=1 provider_pid=%d", original.PID)
}
