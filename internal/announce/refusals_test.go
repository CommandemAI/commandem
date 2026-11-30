package announce

import (
	"strings"
	"testing"
	"time"
)

func TestRefusalLogRoundTripIsContentFree(t *testing.T) {
	t.Setenv("COMMANDEM_SUPPORT_DIR", t.TempDir())
	now := time.Now().UTC()
	if err := RecordRefusal(Refusal{At: now, Code: "draft_not_allowed", Cause: "--draft is not allowed with a named destination", To: "@x", From: "claude"}); err != nil {
		t.Fatal(err)
	}
	got, err := ListRefusals(0)
	if err != nil || len(got) != 1 {
		t.Fatalf("got %v err %v", got, err)
	}
	if got[0].Code != "draft_not_allowed" || got[0].Outcome != "refused" || !strings.Contains(got[0].Cause, "--draft") {
		t.Fatalf("bad row %+v", got[0])
	}
}
