package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"
	"unicode/utf8"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"

	"github.com/CommandemAI/commandem/internal/agentaccount"
	"github.com/CommandemAI/commandem/internal/agents"
	"github.com/CommandemAI/commandem/internal/chattransport"
	"github.com/CommandemAI/commandem/internal/support"
)

const chatTransportMode = "unix-v1"
const chatTransportDescriptorName = "descriptor.json"

// These flags are explicit capability negotiation: an older binary rejects
// --transport instead of silently keeping a provider on stdio. This adapter
// does not enable desktop adoption or change the default stdio lifecycle.
func registerChatTransportFlags(fs *pflag.FlagSet) {
	fs.String("transport", "stdio", "Chat I/O: stdio or unix-v1 (opt-in local transport; desktop adoption is not enabled).")
	fs.String("transport-dir", "", "With --transport unix-v1: private session directory for the socket and descriptor.json (the transport writes no disk transcript).")
	fs.String("transport-tab", "", "With --transport unix-v1: stable opaque tab identity, required for authenticated session scope.")
	// --transport-attach is the CLIENT half of unix-v1: a thin bridge that
	// dials an ALREADY-RUNNING host's socket (published at --transport-dir)
	// and shuttles stdin/stdout through chattransport's Events/Submit/Ack
	// RPCs, exactly as if this process's own stdio were the provider's --
	// so a desktop caller gets the SAME NDJSON contract it already speaks
	// to plain stdio chat, whether this is the FIRST owner (generation 0)
	// or a RECONNECTING one after a prior owner died (see docs/design-
	// chat-survive-app-recovery.md, "Swift follow-up"). This process never
	// runs the provider itself; it owns no claude/codex/gemini logic.
	fs.Bool("transport-attach", false, "With --transport unix-v1: attach as a CLIENT to an existing host's socket instead of hosting one (bridges stdio over chattransport RPCs).")
	fs.Uint64("transport-generation", 0, "With --transport-attach: the ExpectedGeneration to attach with (0 for a session's first-ever owner).")
	fs.Uint64("transport-offset", 0, "With --transport-attach: the journal offset to resume replay from (0 to replay everything still retained).")
	fs.String("transport-consumer", "", "With --transport-attach: checkpoint-v1 uses explicit durable-consumer frames and acknowledgments; empty preserves the legacy bridge.")
}

// The owning app may close its reader while a provider is still working.
// Keep Go alive on fd1/fd2 EPIPE through command exit and journal flush.
func protectChatTransportSignals() func() {
	closedPipe := make(chan os.Signal, 1)
	signal.Notify(closedPipe, syscall.SIGPIPE)
	return func() { signal.Stop(closedPipe) }
}

type chatStdioOutput struct {
	writer    io.Writer
	ownerGone chan struct{}
	once      sync.Once
}

func (out *chatStdioOutput) Write(p []byte) (int, error) {
	select {
	case <-out.ownerGone:
		return 0, syscall.EPIPE
	default:
	}
	n, err := out.writer.Write(p)
	if errors.Is(err, syscall.EPIPE) {
		out.once.Do(func() { close(out.ownerGone) })
	}
	return n, err
}

// cmdChat's empty effective provider already dispatches to Claude. Resolve
// its account identity in unix-v1 before scope publication, without changing
// the established empty-agent stdio path or exporting an inherited home.
func chatTransportAccountAgent(cmd *cobra.Command, effective string) string {
	if effective != "" || cmd.Flags().Lookup("transport") == nil {
		return effective
	}
	mode, err := cmd.Flags().GetString("transport")
	if err == nil && mode == chatTransportMode {
		return "claude"
	}
	return effective
}

type chatTransportOptions struct{ Mode, Directory, Tab string }
type chatTransportIdentity struct {
	Provider, Account, WorkingDir, ProfileHome, RuntimeHome, Privacy string
	Incognito                                                        bool
}
type chatTransportPolicy struct {
	Limits                                                       chattransport.Limits
	InitialAttachTimeout, FinalDrainTimeout, CallbackJoinTimeout time.Duration
}
type chatTransportDescriptor struct {
	ProtocolVersion int                      `json:"protocol_version"`
	Transport       string                   `json:"transport"`
	Descriptor      chattransport.Descriptor `json:"descriptor"`
}

