package main

// Recovery-code handoff for `commandem org create`. The code restores the
// workspace root key, so anyone holding it can act as the owner. It is shown
// or written exactly once and never reaches a log, a receipt or a file other
// than the one the owner names. Three handoffs:
//   - --recovery-file <path>: a NEW file, created 0600 with O_EXCL, in a
//     directory only the owner can write. Stdout carries the path, not the code.
//   - a terminal: shown once, the owner types (owner request), the lines are erased.
//   - no terminal and no file (a pipe): printed to stdout once, as before.
//   --json prints recovery_code once to stdout only when no file was asked for.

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

// recoveryFilePreflight refuses a bad destination BEFORE the organization is
// created, because the code cannot be shown again if the write fails after.
func recoveryFilePreflight(path string) error {
	abs, err := filepath.Abs(path)
	if err != nil {
		return err
	}
	if _, err := os.Lstat(abs); err == nil {
		return fmt.Errorf("--recovery-file %s already exists; pick a new path (an existing file is never overwritten)", path)
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	dir := filepath.Dir(abs)
	st, err := os.Stat(dir)
	if err != nil {
		return fmt.Errorf("--recovery-file: %w", err)
	}
	if !st.IsDir() {
		return fmt.Errorf("--recovery-file: %s is not a directory", dir)
	}
	if st.Mode().Perm()&0o022 != 0 {
		return fmt.Errorf("--recovery-file: %s is writable by its group or by everyone (mode %o); choose a directory only you can write", dir, st.Mode().Perm())
	}
	return nil
}

// writeRecoveryFile creates path with 0600, failing if it exists.
func writeRecoveryFile(path, code string) error {
	if err := recoveryFilePreflight(path); err != nil {
		return err
	}
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	if _, err := io.WriteString(f, code+"\n"); err != nil {
		f.Close()
		return err
	}
	return f.Close()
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
