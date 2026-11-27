package e2e

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
)

// TestAttentionFeedbackVerb drives record, report and replay through the real
// binary: a false flag and a missed ask are stored (redacted, and with no text
// for a private chat), the weekly report counts the false flag against the rule
// the live rules derived, and replay grades the stored corpus.
func TestAttentionFeedbackVerb(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	secret := "sk-ant-api03-" + strings.Repeat("a1B2c3D4", 6)

	out, stderr, code := c.runStdin("Use "+secret+" for the call.\nWhich one do you want?",
		"attention-feedback", "record", "--label", "false_flag", "--turn", "turn-1",
		"--agent", "claude", "--text-stdin", "--json")
	if code != 0 {
		t.Fatalf("record: exit %d stderr=%s", code, stderr)
	}
	var rec struct {
		Recorded struct {
			Rule       string `json:"rule"`
			TextStored bool   `json:"text_stored"`
		} `json:"recorded"`
	}
	if err := json.Unmarshal([]byte(out), &rec); err != nil || rec.Recorded.Rule != "awaiting_decision" || !rec.Recorded.TextStored {
		t.Fatalf("record json: %v %s", err, out)
	}
	if _, stderr, code = c.runStdin("Pick one?\n```options\na\nb\n```",
		"attention-feedback", "record", "--label", "missed_ask", "--turn", "turn-2",
		"--privacy", "incognito", "--text-stdin"); code != 0 {
		t.Fatalf("private record: exit %d stderr=%s", code, stderr)
	}
	b, err := os.ReadFile(supportPath(c.home, "attention_feedback.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(b), secret) || strings.Contains(string(b), "Pick one") {
		t.Fatalf("corpus kept a secret or private text:\n%s", b)
	}

	out, _, code = c.run("attention-feedback", "report", "--json")
	var rep struct {
		FalseFlags []struct {
			Rule  string `json:"rule"`
			Count int    `json:"count"`
		} `json:"false_flags"`
	}
	if err := json.Unmarshal([]byte(out), &rep); err != nil || code != 0 ||
		len(rep.FalseFlags) != 1 || rep.FalseFlags[0].Rule != "awaiting_decision" || rep.FalseFlags[0].Count != 1 {
		t.Fatalf("report: %v exit %d %s", err, code, out)
	}

	out, _, code = c.run("attention-feedback", "replay", "--json")
	var rp struct {
		Replay struct {
			Replayed int  `json:"replayed"`
			Skipped  int  `json:"skipped"`
			Advisory bool `json:"advisory"`
		} `json:"replay"`
	}
	// The false flag still fires today, so replay grades it a miss: exit 1.
	if err := json.Unmarshal([]byte(out), &rp); err != nil || code != 1 ||
		rp.Replay.Replayed != 1 || rp.Replay.Skipped != 1 || !rp.Replay.Advisory {
		t.Fatalf("replay: %v exit %d %s", err, code, out)
	}

	out, _, code = c.run("attention-feedback", "acks", "--json")
	var acks struct {
		Acknowledged []string `json:"acknowledged"`
	}
	if err := json.Unmarshal([]byte(out), &acks); err != nil || code != 0 || len(acks.Acknowledged) != 1 || acks.Acknowledged[0] != "turn-1" {
		t.Fatalf("acks: %v exit %d %s (turn-1 is the false flag; turn-2 is a missed ask)", err, code, out)
	}

	if _, _, code = c.run("attention-feedback", "record", "--label", "bogus", "--turn", "x"); code != 2 {
		t.Fatalf("bad label exit %d, want 2", code)
	}
}