func readChatTransportOptions(cmd *cobra.Command) (chatTransportOptions, error) {
	options := chatTransportOptions{Mode: "stdio"}
	if cmd.Flags().Lookup("transport-consumer") != nil {
		consumer, _ := cmd.Flags().GetString("transport-consumer")
		if consumer != "" {
			return options, errors.New("--transport-consumer requires --transport unix-v1 --transport-attach")
		}
	}
	values := []struct {
		name  string
		value *string
	}{
		{"transport", &options.Mode}, {"transport-dir", &options.Directory}, {"transport-tab", &options.Tab},
	}
	for _, flag := range values {
		// Existing direct cmdChat fixtures can omit new flags and retain stdio.
		if cmd.Flags().Lookup(flag.name) == nil {
			continue
		}
		value, err := cmd.Flags().GetString(flag.name)
		if err != nil {
			return options, err
		}
		*flag.value = value
	}
	if options.Mode == "stdio" {
		if options.Directory != "" || options.Tab != "" {
			return options, errors.New("--transport-dir and --transport-tab require --transport unix-v1")
		}
		return options, nil
	}
	if options.Mode != chatTransportMode {
		return options, errors.New("--transport must be stdio or unix-v1")
	}
	if !filepath.IsAbs(options.Directory) || strings.TrimSpace(options.Tab) == "" || len(options.Tab) > 256 || !utf8.ValidString(options.Tab) {
		return options, errors.New("unix-v1 requires an absolute --transport-dir and nonempty --transport-tab of at most 256 UTF-8 bytes")
	}
	options.Directory = filepath.Clean(options.Directory)
	return options, nil
}

func runChatWithTransport(ctx context.Context, cmd *cobra.Command, identity chatTransportIdentity,
	run func(context.Context, io.Reader, io.Writer) error) error {
	options, err := readChatTransportOptions(cmd)
	if err != nil {
		return err
	}
	declareChatInputSeam(options.Mode, chatStdinIsTerminal())
	if options.Mode == "stdio" {
		output := &chatStdioOutput{writer: os.Stdout, ownerGone: make(chan struct{})}
		return run(agents.WithStdioOwnerGone(ctx, output.ownerGone), os.Stdin, output)
	}
	scope, err := resolveChatTransportScope(identity, options.Tab)
	if err != nil {
		return err
	}
	return serveChatTransport(ctx, options, scope, run, chatTransportPolicy{})
}

func chatTransportPath(value string) (string, error) {
	if !filepath.IsAbs(value) {
		return "", errors.New("chat transport requires resolved absolute identity paths")
	}
	value = filepath.Clean(value)
	// Resolve the existing ancestor even when the selected vendor directory
	// does not exist yet. Its later creation must not change account scope
	// merely because a parent was already selected through a symlink.
	var missing []string
	for anchor := value; ; {
		_, err := os.Lstat(anchor)
		if err == nil {
			resolved, err := filepath.EvalSymlinks(anchor)
			if err != nil {
				return "", err // Existing dangling links are unresolved identities.
			}
			for index := len(missing) - 1; index >= 0; index-- {
				resolved = filepath.Join(resolved, missing[index])
			}
			return resolved, nil
		}
		if !errors.Is(err, os.ErrNotExist) {
			return "", err
		}
		parent := filepath.Dir(anchor)
		if parent == anchor {
			return "", err
		}
		missing = append(missing, filepath.Base(anchor))
		anchor = parent
	}
}

func chatTransportScopeHash(value any) (string, error) {
	encoded, err := json.Marshal(value)
	if err != nil {
		return "", err
	}
	digest := sha256.Sum256(encoded)
	return hex.EncodeToString(digest[:]), nil
}

