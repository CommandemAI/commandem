//go:build darwin

package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"syscall"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/chattransport"
)

// Darwin is required by the real authenticated kernel process-identity boundary.
// This fixture's checkpoint is a complete private byte prefix plus its one
// synthetic outbox item. It is not the production Swift reducer DTO/store.
func bridgeRoleConsumerAttach(ctx context.Context, root, role string) error {
	data, err := os.ReadFile(filepath.Join(root, role+"-options.json"))
	if err != nil {
		return err
	}
	var options cursorAttachSampleOptions
	if err := json.Unmarshal(data, &options); err != nil {
		return err
	}
	identity, err := bridgeActualIdentity(ctx, role)
	if err != nil {
		return err
	}
	args := []string{"chat", "--transport=unix-v1", "--transport-attach", "--transport-consumer=checkpoint-v1",
		"--transport-dir=" + filepath.Join(root, "transport"), "--transport-generation=" + strconv.FormatUint(options.Generation, 10),
		"--transport-offset=" + strconv.FormatUint(options.Offset, 10), "TransportFixture"}
	if err := bridgeWriteReceipt(root, role+"-argv.json", struct {
		Identity bridgeProcessReceipt `json:"identity"`
		Argv     []string             `json:"argv"`
	}{identity, args}); err != nil {
		return err
	}
	command := newRootCmd()
	command.SetArgs(args)
	command.SetIn(os.Stdin)
	command.SetOut(os.Stdout)
	command.SetErr(os.Stderr)
	err = command.ExecuteContext(ctx)
	if writeErr := bridgeWriteReceipt(root, role+"-return.json", struct {
		Identity bridgeProcessReceipt `json:"identity"`
		Error    string               `json:"error"`
	}{identity, fmt.Sprint(err)}); writeErr != nil {
		return writeErr
	}
	return err
}

type consumerProcessCheckpoint struct {
	Offset        uint64                            `json:"offset"`
	Generation    uint64                            `json:"generation"`
	Events        []json.RawMessage                 `json:"events"`
	Outbox        *chattransport.PreparedSubmission `json:"outbox,omitempty"`
	OutboxOrdinal uint64                            `json:"outbox_ordinal"`
	Receipt       *chattransport.Receipt            `json:"receipt,omitempty"`
}

type consumerProcessPeer struct {
	child      *bridgeOwnedChild
	input      *os.File
	frames     chan map[string]json.RawMessage
	readEnd    chan struct{}
	readErr    error
	epoch      string
	generation uint64
}

func newConsumerProcessPeer(t *testing.T, f *bridgeProcessFixture, role string, options cursorAttachSampleOptions, scope chattransport.Scope, epoch string) *consumerProcessPeer {
	t.Helper()
	if err := bridgeWriteReceipt(f.root, role+"-options.json", options); err != nil {
		t.Fatal(err)
	}
	in, input, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	output, out, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	raw, err := os.OpenFile(filepath.Join(f.root, role+"-stdout.jsonl"), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		t.Fatal(err)
	}
	diagnostic, err := os.OpenFile(filepath.Join(f.root, role+"-stderr.log"), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		t.Fatal(err)
	}
	p := &consumerProcessPeer{input: input, frames: make(chan map[string]json.RawMessage, 128), readEnd: make(chan struct{}), epoch: epoch}
	p.child = f.start(role, nil, in, out, diagnostic)
	in.Close()
	out.Close()
	diagnostic.Close()
	go func() {
		defer close(p.readEnd)
		defer close(p.frames)
		defer output.Close()
		defer raw.Close()
		decoder := json.NewDecoder(io.TeeReader(output, raw))
		for {
			var frame map[string]json.RawMessage
			if err := decoder.Decode(&frame); err != nil {
				p.readErr = err
				return
			}
			select {
			case p.frames <- frame:
			case <-f.ctx.Done():
				return
			}
		}
	}()
	t.Cleanup(func() {
		input.Close()
		output.Close()
		select {
		case <-p.readEnd:
		case <-time.After(3 * time.Second):
			t.Error("owned consumer output reader did not join")
		}
	})
	p.send(t, "open", map[string]any{"epoch": epoch, "expected_generation": options.Generation, "offset": options.Offset, "scope": scope})
	return p
}
func (p *consumerProcessPeer) send(t *testing.T, kind string, fields map[string]any) {
	t.Helper()
	fields["kind"] = kind
	fields["chat_transport_consumer"] = chatTransportConsumerVersion
	if kind != "open" {
		fields["epoch"] = p.epoch
		fields["generation"] = p.generation
	}
	if err := json.NewEncoder(p.input).Encode(fields); err != nil {
		t.Fatal(err)
	}
}
func (p *consumerProcessPeer) read(t *testing.T) map[string]json.RawMessage {
	t.Helper()
	select {
	case frame, ok := <-p.frames:
		if !ok {
			t.Fatal("actual consumer stdout ended before boundary")
		}
		return frame
	case <-time.After(8 * time.Second):
		t.Fatal("actual consumer stdout boundary missing")
		return nil
	}
}
func consumerProcessJoinedOutput(t *testing.T, peer *consumerProcessPeer) {
	t.Helper()
	select {
	case <-peer.readEnd:
	case <-time.After(3 * time.Second):
		t.Fatal("owned consumer output reader did not join")
	}
	if peer.readErr != io.EOF {
		t.Fatalf("actual consumer stdout malformed or uncertain: %v", peer.readErr)
	}
}

