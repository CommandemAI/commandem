package agents

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

func TestClaudeTurnRetainsSessionAfterFailure(t *testing.T) {
	for _, exit := range []string{"0", "1"} {
		t.Run("exit-"+exit, func(t *testing.T) {
			t.Setenv("COMMANDEM_HOME", t.TempDir())
			t.Setenv("COMMANDEM_EGRESS_SANDBOX", "0")
			t.Setenv("COMMANDEM_SANDBOX_WRITABLE", "")
			dir := t.TempDir()
			bin := filepath.Join(dir, "fake-claude")
			script := "#!/bin/sh\ncat <<'JSON'\n" +
				`{"type":"system","subtype":"init","session_id":"failed-turn-session"}` + "\n" +
				`{"type":"result","is_error":true,"result":"turn failed","session_id":"failed-turn-session","total_cost_usd":0.25}` +
				"\nJSON\nexit " + exit + "\n"
			if err := os.WriteFile(bin, []byte(script), 0700); err != nil {
				t.Fatal(err)
			}
			t.Setenv("COMMANDEM_CLAUDE_BIN", bin)
			_, sid, cost, err := runClaudeTurnLocked(context.Background(), dir, "test", "acceptEdits", "", "", "", 0, false, nil)
			if err == nil || sid != "failed-turn-session" || cost != 0.25 {
				t.Fatalf("session=%q cost=%v err=%v", sid, cost, err)
			}
		})
	}
}
