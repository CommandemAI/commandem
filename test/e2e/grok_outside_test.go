package e2e

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A write outside the project root is refused before any card is shown, even
// when the Grok sandbox would have allowed the location (e.g. /tmp).
func TestGrokChatRefusesWritesOutsideProject(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	outside := filepath.Join(t.TempDir(), "outside.txt")
	_, errMsg, ok, confirms := grokTurn(t, c, outside, "allow", nil, nil)
	if confirms != 0 {
		t.Fatalf("an outside-project write must not reach the human: confirms=%d", confirms)
	}
	if _, err := os.Stat(outside); err == nil {
		t.Fatal("outside-project write happened")
	}
	if errMsg != "" || !ok {
		t.Fatalf("the turn should finish cleanly after the denial: ok=%v err=%q", ok, errMsg)
	}
	// An in-project write is unchanged: it still reaches the human.
	c2 := newCLI(t)
	inside := c2.home + "/Code/grok-defaults/inside.txt"
	if _, _, _, n := grokTurn(t, c2, inside, "allow", nil, nil); n != 1 {
		t.Fatalf("inside-project write must still prompt: confirms=%d", n)
	}
	if data, err := os.ReadFile(inside); err != nil || !strings.Contains(string(data), "grok-e2e") {
		t.Fatalf("inside-project allowed write lost: %v %q", err, data)
	}
}

// Real Grok Build's permission request names the path only in its title (and
// an earlier tool_call's rawInput); the refusal must still fire before a card.
func TestGrokChatRefusesOutsideWriteInRealGrokShape(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	outside := filepath.Join(t.TempDir(), "outside.txt")
	_, errMsg, ok, confirms := grokTurnShape(t, c, outside, "allow", nil, nil, true)
	if confirms != 0 {
		t.Fatalf("real-shape outside write reached the human: confirms=%d", confirms)
	}
	if _, err := os.Stat(outside); err == nil {
		t.Fatal("outside-project write happened")
	}
	if errMsg != "" || !ok {
		t.Fatalf("turn should finish: ok=%v err=%q", ok, errMsg)
	}
	c2 := newCLI(t)
	inside := c2.home + "/Code/grok-defaults/inside.txt"
	if _, _, _, n := grokTurnShape(t, c2, inside, "allow", nil, nil, true); n != 1 {
		t.Fatalf("real-shape inside write must still prompt: confirms=%d", n)
	}
}
