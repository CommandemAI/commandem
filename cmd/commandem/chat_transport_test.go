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
	"reflect"
	"runtime"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/chattransport"
	"github.com/spf13/cobra"
)

// Publisher controls exercise the actual shared publisher, including its
// file-backed byte verification and inode cleanup. Callback controls below
// exercise the real bridge and Unix protocol, not the cmdChat/provider adapter.
// The separate process fixture supplies that adapter acceptance boundary.
func bridgeDescriptorFixture(t *testing.T) (string, chattransport.Descriptor) {
	return bridgeDescriptorFixtureWithCleanup(t, nil)
}

func bridgeDescriptorFixtureWithCleanup(t *testing.T, confirmed *atomic.Bool) (string, chattransport.Descriptor) {
	t.Helper()
	dir, err := os.MkdirTemp("/tmp", "cb-meta-")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(dir, 0700); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if confirmed != nil && !confirmed.Load() {
			t.Errorf("runtime teardown unresolved; private fixture retained at %s", dir)
			return
		}
		if err := os.RemoveAll(dir); err != nil {
			t.Error(err)
		}
	})
	return dir, chattransport.Descriptor{
		SocketPath: filepath.Join(dir, "proxy.sock"), CredentialPath: filepath.Join(dir, "token"),
		Epoch: "metadata-fixture-epoch", Proxy: chattransport.Owner{PID: os.Getpid(), Birth: "metadata-only"},
		Scope: chattransport.Scope{Namespace: "fixture-ns", Project: "fixture-project", Tab: "fixture-tab",
			Provider: "claude", Account: "default", Home: "fixture-home", Privacy: "standard"},
	}
}

