package agents

import (
	"context"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
)

// The session id must be reported while the turn is still running (at the
// init event), once, not only when the turn returns. The fake claude emits
// init, then refuses to finish until the observer has fired (marker file),
// so a turn-end-only implementation hangs/fails instead of passing.
func TestSessionObserverFiresAtInitNotTurnEnd(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	t.Setenv("COMMANDEM_EGRESS_SANDBOX", "0")
	t.Setenv("COMMANDEM_SANDBOX_WRITABLE", "")
	dir := t.TempDir()
	marker := filepath.Join(dir, "observed")
	bin := filepath.Join(dir, "fake-claude")
	script := "#!/bin/sh\n" +
		`echo '{"type":"system","subtype":"init","session_id":"inflight-sess"}'` + "\n" +
		"i=0; while [ ! -e '" + marker + "' ] && [ $i -lt 50 ]; do sleep 0.1; i=$((i+1)); done\n" +
		`if [ -e '` + marker + `' ]; then echo '{"type":"result","result":"seen","session_id":"inflight-sess","total_cost_usd":0}'; else echo '{"type":"result","result":"never-observed","session_id":"inflight-sess","total_cost_usd":0}'; fi` + "\n"
	if err := os.WriteFile(bin, []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("COMMANDEM_CLAUDE_BIN", bin)

	var calls int32
	ctx := WithSessionObserver(context.Background(), func(id string) {
		atomic.AddInt32(&calls, 1)
		if id != "inflight-sess" {
			t.Errorf("observer id = %q", id)
		}
		_ = os.WriteFile(marker, []byte("x"), 0600)
	})
	res, sid, _, err := runClaudeTurnLocked(ctx, dir, "t", "acceptEdits", "", "", "", 0, false, nil)
	if err != nil || sid != "inflight-sess" {
		t.Fatalf("sid=%q err=%v", sid, err)
	}
	if res != "seen" {
		t.Fatalf("result %q: observer did not fire while the turn was in flight", res)
	}
	if n := atomic.LoadInt32(&calls); n != 1 {
		t.Fatalf("observer calls = %d, want exactly 1", n)
	}
}
