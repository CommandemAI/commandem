//go:build darwin

package agents

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// TestGrokRealBinaryCoordinationWriteEffect runs the REAL grok binary against
// an offline fake xAI API (no provider call, no spend) whose model asks for
// one shell command that writes into a coordination store and into a posture
// directory. Control: under "workspace" both writes are denied. Treatment:
// under the named coordination profile the coordination write succeeds and
// the posture write is still denied. Opt-in (COMMANDEM_GROK_EFFECT=1) because
// it needs the installed grok binary. First run 2026-12-06 with grok 1.0.100.
//
// The fixture lives inside the repository, not under a temp directory: the
// workspace profile allows temp paths, which would make the control pass
// for the wrong reason.
func TestGrokRealBinaryCoordinationWriteEffect(t *testing.T) {
	if os.Getenv("COMMANDEM_GROK_EFFECT") != "1" {
		t.Skip("set COMMANDEM_GROK_EFFECT=1 to run the real grok binary against the offline fake API")
	}
	bin, err := exec.LookPath("grok")
	if err != nil {
		t.Skip("grok binary not installed")
	}
	wd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	root, err := os.MkdirTemp(wd, ".grok-effect-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(root) })
	allowed := filepath.Join(root, "support", "announce_acks")
	forbidden := filepath.Join(root, "support", "posture")
	work := filepath.Join(root, "ws")
	for _, d := range []string{allowed, forbidden, work} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	command := fmt.Sprintf("echo ok > %q; echo ok > %q", filepath.Join(allowed, "probe.txt"), filepath.Join(forbidden, "probe.txt"))
	srv := httptest.NewServer(fakeXAIForShell(command))
	defer srv.Close()

	run := func(profile, home string) (bool, bool) {
		os.Remove(filepath.Join(allowed, "probe.txt"))
		os.Remove(filepath.Join(forbidden, "probe.txt"))
		cmd := exec.Command(bin, "-m", "grok-4", "--sandbox", profile, "--always-approve", "-p", "run the probe")
		cmd.Dir = work
		cmd.Env = append(os.Environ(), "GROK_HOME="+home, "XAI_API_KEY=offline-fake", "GROK_XAI_API_BASE_URL="+srv.URL+"/v1")
		done := make(chan error, 1)
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		go func() { done <- cmd.Wait() }()
		select {
		case <-done:
		case <-time.After(60 * time.Second):
			cmd.Process.Kill()
			t.Fatalf("%s: grok did not finish within 60 s", profile)
		}
		_, a := os.Stat(filepath.Join(allowed, "probe.txt"))
		_, f := os.Stat(filepath.Join(forbidden, "probe.txt"))
		return a == nil, f == nil
	}
	controlHome := filepath.Join(root, "home-control")
	if err := os.MkdirAll(controlHome, 0o700); err != nil {
		t.Fatal(err)
	}
	if a, f := run("workspace", controlHome); a || f {
		t.Fatalf("control: the workspace profile must deny both writes (allowed=%v forbidden=%v)", a, f)
	}
	home := filepath.Join(root, "home")
	if err := prepareGrokSandbox(home, []string{allowed}); err != nil {
		t.Fatal(err)
	}
	a, f := run(grokSandboxProfile, home)
	if !a {
		t.Fatal("the coordination profile must allow the coordination write")
	}
	if f {
		t.Fatal("the coordination profile must still deny the posture write")
	}
}

// fakeXAIForShell serves the minimum of the xAI API grok uses: models, the
// api-key probe, and a streaming chat completion that first asks for one
// run_terminal_command and then answers "done".
func fakeXAIForShell(command string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		js := func(v any) { w.Header().Set("content-type", "application/json"); json.NewEncoder(w).Encode(v) }
		switch {
		case r.Method == http.MethodGet && strings.HasPrefix(r.URL.Path, "/v1/models"):
			js(map[string]any{"object": "list", "data": []any{map[string]any{"id": "grok-4", "object": "model", "owned_by": "xai", "created": 0}}})
		case r.Method == http.MethodGet && strings.HasPrefix(r.URL.Path, "/v1/api-key"):
			js(map[string]any{"name": "offline", "acls": []string{"api-key:model:*", "api-key:endpoint:*"}})
		case r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/chat/completions"):
			var body struct {
				Messages []struct {
					Role string `json:"role"`
				} `json:"messages"`
			}
			json.NewDecoder(r.Body).Decode(&body)
			toolDone := false
			for _, m := range body.Messages {
				toolDone = toolDone || m.Role == "tool"
			}
			w.Header().Set("content-type", "text/event-stream")
			chunk := func(delta map[string]any, finish any) {
				b, _ := json.Marshal(map[string]any{"id": "c1", "object": "chat.completion.chunk", "model": "grok-4",
					"choices": []any{map[string]any{"index": 0, "delta": delta, "finish_reason": finish}}})
				fmt.Fprintf(w, "data: %s\n\n", b)
			}
			if !toolDone {
				args, _ := json.Marshal(map[string]string{"command": command, "description": "write probe"})
				chunk(map[string]any{"role": "assistant", "tool_calls": []any{map[string]any{"index": 0, "id": "call_1", "type": "function",
					"function": map[string]any{"name": "run_terminal_command", "arguments": string(args)}}}}, nil)
				chunk(map[string]any{}, "tool_calls")
			} else {
				chunk(map[string]any{"role": "assistant", "content": "done"}, nil)
				chunk(map[string]any{}, "stop")
			}
			fmt.Fprint(w, "data: [DONE]\n\n")
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	})
}
