package e2e

// Mission 1138: the owner's everyday flow for each ACP preset agent (OpenCode,
// Copilot CLI, Cursor CLI), driven through the REAL built binary against the
// fake ACP peers in test/fakeagents (no provider, no network, no spend):
//   1. two messages in one session share context (one peer, one session)
//   2. a relaunch resumes the saved session and shows its history
//   3. Stop (interrupt) keeps the chat usable: the next message works
//   4. Full auto raises zero cards for an ordinary command; standard
//      autonomy DOES raise one (the control that proves the zero is real).

import (
	"bufio"
	"encoding/json"
	"github.com/CommandemAI/commandem/internal/testleak"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

type acpFlowEvent struct {
	Event      string `json:"event"`
	Text       string `json:"text"`
	Role       string `json:"role"`
	Session    string `json:"session_id"`
	Message    string `json:"message"`
	ConfirmID  string `json:"confirm_id"`
	Historical bool   `json:"historical"`
	StopReason string `json:"stop_reason"`
}

type acpFlowChat struct {
	t      *testing.T
	cmd    *exec.Cmd
	in     interface{ Write([]byte) (int, error) }
	closeF func()
	events chan acpFlowEvent
	all    []acpFlowEvent
}

func acpFlowStart(t *testing.T, c *cli, project, agent string, env []string, extra ...string) *acpFlowChat {
	t.Helper()
	args := append([]string{"chat", project, "--agent", agent}, extra...)
	testleak.Guard(t)
	cmd := exec.Command(binPath, args...)
	testleak.Group(cmd)
	cmd.Env = append(baseEnv(c.home), env...)
	in, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	cmd.Stderr = os.Stderr
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	ch := &acpFlowChat{t: t, cmd: cmd, in: in, events: make(chan acpFlowEvent, 256)}
	ch.closeF = func() { _ = in.Close() }
	go func() {
		sc := bufio.NewScanner(out)
		sc.Buffer(make([]byte, 1<<20), 1<<20)
		for sc.Scan() {
			var e acpFlowEvent
			if json.Unmarshal(sc.Bytes(), &e) == nil {
				ch.events <- e
			}
		}
		close(ch.events)
	}()
	t.Cleanup(func() { ch.closeF(); testleak.KillGroup(cmd); testleak.ReapTest(t) })
	return ch
}

// until reads events until pred matches one, failing on error or timeout.
func (ch *acpFlowChat) until(what string, pred func(acpFlowEvent) bool) acpFlowEvent {
	ch.t.Helper()
	timeout := time.After(20 * time.Second)
	for {
		select {
		case e, ok := <-ch.events:
			if !ok {
				ch.t.Fatalf("stream closed while waiting for %s; events so far: %+v", what, ch.all)
			}
			ch.all = append(ch.all, e)
			if pred(e) {
				return e
			}
			if e.Event == "error" {
				ch.t.Fatalf("error event while waiting for %s: %s", what, e.Message)
			}
		case <-timeout:
			ch.t.Fatalf("timed out waiting for %s; events so far: %+v", what, ch.all)
		}
	}
}

func (ch *acpFlowChat) send(text string) {
	ch.t.Helper()
	b, _ := json.Marshal(map[string]string{"text": text})
	if _, err := ch.in.Write(append(b, '\n')); err != nil {
		ch.t.Fatal(err)
	}
}

func (ch *acpFlowChat) ready() {
	ch.until("ready", func(e acpFlowEvent) bool { return e.Event == "ready" })
}

// turn sends text and returns the assistant text, the result event's session
// and how many confirm cards appeared before the result.
func (ch *acpFlowChat) turn(text string) (reply, session string, cards int) {
	ch.t.Helper()
	ch.send(text)
	var sb strings.Builder
	ch.until("result of "+text, func(e acpFlowEvent) bool {
		switch e.Event {
		case "confirm":
			cards++
		case "session":
			session = e.Session
		case "message", "delta":
			if e.Role != "user" && !e.Historical {
				sb.WriteString(e.Text)
			}
		}
		return e.Event == "result"
	})
	return sb.String(), session, cards
}

func TestACPPresetAgentsEverydayFlow(t *testing.T) {
	fakes, err := filepath.Abs(filepath.Join("..", "fakeagents"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := exec.LookPath("python3"); err != nil {
		t.Skip("python3 is needed for the fake ACP peers")
	}
	for _, preset := range []string{"opencode", "copilot", "cursor"} {
		preset := preset
		t.Run(preset, func(t *testing.T) {
			t.Parallel()
			c := newCLI(t)
			project := "acp-flow-" + preset
			c.gitRepo(project)
			// PATH carries only the fake binaries first: the preset's real
			// command name (copilot, opencode, cursor-agent) resolves to the fake.
			bin := t.TempDir()
			for _, name := range []string{"copilot", "opencode", "cursor-agent"} {
				if err := os.Symlink(filepath.Join(fakes, name), filepath.Join(bin, name)); err != nil {
					t.Fatal(err)
				}
			}
			env := []string{"PATH=" + bin + ":" + os.Getenv("PATH"),
				"FAKE_AGENT_LOG=" + filepath.Join(c.home, "fake.log"),
				"FAKE_AGENT_SLOW_SECONDS=20",
				// The copilot fake keeps the session files the real CLI keeps, here;
				// Commandem reads them to show a saved session without starting it.
				"COPILOT_HOME=" + filepath.Join(c.home, "copilot-home")}
			peerStarts := func() int {
				b, _ := os.ReadFile(filepath.Join(c.home, "fake.log"))
				return strings.Count(string(b), `"event": "peer-start"`)
			}
			if out, stderr, code := c.runEnv(env, "acp", "add", preset, "--preset", preset, "--sandbox", "none", "--json"); code != 0 {
				t.Fatalf("acp add: %d %s %s", code, out, stderr)
			}
			agent := "acp:" + preset
			standard := []string{"--mode", "default", "--autonomy", "standard", "--approve"}

			// 1. two messages, one session, shared context.
			a := acpFlowStart(t, c, project, agent, env, standard...)
			a.ready()
			r1, session, _ := a.turn("first message")
			if !strings.Contains(r1, "context=0") {
				t.Fatalf("first reply %q", r1)
			}
			r2, _, _ := a.turn("second message")
			if !strings.Contains(r2, "context=1") || !strings.Contains(r2, "prev=first message") {
				t.Fatalf("second message did not share context: %q", r2)
			}
			if session == "" {
				for _, e := range a.all {
					if e.Event == "session" {
						session = e.Session
					}
				}
			}
			if session == "" {
				t.Fatalf("no session id surfaced: %+v", a.all)
			}

			// 3. Stop keeps the chat usable.
			a.send("fake:slow keep going")
			a.until("partial reply", func(e acpFlowEvent) bool { return strings.Contains(e.Text, "working on it") })
			if _, err := a.in.Write([]byte("{\"interrupt\":true}\n")); err != nil {
				t.Fatal(err)
			}
			a.until("stop notice", func(e acpFlowEvent) bool {
				return e.Event == "error" && strings.Contains(e.Message, "interrupted; the conversation is retained")
			})
			r3, _, _ := a.turn("after stop")
			if !strings.Contains(r3, "FAKE-") || !strings.Contains(r3, "context=2") {
				t.Fatalf("message after Stop did not continue the session: %q", r3)
			}
			a.closeF()
			_ = a.cmd.Wait()

			// 2. relaunch resumes the saved session and shows its history.
			startsBefore := peerStarts()
			b := acpFlowStart(t, c, project, agent, env, append([]string{"--resume", session}, standard...)...)
			b.ready()
			if preset == "copilot" {
				// Copilot has a local reader: the history shows before ready from its
				// session files and the agent is NOT started just to show it.
				if got := peerStarts(); got != startsBefore {
					t.Fatalf("Copilot was started to show history: peer starts %d -> %d", startsBefore, got)
				}
				shown := 0
				for _, e := range b.all {
					if e.Historical {
						shown++
					}
				}
				if shown == 0 {
					t.Fatalf("no history was shown before ready: %+v", b.all)
				}
			}
			var history []string
			for _, e := range b.all {
				if e.Historical {
					history = append(history, e.Text)
				}
			}
			r4, _, _ := b.turn("after relaunch")
			for _, e := range b.all {
				if e.Historical {
					history = append(history, e.Text)
				}
			}
			joined := strings.Join(history, "\n")
			if !strings.Contains(joined, "first message") || !strings.Contains(joined, "second message") {
				t.Fatalf("relaunch did not show history: %q (events %+v)", joined, b.all)
			}
			if !strings.Contains(r4, "context=3") {
				t.Fatalf("relaunched chat lost context: %q", r4)
			}

			// 4a. control: standard autonomy DOES raise a card for an ordinary
			// command, so the zero below is a real measurement. (Answering the
			// card is TestACPPresetAgentsCardIsAnswerable.)
			b.send("fake:tool ls -la")
			b.until("approval card", func(e acpFlowEvent) bool { return e.Event == "confirm" })
			_, _ = b.in.Write([]byte("{\"interrupt\":true}\n")) // do not wait out the card's timeout
			b.closeF()
			_ = b.cmd.Wait()

			// 4b. Full auto: zero cards for the same command, and it was allowed.
			f := acpFlowStart(t, c, project, agent, env, "--mode", "bypassPermissions", "--autonomy", "full", "--approve")
			f.ready()
			reply, _, fullCards := f.turn("fake:tool ls -la")
			if fullCards != 0 || !strings.Contains(reply, "decision=allow") {
				t.Fatalf("Full auto: cards=%d reply=%q", fullCards, reply)
			}
		})
	}
}

// TestACPPresetAgentsCardIsAnswerable: an ACP agent's approval card must be
// answerable: chat gives acp:<name> an approval bridge (agentproxy.go), so the
// reply reaches the peer instead of being dropped as an unsupported control.
func TestACPPresetAgentsCardIsAnswerable(t *testing.T) {
	fakes, _ := filepath.Abs(filepath.Join("..", "fakeagents"))
	c := newCLI(t)
	c.gitRepo("acp-card")
	bin := t.TempDir()
	if err := os.Symlink(filepath.Join(fakes, "opencode"), filepath.Join(bin, "opencode")); err != nil {
		t.Fatal(err)
	}
	env := []string{"PATH=" + bin + ":" + os.Getenv("PATH"), "FAKE_AGENT_LOG=" + filepath.Join(c.home, "fake.log")}
	if _, stderr, code := c.runEnv(env, "acp", "add", "opencode", "--preset", "opencode", "--sandbox", "none"); code != 0 {
		t.Fatalf("acp add: %d %s", code, stderr)
	}
	ch := acpFlowStart(t, c, "acp-card", "acp:opencode", env, "--mode", "default", "--autonomy", "standard", "--approve")
	ch.ready()
	reply, _, cards := ch.turnApproving("fake:tool ls -la")
	if cards != 1 || !strings.Contains(reply, "decision=allow") {
		t.Fatalf("cards=%d reply=%q", cards, reply)
	}
}

// turnApproving is turn() for a gated command: it allows the first card.
func (ch *acpFlowChat) turnApproving(text string) (reply, session string, cards int) {
	ch.t.Helper()
	ch.send(text)
	var sb strings.Builder
	ch.until("result of "+text, func(e acpFlowEvent) bool {
		switch e.Event {
		case "confirm":
			cards++
			b, _ := json.Marshal(map[string]string{"confirm_id": e.ConfirmID, "decision": "allow"})
			_, _ = ch.in.Write(append(b, '\n'))
		case "message", "delta":
			if e.Role != "user" && !e.Historical {
				sb.WriteString(e.Text)
			}
		}
		return e.Event == "result"
	})
	return sb.String(), session, cards
}

// An app-shaped launch carries the tier as COMMANDEM_CHAT_AUTONOMY (no
// --autonomy flag). "full" must reach Go's Full branch for an ACP agent (zero
// cards for an ordinary command); "standard" must still raise the card. This
// is the contract CommandemChat.launchAutonomy now keeps for acp: agents.
func TestACPAppShapedLaunchReachesTheChosenTier(t *testing.T) {
	fakes, _ := filepath.Abs(filepath.Join("..", "fakeagents"))
	c := newCLI(t)
	c.gitRepo("acp-tier")
	bin := t.TempDir()
	if err := os.Symlink(filepath.Join(fakes, "copilot"), filepath.Join(bin, "copilot")); err != nil {
		t.Fatal(err)
	}
	base := []string{"PATH=" + bin + ":" + os.Getenv("PATH"), "FAKE_AGENT_LOG=" + filepath.Join(c.home, "fake.log")}
	if _, stderr, code := c.runEnv(base, "acp", "add", "copilot", "--preset", "copilot", "--sandbox", "none"); code != 0 {
		t.Fatalf("acp add: %d %s", code, stderr)
	}
	// Full: the app passes the bypass mode and the env tier.
	full := acpFlowStart(t, c, "acp-tier", "acp:copilot", append(base, "COMMANDEM_CHAT_AUTONOMY=full"),
		"--mode", "bypassPermissions", "--approve")
	full.ready()
	reply, _, cards := full.turn("fake:tool ls -la")
	if cards != 0 || !strings.Contains(reply, "decision=allow") {
		t.Fatalf("Full via env: cards=%d reply=%q", cards, reply)
	}
	// Standard keeps the card.
	std := acpFlowStart(t, c, "acp-tier", "acp:copilot", append(base, "COMMANDEM_CHAT_AUTONOMY=standard"),
		"--mode", "default", "--approve")
	std.ready()
	std.send("fake:tool ls -la")
	std.until("approval card", func(e acpFlowEvent) bool { return e.Event == "confirm" })
	_, _ = std.in.Write([]byte("{\"interrupt\":true}\n"))
}