func resolveChatTransportScope(identity chatTransportIdentity, tab string) (chattransport.Scope, error) {
	provider := identity.Provider
	if provider == "" {
		provider = "claude"
	}
	if provider != "claude" && provider != "codex" && provider != "gemini" {
		return chattransport.Scope{}, errors.New("unix-v1 currently supports Claude, Codex, and Gemini account-home identities")
	}
	if identity.Privacy != "standard" && identity.Privacy != "incognito" && identity.Privacy != "strict" {
		return chattransport.Scope{}, errors.New("chat transport requires a resolved Privacy mode")
	}
	// Private stdio sessions retain their existing provider behavior. This
	// opt-in transport does not choose a private-mode replay retention policy.
	if identity.Privacy != "standard" || identity.Incognito {
		return chattransport.Scope{}, errors.New("unix-v1 currently requires standard Privacy; private-mode reconnect retention is not implemented")
	}
	account := identity.Account
	if account == "" {
		account = agentaccount.DefaultName
	}
	namespace, err := chatTransportPath(support.Dir())
	if err != nil {
		return chattransport.Scope{}, err
	}
	project, err := chatTransportPath(identity.WorkingDir)
	if err != nil {
		return chattransport.Scope{}, err
	}
	profileHome, err := chatTransportPath(identity.ProfileHome)
	if err != nil {
		return chattransport.Scope{}, err
	}
	inheritedHome, err := os.UserHomeDir()
	if err != nil {
		return chattransport.Scope{}, err
	}
	inheritedHome, err = chatTransportPath(inheritedHome)
	if err != nil {
		return chattransport.Scope{}, err
	}
	runtimeHome := identity.RuntimeHome
	if runtimeHome != "" {
		runtimeHome, err = chatTransportPath(runtimeHome)
		if err != nil {
			return chattransport.Scope{}, err
		}
	}
	// An empty RuntimeHome means the provider environment remains inherited.
	// Hash that distinction with the actual inherited HOME and resolved account
	// root; exporting a default Claude home is a different auth namespace.
	home, err := chatTransportScopeHash(struct {
		ProfileHome, RuntimeHome, InheritedHome string
		RuntimeOverride                         bool
	}{profileHome, runtimeHome, inheritedHome, identity.RuntimeHome != ""})
	if err != nil {
		return chattransport.Scope{}, err
	}
	namespace, err = chatTransportScopeHash(namespace)
	if err != nil {
		return chattransport.Scope{}, err
	}
	project, err = chatTransportScopeHash(project)
	if err != nil {
		return chattransport.Scope{}, err
	}
	return chattransport.Scope{Namespace: namespace, Project: project, Tab: tab,
		Provider: provider, Account: account, Home: home, Privacy: identity.Privacy}, nil
}

// These trusted source-control hooks are never configurable over the wire or
// CLI. Defaults execute the same publisher with real file I/O and no observer.
type chatTransportPublication struct {
	Write      func(*os.File, []byte) error
	BeforeLink func(temporaryPath, finalPath string) error
}

func removeOwnedChatTransportDescriptor(path string, expected os.FileInfo) error {
	current, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if !os.SameFile(expected, current) {
		return errors.New("chat transport descriptor identity changed; replacement retained")
	}
	return os.Remove(path)
}

func publishChatTransportDescriptor(descriptor chattransport.Descriptor) (func() error, error) {
	return publishChatTransportDescriptorWithControl(descriptor, chatTransportPublication{})
}

