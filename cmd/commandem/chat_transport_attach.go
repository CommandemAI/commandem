package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/spf13/cobra"

	"github.com/CommandemAI/commandem/internal/chattransport"
)

// chatTransportAttachOptions is the CLIENT half of unix-v1 (see
// registerChatTransportFlags's doc comment). Mission m-60289f3a's design
// doc ("Swift follow-up", item 3) names the gap this closes: the shipped
// --transport unix-v1 CLI only ever HOSTS a session (chattransport.Dial is
// otherwise called only from Go test code, never from a shipped binary) --
// so nothing could actually become the first owner, let alone a later
// reconnecting one, outside a test process. This file is the missing
// client: a thin bridge, reusing only chattransport's exported Dial/Client
// API, that never touches the package internals the kernel's own contract
// protects.
type chatTransportAttachOptions struct {
	Directory  string
	Generation uint64
	Offset     uint64
	Consumer   string
}

func readChatTransportAttachOptions(cmd *cobra.Command) (bool, chatTransportAttachOptions, error) {
	consumer := ""
	if cmd.Flags().Lookup("transport-consumer") != nil {
		var err error
		consumer, err = cmd.Flags().GetString("transport-consumer")
		if err != nil {
			return false, chatTransportAttachOptions{}, err
		}
		if consumer != "" && consumer != chatTransportConsumerVersion {
			return false, chatTransportAttachOptions{}, errors.New("--transport-consumer must be checkpoint-v1 or empty")
		}
	}
	if cmd.Flags().Lookup("transport-attach") == nil {
		if consumer != "" {
			return false, chatTransportAttachOptions{}, errors.New("--transport-consumer requires --transport unix-v1 --transport-attach")
		}
		return false, chatTransportAttachOptions{}, nil
	}
	attach, err := cmd.Flags().GetBool("transport-attach")
	if err != nil || !attach {
		if err == nil && consumer != "" {
			return false, chatTransportAttachOptions{}, errors.New("--transport-consumer requires --transport unix-v1 --transport-attach")
		}
		return false, chatTransportAttachOptions{}, err
	}
	mode, err := cmd.Flags().GetString("transport")
	if err != nil {
		return false, chatTransportAttachOptions{}, err
	}
	if mode != chatTransportMode {
		return false, chatTransportAttachOptions{}, errors.New("--transport-attach requires --transport unix-v1")
	}
	directory, err := cmd.Flags().GetString("transport-dir")
	if err != nil {
		return false, chatTransportAttachOptions{}, err
	}
	if !filepath.IsAbs(directory) {
		return false, chatTransportAttachOptions{}, errors.New("--transport-attach requires an absolute --transport-dir")
	}
	generation, err := cmd.Flags().GetUint64("transport-generation")
	if err != nil {
		return false, chatTransportAttachOptions{}, err
	}
	offset, err := cmd.Flags().GetUint64("transport-offset")
	if err != nil {
		return false, chatTransportAttachOptions{}, err
	}
	return true, chatTransportAttachOptions{Directory: filepath.Clean(directory), Generation: generation, Offset: offset, Consumer: consumer}, nil
}

// readChatTransportAttachDescriptor loads the SAME descriptor.json
// publishChatTransportDescriptorWithControl writes, refusing anything that
// doesn't match this binary's own wire version/transport -- an attach
// attempt must never silently misinterpret a future-schema descriptor.
func readChatTransportAttachDescriptor(directory string) (chattransport.Descriptor, error) {
	path := filepath.Join(directory, chatTransportDescriptorName)
	data, err := os.ReadFile(path)
	if err != nil {
		return chattransport.Descriptor{}, fmt.Errorf("chat transport descriptor: %w", err)
	}
	var parsed chatTransportDescriptor
	if err := json.Unmarshal(data, &parsed); err != nil {
		return chattransport.Descriptor{}, fmt.Errorf("chat transport descriptor is not valid JSON: %w", err)
	}
	if parsed.Transport != chatTransportMode {
		return chattransport.Descriptor{}, fmt.Errorf("chat transport descriptor transport %q is not %q", parsed.Transport, chatTransportMode)
	}
	if parsed.ProtocolVersion != chattransport.Version {
		return chattransport.Descriptor{}, fmt.Errorf("chat transport descriptor protocol_version %d is not %d", parsed.ProtocolVersion, chattransport.Version)
	}
	return parsed.Descriptor, nil
}

// chatTransportAttachControl is this bridge's OWN side-channel line,
// interleaved on the same stdout as ordinary ChatEvent NDJSON. It is
// deliberately NOT shaped like a ChatEvent (no "event" key, which every
// real ChatEvent requires) and carries a namespaced discriminator a desktop
// caller can cheaply recognize and strip before handing the rest of the
// line to its ordinary ChatEvent decoder.
type chatTransportAttachControl struct {
	ChatTransportControl string `json:"chat_transport_control"`
	Generation           uint64 `json:"generation"`
	Offset               uint64 `json:"offset,omitempty"`
	Barrier              uint64 `json:"barrier,omitempty"`
	HighWater            uint64 `json:"high_water,omitempty"`
	CommandHighWater     uint64 `json:"command_high_water,omitempty"`
	Reason               string `json:"reason,omitempty"`
}

