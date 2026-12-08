package sandbox

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
)

// The Custom auto spawn notice is wire vocabulary: Go and the clients render
// the same text from contract/vocab.json.
func TestCustomAutoNoticePinnedToVocab(t *testing.T) {
	b, err := os.ReadFile("../../contract/vocab.json")
	if err != nil {
		t.Fatal(err)
	}
	var v struct {
		Notice string `json:"custom_auto_spawn_notice"`
	}
	if err := json.Unmarshal(b, &v); err != nil {
		t.Fatal(err)
	}
	if v.Notice != CustomAutoNoticeText {
		t.Fatalf("CUSTOM_AUTO_NOTICE_DRIFT:\nvocab: %q\ngo:    %q", v.Notice, CustomAutoNoticeText)
	}
	n := SpawnDisclosure{Profile: ""}.CustomAutoNotice([]string{"git push", "WebFetch"})
	if !strings.Contains(n, "git push, WebFetch") || !strings.Contains(n, "Sandbox: NONE.") || strings.Contains(n, "{") || strings.ContainsRune(n, '—') {
		t.Fatalf("CUSTOM_AUTO_NOTICE_RENDER: %q", n)
	}
}
