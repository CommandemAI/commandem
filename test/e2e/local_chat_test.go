package e2e

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Local chat end to end (Mission m-8edbf066): the real `commandem chat --agent
// local` process against the fake local server (test/fakeagents/localserver).
// One scenario covers a streamed reply, a proposed edit held for approval and
// answered, a cancelled turn, and a resumed session. The two control tests run
// the same scenario against a deliberately broken server and require it to
// fail, so the scenario is known able to go red.

type localChatSession struct {
	cmd    *exec.Cmd
	stdin  io.WriteCloser
	events chan map[string]any
	done   chan struct{}
}

func startFakeLocalServer(t *testing.T, env ...string) string {
	t.Helper()
	fakes, err := filepath.Abs(filepath.Join("..", "fakeagents"))
	if err != nil {
		t.Fatal(err)
	}
	portFile := filepath.Join(t.TempDir(), "port")
	cmd := exec.Command("python3", filepath.Join(fakes, "localserver"), "--port-file", portFile)
	cmd.Env = append(os.Environ(), env...)
	if err := cmd.Start(); err != nil {
		t.Skipf("python3 unavailable for the fake local server: %v", err)
	}
	t.Cleanup(func() { _ = cmd.Process.Kill(); _, _ = cmd.Process.Wait() })
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		if b, err := os.ReadFile(portFile); err == nil && len(b) > 0 {
			return "http://127.0.0.1:" + strings.TrimSpace(string(b)) + "/v1"
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatal("fake local server did not write its port")
	return ""
}

func startLocalChat(t *testing.T, c *cli, project, url string, extra ...string) *localChatSession {
	t.Helper()
	args := append([]string{"chat", "e2e-local", "--agent", "local", "--approve", "--mode", "default"}, extra...)
	cmd := exec.Command(binPath, args...)
	cmd.Dir = project
	cmd.Env = append(baseEnv(c.home), "COMMANDEM_LOCAL_LLM_URL="+url, "COMMANDEM_NO_DOTENV=1")
	stdin, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	s := &localChatSession{cmd: cmd, stdin: stdin, events: make(chan map[string]any, 256), done: make(chan struct{})}
	go func() {
		defer close(s.done)
		sc := bufio.NewScanner(stdout)
		sc.Buffer(make([]byte, 1<<20), 1<<20)
		for sc.Scan() {
			var ev map[string]any
			if json.Unmarshal(sc.Bytes(), &ev) == nil {
				s.events <- ev
			}
		}
	}()
	t.Cleanup(s.stop)
	return s
}

func (s *localChatSession) stop() {
	_ = s.stdin.Close()
	select {
	case <-s.done:
	case <-time.After(5 * time.Second):
		_ = s.cmd.Process.Kill()
	}
	_ = s.cmd.Wait()
}

func (s *localChatSession) send(v any) error {
	b, _ := json.Marshal(v)
	_, err := s.stdin.Write(append(b, '\n'))
	return err
}

// await returns the first event satisfying match within d, or an error naming
// what it was waiting for and the events seen.
func (s *localChatSession) await(what string, d time.Duration, match func(map[string]any) bool) (map[string]any, error) {
	deadline := time.After(d)
	var seen []string
	for {
		select {
		case ev := <-s.events:
			if match(ev) {
				return ev, nil
			}
			seen = append(seen, fmt.Sprint(ev["event"]))
		case <-s.done:
			return nil, fmt.Errorf("chat exited while waiting for %s (events seen: %v)", what, seen)
		case <-deadline:
			return nil, fmt.Errorf("timed out waiting for %s (events seen: %v)", what, seen)
		}
	}
}

func localChatEvent(name string) func(map[string]any) bool {
	return func(ev map[string]any) bool { return ev["event"] == name }
}

// runLocalChatScenario returns the first thing that went wrong, or nil.
func runLocalChatScenario(t *testing.T, serverEnv ...string) error {
	t.Helper()
	c := newCLI(t)
	project := filepath.Join(c.home, "proj")
	if err := os.MkdirAll(project, 0o700); err != nil {
		return err
	}
	target := filepath.Join(project, "a.txt")
	if err := os.WriteFile(target, []byte("hello world\n"), 0o600); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(project, "commandem.toml"), []byte("name = \"e2e-local\"\n"), 0o600); err != nil {
		return err
	}
	if _, e, code := c.run("add", project); code != 0 {
		return fmt.Errorf("add failed: %s", e)
	}
	url := startFakeLocalServer(t, append([]string{
		`FAKE_LOCAL_EDIT={"path":"a.txt","old_text":"hello","new_text":"howdy"}`,
		"FAKE_AGENT_SLOW_SECONDS=30"}, serverEnv...)...)

	s := startLocalChat(t, c, project, url)
	if _, err := s.await("ready", 20*time.Second, localChatEvent("ready")); err != nil {
		return err
	}

	// 1. A streamed reply: deltas, the assembled message, then the result.
	if err := s.send(map[string]any{"text": "fake:reply say hi"}); err != nil {
		return err
	}
	sess, err := s.await("session", 20*time.Second, localChatEvent("session"))
	if err != nil {
		return err
	}
	sid, _ := sess["session_id"].(string)
	if sid == "" {
		return fmt.Errorf("session event carried no session_id: %v", sess)
	}
	if _, err := s.await("streamed delta", 10*time.Second, localChatEvent("delta")); err != nil {
		return err
	}
	msg, err := s.await("assistant message", 10*time.Second, localChatEvent("message"))
	if err != nil {
		return err
	}
	if text, _ := msg["text"].(string); !strings.Contains(text, "FAKE-local reply to: say hi") {
		return fmt.Errorf("unexpected reply text %q", text)
	}
	if _, err := s.await("result", 10*time.Second, localChatEvent("result")); err != nil {
		return err
	}

	// 2. A proposed edit is held for approval and nothing changes until it is
	// answered; allowing it applies exactly the proposed change.
	if err := s.send(map[string]any{"text": "fake:edit-call change the greeting"}); err != nil {
		return err
	}
	confirm, err := s.await("approval card for the edit", 15*time.Second, localChatEvent("confirm"))
	if err != nil {
		return err
	}
	if diff, _ := confirm["diff"].(string); !strings.Contains(diff, "+ howdy") {
		return fmt.Errorf("approval card diff %q does not show the proposed edit", diff)
	}
	if b, _ := os.ReadFile(target); string(b) != "hello world\n" {
		return fmt.Errorf("file changed before the approval was answered: %q", b)
	}
	if err := s.send(map[string]any{"confirm_id": confirm["confirm_id"], "decision": "allow"}); err != nil {
		return err
	}
	tr, err := s.await("tool_result for the edit", 15*time.Second, localChatEvent("tool_result"))
	if err != nil {
		return err
	}
	if bad, _ := tr["tool_error"].(bool); bad {
		return fmt.Errorf("approved edit failed: %v", tr["text"])
	}
	if _, err := s.await("result after the edit", 15*time.Second, localChatEvent("result")); err != nil {
		return err
	}
	if b, _ := os.ReadFile(target); string(b) != "howdy world\n" {
		return fmt.Errorf("approved edit not applied: %q", b)
	}

	// 3. A cancelled turn: the chat is closed while an edit waits for its
	// approval. The pending edit is refused (never applied), the turn ends as
	// interrupted with the conversation retained, and the file is untouched.
	// (A {"type":"interrupt"} control line is NOT honored by the local adapter
	// today, although its hello advertises it; see the commit body.)
	if err := s.send(map[string]any{"text": "fake:edit-call change it again"}); err != nil {
		return err
	}
	if _, err := s.await("second approval card", 15*time.Second, localChatEvent("confirm")); err != nil {
		return err
	}
	_ = s.stdin.Close()
	tr2, err := s.await("refused tool_result", 10*time.Second, localChatEvent("tool_result"))
	if err != nil {
		return err
	}
	if tr2["failure_kind"] != "denied" {
		return fmt.Errorf("cancelled edit was not refused: %v", tr2)
	}
	if _, err := s.await("interrupted turn", 10*time.Second, func(ev map[string]any) bool {
		m, _ := ev["message"].(string)
		return ev["event"] == "error" && strings.Contains(m, "interrupted")
	}); err != nil {
		return err
	}
	s.stop()
	if b, _ := os.ReadFile(target); string(b) != "howdy world\n" {
		return fmt.Errorf("cancelled edit changed the file: %q", b)
	}

	// 4. Resume: a new process with --resume keeps the earlier turns. The
	// fake server's reply names the turn number and the first earlier user
	// message, so lost history reads "turn 1".
	r := startLocalChat(t, c, project, url, "--resume", sid)
	if _, err := r.await("ready after resume", 20*time.Second, localChatEvent("ready")); err != nil {
		return err
	}
	if err := r.send(map[string]any{"text": "fake:reply and again"}); err != nil {
		return err
	}
	rm, err := r.await("resumed reply", 20*time.Second, localChatEvent("message"))
	if err != nil {
		return err
	}
	text, _ := rm["text"].(string)
	if strings.Contains(text, "[turn 1]") || !strings.Contains(text, "remembers: fake:reply say hi") {
		return fmt.Errorf("resumed session lost its history: %q", text)
	}
	return nil
}

func TestLocalChatE2EStreamEditApprovalCancelResume(t *testing.T) {
	if err := runLocalChatScenario(t); err != nil {
		t.Fatal(err)
	}
}

// The scenario must be able to fail: a server that never proposes the edit, or
// that fails every completion, has to turn it red.
func TestLocalChatE2EScenarioFailsOnBrokenServer(t *testing.T) {
	for _, broken := range []string{"no-edit", "http500"} {
		t.Run(broken, func(t *testing.T) {
			err := runLocalChatScenario(t, "FAKE_LOCAL_BREAK="+broken)
			if err == nil {
				t.Fatalf("scenario passed against a server broken as %q", broken)
			}
			t.Logf("went red as intended: %v", err)
		})
	}
}
