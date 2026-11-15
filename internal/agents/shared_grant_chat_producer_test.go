package agents

// Real Chat producer controls. The only provider is an owned re-exec test
// binary; it calls the actual configured hook socket, never a shell operation.
import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/approvals"
	"github.com/CommandemAI/commandem/internal/interactionevents"
	"github.com/CommandemAI/commandem/internal/policy"
	"github.com/CommandemAI/commandem/internal/registry"
)

const bR4ProducerChildEnv = "COMMANDEM_B_R4_PRODUCER_CHILD"
const bR4ProducerReceiptEnv = "COMMANDEM_B_R4_PRODUCER_RECEIPT"
const bR4ProducerRootEnv = "COMMANDEM_B_R4_PRODUCER_ROOT"
const bR4ProducerCommand = "printf b-r4-producer-only"
const bR4ProducerTurn = "b-r4-producer-turn"
const bR4ProducerHookID = "b-r4-producer-hook"

type bR4ProducerReceipt struct {
	PID            int             `json:"pid"`
	WorkingDir     string          `json:"working_dir"`
	ConfigDir      string          `json:"config_dir"`
	PermissionMode string          `json:"permission_mode"`
	Matcher        string          `json:"matcher"`
	Settings       string          `json:"settings"`
	Socket         string          `json:"socket"`
	SawTurn        bool            `json:"saw_turn"`
	HookRaw        json.RawMessage `json:"hook_raw"`
	HookDecision   permDecision    `json:"hook_decision"`
	HookEOF        bool            `json:"hook_eof"`
	Error          string          `json:"error,omitempty"`
}

func bR4ProducerArgument(args []string, name string) (string, error) {
	var result string
	count := 0
	for i, arg := range args {
		if arg == name {
			if i+1 >= len(args) {
				return "", fmt.Errorf("missing %s value", name)
			}
			result = args[i+1]
			count++
		}
	}
	if count != 1 {
		return "", fmt.Errorf("expected one %s, got %d", name, count)
	}
	return result, nil
}

func bR4ProducerSocket(settings string) (sock, matcher string, err error) {
	var config struct {
		Hooks struct {
			PreToolUse []struct {
				Matcher string `json:"matcher"`
				Hooks   []struct {
					Type    string `json:"type"`
					Command string `json:"command"`
				} `json:"hooks"`
			} `json:"PreToolUse"`
		} `json:"hooks"`
	}
	if err = json.Unmarshal([]byte(settings), &config); err != nil {
		return "", "", err
	}
	count := 0
	for _, entry := range config.Hooks.PreToolUse {
		for _, hook := range entry.Hooks {
			if !strings.Contains(hook.Command, " __chat-permission-hook --sock ") {
				continue
			}
			count++
			matcher = entry.Matcher
			_, tail, found := strings.Cut(hook.Command, " __chat-permission-hook --sock ")
			if !found || len(tail) < 2 || tail[0] != '\'' || tail[len(tail)-1] != '\'' {
				return "", "", fmt.Errorf("unexpected owned hook command shape")
			}
			sock = tail[1 : len(tail)-1]
			// makePermGateDir's generated socket never contains a quote. Reject
			// anything more complex; this fixture is not a shell parser.
			if strings.ContainsAny(sock, "'\n\r") || !filepath.IsAbs(sock) {
				return "", "", fmt.Errorf("unexpected owned socket spelling")
			}
		}
	}
	if count != 1 {
		return "", "", fmt.Errorf("expected one real gate hook, got %d", count)
	}
	return sock, matcher, nil
}

// Child mode is selected only by the owned wrapper. os.Exit avoids Go's PASS
// footer contaminating the provider's JSON stdout; natural Chat return waits
// and reaps this exact process. Its watchdog can only end this child.
func TestSharedGrantChatProducerChild(t *testing.T) {
	if os.Getenv(bR4ProducerChildEnv) != "1" {
		t.Skip("owned re-exec helper only")
	}
	watchdog := time.AfterFunc(10*time.Second, func() { os.Exit(82) })
	defer watchdog.Stop()
	if err := bR4ProducerChildMain(); err != nil {
		fmt.Fprintln(os.Stderr, "owned B producer fixture:", err)
		os.Exit(81)
	}
	os.Exit(0)
}

