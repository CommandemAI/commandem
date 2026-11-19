//go:build darwin

package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"syscall"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/chattransport"
)

// This is a compatibility sample, not an app checkpoint implementation. It
// exercises the shipped Cobra attach client against the same private real host
// and fake SDK used by the original-turn survival controls.
type cursorAttachSampleOptions struct {
	Generation uint64 `json:"generation"`
	Offset     uint64 `json:"offset"`
}

func bridgeRoleCursorAttach(ctx context.Context, root, role string) error {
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
	args := []string{"chat", "--transport=unix-v1", "--transport-attach",
		"--transport-dir=" + filepath.Join(root, "transport"),
		"--transport-generation=" + strconv.FormatUint(options.Generation, 10),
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
	var protocol *chattransport.ProtocolError
	code := ""
	if errors.As(err, &protocol) {
		code = protocol.Code
	}
	var exit *exitErr
	if errors.As(err, &exit) {
		code = fmt.Sprintf("cli_exit_%d", exit.code)
	}
	if writeErr := bridgeWriteReceipt(root, role+"-return.json", struct {
		Identity bridgeProcessReceipt `json:"identity"`
		Code     string               `json:"code"`
		Error    string               `json:"error"`
	}{identity, code, fmt.Sprint(err)}); writeErr != nil {
		return writeErr
	}
	return err
}

type cursorCheckpointSample struct {
	Offset     uint64 `json:"offset"`
	Generation uint64 `json:"generation"`
	Prefix     []byte `json:"prefix"`
}

func TestChatRecoveryAttachCursorCompatibilitySample(t *testing.T) {
	for _, arm := range []string{"swift-zero-offset", "reopened-prefix-checkpoint"} {
		t.Run(arm, func(t *testing.T) {
			f := newBridgeProcessFixture(t, chatTransportMode)
			// Preserve all raw private receipts even on the healthy opposite. This
			// archive is explicitly supplied by the bounded sample runner only.
			if archive := os.Getenv("COMMANDEM_CHAT_RECOVERY_SAMPLE_ARCHIVE"); archive != "" {
				defer func() {
					destination := filepath.Join(archive, arm)
					if err := os.Mkdir(destination, 0700); err != nil {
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
							err = os.WriteFile(filepath.Join(destination, entry.Name()), data, 0600)
						}
						if err != nil {
							t.Error(err)
						}
					}
				}()
			}
			adoption, err := os.ReadFile("../../menubar/Sources/CommandemMenuBar/ChatTransportAdoption.swift")
			if err != nil {
				t.Fatal(err)
			}
			chat, err := os.ReadFile("../../menubar/Sources/CommandemMenuBar/CommandemChat.swift")
			if err != nil {
				t.Fatal(err)
			}
			if !bytes.Contains(adoption, []byte(`"--transport-offset=0", project`)) || !bytes.Contains(chat, []byte(`"--transport-offset=0", project`)) {
				t.Fatal("CURSOR_SAMPLE_INVALID current Swift zero-offset argv changed")
			}
			if err := bridgeWriteReceipt(f.root, "cursor-attach-a-options.json", cursorAttachSampleOptions{}); err != nil {
				t.Fatal(err)
			}
			host := f.start("host", nil, nil, nil, nil)
			proxy := f.awaitReceipt("host-ready.json")
			start := func(role string) (*bridgeOwnedChild, *os.File, string) {
				input, writer, err := os.Pipe()
				if err != nil {
					t.Fatal(err)
				}
				outputPath := filepath.Join(f.root, role+"-stdout.jsonl")
				output, err := os.OpenFile(outputPath, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
				if err != nil {
					t.Fatal(err)
				}
				diagnostic, err := os.OpenFile(filepath.Join(f.root, role+"-stderr.log"), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
				if err != nil {
					t.Fatal(err)
				}
				child := f.start(role, nil, input, output, diagnostic)
				input.Close()
				output.Close()
				diagnostic.Close()
				t.Cleanup(func() { writer.Close() })
				return child, writer, outputPath
			}
			await := func(path string, predicate func([]byte) bool) []byte {
				deadline := time.Now().Add(8 * time.Second)
				for time.Now().Before(deadline) {
					data, err := os.ReadFile(path)
					if err == nil && predicate(data) {
						return data
					}
					time.Sleep(5 * time.Millisecond)
				}
				t.Fatalf("CURSOR_SAMPLE_INVALID missing observable stdout boundary: %s", filepath.Base(path))
				return nil
			}
			a, input, aout := start("cursor-attach-a")
			await(aout, func(b []byte) bool { return bytes.Contains(b, []byte(`"chat_transport_control":"ready"`)) })
			if _, err := fmt.Fprintf(input, "{\"text\":%q}\n", bridgeFixtureNonce); err != nil {
				t.Fatal(err)
			}
			provider := f.awaitReceipt("provider-active.json")
			var checkpoint cursorCheckpointSample
			prefix := await(aout, func(b []byte) bool {
				if !bytes.Contains(b, []byte("ACTIVE "+bridgeFixtureNonce)) {
					return false
				}
				active, ackedActive := false, false
				for _, line := range bytes.Split(b, []byte{'\n'}) {
					if bytes.Contains(line, []byte("ACTIVE "+bridgeFixtureNonce)) {
						active = true
					}
					var v chatTransportAttachControl
					if json.Unmarshal(line, &v) == nil {
						if v.ChatTransportControl == "attached" {
							checkpoint.Generation = v.Generation
						}
						if active && (v.ChatTransportControl == "ready" || v.ChatTransportControl == "offset") && v.Offset > 0 {
							checkpoint.Offset = v.Offset
							ackedActive = true
						}
					}
				}
				return checkpoint.Generation > 0 && ackedActive
			})
			// Cut at the last COMPLETE control: that sideband is written only
			// after the real server Ack returned, binding the actual prefix.
			lines := bytes.SplitAfter(prefix, []byte{'\n'})
			var bound []byte
			for _, line := range lines {
				bound = append(bound, line...)
				var v chatTransportAttachControl
				if json.Unmarshal(bytes.TrimSpace(line), &v) == nil && (v.ChatTransportControl == "ready" || v.ChatTransportControl == "offset") && v.Offset == checkpoint.Offset {
					checkpoint.Prefix = append([]byte(nil), bound...)
				}
			}
			if len(checkpoint.Prefix) == 0 || !bytes.Contains(checkpoint.Prefix, []byte("ACTIVE "+bridgeFixtureNonce)) {
				t.Fatal("CURSOR_SAMPLE_INVALID ACTIVE not inside ACKed prefix")
			}
			if err := bridgeWriteReceipt(f.root, "cursor-checkpoint.json", checkpoint); err != nil {
				t.Fatal(err)
			}
			directory, err := os.Open(f.root)
			if err != nil {
				t.Fatal(err)
			}
			err = directory.Sync()
			directory.Close()
			if err != nil {
				t.Fatal(err)
			}
			encoded, err := os.ReadFile(filepath.Join(f.root, "cursor-checkpoint.json"))
			if err != nil {
				t.Fatal(err)
			}
			var reopened cursorCheckpointSample
			if err := json.Unmarshal(encoded, &reopened); err != nil {
				t.Fatal(err)
			}
			if reopened.Offset != checkpoint.Offset || reopened.Generation != checkpoint.Generation || !bytes.Equal(reopened.Prefix, checkpoint.Prefix) {
				t.Fatal("CURSOR_SAMPLE_INVALID reopened checkpoint mismatch")
			}
			f.forceAndJoin(a)
			input.Close()
			f.assertSameAlive(proxy)
			f.assertSameAlive(provider)
			offset := uint64(0)
			if arm == "reopened-prefix-checkpoint" {
				offset = reopened.Offset
			}
			if err := bridgeWriteReceipt(f.root, "cursor-attach-b-options.json", cursorAttachSampleOptions{reopened.Generation, offset}); err != nil {
				t.Fatal(err)
			}
			b, bin, bout := start("cursor-attach-b")
			if offset == 0 {
				if err, joined := f.wait(b, 8*time.Second); !joined || err == nil {
					t.Fatalf("CURSOR_SAMPLE_INVALID expected classified gap, err=%v joined=%t", err, joined)
				}
				data, err := os.ReadFile(filepath.Join(f.root, "cursor-attach-b-return.json"))
				if err != nil {
					t.Fatal(err)
				}
				var result struct {
					Code string `json:"code"`
				}
				if err := json.Unmarshal(data, &result); err != nil || result.Code != "cli_exit_1" {
					t.Fatalf("CURSOR_SAMPLE_INVALID error is not exact gap: %s", data)
				}
				diagnostic, err := os.ReadFile(filepath.Join(f.root, "cursor-attach-b-stderr.log"))
				if err != nil || string(diagnostic) != "commandem: chat transport attach: chat transport: "+chattransport.ErrGap+"\n" {
					t.Fatalf("CURSOR_SAMPLE_INVALID CLI exit lacks exact protocol-gap diagnostic: %q err=%v", diagnostic, err)
				}
				data, _ = os.ReadFile(bout)
				if bytes.Contains(data, []byte(`"attached"`)) {
					t.Fatal("gap arm unexpectedly attached")
				}
			} else {
				data := await(bout, func(b []byte) bool { return bytes.Contains(b, []byte(`"chat_transport_control":"ready"`)) })
				var attached chatTransportAttachControl
				for _, line := range bytes.Split(data, []byte{'\n'}) {
					var v chatTransportAttachControl
					if json.Unmarshal(line, &v) == nil && v.ChatTransportControl == "attached" {
						attached = v
					}
				}
				if attached.Generation != reopened.Generation+1 || attached.Offset != offset {
					t.Fatal("checkpoint opposite generation/cursor mismatch")
				}
			}
			f.assertSameAlive(proxy)
			f.assertSameAlive(provider)
			f.trigger("provider.release")
			terminal := f.awaitReceipt("provider-terminal.json")
			if err := bridgeVerifyContinuation(provider, terminal, f.providerSpawns()); err != nil {
				t.Fatal(err)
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
					t.Fatalf("CURSOR_SAMPLE_INVALID continuity accepted %s cheater", kind)
				}
			}
			if offset > 0 {
				data := await(bout, func(b []byte) bool {
					return bytes.Contains(b, []byte("COMPLETED "+bridgeFixtureNonce)) && bytes.Contains(b, []byte(`"event":"result"`))
				})
				if bytes.Contains(data, []byte("ACTIVE "+bridgeFixtureNonce)) {
					t.Fatal("checkpoint prefix duplicated")
				}
				bin.Close()
				if err, joined := f.wait(b, 8*time.Second); !joined || err != nil {
					t.Fatalf("healthy bridge join: %v joined=%t", err, joined)
				}
			}
			if err := host.command.Process.Signal(syscall.SIGTERM); err != nil {
				t.Fatal(err)
			}
			if err, joined := f.wait(host, 8*time.Second); !joined || err != nil {
				t.Fatalf("host final join: %v joined=%t", err, joined)
			}
			t.Logf("CURSOR_SAMPLE_FACTS arm=%s ack_offset=%d generation=%d original_provider_pid=%d original_birth=%q original_turn=%q original_inputs=%d provider_spawns=%d source_adoption_sha256=%x source_chat_sha256=%x semantic=%s", arm, reopened.Offset, reopened.Generation, provider.PID, provider.Birth, provider.TurnInstance, terminal.InputCount, len(f.providerSpawns()), sha256.Sum256(adoption), sha256.Sum256(chat), map[bool]string{true: "GAP_CONVICTED", false: "CHECKPOINT_OPPOSITE_PASS"}[offset == 0])
		})
	}
}
