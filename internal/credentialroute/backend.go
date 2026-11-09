package credentialroute

import (
	"context"
	"io"
	"os"
	"os/exec"
	"strings"
	"time"
)

// ReaderError contains only a fixed classification, never a tool diagnostic.
type ReaderError struct{ Code string }

func (e *ReaderError) Error() string { return "credential reader unavailable: " + e.Code }

// A bounded sink consumes excess bytes without keeping them. Tool diagnostics
// and environment credentials are never copied into logs or returned errors.
type secretSink struct {
	data     []byte
	overflow bool
}

func (w *secretSink) Write(p []byte) (int, error) {
	n := len(p)
	room := (64 << 10) + 1 - len(w.data)
	if room > 0 {
		keep := len(p)
		if keep > room {
			keep = room
		}
		w.data = append(w.data, p[:keep]...)
	}
	w.overflow = len(w.data) > 64<<10
	return n, nil
}
func ReferenceCommand(ref string) (binary string, args []string, err error) {
	if err = ValidateReference(ref); err != nil {
		return
	}
	switch {
	case strings.HasPrefix(ref, "keychain:"):
		binary = "/usr/bin/security"
		args = []string{"find-generic-password", "-s", "com.commandem.provider", "-a", strings.TrimPrefix(ref, "keychain:"), "-w"}
	case strings.HasPrefix(ref, "bitwarden:"):
		binary = "bw"
		args = []string{"get", "password", strings.TrimPrefix(ref, "bitwarden:"), "--nointeraction"}
	default:
		binary = "op"
		args = []string{"read", "--no-newline", ref}
	}
	return
}
func ReadReference(ctx context.Context, ref string) (string, error) {
	return readWith(ctx, ref, exec.LookPath)
}
func readWith(ctx context.Context, ref string, lookup func(string) (string, error)) (string, error) {
	binary, args, e := ReferenceCommand(ref)
	if e != nil {
		return "", e
	}
	binary, e = lookup(binary)
	if e != nil {
		return "", &ReaderError{Code: "missing_cli"}
	}
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, binary, args...)
	cmd.Stdin = nil
	cmd.Stderr = io.Discard
	cmd.WaitDelay = time.Second
	for _, entry := range os.Environ() {
		if !strings.HasPrefix(entry, "OP_DEBUG=") && !strings.HasPrefix(entry, "OP_CACHE=") && !strings.HasPrefix(entry, "OP_BIOMETRIC_UNLOCK_ENABLED=") && !strings.HasPrefix(entry, "BW_NOINTERACTION=") {
			cmd.Env = append(cmd.Env, entry)
		}
	}
	cmd.Env = append(cmd.Env, "OP_DEBUG=false", "OP_CACHE=false", "OP_BIOMETRIC_UNLOCK_ENABLED=false", "BW_NOINTERACTION=true")
	var sink secretSink
	cmd.Stdout = &sink
	runErr := cmd.Run()
	if ctx.Err() != nil {
		return "", &ReaderError{Code: "reader_timeout"}
	}
	if sink.overflow {
		return "", &ReaderError{Code: "oversized_response"}
	}
	if runErr != nil {
		return "", &ReaderError{Code: "reader_refused_or_locked"}
	}
	value := string(sink.data)
	if !strings.HasPrefix(ref, "op://") {
		value = strings.TrimSuffix(value, "\n")
	}
	if value == "" {
		return "", &ReaderError{Code: "empty_response"}
	}
	return value, nil
}
