package main

// Recovery-code handoff for `commandem org create`. The code restores the
// workspace root key, so anyone holding it can act as the owner. It is shown
// or written exactly once and never reaches a log, a receipt or a file other
// than the one the owner names. Three handoffs:
//   - --recovery-file <path>: a NEW file, created 0600 with O_EXCL, in a
//     directory only the owner can write. Stdout carries the path, not the code.
//   - a terminal: shown once, the owner types (owner request), the lines are erased.
//   - --show-recovery-code off a terminal: printed to stdout once (or in --json).
//   Neither is chosen by default: with no --recovery-file and no consent
//   (--show-recovery-code, or typing "show" on a terminal) the verb refuses
//   before creating anything. A failed file handoff never falls back to stdout.

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

const recoveryAdvice = "Store it in a password manager. Anyone with this code can restore the workspace key and act as its owner. Without it, a lost Mac means a new organization: nobody could be admitted or removed. It is not stored on this Mac."

// reserveRecoveryFile creates path (0600, O_EXCL) BEFORE the organization is
// created, so a bad destination is found while nothing exists yet. The caller
// keeps the handle, writes and syncs the code after, and removes the empty
// file if creation fails.
func reserveRecoveryFile(path string) (*os.File, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return nil, err
	}
	dir := filepath.Dir(abs)
	st, err := os.Stat(dir)
	if err != nil {
		return nil, fmt.Errorf("--recovery-file: %w", err)
	}
	if !st.IsDir() {
		return nil, fmt.Errorf("--recovery-file: %s is not a directory", dir)
	}
	if st.Mode().Perm()&0o022 != 0 {
		return nil, fmt.Errorf("--recovery-file: %s is writable by its group or by everyone (mode %o); choose a directory only you can write", dir, st.Mode().Perm())
	}
	f, err := os.OpenFile(abs, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		if errors.Is(err, os.ErrExist) {
			return nil, fmt.Errorf("--recovery-file %s already exists; pick a new path (an existing file is never overwritten)", path)
		}
		return nil, fmt.Errorf("--recovery-file: %w", err)
	}
	return f, nil
}

// fillRecoveryFile writes the code into the reserved handle and syncs it.
func fillRecoveryFile(f *os.File, code string) error {
	if _, err := io.WriteString(f, code+"\n"); err != nil {
		f.Close()
		return err
	}
	if err := f.Sync(); err != nil {
		f.Close()
		return err
	}
	return f.Close()
}

// recoveryRefusal is printed, and nothing is created, when `org create` was
// given no way to hand the code over.
const recoveryRefusal = "org create needs a way to hand you the recovery code, and nothing was created. Choose one:\n" +
	"  --recovery-file <path>   write it to a NEW file only you can read (recommended)\n" +
	"  --show-recovery-code     you consent to the code being printed once to this terminal or to stdout (with --json, in the JSON)\n" +
	"Then store it in a password manager."

// recoveryStorageFailed is the honest message when the workspace exists but
// the code was not saved. No verb issues a new recovery code today.
func recoveryStorageFailed(workspace string, err error) string {
	return fmt.Sprintf("the workspace %s WAS created, but the recovery code could not be saved (%v). The code was not printed and is lost. "+
		"There is no verb to issue a new recovery code yet, so the supported path is to create a new organization under another name with --recovery-file, and stop using this one.", workspace, err)
}

// showRecoveryOnce prints the code on a terminal, waits for the owner to type
// "stored", then erases what it printed. It returns the number of lines it
// printed. A closed input counts as not confirmed.
func showRecoveryOnce(out io.Writer, in *bufio.Reader, code string) (confirmed bool) {
	block := "Recovery code (shown once):\n\n  " + code + "\n\n" + recoveryAdvice + "\n\n"
	fmt.Fprint(out, block)
	lines := strings.Count(block, "\n")
	for {
		fmt.Fprint(out, "Type stored once it is saved somewhere safe: ")
		lines++
		line, err := in.ReadString('\n')
		if strings.EqualFold(strings.TrimSpace(line), "stored") {
			lines++ // the Enter the owner pressed
			fmt.Fprintf(out, "\x1b[%dA\x1b[J", lines)
			return true
		}
		if err != nil {
			fmt.Fprintln(out)
			return false
		}
		lines++
	}
}
