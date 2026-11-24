// commandem-workflow-gateway is the standalone review-only ingress pilot.
package main

import (
	"bytes"
	"context"
	"errors"
	"flag"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/CommandemAI/commandem/internal/workflowingress"
)

func main() {
	listen := flag.String("listen", "127.0.0.1:7380", "loopback address to listen on")
	secretFile := flag.String("secret-file", "", "private file containing the source HMAC key")
	operatorTokenFile := flag.String("operator-token-file", "", "private file containing a separate bearer token for listing pending reviews")
	var config workflowingress.Config
	flag.StringVar(&config.Dir, "state", "", "private directory for pending review records")
	flag.StringVar(&config.Source, "source", "", "authenticated event source")
	flag.StringVar(&config.Project, "project", "", "fixed project binding")
	flag.StringVar(&config.Workflow, "workflow", "", "fixed workflow revision")
	flag.Parse()
	if err := serve(*listen, *secretFile, *operatorTokenFile, config); err != nil {
		fmt.Fprintln(os.Stderr, "commandem-workflow-gateway:", err)
		os.Exit(1)
	}
}

func serve(address, keyPath, operatorTokenPath string, config workflowingress.Config) error {
	host, _, err := net.SplitHostPort(address)
	if err != nil || !net.ParseIP(host).IsLoopback() {
		return errors.New("listen address must use a loopback IP and port")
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
	fmt.Fprintln(os.Stderr, "commandem-workflow-gateway listening on", listener.Addr())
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
