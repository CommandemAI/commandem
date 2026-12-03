package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestWindowTokenRoundTripWithoutApp(t *testing.T) {
	wbpruneHome(t)
	wbpruneRepo(t, "fixture")
	for _, key := range []string{"COMMANDEM_SESSION_ID", "CLAUDE_CODE_SESSION_ID", "COMMANDEM_CHAT_ADDRESS", "COMMANDEM_CHAT_PREFERENCE_KEY"} {
		t.Setenv(key, "")
	}
	code, out := execVerb(t, "window", "hold", "fixture", "--reason", "fixture", "--tokenize", "--json")
	var result struct {
		Token string `json:"hold_token"`
	}
	if code != 0 || json.Unmarshal([]byte(out), &result) != nil || len(result.Token) != 64 {
		t.Fatal("tokenized hold did not return a private release token")
	}
	for _, verb := range []string{"show", "check"} {
		_, out := execVerb(t, "window", verb, "fixture", "--json")
		if strings.Contains(out, result.Token) || strings.Contains(out, "hold_token_sha256") {
			t.Fatalf("window %s exposed token data", verb)
		}
	}
	if code, _ := execVerb(t, "window", "release", "fixture", "--reason", "legacy attempt"); code == 0 {
		t.Fatal("legacy release cleared an active tokenized hold")
	}
	input := filepath.Join(t.TempDir(), "private-input")
	if err := os.WriteFile(input, []byte(result.Token+"\n"), 0600); err != nil {
		t.Fatal(err)
	}
	file, err := os.Open(input)
	if err != nil {
		t.Fatal(err)
	}
	old := os.Stdin
	os.Stdin = file
	defer func() {
		os.Stdin = old
		_ = file.Close()
	}()
	if code, out := execVerb(t, "window", "release", "fixture", "--reason", "fixture", "--hold-token-stdin"); code != 0 || strings.Contains(out, result.Token) {
		t.Fatalf("private release failed or exposed token data, exit=%d", code)
	}
}