func consumerProcessUint(t *testing.T, frame map[string]json.RawMessage, key string) uint64 {
	t.Helper()
	var value uint64
	if json.Unmarshal(frame[key], &value) != nil {
		t.Fatalf("missing actual uint %s", key)
	}
	return value
}
func consumerProcessKind(frame map[string]json.RawMessage) string {
	var kind string
	_ = json.Unmarshal(frame["kind"], &kind)
	return kind
}
func consumerProcessBatch(t *testing.T, frame map[string]json.RawMessage) []json.RawMessage {
	t.Helper()
	var events []struct {
		Sequence uint64 `json:"sequence"`
		Payload  string `json:"payload_base64"`
	}
	if json.Unmarshal(frame["events"], &events) != nil {
		t.Fatal("invalid actual batch")
	}
	from := consumerProcessUint(t, frame, "from")
	var payloads []json.RawMessage
	for i, e := range events {
		if e.Sequence != from+uint64(i)+1 {
			t.Fatal("actual batch sequence gap")
		}
		b, err := base64.StdEncoding.Strict().DecodeString(e.Payload)
		if err != nil || !json.Valid(b) {
			t.Fatal("actual batch bytes invalid")
		}
		payloads = append(payloads, b)
	}
	if from+uint64(len(events)) != consumerProcessUint(t, frame, "to") {
		t.Fatal("actual batch endpoint mismatch")
	}
	return payloads
}
func consumerProcessContains(events []json.RawMessage, text string) bool {
	for _, e := range events {
		if bytes.Contains(e, []byte(text)) {
			return true
		}
	}
	return false
}
func consumerProcessPersist(t *testing.T, root string, checkpoint consumerProcessCheckpoint) string {
	t.Helper()
	if err := bridgeWriteReceipt(root, "consumer-checkpoint.json", checkpoint); err != nil {
		t.Fatal(err)
	}
	dir, err := os.Open(root)
	if err != nil {
		t.Fatal(err)
	}
	err = dir.Sync()
	dir.Close()
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(root, "consumer-checkpoint.json"))
	if err != nil {
		t.Fatal(err)
	}
	var reopened consumerProcessCheckpoint
	if json.Unmarshal(data, &reopened) != nil {
		t.Fatal("checkpoint reopen invalid")
	}
	expected, _ := json.Marshal(checkpoint)
	actual, _ := json.Marshal(reopened)
	if !bytes.Equal(expected, actual) {
		t.Fatal("checkpoint reopen changed exact prefix/outbox")
	}
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}
func consumerProcessCommit(t *testing.T, root string, p *consumerProcessPeer, checkpoint *consumerProcessCheckpoint, frame map[string]json.RawMessage) {
	t.Helper()
	if consumerProcessUint(t, frame, "from") != checkpoint.Offset {
		t.Fatal("checkpoint cursor mismatch")
	}
	checkpoint.Events = append(checkpoint.Events, consumerProcessBatch(t, frame)...)
	checkpoint.Offset = consumerProcessUint(t, frame, "to")
	checkpoint.Generation = p.generation
	digest := consumerProcessPersist(t, root, *checkpoint)
	p.send(t, "ack", map[string]any{"batch_id": consumerProcessUint(t, frame, "batch_id"), "offset": checkpoint.Offset, "checkpoint_digest": digest})
}

