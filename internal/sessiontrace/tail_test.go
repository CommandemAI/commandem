package sessiontrace

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// bigTranscript writes a fixture (never a real transcript) of about 3 MB:
// a marked prompt at the head, many plain turns, then an Edit that was
// answered and a Bash call that has no result yet.
func bigTranscript(t *testing.T) string {
	t.Helper()
	var b strings.Builder
	b.WriteString(`{"type":"user","timestamp":"2026-12-07T10:00:00Z","message":{"content":"HEAD-MARKER first prompt"}}` + "\n")
	pad := strings.Repeat("x", 900)
	for i := 0; i < 3000; i++ {
		fmt.Fprintf(&b, `{"type":"assistant","timestamp":"2026-12-07T10:%02d:%02dZ","message":{"content":"turn %d %s"}}`+"\n", (i/60)%60, i%60, i, pad)
	}
	b.WriteString(`{"type":"assistant","timestamp":"2026-12-07T11:00:00Z","message":{"content":[{"type":"tool_use","id":"e1","name":"Edit","input":{"file_path":"/work/a.go"}}]}}` + "\n")
	b.WriteString(`{"type":"user","timestamp":"2026-12-07T11:00:02Z","message":{"content":[{"type":"tool_result","tool_use_id":"e1","is_error":false}]}}` + "\n")
	b.WriteString(`{"type":"assistant","timestamp":"2026-12-07T11:00:05Z","message":{"content":[{"type":"tool_use","id":"b1","name":"Bash","input":{"command":"go test ./internal/x"}}]}}` + "\n")
	p := filepath.Join(t.TempDir(), "big.jsonl")
	if err := os.WriteFile(p, []byte(b.String()), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestParseTailReadsOnlyTheTailAndFindsTheLastCalls(t *testing.T) {
	p := bigTranscript(t)
	st, _ := os.Stat(p)
	if st.Size() < 2<<20 {
		t.Fatalf("fixture is only %d bytes", st.Size())
	}
	tr, info, err := ParseTail(p, "s", DefaultTailBytes)
	if err != nil {
		t.Fatal(err)
	}
	if info.BytesRead == 0 || info.BytesRead > DefaultTailBytes || !info.Truncated {
		t.Fatalf("tail info = %+v, want a read of at most %d bytes, truncated", info, DefaultTailBytes)
	}
	var edit, bash *Event
	for i := range tr.Events {
		if strings.Contains(tr.Events[i].Detail, "HEAD-MARKER") {
			t.Fatalf("the head of the file was parsed: %+v", tr.Events[i])
		}
		switch tr.Events[i].Tool {
		case "Edit":
			edit = &tr.Events[i]
		case "Bash":
			bash = &tr.Events[i]
		}
	}
	if edit == nil || edit.Detail != "/work/a.go" || !edit.ResultObserved {
		t.Fatalf("the answered Edit is missing or unanswered: %+v", edit)
	}
	if bash == nil || bash.ResultObserved {
		t.Fatalf("the last Bash must be present and still pending: %+v", bash)
	}
}

func TestParseTailSmallFileIsReadWhole(t *testing.T) {
	p := filepath.Join(t.TempDir(), "s.jsonl")
	body := `{"type":"user","timestamp":"2026-12-07T10:00:00Z","message":{"content":"first"}}` + "\n" +
		`{"type":"assistant","timestamp":"2026-12-07T10:00:01Z","message":{"content":[{"type":"tool_use","id":"a","name":"Read","input":{"file_path":"/w/r.go"}}]}}` + "\n"
	if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	tr, info, err := ParseTail(p, "s", DefaultTailBytes)
	if err != nil || info.Truncated || len(tr.Events) != 2 || tr.Prompts != 1 {
		t.Fatalf("whole-file parse = %+v %+v %v", tr, info, err)
	}
}

func TestParseTailMissingFileIsAnError(t *testing.T) {
	if _, _, err := ParseTail(filepath.Join(t.TempDir(), "none.jsonl"), "s", DefaultTailBytes); err == nil {
		t.Fatal("a missing transcript must be an error, not an empty trace")
	}
}

// The conversion keeps tool names and file paths and drops command text.
func TestActivityEventsKeepPathsAndDropCommandText(t *testing.T) {
	p := bigTranscript(t)
	tr, _, err := ParseTail(p, "s", DefaultTailBytes)
	if err != nil {
		t.Fatal(err)
	}
	evs := tr.ActivityEvents()
	if len(evs) == 0 {
		t.Fatal("no activity events from a transcript with tool calls")
	}
	last := evs[len(evs)-1]
	if last.Tool != "Bash" || !last.Pending || !last.IsTest || last.Path != "" {
		t.Fatalf("last event = %+v, want a pending test-looking Bash with no path", last)
	}
	prev := evs[len(evs)-2]
	if prev.Tool != "Edit" || prev.Path != "/work/a.go" || prev.Pending {
		t.Fatalf("previous event = %+v, want the answered Edit of /work/a.go", prev)
	}
}

// A corrupt or truncated tail yields a partial trace, never a panic.
func TestParseTailSurvivesGarbage(t *testing.T) {
	p := filepath.Join(t.TempDir(), "g.jsonl")
	body := "\x00\x01not json\n{\"type\":\"assistant\",\"message\":{\"content\":[{\"type\":\"tool_use\"\n" + strings.Repeat("{\n", 5000)
	if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, _, err := ParseTail(p, "g", 1024); err != nil {
		t.Fatalf("garbage tail must not error: %v", err)
	}
}
