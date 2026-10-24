package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/registry"
)

// These controls exercise the real Cobra handler and temporary registry; no
// provider or external CLI participates. They must not run in parallel because
// the production handler writes to process stdout/stderr.
func createdRegistrationRun(t *testing.T, args ...string) (int, string, string) {
	t.Helper()
	oldOut, oldErr, oldIn := os.Stdout, os.Stderr, os.Stdin
	outR, outW, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	errR, errW, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	inR, inW, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	inW.Close()
	defer outR.Close()
	defer errR.Close()
	defer inR.Close()
	os.Stdout, os.Stderr, os.Stdin = outW, errW, inR
	defer func() { os.Stdout, os.Stderr, os.Stdin = oldOut, oldErr, oldIn }()
	outDone, errDone := make(chan string, 1), make(chan string, 1)
	go func() { b, _ := io.ReadAll(outR); outDone <- string(b) }()
	go func() { b, _ := io.ReadAll(errR); errDone <- string(b) }()
	root := newRootCmd()
	root.SetOut(outW)
	root.SetErr(errW)
	root.SetArgs(args)
	runErr := root.Execute()
	code := 0
	var ee *exitErr
	if errors.As(runErr, &ee) {
		code = ee.code
	} else if runErr != nil {
		code = 2
		fmt.Fprintln(errW, "commandem:", runErr)
	}
	outW.Close()
	errW.Close()
	return code, <-outDone, <-errDone
}

func createdRegistrationFixture(t *testing.T, extra string) (string, string, string) {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("COMMANDEM_HOME", filepath.Join(home, "support"))
	t.Setenv("COMMANDEM_NO_DOTENV", "1")
	picked := filepath.Join(home, "picked-folder")
	actual := filepath.Join(home, "actual-root")
	for _, p := range []string{picked, actual} {
		if err := os.Mkdir(p, 0700); err != nil {
			t.Fatal(err)
		}
	}
	manifest := fmt.Sprintf("name = %q\nworking_dir = %q\nforge = \"none\"\n%s", "Registered Cedar", actual, extra)
	if err := os.WriteFile(filepath.Join(picked, "commandem.toml"), []byte(manifest), 0600); err != nil {
		t.Fatal(err)
	}
	return home, picked, actual
}

func createdRegistrationIdentity(t *testing.T, actual string) {
	t.Helper()
	configs, err := registry.Load()
	if err != nil || len(configs) != 1 {
		t.Fatalf("INVALID fixture registration: count=%d err=%v", len(configs), err)
	}
	if configs[0].Name != "Registered Cedar" || configs[0].WorkingDir != actual {
		t.Fatal("INVALID actual registry identity differs from cross-root manifest")
	}
}

func TestCreatedRegistrationPlainBytes(t *testing.T) {
	_, picked, actual := createdRegistrationFixture(t, "")
	code, out, diagnostic := createdRegistrationRun(t, "add", picked)
	want := fmt.Sprintf("commandem: registered %q (observe-only) -> %s\ncommandem: `commandem status` will now include it.\n", "Registered Cedar", filepath.Join(registry.Dir(), "registered-cedar.toml"))
	if code != 0 || diagnostic != "" || out != want {
		t.Fatalf("plain contract: exit=%d stderr=%q stdout=%q", code, diagnostic, out)
	}
	createdRegistrationIdentity(t, actual)
}

func TestCreatedRegistrationPlainCommandDisclosureBytes(t *testing.T) {
	_, picked, actual := createdRegistrationFixture(t, "run_command = \"printf synthetic-command\"\n")
	code, out, diagnostic := createdRegistrationRun(t, "add", picked)
	want := fmt.Sprintf("commandem: registered %q (observe-only) -> %s\ncommandem: `commandem status` will now include it.\n", "Registered Cedar", filepath.Join(registry.Dir(), "registered-cedar.toml")) +
		"commandem: this project's manifest declares commands commandem will RUN on your machine:\n  run_command: printf synthetic-command\ncommandem: they run via `sh -c` (checks on the daemon's schedule, others on dispatch).\ncommandem: review them with `commandem manifest Registered Cedar`; `commandem remove` un-tracks the project.\n"
	if code != 0 || diagnostic != "" || out != want {
		t.Fatalf("plain disclosure bytes: exit=%d stderr=%q stdout=%q", code, diagnostic, out)
	}
	createdRegistrationIdentity(t, actual)
}

func TestCreatedRegistrationPlainFailureCleanStdout(t *testing.T) {
	home, _, _ := createdRegistrationFixture(t, "")
	code, out, diagnostic := createdRegistrationRun(t, "add", filepath.Join(home, "missing"))
	if code == 0 || out != "" || !strings.Contains(diagnostic, "commandem:") {
		t.Fatalf("plain failure: exit=%d stdout_empty=%t stderr_present=%t", code, out == "", diagnostic != "")
	}
}

func TestCreatedRegistrationJSONActualCrossRootIdentity(t *testing.T) {
	_, picked, actual := createdRegistrationFixture(t, "")
	code, out, diagnostic := createdRegistrationRun(t, "add", picked, "--json")
	if code != 0 {
		t.Fatalf("ADD_JSON_REGISTERED_IDENTITY_UNAVAILABLE: actual trailing --json exit=%d stderr_present=%t", code, diagnostic != "")
	}
	var envelope map[string]json.RawMessage
	if json.Unmarshal([]byte(out), &envelope) != nil || len(envelope) != 1 {
		t.Fatal("ADD_JSON_REGISTERED_IDENTITY_UNAVAILABLE: expected one project envelope")
	}
	var project map[string]string
	if json.Unmarshal(envelope["project"], &project) != nil || len(project) != 2 || project["name"] != "Registered Cedar" || project["working_dir"] != actual || !filepath.IsAbs(project["working_dir"]) || diagnostic != "" {
		t.Fatal("ADD_JSON_REGISTERED_IDENTITY_UNAVAILABLE: returned identity is not exact registered name/root")
	}
	createdRegistrationIdentity(t, actual)
}

func TestCreatedRegistrationJSONFailureCleanStdout(t *testing.T) {
	home, _, _ := createdRegistrationFixture(t, "")
	code, out, diagnostic := createdRegistrationRun(t, "add", filepath.Join(home, "missing"), "--json")
	if code == 0 || out != "" || !strings.Contains(diagnostic, "commandem:") {
		t.Fatalf("JSON failure: exit=%d stdout_empty=%t stderr_present=%t", code, out == "", diagnostic != "")
	}
}