func bR4ProducerChildMain() (retErr error) {
	receipt := bR4ProducerReceipt{PID: os.Getpid(), ConfigDir: os.Getenv("CLAUDE_CONFIG_DIR")}
	defer func() {
		if retErr != nil {
			receipt.Error = retErr.Error()
		}
		body, err := json.MarshalIndent(receipt, "", "  ")
		if err == nil {
			err = os.WriteFile(os.Getenv(bR4ProducerReceiptEnv), body, 0600)
		}
		if retErr == nil && err != nil {
			retErr = err
		}
	}()
	var err error
	receipt.WorkingDir, err = os.Getwd()
	if err != nil {
		return err
	}
	wantRoot := os.Getenv(bR4ProducerRootEnv)
	wantInfo, err := os.Stat(wantRoot)
	if err != nil {
		return err
	}
	gotInfo, err := os.Stat(receipt.WorkingDir)
	if err != nil || !os.SameFile(wantInfo, gotInfo) {
		return fmt.Errorf("provider cwd differs from owned project: %v", err)
	}
	receipt.Settings, err = bR4ProducerArgument(os.Args, "--settings")
	if err != nil {
		return err
	}
	receipt.PermissionMode, err = bR4ProducerArgument(os.Args, "--permission-mode")
	if err != nil {
		return err
	}
	receipt.Socket, receipt.Matcher, err = bR4ProducerSocket(receipt.Settings)
	if err != nil {
		return err
	}
	enc := json.NewEncoder(os.Stdout)
	if err := enc.Encode(map[string]any{"type": "system", "subtype": "init", "session_id": "00000000-0000-4000-8000-000000000001", "model": "synthetic"}); err != nil {
		return err
	}
	turn, err := bufio.NewReader(os.Stdin).ReadBytes('\n')
	if err != nil {
		return err
	}
	var envelope map[string]any
	if err := json.Unmarshal(turn, &envelope); err != nil || envelope["type"] != "user" || !bytes.Contains(turn, []byte(bR4ProducerTurn)) {
		return fmt.Errorf("actual provider turn not delivered: %v", err)
	}
	receipt.SawTurn = true
	c, err := net.DialTimeout("unix", receipt.Socket, 2*time.Second)
	if err != nil {
		return err
	}
	defer c.Close()
	if err := c.SetDeadline(time.Now().Add(6 * time.Second)); err != nil {
		return err
	}
	payload := map[string]any{"cwd": receipt.WorkingDir, "tool_name": "Bash", "tool_use_id": bR4ProducerHookID, "tool_input": map[string]string{"command": bR4ProducerCommand}}
	if err := json.NewEncoder(c).Encode(payload); err != nil {
		return err
	}
	r := bufio.NewReader(c)
	line, err := r.ReadBytes('\n')
	if err != nil {
		return err
	}
	receipt.HookRaw = append(json.RawMessage(nil), bytes.TrimSpace(line)...)
	if err := json.Unmarshal(line, &receipt.HookDecision); err != nil {
		return err
	}
	rest, err := io.ReadAll(r)
	if err != nil || len(rest) != 0 {
		return fmt.Errorf("hook terminal EOF not observed: trailing=%d err=%v", len(rest), err)
	}
	receipt.HookEOF = true
	return enc.Encode(map[string]any{"type": "result", "subtype": "success", "is_error": false, "session_id": "00000000-0000-4000-8000-000000000001", "result": "owned producer fixture complete"})
}

type bR4ProducerStream struct {
	events []ChatEvent
	err    error
}
type bR4ProducerWrites struct {
	count int
	err   error
}

