package main

// `commandem node` -- the Outpost: the SAME binary run headless on hardware you
// own (a $5 VPS, a home server, a Mac mini in the closet) so agents keep working
// with the laptop closed, WITHOUT surrendering your code or chats to a cloud.
// It is the sovereign answer to "works when my Mac is asleep": your metal, your
// Claude subscription (CLAUDE_CODE_OAUTH_TOKEN), git remotes as the sync layer.
//
//	commandem node --repos owner/a,owner/b --token-file web.tok
//	COMMANDEM_NODE_REPOS="git@github.com:me/x.git me/y" commandem node --token-file web.tok
//
// What it does, in one process:
//  1. BOOTSTRAP: clone each configured repo into the workspace (or `git pull`
//     if present), scaffold a minimal commandem.toml if absent, and register it
//     -- git IS the sync layer, so agent work lands on branches you review from
//     anywhere.
//  2. SERVE: run `commandem web --allow-dispatch` in-process (the phone connects
//     directly to the always-on node -- no relay), plus the runner as a
//     supervised child so enqueued/conducted work actually executes here.
//
// v1 is deliberately STANDALONE: the node owns its runs; it does not sync state
// with your Mac fleet (that's a later merge). Every existing guardrail applies
// unchanged (denylist floor, worktree isolation, quota-gating, budget/turn caps,
// kill switch) -- an always-on host makes those MORE important, and they're
// already there.

import (
	"context"
	"errors"
	"fmt"
	"github.com/CommandemAI/commandem/internal/childenv"
	"github.com/CommandemAI/commandem/internal/policy"
	"net"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strings"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/spf13/cobra"
	"golang.org/x/sync/errgroup"

	"github.com/CommandemAI/commandem/internal/registry"
	"github.com/CommandemAI/commandem/internal/support"
)

// nodeDefaultListen keeps the node on this machine unless the owner widens it:
// the node serves plain HTTP with dispatch enabled, and its bearer token would
// cross the network in the clear.
const nodeDefaultListen = "127.0.0.1:7375"

// validateNodeListen refuses an address with no host or no port, so an empty
// --listen (or a bare ":7375") cannot silently mean every interface.
func validateNodeListen(listen string) error {
	host, port, err := net.SplitHostPort(strings.TrimSpace(listen))
	if err != nil {
		return fmt.Errorf("--listen %q is not host:port: %v", listen, err)
	}
	if host == "" || port == "" {
		return fmt.Errorf("--listen %q needs a host and a port (for example 127.0.0.1:7375)", listen)
	}
	return nil
}

// nodeListenNotice is the one stderr line the node prints once its listener is
// open. It judges ONLY the address really bound: the node cannot see how a
// container host publishes the port, so a wide bind says what the compose file
// claims, never as fact. published is what compose says it publishes
// (COMMANDEM_NODE_BIND and COMMANDEM_NODE_PORT passed into the container), or
// "" when unknown. Only --no-tls leaves a wide bind open to plain HTTP, and
// that is refused at startup unless a declared proxy fronts it.
func nodeListenNotice(bound, published string, nt nodeTransport) string {
	host, _, _ := net.SplitHostPort(bound)
	ip := net.ParseIP(host)
	claim := ""
	if published != "" {
		claim = " (compose says the port is published on " + published + "; the node cannot check that)"
	}
	if nt.noTLS {
		if remoteMCPLoopback(bound) || (ip != nil && isTailscaleIP(ip)) {
			return "commandem: node listening on " + bound + " over plain HTTP (--no-tls). Only this machine, Tailscale peers" +
				" and declared proxies are served; the 100.64.0.0/10 range is also used by some carrier networks."
		}
		return "commandem: warning: node is listening on " + bound + " over plain HTTP (--no-tls) behind a declared proxy" + claim +
			"; only the proxies named by --trusted-proxies, this machine and Tailscale peers are served. The port must not be reachable from anywhere else."
	}
	switch {
	case remoteMCPLoopback(bound):
		return "commandem: node listening on " + bound + " (this machine only; HTTPS, with plain HTTP allowed on this machine). " +
			"To reach it from another device, pass --listen <address>:7375 (compose: set COMMANDEM_NODE_BIND) and pair with https://, or run `tailscale serve` in front of it."
	case ip != nil && isTailscaleIP(ip):
		return "commandem: node listening on " + bound + " over HTTPS. Plain HTTP is accepted from Tailscale peers only " +
			"(the interface check is pending verification on Linux); the 100.64.0.0/10 range is also used by some carrier networks."
	}
	return "commandem: node listening on " + bound + " over HTTPS" + claim +
		"; plain HTTP is refused except from this machine, Tailscale peers and declared proxies. Pair with an https:// URL."
}