func bridgeReadEnvelope(path string) (chatTransportDescriptor, error) {
	var value chatTransportDescriptor
	data, err := os.ReadFile(path)
	if err != nil {
		return value, err
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	if err := dec.Decode(&value); err != nil {
		return value, err
	}
	var tail any
	if err := dec.Decode(&tail); err != io.EOF {
		return value, fmt.Errorf("descriptor contains incomplete/trailing JSON: %v", err)
	}
	if value.ProtocolVersion != chattransport.Version || value.Transport != chatTransportMode {
		return value, errors.New("wrong descriptor protocol envelope")
	}
	return value, nil
}

func bridgeAssertNoOwnedTemporary(t *testing.T, dir string) {
	t.Helper()
	matches, err := filepath.Glob(filepath.Join(dir, ".descriptor-*"))
	if err != nil || len(matches) != 0 {
		t.Fatalf("owned publication temporary files remain: %v, %v", matches, err)
	}
}

func TestChatTransportPublicationExposesOnlyCompletePrivateEnvelope(t *testing.T) {
	dir, descriptor := bridgeDescriptorFixture(t)
	fakeBearer := []byte("fixture-bearer-not-a-real-credential-359019")
	if err := os.WriteFile(descriptor.CredentialPath, fakeBearer, 0600); err != nil {
		t.Fatal(err)
	}
	called := false
	cleanup, err := publishChatTransportDescriptorWithControl(descriptor, chatTransportPublication{
		BeforeLink: func(tmp, final string) error {
			called = true
			if _, err := os.Lstat(final); !errors.Is(err, os.ErrNotExist) {
				return fmt.Errorf("final visible before exclusive atomic publication: %v", err)
			}
			info, err := os.Lstat(tmp)
			if err != nil || !info.Mode().IsRegular() || info.Mode().Perm() != 0600 {
				return fmt.Errorf("prepared file not private regular: %v", err)
			}
			value, err := bridgeReadEnvelope(tmp)
			if err != nil || !reflect.DeepEqual(value.Descriptor, descriptor) {
				return fmt.Errorf("prepared descriptor incomplete/different: %v", err)
			}
			return nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if !called {
		t.Fatal("actual before-link treatment was not delivered")
	}
	t.Cleanup(func() {
		if err := cleanup(); err != nil {
			t.Error(err)
		}
	})
	path := filepath.Join(dir, chatTransportDescriptorName)
	value, err := bridgeReadEnvelope(path)
	if err != nil || !reflect.DeepEqual(value.Descriptor, descriptor) {
		t.Fatalf("published descriptor not complete: %v", err)
	}
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() || info.Mode().Perm() != 0600 {
		t.Fatalf("published mode/type incorrect: %v", err)
	}
	encoded, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(encoded, fakeBearer) {
		t.Fatal("bearer payload serialized into discovery metadata")
	}
	bridgeAssertNoOwnedTemporary(t, dir)
}

func TestChatTransportPublicationRejectsPartialErrorAndSuccessWriters(t *testing.T) {
	for _, reportsError := range []bool{true, false} {
		t.Run(fmt.Sprintf("reports-error-%t", reportsError), func(t *testing.T) {
			dir, descriptor := bridgeDescriptorFixture(t)
			wrote := false
			cleanup, err := publishChatTransportDescriptorWithControl(descriptor, chatTransportPublication{
				Write: func(file *os.File, data []byte) error {
					wrote = true
					if _, err := file.Write(data[:len(data)/2]); err != nil {
						return err
					}
					if reportsError {
						return errors.New("controlled partial write")
					}
					return nil // cheater: completion must verify actual bytes, not this claim
				},
			})
			if !wrote {
				t.Fatal("actual writer treatment was not delivered")
			}
			if err == nil || cleanup != nil {
				t.Fatal("partial descriptor was accepted")
			}
			if _, err := os.Lstat(filepath.Join(dir, chatTransportDescriptorName)); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("failed publication exposed final: %v", err)
			}
			bridgeAssertNoOwnedTemporary(t, dir)
		})
	}
}

func TestChatTransportPublicationRefusesForeignMetadataAndRetainsReplacement(t *testing.T) {
	t.Run("preexisting", func(t *testing.T) {
		dir, descriptor := bridgeDescriptorFixture(t)
		path := filepath.Join(dir, chatTransportDescriptorName)
		original := []byte("foreign descriptor fixture\n")
		if err := os.WriteFile(path, original, 0600); err != nil {
			t.Fatal(err)
		}
		before, err := os.Lstat(path)
		if err != nil {
			t.Fatal(err)
		}
		cleanup, err := publishChatTransportDescriptor(descriptor)
		if err == nil || cleanup != nil {
			t.Fatal("foreign descriptor unexpectedly replaced")
		}
		after, statErr := os.Lstat(path)
		if statErr != nil {
			t.Fatal(statErr)
		}
		bytesAfter, readErr := os.ReadFile(path)
		if readErr != nil || !os.SameFile(before, after) || !bytes.Equal(bytesAfter, original) {
			t.Fatal("foreign inode/bytes changed")
		}
		bridgeAssertNoOwnedTemporary(t, dir)
	})
	t.Run("replacement", func(t *testing.T) {
		dir, descriptor := bridgeDescriptorFixture(t)
		cleanup, err := publishChatTransportDescriptor(descriptor)
		if err != nil {
			t.Fatal(err)
		}
		path := filepath.Join(dir, chatTransportDescriptorName)
		originalInfo, err := os.Lstat(path)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.Rename(path, filepath.Join(dir, "owned-original.json")); err != nil {
			t.Fatal(err)
		}
		replacement := []byte("new owner discovery fixture\n")
		if err := os.WriteFile(path, replacement, 0600); err != nil {
			t.Fatal(err)
		}
		before, err := os.Lstat(path)
		if err != nil {
			t.Fatal(err)
		}
		if os.SameFile(originalInfo, before) {
			t.Fatal("replacement did not deliver distinct-inode treatment")
		}
		if err := cleanup(); err == nil {
			t.Fatal("replacement cleanup claimed success")
		}
		after, err := os.Lstat(path)
		if err != nil {
			t.Fatal(err)
		}
		observed, err := os.ReadFile(path)
		if err != nil || !os.SameFile(before, after) || !bytes.Equal(observed, replacement) {
			t.Fatal("cleanup removed/replaced foreign discovery inode")
		}
		bridgeAssertNoOwnedTemporary(t, dir)
	})
}

func TestChatTransportPublicationRefusesChangedPreparedIdentity(t *testing.T) {
	dir, descriptor := bridgeDescriptorFixture(t)
	var replacementPath string
	replacement := []byte("foreign prepared replacement\n")
	cleanup, err := publishChatTransportDescriptorWithControl(descriptor, chatTransportPublication{
		BeforeLink: func(tmp, final string) error {
			replacementPath = tmp
			before, err := os.Lstat(tmp)
			if err != nil {
				return err
			}
			if err := os.Rename(tmp, filepath.Join(dir, "owned-prepared-shadow")); err != nil {
				return err
			}
			if err := os.WriteFile(tmp, replacement, 0600); err != nil {
				return err
			}
			after, err := os.Lstat(tmp)
			if err != nil {
				return err
			}
			if os.SameFile(before, after) {
				return errors.New("replacement did not deliver distinct-inode treatment")
			}
			return nil
		},
	})
	if err == nil || cleanup != nil {
		t.Fatal("replacement temporary identity accepted")
	}
	if _, err := os.Lstat(filepath.Join(dir, chatTransportDescriptorName)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("changed prepared identity became final: %v", err)
	}
	observed, err := os.ReadFile(replacementPath)
	if err != nil || !bytes.Equal(observed, replacement) {
		t.Fatal("cleanup removed foreign temporary replacement")
	}
}

func TestChatTransportFlagsReachActualChatLeaf(t *testing.T) {
	root := newRootCmd()
	chat, _, err := root.Find([]string{"chat"})
	if err != nil {
		t.Fatal(err)
	}
	if err := chat.Flags().Parse([]string{"--transport=unix-v1", "--transport-dir=/tmp/fixture-session", "--transport-tab=fixture-tab"}); err != nil {
		t.Fatal(err)
	}
	options, err := readChatTransportOptions(chat)
	if err != nil || options.Mode != chatTransportMode || options.Directory != "/tmp/fixture-session" || options.Tab != "fixture-tab" {
		t.Fatalf("actual chat flags not routed: %+v, %v", options, err)
	}
}

func bridgeCommand(t *testing.T, mode, directory string) *cobra.Command {
	t.Helper()
	command := &cobra.Command{Use: "fixture"}
	registerChatTransportFlags(command.Flags())
	if err := command.Flags().Set("transport", mode); err != nil {
		t.Fatal(err)
	}
	if mode != "stdio" {
		if err := command.Flags().Set("transport-dir", directory); err != nil {
			t.Fatal(err)
		}
		if err := command.Flags().Set("transport-tab", "fixture-tab"); err != nil {
			t.Fatal(err)
		}
	}
	return command
}

func TestChatTransportDefaultStdioPreservesStreamsAndTracksOwnerLoss(t *testing.T) {
	called := 0
	err := runChatWithTransport(context.Background(), bridgeCommand(t, "stdio", ""), chatTransportIdentity{},
		func(_ context.Context, input io.Reader, output io.Writer) error {
			called++
			pipe, ok := output.(*chatStdioOutput)
			if input != os.Stdin || !ok || pipe.writer != os.Stdout || pipe.ownerGone == nil {
				return errors.New("default stdio does not use the original streams through the owner-loss writer")
			}
			var captured bytes.Buffer
			pipe.writer = &captured
			if _, err := io.WriteString(pipe, "same bytes"); err != nil || captured.String() != "same bytes" {
				return fmt.Errorf("owner-loss writer changed healthy output: %v", err)
			}
			rd, wr, err := os.Pipe()
			if err != nil {
				return err
			}
			defer wr.Close()
			_ = rd.Close()
			pipe.writer = wr
			if _, err := io.WriteString(pipe, "closed"); !errors.Is(err, syscall.EPIPE) {
				return fmt.Errorf("closed pipe did not report EPIPE: %v", err)
			}
			select {
			case <-pipe.ownerGone:
			default:
				return errors.New("closed pipe did not record owner loss")
			}
			return nil
		})
	if err != nil || called != 1 {
		t.Fatalf("default stdio dispatch changed: calls=%d, %v", called, err)
	}
}

func TestChatTransportOptInRejectsPrivateModesBeforePublication(t *testing.T) {
	root := t.TempDir()
	t.Setenv("HOME", filepath.Join(root, "home"))
	t.Setenv("COMMANDEM_HOME", filepath.Join(root, "support", "commandem"))
	for _, privacy := range []string{"incognito", "strict"} {
		t.Run(privacy, func(t *testing.T) {
			dir, _ := bridgeDescriptorFixture(t)
			called := 0
			err := runChatWithTransport(context.Background(), bridgeCommand(t, chatTransportMode, dir),
				chatTransportIdentity{Provider: "claude", Privacy: privacy, WorkingDir: root, ProfileHome: root},
				func(context.Context, io.Reader, io.Writer) error { called++; return nil })
			if err == nil || called != 0 {
				t.Fatalf("private mode crossed provider boundary: %d, %v", called, err)
			}
			files, err := os.ReadDir(dir)
			if err != nil || len(files) != 0 {
				t.Fatalf("private mode published endpoint/metadata: %v", err)
			}
		})
	}
}

func TestChatTransportAccountAgentNormalizesOnlyOptInImplicitClaude(t *testing.T) {
	unix := bridgeCommand(t, chatTransportMode, "/tmp/fixture-session")
	stdio := bridgeCommand(t, "stdio", "")
	if got := chatTransportAccountAgent(unix, ""); got != "claude" {
		t.Fatalf("implicit opt-in Claude unresolved: %q", got)
	}
	if got := chatTransportAccountAgent(unix, "claude"); got != "claude" {
		t.Fatalf("explicit Claude changed: %q", got)
	}
	if got := chatTransportAccountAgent(stdio, ""); got != "" {
		t.Fatalf("stdio implicit resolution changed: %q", got)
	}
	for _, mode := range []*cobra.Command{unix, stdio} {
		for _, agent := range []string{"claude", "codex", "gemini"} {
			if got := chatTransportAccountAgent(mode, agent); got != agent {
				t.Fatalf("explicit account agent changed: %q -> %q", agent, got)
			}
		}
	}
}

func TestChatTransportScopeBindsProfileRuntimeAndInheritedHome(t *testing.T) {
	root := t.TempDir()
	home := filepath.Join(root, "home")
	if err := os.Mkdir(home, 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", home)
	t.Setenv("COMMANDEM_HOME", filepath.Join(root, "support", "commandem"))
	identity := chatTransportIdentity{Provider: "claude", Account: "default", Privacy: "standard", WorkingDir: root, ProfileHome: home}
	before, err := resolveChatTransportScope(identity, "fixture-tab")
	if err != nil {
		t.Fatal(err)
	}
	for _, field := range []string{"profile", "runtime", "inherited", "account"} {
		t.Run(field, func(t *testing.T) {
			changed := identity
			switch field {
			case "profile":
				changed.ProfileHome = filepath.Join(root, "different-profile")
			case "runtime":
				changed.RuntimeHome = home // inherited versus explicitly exported is distinct
			case "inherited":
				t.Setenv("HOME", filepath.Join(root, "different-inherited"))
			case "account":
				changed.Account = "fixture-secondary"
			}
			after, err := resolveChatTransportScope(changed, "fixture-tab")
			if err != nil {
				t.Fatal(err)
			}
			if reflect.DeepEqual(before, after) {
				t.Fatal("distinct selected namespace collapsed")
			}
		})
	}
	implicit := identity
	implicit.Provider = ""
	same, err := resolveChatTransportScope(implicit, "fixture-tab")
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(before, same) {
		t.Fatal("implicit and explicit Claude scope differ")
	}
}

func bridgePolicy() chatTransportPolicy {
	return chatTransportPolicy{InitialAttachTimeout: 3 * time.Second, FinalDrainTimeout: time.Millisecond,
		CallbackJoinTimeout: 3 * time.Second, Limits: chattransport.Limits{DetachedTTL: 3 * time.Second}}
}

func bridgeContext(t *testing.T) (context.Context, context.CancelFunc) {
	t.Helper()
	if runtime.GOOS != "darwin" {
		t.Skip("default authenticated endpoint identity currently requires Darwin; unvalidated here")
	}
	return context.WithTimeout(context.Background(), 12*time.Second)
}

func bridgeAwaitDescriptor(ctx context.Context, directory string) (chattransport.Descriptor, error) {
	path := filepath.Join(directory, chatTransportDescriptorName)
	ticker := time.NewTicker(10 * time.Millisecond)
	defer ticker.Stop()
	for {
		value, err := bridgeReadEnvelope(path)
		if err == nil {
			return value.Descriptor, nil
		}
		if !errors.Is(err, os.ErrNotExist) {
			return chattransport.Descriptor{}, err
		}
		select {
		case <-ctx.Done():
			return chattransport.Descriptor{}, ctx.Err()
		case <-ticker.C:
		}
	}
}

func bridgeSynchronize(ctx context.Context, client *chattransport.Client, info chattransport.AttachInfo) error {
	offset := info.Floor - 1
	for offset < info.Barrier {
		events, err := client.Events(ctx, offset, 64)
		if err != nil {
			return err
		}
		if len(events) == 0 {
			return errors.New("fixed attach barrier not delivered")
		}
		offset = events[len(events)-1].Sequence
	}
	return client.Synced(ctx, info.Barrier)
}

// No authenticated client is offered here: this proves collision refusal and
// zero provider invocation on that path, not the concurrent publication gate.
func TestChatTransportBridgeCollisionWithoutAttachDoesNotInvokeProvider(t *testing.T) {
	ctx, cancel := bridgeContext(t)
	defer cancel()
	dir, descriptor := bridgeDescriptorFixture(t)
	path := filepath.Join(dir, chatTransportDescriptorName)
	foreign := []byte("preexisting metadata\n")
	if err := os.WriteFile(path, foreign, 0600); err != nil {
		t.Fatal(err)
	}
	var calls atomic.Int32
	err := serveChatTransport(ctx, chatTransportOptions{Mode: chatTransportMode, Directory: dir, Tab: "fixture-tab"}, descriptor.Scope,
		func(context.Context, io.Reader, io.Writer) error { calls.Add(1); return nil }, bridgePolicy())
	if err == nil || calls.Load() != 0 {
		t.Fatalf("failure crossed publication gate: calls=%d, %v", calls.Load(), err)
	}
	observed, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(observed, foreign) {
		t.Fatal("failed bridge modified foreign descriptor")
	}
	bridgeAssertNoOwnedTemporary(t, dir)
}

func TestChatTransportBridgeDetachRetainsReaderAndStopJoinsCallback(t *testing.T) {
	ctx, cancel := bridgeContext(t)
	defer cancel()
	var joined atomic.Bool
	dir, descriptor := bridgeDescriptorFixtureWithCleanup(t, &joined)
	inputs := make(chan string, 4)
	callbackExited := make(chan struct{})
	result := make(chan error, 1)
	go func() {
		result <- serveChatTransport(ctx, chatTransportOptions{Mode: chatTransportMode, Directory: dir, Tab: "fixture-tab"}, descriptor.Scope,
			func(callbackCtx context.Context, input io.Reader, output io.Writer) error {
				defer close(callbackExited)
				scanner := bufio.NewScanner(input)
				for scanner.Scan() {
					inputs <- scanner.Text()
					if _, err := fmt.Fprintln(output, `{"event":"fixture-active"}`); err != nil {
						return err
					}
				}
				if callbackCtx.Err() != nil {
					return callbackCtx.Err()
				}
				return scanner.Err()
			}, bridgePolicy())
	}()
	t.Cleanup(func() {
		cancel()
		select {
		case err := <-result:
			select {
			case <-callbackExited:
				if err == nil || err == ctx.Err() {
					joined.Store(true)
				} else {
					t.Errorf("bridge result does not prove callback join: %v", err)
				}
			default:
				t.Error("actual callback-exit receipt absent; runtime fixture retained")
			}
		case <-time.After(4 * time.Second):
			t.Error("bridge callback/server join unresolved")
		}
	})
	published, err := bridgeAwaitDescriptor(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	a, info, err := chattransport.Dial(ctx, published, chattransport.AttachOptions{})
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	if err := bridgeSynchronize(ctx, a, info); err != nil {
		t.Fatal(err)
	}
	first := json.RawMessage(`{"text":"held-reader"}`)
	if _, err := a.Submit(ctx, 1, first); err != nil {
		t.Fatal(err)
	}
	select {
	case got := <-inputs:
		if got != string(first) {
			t.Fatalf("wrong actual input %q", got)
		}
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	if err := a.Close(); err != nil {
		t.Fatal(err)
	}
	select {
	case <-callbackExited:
		t.Fatal("detach closed stable callback Reader")
	default:
	}
	b, next, err := chattransport.Dial(ctx, published, chattransport.AttachOptions{ExpectedGeneration: info.Generation})
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	if err := bridgeSynchronize(ctx, b, next); err != nil {
		t.Fatal(err)
	}
	second := json.RawMessage(`{"text":"same-reader-probe"}`)
	if _, err := b.Submit(ctx, 2, second); err != nil {
		t.Fatal(err)
	}
	select {
	case got := <-inputs:
		if got != string(second) {
			t.Fatalf("wrong continued Reader input %q", got)
		}
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	if err := b.Stop(ctx); err != nil {
		t.Fatal(err)
	}
	select {
	case <-callbackExited:
	case <-ctx.Done():
		t.Fatal("Stop did not yield callback exit receipt")
	}
	select {
	case err := <-result:
		if err != nil {
			t.Fatal(err)
		}
		result <- nil
	case <-ctx.Done():
		t.Fatal("bridge join did not complete")
	}
}

func TestChatTransportEndpointReceiptDoesNotSubstituteTerminalDecision(t *testing.T) {
	ctx, cancel := bridgeContext(t)
	defer cancel()
	var callbackJoined atomic.Bool
	dir, descriptor := bridgeDescriptorFixtureWithCleanup(t, &callbackJoined)
	// A clean cooperative callback closes Done/CallbackDone while leaving the
	// endpoint available for final event drain. This is the differentiating
	// treatment: EndpointDone must remain open until actual Close operations.
	server, err := chattransport.NewServer(ctx, chattransport.Config{Directory: dir, Scope: descriptor.Scope,
		Session: func(context.Context, io.Reader, io.Writer) error { return nil },
		Limits:  chattransport.Limits{DetachedTTL: time.Minute}})
	if err != nil {
		callbackJoined.Store(true)
		t.Fatal(err)
	}
	t.Cleanup(func() {
		cancel()
		_ = server.Close()
		select {
		case <-server.CallbackDone():
			callbackJoined.Store(true)
		case <-time.After(3 * time.Second):
			t.Error("endpoint fixture callback join unresolved")
		}
	})
	client, info, err := chattransport.Dial(ctx, server.Descriptor(), chattransport.AttachOptions{})
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	if err := bridgeSynchronize(ctx, client, info); err != nil {
		t.Fatal(err)
	}
	select {
	case <-server.Done():
	case <-ctx.Done():
		t.Fatal("actual terminal decision missing")
	}
	select {
	case <-server.CallbackDone():
	case <-ctx.Done():
		t.Fatal("actual callback join missing")
	}
	select {
	case <-server.EndpointDone():
		t.Fatal("clean callback terminal decision was mislabeled endpoint closure")
	default:
	}
	if err := awaitChatTransportEndpoint(ctx, server, 25*time.Millisecond); err == nil {
		t.Fatal("terminal decision substituted for endpoint operations receipt")
	}
	if err := server.Close(); err != nil {
		t.Fatal(err)
	}
	select {
	case <-server.EndpointDone():
	case <-ctx.Done():
		t.Fatal("actual Close operations receipt missing")
	}
	if err := awaitChatTransportEndpoint(ctx, server, time.Second); err != nil {
		t.Fatal(err)
	}
	// No artifact-absence/serve-handler-join/Stop-ACK claim follows from this
	// receipt. Separate real Stop tests require actual Client.Stop response.
}
