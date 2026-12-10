package e2e

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestGrokFleetSessionUsage(t *testing.T) {
	c := newCLI(t)
	home := filepath.Join(c.home, ".grok")
	marker := filepath.Join(c.home, "grok-probe")
	fake := filepath.Join(c.home, "fake-grok")
	ledger := supportPath(c.home, "chat_processes.json")
	for _, dir := range []string{home, filepath.Dir(ledger)} {
		if err := os.MkdirAll(dir, 0700); err != nil {
			t.Fatal(err)
		}
	}
	for name, data := range map[string]string{
		filepath.Join(home, "auth.json"): "{}",
		ledger:                           `[{"agent":"grok","account":"default","session_id":"one"},{"agent":"grok","account":"default","session_id":"two"},{"agent":"grok","account":"default","session_id":"one"},{"agent":"grok","session_id":"unowned"}]`,
	} {
		if err := os.WriteFile(name, []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
	}
	script := "#!/bin/sh\n" + "printf '%s\\n' \"$*\" >> '" + marker + "'\n" + `
[ "$1" = usage ] || exit 1
case "$2" in
one) echo '{"sessionId":"one","session":{"inputTokens":20,"outputTokens":7,"totalTokens":27,"modelCalls":2,"turnCount":1,"costUsdTicks":999},"turns":[]}' ;;
two) echo '{"sessionId":"two","session":{"inputTokens":10,"cachedReadTokens":0,"turnCount":2},"turns":[]}' ;;
*) exit 1 ;;
esac
`
	if err := os.WriteFile(fake, []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	env := []string{"COMMANDEM_GROK_BIN=" + fake, "GROK_HOME=" + home, "COMMANDEM_GROK_PANEL_PROBE=0"}
	for _, cached := range []bool{false, false, true} {
		args := []string{"usage", "--fleet", "--json"}
		if cached {
			args = append(args, "--cached")
		}
		out, stderr, code := c.runEnv(env, args...)
		if code != 0 {
			t.Fatalf("usage exit %d: %s", code, stderr)
		}
		var report struct {
			Rows []struct {
				Provider      string   `json:"provider"`
				UsedPct       *float64 `json:"used_pct"`
				LimitState    string   `json:"limit_state"`
				SessionTotals struct {
					InputTokens      *int64 `json:"input_tokens"`
					OutputTokens     *int64 `json:"output_tokens"`
					CachedReadTokens *int64 `json:"cached_read_tokens"`
					ReasoningTokens  *int64 `json:"reasoning_tokens"`
					TotalTokens      *int64 `json:"total_tokens"`
					ModelCalls       *int64 `json:"model_calls"`
					TurnCount        *int64 `json:"turn_count"`
					Source           string
					AsOf             string `json:"as_of"`
					Sessions         int
				} `json:"session_totals"`
			}
		}
		if err := json.Unmarshal([]byte(out), &report); err != nil {
			t.Fatal(err)
		}
		var found bool
		for _, row := range report.Rows {
			if row.Provider != "grok" {
				continue
			}
			found = true
			x := row.SessionTotals
			if row.UsedPct != nil || row.LimitState != "unknown" || x.Source == "" || x.AsOf == "" || x.Sessions != 2 ||
				x.InputTokens == nil || *x.InputTokens != 30 || x.CachedReadTokens == nil || *x.CachedReadTokens != 0 ||
				x.ReasoningTokens != nil || x.TurnCount == nil || *x.TurnCount != 3 ||
				x.OutputTokens == nil || *x.OutputTokens != 7 || x.TotalTokens == nil || *x.TotalTokens != 27 ||
				x.ModelCalls == nil || *x.ModelCalls != 2 {
				t.Fatalf("bad Grok usage row: %+v", row)
			}
		}
		if !found {
			t.Fatal("no Grok row")
		}
	}
	data, err := os.ReadFile(marker)
	if err != nil || strings.TrimSpace(string(data)) != "usage one\nusage two" {
		t.Fatalf("unexpected Grok commands: %q (%v)", data, err)
	}
}
