// commandem-server is the standalone review-only intake service.
//
// PREVIEW: loopback only, one owner, one source, one project, one workflow.
// It stores signed feedback for the owner to review and never dispatches work.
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
	fs := flag.NewFlagSet(binaryName, flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.Usage = func() {
		fmt.Fprintf(stderr, "%s (PREVIEW)\n\n%s\n\nUsage: %s [flags]\n\n", binaryName, previewNotice, binaryName)
		fs.PrintDefaults()
	}
	listen := fs.String("listen", "127.0.0.1:7380", "loopback address to listen on (non-loopback is refused)")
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
	return serve(*listen, *secretFile, *operatorTokenFile, config)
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
