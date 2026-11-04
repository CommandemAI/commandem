package agents

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestSetCheckKindsAndNone(t *testing.T) {
	var r Receipt
	r.SetCheck(CheckSpec{}, CheckPassed)
	if r.CheckKind != "none" || r.CheckOutcome != "" || r.CheckLabel != "" {
		t.Fatalf("none must carry no outcome: %+v", r)
	}
	r.SetCheck(CheckSpec{Command: "go test ./...", URL: "http://127.0.0.1:3000/", Until: "test -f x", Gate: "g1"}, CheckFailed)
	if r.CheckKind != "command,url,until,gate" || r.CheckOutcome != "failed" {
		t.Fatalf("kinds: %+v", r)
	}
	for _, want := range []string{"command: go test", "url: http://127.0.0.1:3000/", "until: test -f x", "gate: g1"} {
		if !strings.Contains(r.CheckLabel, want) {
			t.Errorf("label %q missing %q", r.CheckLabel, want)
		}
	}
}

func TestSetCheckRedactsAndBoundsLabel(t *testing.T) {
	t.Setenv("COMMANDEM_NO_REDACT", "1") // display redaction off must not leak to disk
	tok := "ghp_1234567890abcdefghijklmnopqrstuvwxyz"
	var r Receipt
	r.SetCheck(CheckSpec{Command: "curl -H 'Authorization: " + tok + "' x && " + strings.Repeat("a", 500)}, CheckNotRun)
	b, _ := json.Marshal(r)
	if strings.Contains(string(b), tok) {
		t.Fatalf("token stored: %s", b)
	}
	if n := len([]rune(r.CheckLabel)); n > checkLabelMax {
		t.Fatalf("label %d runes", n)
	}
}

func TestCheckOutcomeFor(t *testing.T) {
	cmd := CheckSpec{Command: "make test"}
	until := CheckSpec{Until: "true"}
	both := CheckSpec{Command: "make test", Until: "true"}
	cases := []struct {
		spec   CheckSpec
		reason string
		fails  int
		want   string
	}{
		{CheckSpec{}, "verified", 0, ""},
		{cmd, "verified", 2, "passed"},
		{cmd, "max-turns", 3, "failed"},
		{cmd, "budget", 0, "not_run"},
		{until, "until", 1, "passed"},
		{both, "until", 0, "not_run"}, // until fired; the verify command never ran
	}
	for _, c := range cases {
		if got := c.spec.OutcomeFor(c.reason, c.fails); got != c.want {
			t.Errorf("%+v %s/%d: got %q want %q", c.spec, c.reason, c.fails, got, c.want)
		}
	}
}

// Receipts written before the fields existed decode, stay valid and read as
// unrecorded; new fields are omitted when unset.
func TestOldReceiptShapesStillDecode(t *testing.T) {
	old := `{"project":"P","task":"t","kind":"autopilot","reason":"verified","verify_fails":1,"finished_at":"2026-10-01T00:00:00Z"}`
	var r Receipt
	if err := json.Unmarshal([]byte(old), &r); err != nil {
		t.Fatal(err)
	}
	if r.CheckKind != "" || r.CheckLabel != "" || r.CheckOutcome != "" || r.Reason != "verified" {
		t.Fatalf("%+v", r)
	}
	b, _ := json.Marshal(r)
	if strings.Contains(string(b), "check_") {
		t.Fatalf("unset fields must be omitted: %s", b)
	}
	// A future writer's unknown keys are ignored too.
	if err := json.Unmarshal([]byte(`{"project":"P","reason":"x","check_kind":"command","check_future":1}`), &r); err != nil || r.CheckKind != "command" {
		t.Fatalf("%v %+v", err, r)
	}
}
