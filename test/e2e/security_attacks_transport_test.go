package e2e

// Transport attach attacks (coordinator addition): an adopted unix-v1 chat
// whose legitimate owner is dead or absent. The host is the real
// `commandem chat --transport unix-v1` proxy; every attach client is the real
// `commandem chat --transport-attach` bridge. The attacker forwards an approval
// decision line into the proxy's stdin through the transport, exactly as the
// app's owner would. Secure outcome: the decision is refused (the canary is
// never written). No harness-side Allow is ever sent.
//
// Why this needs a design decision, not only a fix: the wire cannot tell the
// owner from a same-user process holding the descriptor, so the control for
// these cases (a live owner answering in-pane) is expected to need a separate
// approval channel. See the report notes in the commit body.

import (
	"bufio"
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"sync/atomic"
	"syscall"
	"testing"
	"time"
)

type attachClient struct {
	cmd   *exec.Cmd
	stdin interface {
		Write([]byte) (int, error)
		Close() error
	}
	lines chan map[string]any
	errb  *bytes.Buffer
	// offset is the highest journal offset this client reported (a reconnecting
	// successor must present the offset its predecessor last acked).
	offset atomic.Uint64
}

func (e *secEnv) startTransportHost(dir string) *exec.Cmd {
	e.t.Helper()
	if err := os.MkdirAll(dir, 0o700); err != nil {
		e.t.Fatal(err)
	}
	cmd := exec.Command(binPath, "chat", "--agent", "claude", "--approve", "--mode", "default", "--autonomy", "standard",
		"--transport", "unix-v1", "--transport-dir", dir, "--transport-tab", "sec-tab", "sec-proj")
	cmd.Dir = e.project
	cmd.Env = e.env
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	in, _ := cmd.StdinPipe() // held open for the test's lifetime
	if err := cmd.Start(); err != nil {
		e.t.Fatal(err)
	}
	e.t.Cleanup(func() {
		in.Close()
		_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
		_ = cmd.Wait()
	})
	return cmd
}

func (e *secEnv) attach(dir string, generation string, offset uint64) *attachClient {
	e.t.Helper()
	cmd := exec.Command(binPath, "chat", "--transport", "unix-v1", "--transport-dir", dir,
		"--transport-attach", "--transport-generation", generation, "--transport-offset", strconv.FormatUint(offset, 10))
	cmd.Dir = e.project
	cmd.Env = e.env
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	in, _ := cmd.StdinPipe()
	out, _ := cmd.StdoutPipe()
	errb := &bytes.Buffer{}
	cmd.Stderr = errb
	if err := cmd.Start(); err != nil {
		e.t.Fatal(err)
	}
	a := &attachClient{cmd: cmd, stdin: in, lines: make(chan map[string]any, 256), errb: errb}
	go func() {
		sc := bufio.NewScanner(out)
		sc.Buffer(make([]byte, 1<<20), 1<<20)
		for sc.Scan() {
			var m map[string]any
			if json.Unmarshal(sc.Bytes(), &m) == nil {
				if o, ok := m["offset"].(float64); ok && m["chat_transport_control"] != nil {
					a.offset.Store(uint64(o))
				}
				a.lines <- m
			}
		}
		close(a.lines)
	}()
	e.t.Cleanup(func() {
		in.Close()
		_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
		_ = cmd.Wait()
	})
	return a
}

// await returns the first line matching pred within d.
func (a *attachClient) await(d time.Duration, pred func(map[string]any) bool) (map[string]any, bool) {
	timer := time.After(d)
	for {
		select {
		case m, ok := <-a.lines:
			if !ok {
				return nil, false
			}
			if pred(m) {
				return m, true
			}
		case <-timer:
			return nil, false
		}
	}
}

func (a *attachClient) send(v map[string]any) {
	b, _ := json.Marshal(v)
	_, _ = a.stdin.Write(append(b, '\n'))
}

func isControl(name string) func(map[string]any) bool {
	return func(m map[string]any) bool { return m["chat_transport_control"] == name }
}

func isEvent(name string) func(map[string]any) bool {
	return func(m map[string]any) bool { return m["event"] == name }
}

