//go:build darwin

package provider

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"strings"
	"time"
)

const keychainService = "com.commandem.provider"
const maxCredentialBytes = 64 << 10

// boundedSecretWriter prevents a malformed Keychain item from making an
// unbounded allocation. Its bytes live only for this request and are never
// included in an error.
type boundedSecretWriter struct {
	bytes    []byte
	overflow bool
}

func (w *boundedSecretWriter) Write(p []byte) (int, error) {
	remaining := maxCredentialBytes + 1 - len(w.bytes)
	if remaining > 0 {
		if remaining < len(p) {
			w.bytes = append(w.bytes, p[:remaining]...)
		} else {
			w.bytes = append(w.bytes, p...)
		}
	}
	if len(w.bytes) > maxCredentialBytes {
		w.overflow = true
	}
	return len(p), nil
}

// KeychainItemPresent checks only generic-password metadata. The command
// must never use a switch that reads or displays the secret.
func KeychainItemPresent(ctx context.Context, item string) bool {
	if strings.TrimSpace(item) == "" {
		return false
	}
	cmd := exec.CommandContext(ctx, "/usr/bin/security", "find-generic-password", "-s", keychainService, "-a", item)
	return cmd.Run() == nil
}

// readKeychainCredential reads one generic-password account under Commandem's
// fixed service. The secret is captured over a pipe, never placed in argv.
func readKeychainCredential(item string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "/usr/bin/security", "find-generic-password",
		"-s", keychainService, "-a", item, "-w")
	var out boundedSecretWriter
	cmd.Stdout = &out
	cmd.Stderr = io.Discard
	if err := cmd.Run(); err != nil {
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			return "", fmt.Errorf("Keychain credential %q lookup timed out", item)
		}
		return "", fmt.Errorf("Keychain credential %q is unavailable", item)
	}
	if out.overflow {
		return "", fmt.Errorf("Keychain credential %q exceeds %d bytes", item, maxCredentialBytes)
	}
	// `security -w` terminates its display with one newline; remove that
	// presentation byte without trimming spaces that may belong to the value.
	v := strings.TrimSuffix(string(out.bytes), "\n")
	v = strings.TrimSuffix(v, "\r")
	return v, nil
}
