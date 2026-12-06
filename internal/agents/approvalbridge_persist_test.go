package agents

import (
	"fmt"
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