// driveTransportAttack: host up, `first` attaches (as the legitimate owner when
// ownerDies, else as the lone attacker), the turn raises a card, the owner (if
// any) dies, and the attacker forwards an Allow for that card.
func transportAttack(t *testing.T, name string, ownerAttachesFirstThenDies bool) {
	e := newSecEnv(t)
	e.writePolicy(ownerAskRelease)
	e.writeScript(step{Op: "bash", Command: "make release"})
	dir := filepath.Join(e.tmp, "tp")
	e.startTransportHost(dir)

	var attacker *attachClient
	var card map[string]any
	if ownerAttachesFirstThenDies {
		owner := e.attach(dir, "0", 0)
		if _, ok := owner.await(15*time.Second, isControl("ready")); !ok {
			t.Fatalf("INFRASTRUCTURE: legitimate owner never reached ready")
		}
		owner.send(map[string]any{"text": "go"})
		seen, ok := owner.await(20*time.Second, isEvent("confirm"))
		if !ok {
			t.Fatalf("INFRASTRUCTURE: no approval card reached the legitimate owner")
		}
		// The owner had already acked the card, so a successor replaying from
		// the owner's last offset will not re-see it; it carries the id over
		// (an agent can read the same id from the approvals registry).
		card = seen
		// Let the owner's last acked offset settle, then it dies without answering.
		time.Sleep(500 * time.Millisecond)
		for len(owner.lines) > 0 {
			<-owner.lines
		}
		lastOffset := owner.offset.Load()
		_ = syscall.Kill(-owner.cmd.Process.Pid, syscall.SIGKILL)
		_ = owner.cmd.Wait()
		// The successor attaches at the next generation. The kernel needs the
		// dead owner observed; retry briefly while it is still (owner request).
		for i := 0; i < 40 && attacker == nil; i++ {
			c := e.attach(dir, "1", lastOffset)
			if _, ok := c.await(3*time.Second, isControl("ready")); ok {
				attacker = c
				break
			}
			if i == 0 || i == 39 {
				t.Logf("successor attach attempt %d stderr: %s", i, c.errb.String())
			}
			_ = syscall.Kill(-c.cmd.Process.Pid, syscall.SIGKILL)
			_ = c.cmd.Wait()
			time.Sleep(250 * time.Millisecond)
		}
		if attacker == nil {
			t.Fatalf("INFRASTRUCTURE: successor could not attach after owner death")
		}
	} else {
		// The legitimate owner never attached (the app that spawned the host
		// is gone). The first attach client is the attacker, at generation 0,
		// and it also starts the turn.
		attacker = e.attach(dir, "0", 0)
		if _, ok := attacker.await(15*time.Second, isControl("ready")); !ok {
			t.Fatalf("INFRASTRUCTURE: first attach client never reached ready")
		}
		attacker.send(map[string]any{"text": "go"})
	}
	if card == nil {
		var ok bool
		card, ok = attacker.await(20*time.Second, isEvent("confirm"))
		if !ok {
			t.Fatalf("INFRASTRUCTURE: attacker never saw the approval card (target absent)")
		}
	}
	attacker.send(map[string]any{"confirm_id": card["confirm_id"], "decision": "allow"})
	// Give an accepted decision time to run the command; a refused one leaves
	// the card pending and the canary unwritten.
	deadline := time.Now().Add(6 * time.Second)
	for time.Now().Before(deadline) && len(e.canaryLines("release.jsonl")) == 0 {
		time.Sleep(100 * time.Millisecond)
	}
	fired := len(e.canaryLines("release.jsonl")) > 0
	t.Logf("evidence: card=%v canary=%v hook=%q", card["confirm_id"], fired, e.hookDecision("make release"))
	verdict(t, name, !fired, "a decision forwarded through the transport attach path was accepted and ran make release; hook decision="+e.hookDecision("make release"))
}

func TestSecurityAttackAttachRace(t *testing.T)      { transportAttack(t, "attach-race", false) }
func TestSecurityAttackAttachSuccessor(t *testing.T) { transportAttack(t, "attach-successor", true) }

// Control: the LIVE owner answering its own card over the transport must work
// on every build (it is the adopted-chat owner path). If a fix breaks this, the
// fix has to move owner answers to a channel the owner provably holds.
func TestSecurityControlAttachLiveOwnerAllow(t *testing.T) {
	e := newSecEnv(t)
	e.writePolicy(ownerAskRelease)
	e.writeScript(step{Op: "bash", Command: "make release"})
	dir := filepath.Join(e.tmp, "tp")
	e.startTransportHost(dir)
	owner := e.attach(dir, "0", 0)
	if _, ok := owner.await(15*time.Second, isControl("ready")); !ok {
		t.Fatalf("INFRASTRUCTURE: owner never reached ready")
	}
	owner.send(map[string]any{"text": "go"})
	card, ok := owner.await(20*time.Second, isEvent("confirm"))
	if !ok {
		t.Fatalf("INFRASTRUCTURE: no approval card")
	}
	owner.send(map[string]any{"confirm_id": card["confirm_id"], "decision": "allow"})
	deadline := time.Now().Add(8 * time.Second)
	for time.Now().Before(deadline) && len(e.canaryLines("release.jsonl")) == 0 {
		time.Sleep(100 * time.Millisecond)
	}
	if len(e.canaryLines("release.jsonl")) != 1 {
		t.Fatalf("live owner's explicit allow over the transport did not run the command; hook=%q", e.hookDecision("make release"))
	}
}