func TestConsumerActualCLICommittedBoundarySurvivesOwnerLoss(t *testing.T) {
	for _, arm := range []string{"before-active-ack", "after-active-ack"} {
		t.Run(arm, func(t *testing.T) {
			f := newBridgeProcessFixture(t, chatTransportMode)
			// Archive only the fixture-owned direct files. Test cleanup still validates
			// and reaps every actual child; no owner HOME/profile/provider is involved.
			if archive := os.Getenv("COMMANDEM_CHAT_RECOVERY_SAMPLE_ARCHIVE"); archive != "" {
				defer func() {
					target := filepath.Join(archive, arm)
					if err := os.Mkdir(target, 0700); err != nil {
						t.Error(err)
						return
					}
					entries, _ := os.ReadDir(f.root)
					for _, entry := range entries {
						if entry.IsDir() {
							continue
						}
						data, err := os.ReadFile(filepath.Join(f.root, entry.Name()))
						if err == nil {
							err = os.WriteFile(filepath.Join(target, entry.Name()), data, 0600)
						}
						if err != nil {
							t.Error(err)
						}
					}
				}()
			}
			source, err := os.ReadFile("chat_transport_consumer.go")
			if err != nil {
				t.Fatal(err)
			}
			sourceHash := sha256.Sum256(source)
			host := f.start("host", nil, nil, nil, nil)
			proxy := f.awaitReceipt("host-ready.json")
			descriptor, err := awaitChatTransportAttachDescriptor(f.ctx, filepath.Join(f.root, "transport"))
			if err != nil {
				t.Fatal(err)
			}
			// Wrong scope is rejected before authenticated Dial. A following expected=0
			// successful lease proves this rejected process did not increment generation.
			wrongScope := descriptor.Scope
			wrongScope.Tab = "wrong-tab"
			invalid := newConsumerProcessPeer(t, f, "consumer-attach-invalid", cursorAttachSampleOptions{}, wrongScope, descriptor.Epoch)
			if err, joined := f.wait(invalid.child, 8*time.Second); !joined || err == nil {
				t.Fatalf("invalid open did not refuse: %v %t", err, joined)
			}
			invalid.input.Close()
			consumerProcessJoinedOutput(t, invalid)
			diagnostic, err := os.ReadFile(filepath.Join(f.root, "consumer-attach-invalid-stderr.log"))
			if err != nil || !bytes.Contains(diagnostic, []byte("chat transport consumer: scope")) {
				t.Fatalf("wrong-scope classification missing: %q %v", diagnostic, err)
			}
			a := newConsumerProcessPeer(t, f, "consumer-attach-a", cursorAttachSampleOptions{}, descriptor.Scope, descriptor.Epoch)
			attached := a.read(t)
			if consumerProcessKind(attached) != "attached" {
				t.Fatal("missing authenticated attached")
			}
			a.generation = consumerProcessUint(t, attached, "generation")
			if a.generation != 1 {
				t.Fatal("rejected open acquired a lease")
			}
			var checkpoint consumerProcessCheckpoint
			for {
				frame := a.read(t)
				switch consumerProcessKind(frame) {
				case "batch":
					consumerProcessCommit(t, f.root, a, &checkpoint, frame)
				case "ready":
					goto initialReady
				case "acked":
				default:
					t.Fatalf("unexpected initial frame %s", consumerProcessKind(frame))
				}
			}
		initialReady:
			a.send(t, "prepare", map[string]any{"request_id": "original-input", "ordinal": 1, "payload_base64": base64.StdEncoding.EncodeToString([]byte(fmt.Sprintf(`{ "text": %q }`, bridgeFixtureNonce)))})
			for {
				frame := a.read(t)
				switch consumerProcessKind(frame) {
				case "batch":
					consumerProcessCommit(t, f.root, a, &checkpoint, frame)
				case "acked":
				case "prepared":
					var prepared chattransport.PreparedSubmission
					_ = json.Unmarshal(frame["encoding"], &prepared.Encoding)
					_ = json.Unmarshal(frame["digest"], &prepared.Digest)
					if json.Unmarshal(frame["inner_frame_bytes"], &prepared.FrameBytes) != nil || consumerProcessUint(t, frame, "ordinal") != 1 || prepared.Encoding != chattransport.SubmissionEncoding || !consumerDigestValid(prepared.Digest) {
						t.Fatal("actual prepared metadata invalid")
					}
					var encoded string
					_ = json.Unmarshal(frame["payload_base64"], &encoded)
					prepared.Payload, err = base64.StdEncoding.DecodeString(encoded)
					if err != nil || prepared.FrameBytes <= len(prepared.Payload) {
						t.Fatal("actual prepared bytes/frame size invalid")
					}
					checkpoint.Outbox = &prepared
					checkpoint.OutboxOrdinal = consumerProcessUint(t, frame, "ordinal")
					consumerProcessPersist(t, f.root, checkpoint)
					persisted, err := os.ReadFile(filepath.Join(f.root, "consumer-checkpoint.json"))
					if err != nil || json.Unmarshal(persisted, &checkpoint) != nil || checkpoint.Outbox == nil || checkpoint.OutboxOrdinal != 1 {
						t.Fatal("preadmission durable intent reopen invalid")
					}
					a.send(t, "submit", map[string]any{"request_id": "original-input", "ordinal": checkpoint.OutboxOrdinal, "disposition": "new", "encoding": checkpoint.Outbox.Encoding, "payload_base64": base64.StdEncoding.EncodeToString(checkpoint.Outbox.Payload), "digest": checkpoint.Outbox.Digest})
					goto submitted
				default:
					t.Fatalf("unexpected prepare frame %s", consumerProcessKind(frame))
				}
			}
		submitted:
			active, admitted := false, false
			var observedAck uint64
			for !active || !admitted {
				frame := a.read(t)
				switch consumerProcessKind(frame) {
				case "batch":
					payloads := consumerProcessBatch(t, frame)
					isActive := consumerProcessContains(payloads, "ACTIVE "+bridgeFixtureNonce)
					if isActive {
						active = true
					}
					if !isActive || arm == "after-active-ack" {
						consumerProcessCommit(t, f.root, a, &checkpoint, frame)
					}
				case "receipt":
					var receipt chattransport.Receipt
					for key, target := range map[string]any{"ordinal": &receipt.Ordinal, "digest": &receipt.Digest, "duplicate": &receipt.Duplicate} {
						if json.Unmarshal(frame[key], target) != nil {
							t.Fatal("invalid admission receipt")
						}
					}
					if receipt.Ordinal != 1 || receipt.Digest != checkpoint.Outbox.Digest || receipt.Duplicate {
						t.Fatal("original receipt mismatch")
					}
					checkpoint.Receipt = &receipt
					consumerProcessPersist(t, f.root, checkpoint)
					admitted = true
				case "acked":
					observedAck = consumerProcessUint(t, frame, "offset")
				default:
					t.Fatalf("unexpected input frame %s", consumerProcessKind(frame))
				}
			}
			if arm == "after-active-ack" && observedAck < checkpoint.Offset {
				for {
					frame := a.read(t)
					if consumerProcessKind(frame) == "acked" && consumerProcessUint(t, frame, "offset") == checkpoint.Offset {
						break
					}
					if consumerProcessKind(frame) == "batch" {
						t.Fatal("unexpected second batch before original ACTIVE ack observation")
					}
				}
			}
			provider := f.awaitReceipt("provider-active.json")
			f.forceAndJoin(a.child)
			a.input.Close()
			consumerProcessJoinedOutput(t, a)
			f.assertSameAlive(proxy)
			f.assertSameAlive(provider)
			data, err := os.ReadFile(filepath.Join(f.root, "consumer-checkpoint.json"))
			if err != nil {
				t.Fatal(err)
			}
			// Retain the exact loss-time checkpoint before B replaces the live file.
			loss, err := os.OpenFile(filepath.Join(f.root, "consumer-loss-checkpoint.json"), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := loss.Write(data); err != nil {
				loss.Close()
				t.Fatal(err)
			}
			if err := loss.Sync(); err != nil {
				loss.Close()
				t.Fatal(err)
			}
			if err := loss.Close(); err != nil {
				t.Fatal(err)
			}
			lossHash := sha256.Sum256(data)
			var restored consumerProcessCheckpoint
			if json.Unmarshal(data, &restored) != nil || restored.Outbox == nil || restored.OutboxOrdinal != 1 || restored.Receipt == nil || restored.Receipt.Ordinal != restored.OutboxOrdinal {
				t.Fatal("persisted outbox/receipt missing")
			}
			if consumerProcessContains(restored.Events, "ACTIVE "+bridgeFixtureNonce) != (arm == "after-active-ack") {
				t.Fatal("checkpoint treatment boundary not delivered")
			}
			b := newConsumerProcessPeer(t, f, "consumer-attach-b", cursorAttachSampleOptions{restored.Generation, restored.Offset}, descriptor.Scope, descriptor.Epoch)
			attached = b.read(t)
			if consumerProcessKind(attached) != "attached" {
				t.Fatal("replacement failed actual attach")
			}
			b.generation = consumerProcessUint(t, attached, "generation")
			if b.generation != restored.Generation+1 || consumerProcessUint(t, attached, "offset") != restored.Offset || consumerProcessUint(t, attached, "command_high_water") != 1 {
				t.Fatal("replacement cursor/generation/admitted high-water mismatch")
			}
			replayedActive := false
			for {
				frame := b.read(t)
				switch consumerProcessKind(frame) {
				case "batch":
					if consumerProcessContains(consumerProcessBatch(t, frame), "ACTIVE "+bridgeFixtureNonce) {
						replayedActive = true
					}
					consumerProcessCommit(t, f.root, b, &restored, frame)
				case "ready":
					goto replacementReady
				case "acked":
				default:
					t.Fatalf("unexpected replacement frame %s", consumerProcessKind(frame))
				}
			}
		replacementReady:
			if replayedActive != (arm == "before-active-ack") {
				t.Fatal("replay did not discriminate uncommitted vs committed prefix")
			}
			b.send(t, "submit", map[string]any{"request_id": "reconcile-original", "ordinal": restored.OutboxOrdinal, "disposition": "reconcile", "encoding": restored.Outbox.Encoding, "payload_base64": base64.StdEncoding.EncodeToString(restored.Outbox.Payload), "digest": restored.Outbox.Digest})
			for {
				frame := b.read(t)
				switch consumerProcessKind(frame) {
				case "batch":
					consumerProcessCommit(t, f.root, b, &restored, frame)
				case "acked":
				case "receipt":
					var duplicate bool
					var digest string
					_ = json.Unmarshal(frame["duplicate"], &duplicate)
					_ = json.Unmarshal(frame["digest"], &digest)
					if !duplicate || consumerProcessUint(t, frame, "ordinal") != 1 || digest != restored.Outbox.Digest {
						t.Fatal("actual duplicate receipt mismatch")
					}
					goto reconciled
				default:
					t.Fatalf("unexpected reconcile frame %s", consumerProcessKind(frame))
				}
			}
		reconciled:
			f.assertSameAlive(provider)
			f.trigger("provider.release")
			terminal := f.awaitReceipt("provider-terminal.json")
			if err := bridgeVerifyContinuation(provider, terminal, f.providerSpawns()); err != nil {
				t.Fatal(err)
			}
			completed, result := false, false
			for !completed || !result {
				frame := b.read(t)
				switch consumerProcessKind(frame) {
				case "batch":
					payloads := consumerProcessBatch(t, frame)
					completed = completed || consumerProcessContains(payloads, "COMPLETED "+bridgeFixtureNonce)
					result = result || consumerProcessContains(payloads, `"event":"result"`)
					consumerProcessCommit(t, f.root, b, &restored, frame)
				case "acked":
				default:
					t.Fatalf("unexpected completion frame %s", consumerProcessKind(frame))
				}
			}
			b.input.Close()
			if err, joined := f.wait(b.child, 8*time.Second); !joined || err != nil {
				t.Fatalf("replacement EOF detach failed: %v %t", err, joined)
			}
			consumerProcessJoinedOutput(t, b)
			if err := host.command.Process.Signal(syscall.SIGTERM); err != nil {
				t.Fatal(err)
			}
			if err, joined := f.wait(host, 8*time.Second); !joined || err != nil {
				t.Fatalf("host join: %v %t", err, joined)
			}
			for _, kind := range []string{"replacement", "resend", "resume"} {
				cheater := terminal
				switch kind {
				case "replacement":
					cheater.PID++
				case "resend":
					cheater.InputCount++
				case "resume":
					cheater.ForbiddenResume = true
				}
				if bridgeVerifyContinuation(provider, cheater, f.providerSpawns()) == nil {
					t.Fatal("continuity instrument accepted " + kind)
				}
			}
			argv, err := os.ReadFile(filepath.Join(f.root, "consumer-attach-b-argv.json"))
			if err != nil || !bytes.Contains(argv, []byte("--transport-consumer=checkpoint-v1")) || !bytes.Contains(argv, []byte("--transport-offset="+strconv.FormatUint(checkpoint.Offset, 10))) {
				t.Fatal("replacement actual argv not bound")
			}
			facts := map[string]any{"arm": arm, "replayed_active": replayedActive, "restore_offset": checkpoint.Offset, "loss_checkpoint_sha256": fmt.Sprintf("%x", lossHash), "first_generation": a.generation, "replacement_generation": b.generation, "original_provider_pid": provider.PID, "original_birth": provider.Birth, "original_turn": provider.TurnInstance, "provider_inputs": terminal.InputCount, "provider_spawns": len(f.providerSpawns()), "wrong_scope_leases": 0, "duplicate_receipt": true, "consumer_source_sha256": fmt.Sprintf("%x", sourceHash), "owner_a_sigkill_joined": a.child.joined, "replacement_eof_joined": b.child.joined, "host_signaled_joined": host.joined}
			encoded, _ := json.Marshal(facts)
			t.Log("CONSUMER_PROCESS_FACTS " + string(encoded))
		})
	}
}
