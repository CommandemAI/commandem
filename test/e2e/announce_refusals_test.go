package e2e

import (
	"encoding/json"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func TestAnnounceRefusalsNameTheirCauseRealBinary(t *testing.T) {
	if runtime.GOOS != "darwin" && runtime.GOOS != "linux" {
		t.Skip("private named staging supports only macOS and Linux")
	}
	t.Parallel()
	c := newCLI(t)
	const project = "refusal-fixture"
	const address = "codex@22222222-2222-4222-8222-222222222222"
	support := filepath.Join(c.home, "refusal-support")
	env := []string{"COMMANDEM_HOME=" + support, "COMMANDEM_NO_DOTENV=1", "POLARIS_NO_DOTENV=1"}
	announceLanesBinaryWrite(t, filepath.Join(support, "chat_processes.json"), `[
		{"pid":8201,"lstart":"Sun Oct 25 00:00:00 2026","project":"refusal-fixture","agent":"codex","preferenceKey":"refusal-fixture\u0001tab:two","address":"codex@22222222-2222-4222-8222-222222222222","state":"idle"}
	]`)
	if _, e, code := c.runEnv(env, "add", c.gitRepo(project)); code != 0 {
		t.Fatalf("add: %s", e)
	}
	if _, e, code := c.runEnv(env, "announce", "name", "set", "fixture", address, "--json"); code != 0 {
		t.Fatalf("name set: %s", e)
	}

	// Each refusal names its exact cause on stderr, with clean stdout.
	for _, tc := range []struct {
		name string
		args []string
		want string
	}{
		{"draft", []string{"announce", "--yes", "--to", "@fixture", "--from", "claude", "--draft", "--", project, "hi"}, "--draft"},
		{"sender", []string{"announce", "--yes", "--to", "@fixture", "--from", "@admiral", "--", project, "hi"}, "@admiral"},
		{"name", []string{"announce", "--yes", "--to", "@Bad!", "--from", "claude", "--", project, "hi"}, "name"},
	} {
		out, stderr, code := c.runEnv(env, tc.args...)
		if code == 0 || out != "" || !strings.Contains(stderr, tc.want) || !strings.Contains(stderr, "No note was stored") {
			t.Fatalf("%s: exit=%d stdout=%q stderr=%q", tc.name, code, out, stderr)
		}
		// The catch-all message listed every flag; a named cause must not.
		if strings.Contains(stderr, "broadcasts and --draft are incompatible") {
			t.Fatalf("%s: still the catch-all message: %q", tc.name, stderr)
		}
		// Dry run agrees with the real send on the refusal.
		dargs := append([]string{"announce", "--dry-run"}, tc.args[1:]...)
		_, dstderr, dcode := c.runEnv(env, dargs...)
		if dcode != code || !strings.Contains(dstderr, tc.want) {
			t.Fatalf("%s dry-run disagrees: exit=%d stderr=%q", tc.name, dcode, dstderr)
		}
	}

	// No TTY and no --yes: fail fast, never block on an open stdin.
	cmd := exec.Command(binPath, "announce", "--to", "@fixture", "--from", "claude", "--", project, "hello")
	cmd.Env = append(baseEnv(c.home), env...)
	stdin, _ := cmd.StdinPipe() // open pipe, never written or closed
	defer stdin.Close()
	var out, errb strings.Builder
	cmd.Stdout, cmd.Stderr = &out, &errb
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	select {
	case err := <-done:
		if err == nil || out.String() != "" || !strings.Contains(errb.String(), "--yes") {
			t.Fatalf("no-tty: err=%v stdout=%q stderr=%q", err, out.String(), errb.String())
		}
	case <-time.After(5 * time.Second):
		_ = cmd.Process.Kill()
		t.Fatal("announce blocked on an open non-TTY stdin without --yes")
	}

	// A real send stores; history lists it with its outcome and the refusals.
	if _, e, code := c.runEnv(env, "announce", "--yes", "--to", "@fixture", "--from", "claude", "--", project, "stored one"); code != 0 {
		t.Fatalf("send: %s", e)
	}
	hout, e, code := c.runEnv(env, "announce", "--history", "--json")
	if code != 0 {
		t.Fatalf("history: %s", e)
	}
	var h struct {
		Receipts []struct {
			Outcome string `json:"outcome"`
			To      string `json:"to"`
		} `json:"receipts"`
		Refused []struct {
			Outcome string `json:"outcome"`
			Code    string `json:"code"`
			Cause   string `json:"cause"`
		} `json:"refused"`
	}
	if err := json.Unmarshal([]byte(hout), &h); err != nil {
		t.Fatal(err, hout)
	}
	if len(h.Refused) < 3 {
		t.Fatalf("history lists %d refused attempts, want >=3: %s", len(h.Refused), hout)
	}
	for _, r := range h.Refused {
		if r.Outcome != "refused" || r.Code == "" || r.Cause == "" {
			t.Fatalf("bad refused row %+v", r)
		}
	}
	stored := false
	for _, r := range h.Receipts {
		if r.Outcome != "" {
			stored = true
		}
	}
	if !stored {
		t.Fatalf("history lacks the stored note with an outcome: %s", hout)
	}
}