// Only a complete, synced, closed file becomes discoverable as descriptor.json.
// Link is exclusive and atomic: an existing foreign descriptor is never
// replaced. Both temporary and published cleanup recheck their exact inode.
// The transport does not rewrite this metadata or serialize bearer bytes.
func publishChatTransportDescriptorWithControl(descriptor chattransport.Descriptor, control chatTransportPublication) (func() error, error) {
	directory := filepath.Dir(descriptor.SocketPath)
	before, err := os.Lstat(directory)
	if err != nil {
		return nil, err
	}
	if !before.IsDir() || before.Mode().Perm() != 0o700 {
		return nil, errors.New("chat transport descriptor parent is not private")
	}
	encoded, err := json.Marshal(chatTransportDescriptor{chattransport.Version, chatTransportMode, descriptor})
	if err != nil {
		return nil, err
	}
	finalPath := filepath.Join(directory, chatTransportDescriptorName)
	if _, err := os.Lstat(finalPath); err == nil || !errors.Is(err, os.ErrNotExist) {
		return nil, errors.New("chat transport descriptor already exists or its identity is unresolved")
	}
	file, err := os.CreateTemp(directory, ".descriptor-*")
	if err != nil {
		return nil, err
	}
	defer file.Close()
	temporaryPath := file.Name()
	info, err := file.Stat()
	if err != nil {
		return nil, fmt.Errorf("descriptor identity lookup failed; metadata cleanup unresolved: %w", err)
	}
	cleanupTemp := func() error { return removeOwnedChatTransportDescriptor(temporaryPath, info) }
	fail := func(cause error) (func() error, error) { return nil, errors.Join(cause, cleanupTemp()) }
	if control.Write == nil {
		control.Write = func(output *os.File, data []byte) error {
			_, err := output.Write(data)
			return err
		}
	}
	expected := append(encoded, '\n')
	if err = file.Chmod(0o600); err == nil {
		err = control.Write(file, expected)
	}
	if err == nil {
		err = file.Sync()
	}
	closeErr := file.Close()
	if err == nil {
		err = closeErr
	}
	if err != nil {
		return fail(err)
	}
	checkDirectory := func() error {
		after, err := os.Lstat(directory)
		if err != nil {
			return err
		}
		if !os.SameFile(before, after) || !after.IsDir() || after.Mode().Perm() != 0o700 {
			return errors.New("chat transport descriptor directory changed during publication")
		}
		return nil
	}
	if control.BeforeLink != nil {
		if err = control.BeforeLink(temporaryPath, finalPath); err != nil {
			return fail(err)
		}
	}
	prepared, err := os.Lstat(temporaryPath)
	if err != nil {
		return fail(err)
	}
	if !os.SameFile(info, prepared) || !prepared.Mode().IsRegular() || prepared.Mode().Perm() != 0o600 {
		return fail(errors.New("chat transport prepared descriptor identity changed"))
	}
	// Verify the complete prepared bytes through a file descriptor bound to
	// the created inode; a partial/no-error source control cannot publish JSON.
	verification, err := os.Open(temporaryPath)
	if err != nil {
		return fail(err)
	}
	verifiedInfo, err := verification.Stat()
	if err == nil && (!os.SameFile(info, verifiedInfo) || verifiedInfo.Size() != int64(len(expected))) {
		err = errors.New("chat transport prepared descriptor length or identity changed")
	}
	var observed []byte
	if err == nil {
		observed, err = io.ReadAll(io.LimitReader(verification, int64(len(expected))+1))
	}
	verifyCloseErr := verification.Close()
	if err == nil {
		err = verifyCloseErr
	}
	if err == nil && !bytes.Equal(expected, observed) {
		err = errors.New("chat transport prepared descriptor bytes are incomplete or changed")
	}
	if err != nil {
		return fail(err)
	}
	if err = checkDirectory(); err != nil {
		return fail(err)
	}
	if err = os.Link(temporaryPath, finalPath); err != nil {
		return fail(err)
	}
	cleanup := func() error { return removeOwnedChatTransportDescriptor(finalPath, info) }
	failPublished := func(cause error) (func() error, error) {
		return nil, errors.Join(cause, cleanup(), cleanupTemp())
	}
	published, err := os.Lstat(finalPath)
	if err != nil {
		return failPublished(err)
	}
	if !os.SameFile(info, published) || !published.Mode().IsRegular() || published.Mode().Perm() != 0o600 {
		return failPublished(errors.New("chat transport published descriptor identity changed"))
	}
	if err = checkDirectory(); err != nil {
		return failPublished(err)
	}
	if err = cleanupTemp(); err != nil {
		return failPublished(err)
	}
	return cleanup, nil
}

func awaitChatTransportCallback(server *chattransport.Server, timeout time.Duration) error {
	timer := time.NewTimer(timeout)
	defer timer.Stop()
	select {
	case <-server.CallbackDone():
		return nil
	case <-timer.C:
		return fmt.Errorf("chat transport callback exit was not observed within %s; provider cleanup remains unresolved", timeout)
	}
}

// The kernel commits Stop before sending its reply. Only EndpointDone
// distinguishes that terminal decision from the handler's reply/Close ordering.
// A bounded timeout is unresolved, not proof that Stop was acknowledged.
func awaitChatTransportEndpoint(ctx context.Context, server *chattransport.Server, timeout time.Duration) error {
	timer := time.NewTimer(timeout)
	defer timer.Stop()
	select {
	case <-server.EndpointDone():
		return nil
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return fmt.Errorf("chat transport endpoint closure operations were not observed within %s; Stop outcome remains unresolved", timeout)
	}
}