func TestSharedGrantChatProducerCopiesDeclaredPosture(t *testing.T) {
	for _, path := range []string{"default_interactive", "bypass_guarded"} {
		for _, unattended := range []bool{false, true} {
			name := "watched"
			if unattended {
				name = "declared_unattended_env_clear"
			}
			t.Run(path+"/"+name, func(t *testing.T) {
				home := t.TempDir()
				root := filepath.Join(home, "project")
				profile := filepath.Join(home, "claude-config")
				state := filepath.Join(home, "support")
				for _, dir := range []string{root, profile, state} {
					if err := os.MkdirAll(dir, 0700); err != nil {
						t.Fatal(err)
					}
				}
				for key, value := range map[string]string{"HOME": home, "COMMANDEM_HOME": state, "CLAUDE_CONFIG_DIR": profile, "COMMANDEM_AGENT_RUN": "", "COMMANDEM_PLUGIN": "", "COMMANDEM_POWER_MODE": "", "COMMANDEM_CHAT_ALLOW_OVERRIDE": "", "COMMANDEM_PRIVACY_MODE": "standard", "COMMANDEM_CHAT_INCOGNITO": "", "COMMANDEM_NO_WEEK_BG": "1", "ANTHROPIC_BASE_URL": "", "ANTHROPIC_API_KEY": "", "ANTHROPIC_AUTH_TOKEN": "", permGateDiagSockEnv: ""} {
					t.Setenv(key, value)
				}
				policy.UnpinGlobal()
				t.Cleanup(policy.UnpinGlobal)
				if err := os.WriteFile(filepath.Join(root, "commandem.toml"), []byte("name = \"b-r4-producer-project\"\n[policy]\n"), 0600); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(policy.GlobalPath(), []byte("# readable synthetic owner policy\n"), 0600); err != nil {
					t.Fatal(err)
				}
				project := "b-r4-producer-project"
				if _, err := registry.Register(registry.ProjectConfig{Name: project, WorkingDir: root}); err != nil {
					t.Fatal(err)
				}
				actions, err := policy.GrantCommand(root, root, bR4ProducerCommand)
				if err != nil {
					t.Fatal(err)
				}
				floor, err := policy.GrantCommand(root, root, "ssh b-r4.invalid")
				if err != nil {
					t.Fatal(err)
				}
				if grantsRestricted(actions) || !grantsRestricted(floor) {
					t.Fatal("INSTRUMENT_INVALID: ordinary/mixed-floor classification absent")
				}
				if err := policy.AddGrant(project, "", "claude", "global", append(actions, floor...)); err != nil {
					t.Fatal(err)
				}
				before, err := os.ReadFile(policy.GrantsPath())
				if err != nil {
					t.Fatal(err)
				}
				doc, err := policy.ReadGrants()
				if err != nil || len(doc.Grants) != 1 || doc.Grants[0].Scope != "global" || doc.Grants[0].Project != "" || doc.Grants[0].Conversation != "" || doc.Grants[0].LastUsedAt != nil {
					t.Fatalf("INSTRUMENT_INVALID: unused global mixed row absent: %v", err)
				}
				receiptPath := filepath.Join(home, "child-receipt.json")
				t.Setenv(bR4ProducerReceiptEnv, receiptPath)
				t.Setenv(bR4ProducerRootEnv, root)
				exe, err := os.Executable()
				if err != nil {
					t.Fatal(err)
				}
				wrapper := filepath.Join(home, "owned-claude")
				body := "#!/bin/sh\n" + bR4ProducerChildEnv + "=1 exec " + shellQuote(exe) + " -test.run=^TestSharedGrantChatProducerChild$ -- \"$@\"\n"
				if err := os.WriteFile(wrapper, []byte(body), 0700); err != nil {
					t.Fatal(err)
				}
				t.Setenv("COMMANDEM_CLAUDE_BIN", wrapper)
				opts := ChatOpts{Project: project, WorkingDir: root, AgentHome: profile, PrivacyMode: "standard", Mode: "default", Autonomy: AutonomyStandard, InteractiveApproval: true, Unattended: unattended, NoSeed: true, AllowOverride: false, AllowElevated: false}
				wantMatcher := interactiveApprovalMatcher
				if path == "bypass_guarded" {
					opts.Mode = "bypassPermissions"
					opts.Autonomy = AutonomyGuarded
					wantMatcher = "Bash|WebFetch"
				}
				ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
				defer cancel()
				inR, inW := io.Pipe()
				outR, outW := io.Pipe()
				send := make(chan []byte, 4)
				events := make(chan ChatEvent, 128)
				chatDone := make(chan error, 1)
				streamDone := make(chan bR4ProducerStream, 1)
				writerDone := make(chan bR4ProducerWrites, 1)
				go func() {
					count := 0
					for {
						select {
						case line, ok := <-send:
							if !ok {
								writerDone <- bR4ProducerWrites{count, nil}
								return
							}
							_, err := inW.Write(append(line, '\n'))
							if err != nil {
								writerDone <- bR4ProducerWrites{count, err}
								return
							}
							count++
						case <-ctx.Done():
							writerDone <- bR4ProducerWrites{count, ctx.Err()}
							return
						}
					}
				}()
				go func() {
					sc := bufio.NewScanner(outR)
					sc.Buffer(make([]byte, 4096), 4<<20)
					var all []ChatEvent
					var readErr error
					for sc.Scan() {
						var e ChatEvent
						if err := json.Unmarshal(sc.Bytes(), &e); err != nil {
							readErr = err
							break
						}
						all = append(all, e)
						select {
						case events <- e:
						case <-ctx.Done():
							readErr = ctx.Err()
							break
						}
					}
					if readErr == nil {
						readErr = sc.Err()
					}
					streamDone <- bR4ProducerStream{all, readErr}
				}()
				go func() { err := Chat(ctx, opts, inR, outW); outW.Close(); chatDone <- err }()
				joined, streamJoined, writerJoined := false, false, false
				defer func() {
					cancel()
					inW.Close()
					inR.Close()
					outR.Close()
					outW.Close()
					if !joined {
						select {
						case <-chatDone:
						case <-time.After(5 * time.Second):
							t.Error("INSTRUMENT_INVALID: real Chat did not join/reap owned child")
						}
					}
					if !streamJoined {
						select {
						case <-streamDone:
						case <-time.After(5 * time.Second):
							t.Error("INSTRUMENT_INVALID: producer reader cleanup did not join")
						}
					}
					if !writerJoined {
						select {
						case <-writerDone:
						case <-time.After(5 * time.Second):
							t.Error("INSTRUMENT_INVALID: producer writer cleanup did not join")
						}
					}
					interactionevents.FlushApprovalJournal()
				}()
				turn, _ := json.Marshal(userTurn{Text: bR4ProducerTurn, Authorship: "owner_composed"})
				send <- turn
				cards := 0
				var cardID, cardSocket string
				var chatErr error
				timedOut := false
			loop:
				for {
					select {
					case e := <-events:
						if e.Event != "confirm" {
							continue
						}
						cards++
						cardID = e.ConfirmID
						entry, found, err := approvals.Get(cardID)
						if err != nil || !found || entry.ID != cardID || entry.Nonce == "" || entry.Socket == "" || entry.Pattern != e.Pattern {
							t.Error("INSTRUMENT_INVALID: real Chat card has no published offer")
						}
						cardSocket = entry.Socket
						if !e.PolicyAsk || !strings.Contains(strings.ToLower(e.PolicyAskNote), "matching saved permission") {
							t.Error("B_PRODUCER_IGNORED_RECORD_REASON_MISSING")
						}
						decision, _ := json.Marshal(decisionLine{ConfirmID: cardID, Decision: "deny", Reason: "declined by owned producer control", Pattern: e.Pattern})
						select {
						case send <- decision:
						case <-ctx.Done():
							t.Error("INSTRUMENT_INVALID: producer stdin decision missed deadline")
						}
					case chatErr = <-chatDone:
						joined = true
						break loop
					case <-ctx.Done():
						timedOut = true
						cancel()
						inW.Close()
						outR.Close()
						select {
						case chatErr = <-chatDone:
							joined = true
						case <-time.After(5 * time.Second):
							t.Error("INSTRUMENT_INVALID: real Chat deadline did not join owned child")
						}
						break loop
					}
				}
				inW.Close()
				close(send)
				var stream bR4ProducerStream
				select {
				case stream = <-streamDone:
					streamJoined = true
				case <-time.After(5 * time.Second):
					t.Fatal("INSTRUMENT_INVALID: producer output reader did not join")
				}
				var writes bR4ProducerWrites
				select {
				case writes = <-writerDone:
					writerJoined = true
				case <-time.After(5 * time.Second):
					t.Fatal("INSTRUMENT_INVALID: producer stdin writer did not join")
				}
				if timedOut || chatErr != nil || stream.err != nil {
					t.Fatalf("INSTRUMENT_INVALID: producer protocol did not complete naturally: timeout=%v Chat=%v stream=%v", timedOut, chatErr, stream.err)
				}
				raw, err := os.ReadFile(receiptPath)
				if err != nil {
					t.Fatal("INSTRUMENT_INVALID: natural child receipt absent:", err)
				}
				var receipt bR4ProducerReceipt
				if err := json.Unmarshal(raw, &receipt); err != nil || receipt.Error != "" || !receipt.SawTurn || !receipt.HookEOF || receipt.PID <= 0 || receipt.Socket == "" {
					t.Fatalf("INSTRUMENT_INVALID: actual child receipt incomplete: %+v err=%v", receipt, err)
				}
				if receipt.ConfigDir != profile || receipt.PermissionMode != opts.Mode || receipt.Matcher != wantMatcher {
					t.Fatalf("INSTRUMENT_INVALID: actual account/mode/constructor branch not delivered: %+v", receipt)
				}
				streamCards := 0
				for _, e := range stream.events {
					if e.Event == "confirm" {
						streamCards++
					}
				}
				if streamCards != cards {
					t.Errorf("INSTRUMENT_INVALID: producer card stream was not fully handled: stream=%d handled=%d", streamCards, cards)
				}
				wantCards := 1
				if unattended {
					wantCards = 0
				}
				if cards != wantCards {
					t.Errorf("B_PRODUCER_POSTURE_CARD_COUNT: got=%d want=%d hook=%s reason=%s", cards, wantCards, receipt.HookDecision.Decision, receipt.HookDecision.Reason)
				}
				if receipt.HookDecision.Decision != "deny" {
					t.Errorf("B_PRODUCER_LEGACY_ROW_ALLOWED: %+v", receipt.HookDecision)
				}
				if cards == 1 {
					resolved := false
					for _, e := range stream.events {
						if e.Event == "confirm_resolved" && e.ConfirmID == cardID {
							resolved = true
						}
					}
					if cardID != bR4ProducerHookID || cardSocket != receipt.Socket || !resolved || receipt.HookDecision.Reason != "declined by owned producer control" {
						t.Errorf("B_PRODUCER_STDIN_DECISION_UNCONFIRMED: id=%s resolved=%v hook=%+v", cardID, resolved, receipt.HookDecision)
					}
				}
				if unattended && !strings.Contains(receipt.HookDecision.Reason, "unattended") {
					t.Errorf("B_PRODUCER_DECLARED_UNATTENDED_NOT_NAMED: %+v", receipt.HookDecision)
				}
				if writes.count != 1+cards || writes.err != nil {
					t.Errorf("INSTRUMENT_INVALID: producer stdin writes incomplete: %+v cards=%d", writes, cards)
				}
				after, err := os.ReadFile(policy.GrantsPath())
				used, readErr := policy.ReadGrants()
				if err != nil || readErr != nil || !bytes.Equal(before, after) || len(used.Grants) != 1 || used.Grants[0].LastUsedAt != nil {
					t.Errorf("B_PRODUCER_LEGACY_RECORD_TOUCHED: read=%v %v", err, readErr)
				}
			})
		}
	}
}