// nodePublished is the compose-side publish address told to the container, or "".
func nodePublished() string {
	bind := strings.TrimSpace(os.Getenv("COMMANDEM_NODE_BIND"))
	if bind == "" {
		return ""
	}
	if port := strings.TrimSpace(os.Getenv("COMMANDEM_NODE_PORT")); port != "" {
		return net.JoinHostPort(bind, port)
	}
	return bind
}

// runNodeServe serves the web listener and the runner until the parent ctx
// ends or one of them fails. A failure exits 1 so a supervisor restarts the
// node. The check is on the PARENT ctx: the errgroup's own context is always
// cancelled by the time Wait returns, so testing it hid every real failure.
func runNodeServe(ctx context.Context, srv *http.Server, ln net.Listener, nt nodeTransport, runner func(context.Context) error, swapped *atomic.Bool) int {
	g, gctx := errgroup.WithContext(ctx)
	// Web (in-process): the phone connects here directly.
	g.Go(func() error {
		<-gctx.Done()
		sc, c2 := context.WithTimeout(context.Background(), webShutdownTimeout(swapped))
		defer c2()
		return srv.Shutdown(sc)
	})
	g.Go(func() error {
		if err := serveNode(srv, ln, nt); err != nil && !errors.Is(err, http.ErrServerClosed) {
			return fmt.Errorf("web server: %w", err)
		}
		// Serving ended with no stop requested (the listener died): fail so a
		// supervisor restarts the node instead of leaving only the runner up.
		if gctx.Err() == nil {
			return errors.New("web server: the listener closed unexpectedly")
		}
		return nil
	})
	// Runner (supervised child): executes enqueued + conducted work on the node.
	g.Go(func() error { return runner(gctx) })

	fmt.Fprintln(os.Stderr, "commandem: Outpost node running. Connect a phone with `commandem pair` output that points here.")
	if err := g.Wait(); err != nil && ctx.Err() == nil {
		fmt.Fprintf(os.Stderr, "commandem: node error: %v\n", err)
		return 1
	}
	return 0
}

func cmdNode(cmd *cobra.Command, _ []string) int {
	// AUTHORIZATION PIN (release gate H2): freeze the owner's global policy as
	// it stands NOW, so a run cannot rewrite policy.toml mid-flight and lift
	// the hard floor on itself next turn. See policy.PinGlobal.
	policy.PinGlobal()

	reposFlag, _ := cmd.Flags().GetString("repos")
	workspace, _ := cmd.Flags().GetString("workspace")
	tokenFile, _ := cmd.Flags().GetString("token-file")
	listen, _ := cmd.Flags().GetString("listen")
	noServe, _ := cmd.Flags().GetBool("bootstrap-only")
	if err := validateNodeListen(listen); err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 2
	}
	nt, err := nodeTransportFromCmd(cmd)
	if err == nil {
		err = nt.validate(listen)
	}
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 2
	}

	// Token: --token-file wins, else COMMANDEM_WEB_TOKEN env (Docker-friendly).
	token := strings.TrimSpace(os.Getenv("COMMANDEM_WEB_TOKEN"))
	if tokenFile != "" {
		t, err := readControlToken(tokenFile)
		if err != nil {
			fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
			return 2
		}
		token = t
	}
	if !noServe {
		if err := validateWebToken(token, true); err != nil { // node always allows dispatch
			fmt.Fprintf(os.Stderr, "commandem: node needs a strong web token: %v\n"+
				"  set --token-file <path> or COMMANDEM_WEB_TOKEN (>= 32 chars).\n", err)
			return 2
		}
	}

	// Workspace: where repos are cloned. Explicit flag/env, else <supportdir>/workspace.
	if workspace == "" {
		workspace = strings.TrimSpace(os.Getenv("COMMANDEM_NODE_WORKSPACE"))
	}
	if workspace == "" {
		workspace = support.Path("workspace")
	}
	if workspace == "" {
		fmt.Fprintln(os.Stderr, "commandem: could not resolve a workspace dir (set --workspace or COMMANDEM_HOME).")
		return 1
	}
	if err := os.MkdirAll(workspace, 0o755); err != nil {
		fmt.Fprintf(os.Stderr, "commandem: create workspace %s: %v\n", workspace, err)
		return 1
	}

	// Auth reality check: unattended agent work needs the subscription token.
	warnIfNoClaudeAuth()
	// Date the OAuth token (once) so /api/health can warn before its silent
	// ~1-year expiry, and nudge now if it's already aging.
	recordClaudeToken(time.Now())
	warnIfTokenStale(time.Now())
	// An always-on box streaming your code to a provider that trains on it by
	// default is exactly what an operator deserves to be told, once, loudly.
	warnIfTrainedOn()

	repos := parseNodeRepos(reposFlag)
	if len(repos) == 0 {
		fmt.Fprintln(os.Stderr, "commandem: no repos configured. Pass --repos owner/a,owner/b or set COMMANDEM_NODE_REPOS.")
		if noServe {
			return 2
		}
		fmt.Fprintln(os.Stderr, "commandem: continuing to serve an empty node.")
	}
	bootstrapNodeRepos(workspace, repos)

	if noServe {
		fmt.Printf("commandem: node bootstrap complete (%d repo(s) in %s).\n", len(repos), workspace)
		return 0
	}

	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()

	// Binary-swap watchdog (roadmap Mission m-95821360): an Outpost node is
	// exactly as long-lived as the daemon/web verbs this was built for --
	// an operator who `git pull && go build`s on the node without
	// restarting it would otherwise keep serving the phone and running the
	// supervised runner on stale code indefinitely. Exiting cleanly relies
	// on the SAME operator-provided supervision this binary already
	// documents (systemd Restart=always, Docker restart policy, or a
	// manual relaunch) -- there is no launchd here, but the contract is
	// identical: self-exit, let something else bring the new binary up.
	// swapped grants the web subsystem's shutdown goroutine below the same
	// longer grace a binary swap gets everywhere else, so an in-flight
	// phone chat stream isn't cut off by this self-maintenance exit.
	var swapped atomic.Bool
	startBinaryWatch(ctx, cancel, "node", "", "", &swapped)

	binPath, err := os.Executable()
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: locate self: %v\n", err)
		return 1
	}
	httpSrv, err := buildWebServer(listen, token, binPath, 5*time.Second, true)
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 1
	}
	// Open the listener here so the notice reports the address really bound.
	ln, err := net.Listen("tcp", listen)
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: node listen on %s: %v\n", listen, err)
		return 1
	}
	fmt.Fprintln(os.Stderr, nodeListenNotice(ln.Addr().String(), nodePublished(), nt))

	return runNodeServe(ctx, httpSrv, ln, nt, func(c context.Context) error { return superviseRunner(c, binPath) }, &swapped)
}

