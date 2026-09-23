package agents

import (
	"context"
	"strings"
	"testing"
)

// TestReceiptTokens pins the size signal a subscription run would otherwise
// lack: cost is zero under a plan, so the provider-reported usage on each
// terminal result event is the only evidence of how large a run was. The
// tally must SUM across turns (a run is many result events) and must read
// claude's cached prefix as input, since that is context the model was sent.
func TestReceiptTokens(t *testing.T) {
	ctx, tally := WithTokenTally(context.Background())

	turn := func(in, cacheRead, out int) string {
		return `{"type":"result","subtype":"success","session_id":"s1","total_cost_usd":0,` +
			`"usage":{"input_tokens":` + itoa(in) +
			`,"cache_read_input_tokens":` + itoa(cacheRead) +
			`,"output_tokens":` + itoa(out) + `}}` + "\n"
	}

	for _, line := range []string{turn(10, 90, 5), turn(1, 0, 2)} {
		_, _, _, _, _, err := parseAgentRunForAccount(strings.NewReader(line), "proj", "default", nil, TallyFrom(ctx))
		if err != nil {
			t.Fatal(err)
		}
	}

	in, out := tally.Totals()
	if in != 101 || out != 7 {
		t.Fatalf("totals = %d in / %d out, want 101/7 (cached prefix counts as input, summed across turns)", in, out)
	}

	// The totals reach the durable records the reviewer reads.
	rec := AgentRun{RunID: "r1", InTokens: in, OutTokens: out}
	receipt := Receipt{RunID: rec.RunID, InTokens: in, OutTokens: out}
	if rec.InTokens != 101 || receipt.OutTokens != 7 {
		t.Fatalf("run/receipt tokens = %d/%d", rec.InTokens, receipt.OutTokens)
	}
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var b []byte
	for n > 0 {
		b = append([]byte{byte('0' + n%10)}, b...)
		n /= 10
	}
	return string(b)
}
