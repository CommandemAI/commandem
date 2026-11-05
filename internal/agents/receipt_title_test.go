package agents

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestDeriveReceiptTitle(t *testing.T) {
	old := ReceiptMissionTitle
	defer func() { ReceiptMissionTitle = old }()
	ReceiptMissionTitle = func(ref string) string {
		if ref == "P@m-aaaaaaaa" {
			return "  Ship   the Overview  "
		}
		return ""
	}
	// Mission title wins over the goal.
	if got := DeriveReceiptTitle(Receipt{MissionRef: "P@m-aaaaaaaa", Task: "something else"}); got != "Ship the Overview" {
		t.Fatalf("mission title: %q", got)
	}
	// Unresolved Mission falls back to the first non-empty goal line.
	if got := DeriveReceiptTitle(Receipt{MissionRef: "P@m-bbbbbbbb", Task: "\n\n  Fix the parser \nsecond line"}); got != "Fix the parser" {
		t.Fatalf("goal fallback: %q", got)
	}
	// No Mission ref: goal line.
	if got := DeriveReceiptTitle(Receipt{Task: "Add a flag"}); got != "Add a flag" {
		t.Fatalf("goal: %q", got)
	}
	// Nothing usable stays empty (never fabricated).
	if got := DeriveReceiptTitle(Receipt{Task: " \n "}); got != "" {
		t.Fatalf("empty: %q", got)
	}
}

func TestDeriveReceiptTitleRedactsAndBounds(t *testing.T) {
	secret := "sk-ant-api03-" + strings.Repeat("a", 40)
	got := DeriveReceiptTitle(Receipt{Task: "use key " + secret + " now"})
	if strings.Contains(got, secret) {
		t.Fatalf("secret leaked into title: %q", got)
	}
	long := DeriveReceiptTitle(Receipt{Task: strings.Repeat("x", 500)})
	if n := len([]rune(long)); n != ReceiptTitleMax {
		t.Fatalf("bound: %d runes", n)
	}
}

func TestOldReceiptWithoutTitleStaysUntitled(t *testing.T) {
	var r Receipt
	if err := json.Unmarshal([]byte(`{"project":"P","task":"a goal","kind":"autopilot","reason":"done","finished_at":"2026-01-01T00:00:00Z"}`), &r); err != nil {
		t.Fatal(err)
	}
	if r.Title != "" {
		t.Fatalf("an old receipt must not gain a title on read: %q", r.Title)
	}
	b, _ := json.Marshal(r)
	if strings.Contains(string(b), `"title"`) {
		t.Fatalf("empty title must be omitted from the wire: %s", b)
	}
}

func TestAppendReceiptWritesTitle(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	if err := AppendReceipt(Receipt{Project: "P", Task: "Write the thing\nmore", Kind: "autopilot", Reason: "done"}); err != nil {
		t.Fatal(err)
	}
	got, err := RecentReceipts(5)
	if err != nil || len(got) != 1 || got[0].Title != "Write the thing" {
		t.Fatalf("got %+v err %v", got, err)
	}
}