func serveChatTransport(ctx context.Context, options chatTransportOptions, scope chattransport.Scope,
	run func(context.Context, io.Reader, io.Writer) error, policy chatTransportPolicy) error {
	if policy.InitialAttachTimeout == 0 {
		policy.InitialAttachTimeout = 2 * time.Minute
	}
	if policy.FinalDrainTimeout == 0 {
		policy.FinalDrainTimeout = 2 * time.Minute
	}
	if policy.CallbackJoinTimeout == 0 {
		policy.CallbackJoinTimeout = 10 * time.Second
	}
	if policy.InitialAttachTimeout <= 0 || policy.InitialAttachTimeout > 2*time.Minute || policy.FinalDrainTimeout < 0 || policy.FinalDrainTimeout > 2*time.Minute || policy.CallbackJoinTimeout <= 0 || policy.CallbackJoinTimeout > 30*time.Second {
		return errors.New("chat transport lifecycle bounds are invalid")
	}
	published := make(chan struct{})
	callbackStarted := make(chan struct{})
	server, err := chattransport.NewServer(ctx, chattransport.Config{Directory: options.Directory, Scope: scope,
		Limits: policy.Limits, Session: func(sessionCtx context.Context, input io.Reader, output io.Writer) error {
			close(callbackStarted) // the package registers and starts this callback once
			select {
			case <-published:
			case <-sessionCtx.Done():
				return sessionCtx.Err()
			}
			if sessionCtx.Err() != nil {
				return sessionCtx.Err()
			}
			// Not local stdio: no attached client may declare owner text.
			filtered := nonStdioAuthorship(input)
			defer filtered.Close()
			return run(sessionCtx, filtered, output)
		}})
	if err != nil {
		return err
	}
	defer server.Close()
	cleanup, err := publishChatTransportDescriptor(server.Descriptor())
	if err != nil {
		server.Close()
		joinErr := awaitChatTransportCallback(server, policy.CallbackJoinTimeout)
		if joinErr != nil {
			fmt.Fprintln(os.Stderr, "commandem:", joinErr)
		}
		return errors.Join(fmt.Errorf("chat transport descriptor publication: %w", err), joinErr)
	}
	defer func() {
		if cleanupErr := cleanup(); cleanupErr != nil {
			fmt.Fprintf(os.Stderr, "commandem: chat transport metadata cleanup unresolved: %v\n", cleanupErr)
		}
	}()
	close(published)
	// DetachedTTL begins only after a lease detaches. Bound the initial wait
	// separately so a proxy whose launcher dies before the first Attach does
	// not retain an unauthenticated endpoint forever.
	initialTimer := time.NewTimer(policy.InitialAttachTimeout)
	select {
	case <-ctx.Done():
	case <-server.Done():
	case <-callbackStarted:
	case <-initialTimer.C:
		select {
		case <-callbackStarted:
		default:
			server.Close()
			joinErr := awaitChatTransportCallback(server, policy.CallbackJoinTimeout)
			if joinErr != nil {
				fmt.Fprintln(os.Stderr, "commandem:", joinErr)
			}
			return errors.Join(fmt.Errorf("initial transport callback start was not observed within %s", policy.InitialAttachTimeout), joinErr)
		}
	}
	initialTimer.Stop()
	// Client stdin/EOF is not read in this mode. Only the retained session
	// Reader reaches the existing provider adapter; a socket loss ends a lease.
	select {
	case <-ctx.Done():
	case <-server.Done():
	}
	terminalErr := server.Err()
	var endpointErr error
	var stopped *chattransport.ProtocolError
	if ctx.Err() == nil && errors.As(terminalErr, &stopped) && stopped.Code == chattransport.ErrStopped {
		requestBound := policy.Limits.RequestTimeout
		if requestBound == 0 {
			requestBound = chattransport.DefaultLimits().RequestTimeout
		}
		// Give the kernel's already committed Stop its bounded reply attempt
		// followed by owned Close. No sleep or callback exit stands in for it.
		endpointErr = awaitChatTransportEndpoint(ctx, server, requestBound+time.Second)
		if endpointErr != nil && ctx.Err() == nil {
			fmt.Fprintln(os.Stderr, "commandem:", endpointErr)
		}
	}
	if terminalErr == nil && ctx.Err() == nil {
		// Done is not endpoint closure. A successful provider callback gets a
		// separate absolute, finite final-journal drain window. Detached TTL
		// may close the endpoint earlier; no guessed file/EOF probe authorizes
		// a join or extends this window. Explicit parent signals end it early.
		timer := time.NewTimer(policy.FinalDrainTimeout)
		select {
		case <-ctx.Done():
		case <-server.EndpointDone():
		case <-timer.C:
		}
		timer.Stop()
	}
	server.Close()
	if joinErr := awaitChatTransportCallback(server, policy.CallbackJoinTimeout); joinErr != nil {
		// cmdChat suppresses cancellation errors after an explicit signal, so
		// emit this concrete unresolved cleanup outcome before returning it.
		fmt.Fprintln(os.Stderr, "commandem:", joinErr)
		return errors.Join(terminalErr, endpointErr, joinErr)
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if endpointErr != nil {
		return errors.Join(terminalErr, endpointErr)
	}
	var protocolErr *chattransport.ProtocolError
	if errors.As(terminalErr, &protocolErr) && protocolErr.Code == chattransport.ErrStopped {
		return nil
	}
	return terminalErr
}
