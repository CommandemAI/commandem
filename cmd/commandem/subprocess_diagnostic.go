package main

import (
	"errors"
	"fmt"
	"os/exec"
)

// subprocessFailureCategory reports only process status. Tool diagnostics and
// start errors can contain credentials, argv, or private paths.
func subprocessFailureCategory(err error) string {
	var exitErr *exec.ExitError
	if !errors.As(err, &exitErr) {
		return "process could not start"
	}
	if code := exitErr.ExitCode(); code >= 0 {
		return fmt.Sprintf("exit status %d", code)
	}
	return "process interrupted"
}
