package agents

import (
	"bufio"
	"encoding/json"
	"fmt"
	"net"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/approvals"
)

// m-88c1f9a0: a card's remote approval target (socket, nonce) must be
// persisted BEFORE the card is shown, or a notification Allow that arrives
// first finds "no pending approval" and never reaches the live gate. observe
// used to only queue the registry write and return, after which the caller
// emitted the card at once.
func TestApprovalBridgePersistsTargetBeforeTheCardIsShown(t *testing.T) {
	t.Setenv("COMMANDEM_SUPPORT_DIR", t.TempDir())
	decisions := make(chan decisionLine, 16)
	b, err := newProviderApprovalBridge("Fixture", false, time.Minute, decisions)
	if err != nil {
		t.Fatal(err)
	}
	defer b.close()
	for i := 0; i < 50; i++ {
		id := fmt.Sprintf("persist-%d", i)
		b.observe(ChatEvent{Event: "confirm", ConfirmID: id, Tool: "Bash", ToolInput: "echo hi"})
		e, ok, err := approvals.Get(id)
		if err != nil || !ok {
			t.Fatalf("card %d: target not persisted when observe returned (ok=%v err=%v)", i, ok, err)
		}
		if e.Socket == "" || e.Nonce == "" {
			t.Fatalf("card %d: persisted target lacks socket or nonce: %+v", i, e)
		}
	}
}

// The notification path end to end, as `approve-tool` runs it: read the
// target from the registry the moment the card exists, send an Allow with
// its nonce over its socket, and the decision reaches the live gate's
// channel. On the old code the registry read finds nothing, so this fails
// before any socket is dialed.
func TestApprovalBridgeNotificationAllowReachesTheLiveGate(t *testing.T) {
	t.Setenv("COMMANDEM_SUPPORT_DIR", t.TempDir())
	decisions := make(chan decisionLine, 4)
	b, err := newProviderApprovalBridge("Fixture", false, time.Minute, decisions)
	if err != nil {
		t.Fatal(err)
	}
	defer b.close()
	b.observe(ChatEvent{Event: "confirm", ConfirmID: "live-card", Tool: "Bash", ToolInput: "make test"})
	e, ok, err := approvals.Get("live-card")
	if err != nil || !ok {
		t.Fatalf("notification found no pending approval (ok=%v err=%v)", ok, err)
	}
	conn, err := net.Dial("unix", e.Socket)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	req, _ := json.Marshal(map[string]string{"type": "decision", "id": "live-card", "decision": "allow", "nonce": e.Nonce, "source": "notification"})
	if _, err := conn.Write(append(req, '\n')); err != nil {
		t.Fatal(err)
	}
	reply, _ := bufio.NewReader(conn).ReadString('\n')
	if !strings.Contains(reply, `"ok":true`) {
		t.Fatalf("bridge refused the notification Allow: %q", reply)
	}
	select {
	case d := <-decisions:
		if d.ConfirmID != "live-card" || d.Decision != "allow" || d.Source != "notification" {
			t.Fatalf("wrong decision reached the gate: %+v", d)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the Allow never reached the live gate")
	}
}
