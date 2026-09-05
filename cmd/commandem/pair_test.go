package main

import (
	"encoding/json"
	"io"
	"os"
	"strings"
	"testing"

	"github.com/spf13/cobra"
)

// pair --json emits the pairing contract as JSON (for a GUI to render its own
// QR) instead of the ANSI QR. Assert the shape + that the payload is the
// commandem://pair deep link the iOS app parses.
func TestPairJSONShape(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	cmd := &cobra.Command{}
	cmd.Flags().Bool("list", false, "")
	cmd.Flags().String("revoke", "", "")
	cmd.Flags().String("name", "iPhone", "")
	cmd.Flags().String("url", "http://test.local:7375", "")
	cmd.Flags().Bool("json", true, "")

	old := os.Stdout
	r, w, _ := os.Pipe()
	os.Stdout = w
	rc := cmdPair(cmd, nil)
	_ = w.Close()
	os.Stdout = old
	out, _ := io.ReadAll(r)

	if rc != 0 {
		t.Fatalf("cmdPair rc = %d, out = %s", rc, out)
	}
	var m map[string]any
	if err := json.Unmarshal(out, &m); err != nil {
		t.Fatalf("output is not JSON: %v\n%s", err, out)
	}
	for _, k := range []string{"url", "code", "payload", "expires_at", "ttl_seconds"} {
		if _, ok := m[k]; !ok {
			t.Errorf("missing key %q in %v", k, m)
		}
	}
	if m["url"] != "http://test.local:7375" {
		t.Errorf("url = %v", m["url"])
	}
	if pl, _ := m["payload"].(string); !strings.HasPrefix(pl, "commandem://pair?u=") {
		t.Errorf("payload = %v, want commandem://pair deep link", m["payload"])
	}
	if code, _ := m["code"].(string); code == "" {
		t.Error("code is empty")
	}
}
