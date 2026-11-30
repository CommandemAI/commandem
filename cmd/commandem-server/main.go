// commandem-server is the standalone review-only intake service.
//
// PREVIEW. Local mode (the default) is loopback only, one owner, one source,
// one project, one workflow. Team mode (--mode team) is one organization's
// own deployment with organization sign-in and roles; see team.go.
// In both modes it stores signed feedback for review and never dispatches work.
package main

import (
	"bytes"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/CommandemAI/commandem/internal/workflowingress"
)

// binaryName is the single place the public name lives (the owner's naming
// question is open); the Makefile and docs use the same string.
const binaryName = "commandem-server"

const previewNotice = "PREVIEW: loopback only, one owner, one source, one project, one workflow; " +
	"stores feedback for review and never dispatches an agent. Not for production."

func main() {
	err := run(os.Args[1:], os.Stderr)
	if errors.Is(err, flag.ErrHelp) {
		return
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, binaryName+":", err)
		os.Exit(1)
	}
}

func run(args []string, stderr io.Writer) error {
	if len(args) > 0 && (args[0] == "backup" || args[0] == "restore") {
		return runArchive(args[0], args[1:], stderr)
	}
	if len(args) > 0 && args[0] == "account" {
		if len(args) < 2 || (args[1] != "-h" && args[1] != "-help" && args[1] != "--help") {
			announceMode(stderr, "account")
		}
		ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
		defer stop()
		return runAccount(ctx, args[1:], stderr, func(addr net.Addr) { fmt.Fprintln(stderr, accountStartupLine(addr)) })
	}
	fs := flag.NewFlagSet(binaryName, flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.Usage = func() {
		fmt.Fprintf(stderr, "%s (PREVIEW)\n\n%s\n\n%s\n\nUsage: %s [flags]\n       %s account [flags]   (the optional Commandem account service; see account --help)\n       %s backup --data-dir DIR --out FILE\n       %s restore --in FILE --data-dir DIR\n\n",
			binaryName, previewNotice, teamNotice, binaryName, binaryName, binaryName, binaryName)
		fs.PrintDefaults()
	}
	mode := fs.String("mode", "local", "local (loopback, single owner) or team (one organization's own deployment)")
	team := teamFlags(fs)
	listen := fs.String("listen", "127.0.0.1:7380", "address to listen on (local mode: loopback only; team mode: required)")
	secretFile := fs.String("secret-file", "", "private file containing the source HMAC key")
	operatorTokenFile := fs.String("operator-token-file", "", "private file containing a separate bearer token for listing pending reviews")
	var config workflowingress.Config
	fs.StringVar(&config.Dir, "state", "", "private directory for pending review records")
	fs.StringVar(&config.Source, "source", "", "authenticated event source")
	fs.StringVar(&config.Project, "project", "", "fixed project binding")
	fs.StringVar(&config.Workflow, "workflow", "", "fixed workflow revision")
	fs.IntVar(&config.RateLimit, "rate-limit", 0, "accepted events per minute for the source key (0 = 60)")
	fs.IntVar(&config.MaxRecords, "max-records", 0, "most stored records before intake refuses with 507 (0 = 5000)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	set := map[string]bool{}
	fs.Visit(func(f *flag.Flag) { set[f.Name] = true })
	if !set["mode"] {
		if fromEnv := os.Getenv(envPrefix + "MODE"); fromEnv != "" {
			*mode = fromEnv
		}
	}
	switch *mode {
	case "local", "team":
		announceMode(stderr, *mode)
	}
	switch *mode {
	case "local":
		// Local mode is the preview exactly as it shipped. A team flag here is
		// a mistake worth stopping for, not something to ignore.
		for _, name := range teamOnlyFlags {
			if set[name] {
				return fmt.Errorf("--%s needs --mode team", name)
			}
		}
		return serve(*listen, *secretFile, *operatorTokenFile, config)
	case "team":
		if err := applyEnv(fs, set); err != nil {
			return err
		}
		if set["state"] || set["operator-token-file"] {
			return errors.New("team mode stores records under --data-dir and lists reviews by signed-in role; --state and --operator-token-file are local mode only")
		}
		team.listen, team.sourceKeyFile, team.ingress = *listen, *secretFile, config
		if !set["listen"] {
			team.listen = ""
		}
		ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
		defer stop()
		return serveTeam(ctx, *team, func(addr net.Addr) { fmt.Fprintln(os.Stderr, teamStartupLine(addr, team.behindProxy)) })
	}
	return fmt.Errorf("unknown --mode %q: use local or team", *mode)
}

// announceMode names the active mode on stderr before anything is served, so
// an operator who selected it with COMMANDEM_SERVER_MODE sees it too. Team and
// account mode face a network and are under review: say so in one line.
func announceMode(w io.Writer, mode string) {
	fmt.Fprintf(w, "%s: mode: %s (PREVIEW)\n", binaryName, mode)
	if mode != "local" {
		fmt.Fprintf(w, "%s: %s mode is a network-facing PREVIEW under security review; do not rely on it for production\n", binaryName, mode)
	}
}

func startupLine(addr net.Addr) string {
	return fmt.Sprintf("%s PREVIEW listening on %s (loopback only; not for production)", binaryName, addr)
}

func serve(address, keyPath, operatorTokenPath string, config workflowingress.Config) error {
	host, _, err := net.SplitHostPort(address)
	if err != nil || !net.ParseIP(host).IsLoopback() {
		return fmt.Errorf("refusing to listen on %q: %s is a PREVIEW and binds a loopback IP and port only (reach it through a tailnet front)", address, binaryName)
	}
	config.Secret, err = readSecretFile(keyPath)
	if err != nil {
		return fmt.Errorf("source key: %w", err)
	}
	if operatorTokenPath != "" {
		config.OperatorToken, err = readSecretFile(operatorTokenPath)
		if err != nil {
			return fmt.Errorf("operator token: %w", err)
		}
		if len(config.OperatorToken) == 0 {
			return errors.New("operator token file is empty")
		}
	}
	handler, err := workflowingress.New(config)
	if err != nil {
		return err
	}

	server := &http.Server{
		Handler: handler, ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 10 * time.Second,
		WriteTimeout: 15 * time.Second, IdleTimeout: 30 * time.Second,
	}
	listener, err := net.Listen("tcp", address)
	if err != nil {
		return err
	}
	defer listener.Close()
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	done := make(chan error, 1)
	go func() { done <- server.Serve(listener) }()
	fmt.Fprintln(os.Stderr, startupLine(listener.Addr()))
	select {
	case err := <-done:
		return err
	case <-ctx.Done():
		deadline, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		return server.Shutdown(deadline)
	}
}

func readSecretFile(path string) ([]byte, error) {
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0o077 != 0 || info.Size() > 4096 {
		return nil, errors.New("secret file must be a private regular file of at most 4096 bytes")
	}
	key, err := os.ReadFile(path)
	if err != nil {
		return nil, errors.New("could not read the secret file")
	}
	return bytes.TrimSpace(key), nil
}
