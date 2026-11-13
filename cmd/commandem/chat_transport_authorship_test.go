package main

import (
	"bufio"
	"encoding/json"
	"os"
	"strings"
	"testing"
)

// Privacy guardrail redesign, section 4: authorship is downgraded to unknown
// when the transport is not local stdio. A client attached to a shared session
// cannot declare owner text.
func TestNonStdioTransportCannotDeclareOwnerAuthorship(t *testing.T) {
	big := strings.Repeat("x", 200_000) // longer than a default scanner token
	in := strings.Join([]string{
		`{"text":"mail jane","authorship":"owner_composed","privacy_message_id":"m-1"}`,
		`{"text":"teed","authorship":"owner_relayed","images":["a"]}`,
		`{"text":"note","authorship":"relayed"}`,
		`{"text":"no claim"}`,
		`{"type":"privacy_ack","occurrence_id":"po-0123456789abcdef01234567"}`,
		`{"interrupt":true}`,
		`not json at all`,
		`{"text":"` + big + `","authorship":"owner_composed"}`,
	}, "\n") + "\n"
	reader := bufio.NewReaderSize(nonStdioAuthorship(strings.NewReader(in)), 1<<20)
	var lines []string
	for {
		line, err := reader.ReadString('\n')
		if line != "" {
			lines = append(lines, strings.TrimSuffix(line, "\n"))
		}
		if err != nil {
			break
		}
	}
	if len(lines) != 8 {
		t.Fatalf("every input line must come through once, got %d", len(lines))
	}
	for i, line := range lines {
		var obj map[string]any
		if json.Unmarshal([]byte(line), &obj) != nil {
			if line != "not json at all" {
				t.Fatalf("line %d was mangled: %.80s", i, line)
			}
			continue
		}
		if a, ok := obj["authorship"]; ok && a != "unknown" {
			t.Errorf("line %d kept authorship %v over a non-stdio transport", i, a)
		}
	}
	var first, second, ack, last map[string]any
	_ = json.Unmarshal([]byte(lines[0]), &first)
	_ = json.Unmarshal([]byte(lines[1]), &second)
	_ = json.Unmarshal([]byte(lines[4]), &ack)
	_ = json.Unmarshal([]byte(lines[7]), &last)
	if first["text"] != "mail jane" || first["privacy_message_id"] != "m-1" {
		t.Errorf("other fields must be untouched: %v", first)
	}
	if imgs, _ := second["images"].([]any); len(imgs) != 1 {
		t.Errorf("images must be untouched: %v", second)
	}
	if lines[3] != `{"text":"no claim"}` || lines[5] != `{"interrupt":true}` {
		t.Errorf("a line with no claim must pass through byte for byte: %q %q", lines[3], lines[5])
	}
	if ack["type"] != "privacy_ack" || ack["occurrence_id"] != "po-0123456789abcdef01234567" {
		t.Errorf("an acknowledgement line must pass through: %v", ack)
	}
	if last["text"] != big {
		t.Error("a long line must come through whole")
	}
}

// The filter is only worth anything where the shared session's input enters
// the chat proxy. Pin that call site.
func TestSharedSessionInputGoesThroughTheAuthorshipFilter(t *testing.T) {
	src, err := os.ReadFile("chat_transport.go")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(src), "filtered := nonStdioAuthorship(input)") ||
		!strings.Contains(string(src), "return run(sessionCtx, filtered, output)") ||
		strings.Contains(string(src), "run(sessionCtx, input, output)") {
		t.Fatal("serveChatTransport must hand the session input to the chat proxy through nonStdioAuthorship")
	}
}