func writeChatTransportControlLine(w io.Writer, control chatTransportAttachControl) error {
	encoded, err := json.Marshal(control)
	if err != nil {
		return err
	}
	encoded = append(encoded, '\n')
	_, err = w.Write(encoded)
	return err
}

// runChatTransportAttach dials an existing host and bridges forever (until
// ctx is cancelled, stdin closes, or the session itself ends). It never
// starts a server and never knows about claude/codex/gemini -- the provider
// adapter already runs inside whichever process is hosting this session.
// chatTransportAttachDescriptorWait bounds how long a FRESH attach (the
// desktop's own two-process spawn: a host and its first attacher launched
// back-to-back) will wait for the host to finish publishing descriptor.json.
// This lives here, not in the caller, specifically so the desktop's own
// spawn path never blocks its main thread on a filesystem poll -- it just
// launches both processes and lets THIS one retry.
const chatTransportAttachDescriptorWait = 5 * time.Second
const chatTransportAttachDescriptorPoll = 25 * time.Millisecond

func awaitChatTransportAttachDescriptor(ctx context.Context, directory string) (chattransport.Descriptor, error) {
	deadline := time.Now().Add(chatTransportAttachDescriptorWait)
	for {
		descriptor, err := readChatTransportAttachDescriptor(directory)
		if err == nil {
			return descriptor, nil
		}
		if !errors.Is(err, os.ErrNotExist) || time.Now().After(deadline) {
			return chattransport.Descriptor{}, err
		}
		select {
		case <-ctx.Done():
			return chattransport.Descriptor{}, ctx.Err()
		case <-time.After(chatTransportAttachDescriptorPoll):
		}
	}
}

func runChatTransportAttach(ctx context.Context, options chatTransportAttachOptions, stdin io.Reader, stdout io.Writer) error {
	if options.Consumer == chatTransportConsumerVersion {
		return runChatTransportConsumer(ctx, options, stdin, stdout)
	}
	if options.Consumer != "" {
		return consumerError("version")
	}
	descriptor, err := awaitChatTransportAttachDescriptor(ctx, options.Directory)
	if err != nil {
		return err
	}
	client, info, err := chattransport.Dial(ctx, descriptor, chattransport.AttachOptions{
		ExpectedGeneration: options.Generation, Offset: options.Offset})
	if err != nil {
		return fmt.Errorf("chat transport attach: %w", err)
	}
	defer client.Close()
	if err := writeChatTransportControlLine(stdout, chatTransportAttachControl{
		ChatTransportControl: "attached", Generation: info.Generation, Offset: options.Offset,
		Barrier: info.Barrier, HighWater: info.HighWater, CommandHighWater: info.CommandHighWater,
	}); err != nil {
		return err
	}
	return bridgeChatTransportAttach(ctx, client, info, options.Offset, stdin, stdout)
}

// bridgeChatTransportAttachClient is the slice of *chattransport.Client this
// bridge actually calls, injected so the pull/submit/sync loop is testable
// against a fake without a real socket.
type bridgeChatTransportAttachClient interface {
	Events(ctx context.Context, after uint64, limit int) ([]chattransport.Event, error)
	Synced(ctx context.Context, barrier uint64) error
	Submit(ctx context.Context, ordinal uint64, payload json.RawMessage) (chattransport.Receipt, error)
	Ack(ctx context.Context, offset uint64) error
	Stop(ctx context.Context) error
}

const chatTransportAttachPullLimit = 64
const chatTransportAttachIdlePoll = 40 * time.Millisecond