// nodeRepo is one repo to host: a clone URL + the local dir name.
type nodeRepo struct {
	name string
	url  string
}

// parseNodeRepos reads the repos flag (falling back to COMMANDEM_NODE_REPOS).
// Entries are separated by comma/space/newline; each is either a full git URL,
// a `name=url` pair, or a GitHub `owner/repo` shorthand (-> https clone).
func parseNodeRepos(flag string) []nodeRepo {
	raw := flag
	if strings.TrimSpace(raw) == "" {
		raw = os.Getenv("COMMANDEM_NODE_REPOS")
	}
	fields := strings.FieldsFunc(raw, func(r rune) bool {
		return r == ',' || r == '\n' || r == ' ' || r == '\t'
	})
	var out []nodeRepo
	for _, f := range fields {
		f = strings.TrimSpace(f)
		if f == "" {
			continue
		}
		name, url := "", f
		if i := strings.Index(f, "="); i > 0 {
			name, url = f[:i], f[i+1:]
		}
		// owner/repo shorthand (no scheme, no @, exactly one slash) -> GitHub https.
		if !strings.Contains(url, "://") && !strings.Contains(url, "@") &&
			strings.Count(url, "/") == 1 {
			url = "https://github.com/" + url + ".git"
		}
		if name == "" {
			name = repoNameFromURL(url)
		}
		out = append(out, nodeRepo{name: name, url: url})
	}
	return out
}

func repoNameFromURL(url string) string {
	u := strings.TrimSuffix(url, ".git")
	u = strings.TrimSuffix(u, "/")
	if i := strings.LastIndexAny(u, "/:"); i >= 0 {
		u = u[i+1:]
	}
	if u == "" {
		u = "repo"
	}
	return u
}

