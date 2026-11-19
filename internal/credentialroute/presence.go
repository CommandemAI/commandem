package credentialroute

import (
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// The Touch ID helper (commandem-keychain) lives inside the app bundle. It
// reads and writes com.commandem.provider items created with a user-presence
// access control, so macOS asks for Touch ID or the password on every read.
// Go calls it only for presence-required routes. The helper prints a value
// only to the pipe Go owns; nothing is logged or placed in argv.
//
// Exit codes: 0 ok, 3 the person declined or authentication failed, 4 no such
// item, anything else a generic failure.
const (
	helperExitDenied = 3
	// A person answers the prompt, so this is longer than the CLI reader bound.
	presenceTimeout = 90 * time.Second
)

// HelperPath finds the helper: COMMANDEM_KEYCHAIN_HELPER (tests), the bundle
// that contains this binary, the installed app, then beside the binary.
func HelperPath() (string, error) {
	if p := os.Getenv("COMMANDEM_KEYCHAIN_HELPER"); p != "" {
		if st, e := os.Stat(p); e != nil || !st.Mode().IsRegular() {
			return "", &ReaderError{Code: "presence_helper_missing"}
		}
		return p, nil
	}
	var candidates []string
	if exe, e := os.Executable(); e == nil {
		if real, e := filepath.EvalSymlinks(exe); e == nil {
			exe = real
		}
		candidates = append(candidates,
			filepath.Join(filepath.Dir(exe), "..", "Helpers", "commandem-keychain"),
			filepath.Join(filepath.Dir(exe), "commandem-keychain"))
	}
	candidates = append(candidates, "/Applications/Commandem.app/Contents/Helpers/commandem-keychain")
	if home, e := os.UserHomeDir(); e == nil {
		candidates = append(candidates, filepath.Join(home, "go", "bin", "commandem-keychain"))
	}
	for _, c := range candidates {
		if st, e := os.Stat(c); e == nil && st.Mode().IsRegular() && st.Mode().Perm()&0111 != 0 {
			return c, nil
		}
	}
	return "", &ReaderError{Code: "presence_helper_missing"}
}

func keychainAccount(ref string) (string, error) {
	if e := ValidateReference(ref); e != nil || !strings.HasPrefix(ref, "keychain:") {
		return "", errors.New("presence needs a keychain: reference")
	}
	return strings.TrimPrefix(ref, "keychain:"), nil
}

// ReadPresence reads one presence-required Keychain item through the helper.
func ReadPresence(ctx context.Context, ref string) (string, error) {
	account, e := keychainAccount(ref)
	if e != nil {
		return "", e
	}
	helper, e := HelperPath()
	if e != nil {
		return "", e
	}
	ctx, cancel := context.WithTimeout(ctx, presenceTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, helper, "read", "--account", account)
	cmd.Stdin = nil
	cmd.Stderr = io.Discard
	cmd.WaitDelay = time.Second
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
		var exit *exec.ExitError
		if errors.As(runErr, &exit) && exit.ExitCode() == helperExitDenied {
			return "", &ReaderError{Code: "presence_denied"}
		}
		return "", &ReaderError{Code: "reader_refused_or_locked"}
	}
	value := strings.TrimSuffix(string(sink.data), "\n")
	if value == "" {
		return "", &ReaderError{Code: "empty_response"}
	}
	return value, nil
}

// StorePresence writes value (read from r, never argv) into the Keychain item
// with a user-presence access control, replacing any existing item.
func StorePresence(ctx context.Context, ref string, r io.Reader) error {
	account, e := keychainAccount(ref)
	if e != nil {
		return e
	}
	helper, e := HelperPath()
	if e != nil {
		return e
	}
	ctx, cancel := context.WithTimeout(ctx, presenceTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, helper, "write", "--account", account)
	cmd.Stdin = io.LimitReader(r, 64<<10)
	cmd.Stderr = io.Discard
	cmd.Stdout = io.Discard
	cmd.WaitDelay = time.Second
	if cmd.Run() != nil {
		return errors.New("the Touch ID helper could not store the credential")
	}
	return nil
}

// PresenceAvailable runs the helper's self-check: it stores and deletes a
// throwaway presence-protected item under a probe name and never prompts. It
// fails with presence_helper_unavailable when the helper is missing or this
// build cannot store protected items (for example, no Keychain entitlement).
func PresenceAvailable(ctx context.Context) error {
	unavailable := &ReaderError{Code: "presence_helper_unavailable"}
	helper, e := HelperPath()
	if e != nil {
		return unavailable
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, helper, "selfcheck")
	cmd.Stdin, cmd.Stdout, cmd.Stderr = nil, io.Discard, io.Discard
	cmd.WaitDelay = time.Second
	if cmd.Run() != nil {
		return unavailable
	}
	return nil
}