// bridgeChatTransportAttach is the whole bridge, factored out of
// runChatTransportAttach so it can run against a fake client in unit tests.
// Protocol shape (internal/chattransport/session.go): a client may Submit
// or Ack only once it has pulled through the attach barrier and called
// Synced -- so this ALWAYS drains the journal up to at least info.Barrier,
// calls Synced exactly once, and only THEN starts accepting stdin. Until
// that point arrives there is nothing wrong with forwarding already-pulled
// events to stdout; only Ack/Submit are gated.
func bridgeChatTransportAttach(ctx context.Context, client bridgeChatTransportAttachClient,
	info chattransport.AttachInfo, requestedOffset uint64, stdin io.Reader, stdout io.Writer) error {
	// requestedOffset is exactly what AttachOptions.Offset carried to the
	// server's attach() call, which already validated it against the
	// journal's current floor/high -- a fresh session's only valid value is
	// 0; a reconnect supplies whatever offset it last durably saw acked.
	delivered := requestedOffset
	synced := false
	ordinal := info.CommandHighWater
	stdinDone := make(chan error, 1)
	// stopOnce is closed ONLY after client.Stop has actually been called and
	// stopErr set -- never before. Closing it first (signaling "stopping" as
	// a promise rather than a fact) would let the main loop's own `case
	// <-stopOnce` race ahead of the real RPC and report success/failure for
	// a call that had not yet happened.
	var stopGuard sync.Once
	stopOnce := make(chan struct{})
	var stopErr error
	doStop := func() {
		stopGuard.Do(func() {
			stopCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			stopErr = client.Stop(stopCtx)
			close(stopOnce)
		})
	}

	// Ctx cancellation (SIGINT/SIGTERM) means an explicit, intentional end --
	// the session should fully Stop, not merely detach for a later reattach.
	go func() {
		select {
		case <-ctx.Done():
			doStop()
		case <-stopOnce:
		}
	}()

	startStdinOnce := func() {
		go func() {
			scanner := bufio.NewScanner(stdin)
			scanner.Buffer(make([]byte, 0, 64*1024), 32<<20)
			for scanner.Scan() {
				line := bytes.TrimSpace(scanner.Bytes())
				if len(line) == 0 {
					continue
				}
				ordinal++
				if _, err := client.Submit(ctx, ordinal, append(json.RawMessage(nil), line...)); err != nil {
					stdinDone <- err
					return
				}
			}
			// A plain EOF (the owning app died, or this side closed its
			// write end gracefully) is NOT a Stop: closing this bridge's
			// own connection lets the session DETACH and start its
			// DetachedTTL countdown, so a later owner can still reattach.
			// Only an explicit signal (above) ends the session outright.
			stdinDone <- scanner.Err()
		}()
	}

	for {
		select {
		case <-stopOnce:
			return stopErr
		default:
		}
		events, err := client.Events(ctx, delivered, chatTransportAttachPullLimit)
		if err != nil {
			select {
			case <-stopOnce:
				return stopErr
			default:
			}
			// A session ended for ANY reason (this bridge's own Stop, a
			// different stale caller's Stop, or DetachedTTL expiry after
			// this bridge itself lost its connection) is a clean, expected
			// terminal state -- not a bridge failure.
			var protocolErr *chattransport.ProtocolError
			if errors.As(err, &protocolErr) && protocolErr.Code == chattransport.ErrStopped {
				return nil
			}
			return fmt.Errorf("chat transport events: %w", err)
		}
		for _, event := range events {
			if _, err := stdout.Write(append(append([]byte(nil), event.Payload...), '\n')); err != nil {
				return fmt.Errorf("chat transport stdout: %w", err)
			}
			delivered = event.Sequence
		}
		if !synced && delivered >= info.Barrier {
			if err := client.Synced(ctx, info.Barrier); err != nil {
				return fmt.Errorf("chat transport synced: %w", err)
			}
			if err := client.Ack(ctx, delivered); err != nil {
				return fmt.Errorf("chat transport ack: %w", err)
			}
			if err := writeChatTransportControlLine(stdout, chatTransportAttachControl{
				ChatTransportControl: "ready", Generation: info.Generation, Offset: delivered,
			}); err != nil {
				return err
			}
			synced = true
			startStdinOnce()
		} else if synced && len(events) > 0 {
			if err := client.Ack(ctx, delivered); err != nil {
				return fmt.Errorf("chat transport ack: %w", err)
			}
			if err := writeChatTransportControlLine(stdout, chatTransportAttachControl{
				ChatTransportControl: "offset", Generation: info.Generation, Offset: delivered,
			}); err != nil {
				return err
			}
		}
		if len(events) == 0 {
			if synced {
				select {
				case err := <-stdinDone:
					// A plain stdin EOF with no signal (the owning app died,
					// or this side's write end closed with no explicit
					// stop) must end THIS PROCESS promptly, not linger: the
					// kernel's owner-live liveness check (session.go's
					// attach()) rejects a future reattach for as long as
					// THIS process's pid is still observably alive,
					// regardless of whether its socket connection is
					// closed. Detaching-but-staying-alive would therefore
					// make a later reconnect impossible -- the opposite of
					// this bridge's entire purpose. Closing our connection
					// (deferred client.Close()) lets the session detach and
					// start its DetachedTTL countdown for whoever reattaches
					// next; we must not wait around after that.
					if err != nil {
						return fmt.Errorf("chat transport stdin: %w", err)
					}
					return nil
				case <-stopOnce:
					return stopErr
				case <-time.After(chatTransportAttachIdlePoll):
				}
			} else {
				select {
				case <-stopOnce:
					return stopErr
				case <-time.After(chatTransportAttachIdlePoll):
				}
			}
		}
	}
}