// bootstrapNodeRepos clones (or pulls) each repo into the workspace and
// registers it. Failures are logged and skipped -- one bad repo never blocks
// the node from serving the others.
func bootstrapNodeRepos(workspace string, repos []nodeRepo) {
	for _, r := range repos {
		dir := filepath.Join(workspace, r.name)
		if _, err := os.Stat(filepath.Join(dir, ".git")); err == nil {
			if out, err := runGit(dir, "pull", "--ff-only"); err != nil {
				fmt.Fprintf(os.Stderr, "commandem: node: pull %s: %v\n%s\n", r.name, err, out)
			} else {
				fmt.Fprintf(os.Stderr, "commandem: node: updated %s\n", r.name)
			}
		} else {
			fmt.Fprintf(os.Stderr, "commandem: node: cloning %s...\n", r.name)
			if out, err := runGit(workspace, "clone", "--depth", "50", r.url, r.name); err != nil {
				fmt.Fprintf(os.Stderr, "commandem: node: clone %s failed: %v\n%s\n", r.name, err, out)
				continue
			}
		}
		if err := registerNodeRepo(r.name, dir); err != nil {
			fmt.Fprintf(os.Stderr, "commandem: node: register %s: %v\n", r.name, err)
		}
	}
}

// registerNodeRepo ensures the cloned repo has a manifest, then registers it so
// status/dispatch/runner see it. A repo the user hasn't authored a
// commandem.toml for still becomes a tracked (observe-only) project.
func registerNodeRepo(name, dir string) error {
	if registry.ManifestPath(dir) == "" {
		return errors.New("no support dir")
	}
	if _, err := os.Stat(registry.ManifestPath(dir)); err != nil {
		// Scaffold a minimal manifest (name + working_dir=".") like `init`.
		content := fmt.Sprintf("name = %q\nworking_dir = \".\"\n", name)
		if err := os.WriteFile(filepath.Join(dir, registry.ManifestName), []byte(content), 0o644); err != nil {
			return err
		}
	}
	cfg, err := registry.LoadManifest(dir)
	if err != nil {
		return err
	}
	_, err = registry.Register(cfg)
	return err
}

// superviseRunner runs `commandem runner --auto-execute` as a child, restarting
// it (with backoff) if it exits, until the context is cancelled. The runner
// keeps its own single-flight + quota-gating + kill-sentinel, so a plain
// subprocess is the clean seam.
func superviseRunner(ctx context.Context, binPath string) error {
	backoff := time.Second
	for attempt := 1; ctx.Err() == nil; attempt++ {
		cmd := exec.CommandContext(ctx, binPath, "runner", "--auto-execute")
		// Marks this child (and only this child) as running on a headless
		// node, not the Mac: agents.SignInFix reads it to swap the Mac-only
		// `--sign-in` remedy for `claude setup-token`, the actual node fix.
		cmd.Env = append(childenv.WithoutServerTokens(os.Environ()), "COMMANDEM_NODE_RUNNER=1")
		cmd.Stdout = os.Stderr
		cmd.Stderr = os.Stderr
		start := time.Now()
		// Keep launch failures distinct from a child that started and exited.
		// Run alone loses that distinction when its returned error is ignored.
		err := cmd.Start()
		launched := err == nil
		if launched {
			err = cmd.Wait()
		}
		if ctx.Err() != nil {
			return nil
		}
		// If it ran a while, reset backoff; if it's crash-looping, back off.
		if time.Since(start) > 30*time.Second {
			backoff = time.Second
		} else {
			backoff = minDuration(backoff*2, 60*time.Second)
		}
		switch {
		case !launched:
			fmt.Fprintf(os.Stderr, "commandem: node: runner launch failed (attempt %d, binary %q): %v; restarting in %s\n", attempt, binPath, err, backoff)
		case err != nil:
			fmt.Fprintf(os.Stderr, "commandem: node: runner exited (attempt %d, binary %q): %v; restarting in %s\n", attempt, binPath, err, backoff)
		default:
			fmt.Fprintf(os.Stderr, "commandem: node: runner exited cleanly (attempt %d, binary %q); restarting in %s\n", attempt, binPath, backoff)
		}
		select {
		case <-time.After(backoff):
		case <-ctx.Done():
			return nil
		}
	}
	return nil
}

func minDuration(a, b time.Duration) time.Duration {
	if a < b {
		return a
	}
	return b
}

// warnIfNoClaudeAuth surfaces the node's load-bearing dependency: unattended
// agent runs need the subscription token. It does not block (web + status work
// without it), it just tells the operator loudly.
func warnIfNoClaudeAuth() {
	if os.Getenv("CLAUDE_CODE_OAUTH_TOKEN") != "" || os.Getenv("ANTHROPIC_API_KEY") != "" {
		return
	}
	fmt.Fprintln(os.Stderr,
		"commandem: WARNING: no CLAUDE_CODE_OAUTH_TOKEN (or ANTHROPIC_API_KEY) set --\n"+
			"  agent runs will fail. Generate a long-lived subscription token on any\n"+
			"  machine with a browser: `claude setup-token`, then export\n"+
			"  CLAUDE_CODE_OAUTH_TOKEN on this node. Status + chat still work without it.")
}
