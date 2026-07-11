package main

import (
	"errors"
	"io"
	"os"
	"testing"
)

// execVerb runs the commandem root command with the given args (verb + flags
// + positionals, in any order) and returns the exit code plus everything
// the verb printed to stdout/stderr.
//
// It exists for tests that used to call a handler directly as
// cmdXxx([]string{...}). Now that migrated handlers take a *cobra.Command,
// the natural way to drive a verb in a test is through the real command
// tree -- which also exercises cobra's flag parsing exactly as the binary
// does. Handlers print via fmt to os.Stdout/os.Stderr, so those are
// captured via an os.Pipe (cobra's SetOut wouldn't catch them).
func execVerb(t *testing.T, args ...string) (code int, out string) {
	t.Helper()
	oldOut, oldErr := os.Stdout, os.Stderr
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	os.Stdout, os.Stderr = w, w
	done := make(chan string, 1)
	go func() {
		b, _ := io.ReadAll(r)
		done <- string(b)
	}()

	root := newRootCmd()
	root.SetArgs(args)
	runErr := root.Execute()

	w.Close()
	os.Stdout, os.Stderr = oldOut, oldErr
	out = <-done

	var ee *exitErr
	switch {
	case errors.As(runErr, &ee):
		code = ee.code
	case runErr != nil:
		code = 1
	}
	return code, out
}
