package main

import (
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/decisions"
)

const webDecisionBody = `{"source":"chat_option","shell":"web","privacy":"standard","project":"Commandem","options":["Fix both","Fix one"],"recommended":0,"chosen":[0]}`

// clearDecisionEnv clears the agent markers a test run inside a chat tab inherits.
func clearDecisionEnv(t *testing.T) {
	for _, k := range []string{"COMMANDEM_AGENT_RUN", "POLARIS_AGENT_RUN", "COMMANDEM_CHAT_AGENT", "COMMANDEM_CHAT_ADDRESS", "COMMANDEM_CHAT_PROJECT", "COMMANDEM_CHAT_PREFERENCE_KEY", "COMMANDEM_CHAT_ROLE", "COMMANDEM_PRIVACY_MODE", "COMMANDEM_CHAT_INCOGNITO", "COMMANDEM_INCOGNITO"} {
		t.Setenv(k, "")
	}
}

func decisionsLogLines(t *testing.T, dir string) int {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(dir, decisions.FileName))
	if err != nil {
		return 0
	}
	return strings.Count(string(b), "\n")
}

// POST /api/decisions records exactly one row through decisions.Record for an
// authenticated dispatch-scope client, and rejects a malformed row.
func TestWebDecisionRecordsOneRow(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("COMMANDEM_SUPPORT_DIR", dir)
	clearDecisionEnv(t)
	s := newTestWebServer(t)
	w := webReq(t, s, "POST", "/api/decisions", s.cfg.Token, webDecisionBody)
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"recorded"`) {
		t.Fatalf("record: %d %s", w.Code, w.Body.String())
	}
	if n := decisionsLogLines(t, dir); n != 1 {
		t.Fatalf("want exactly one row, got %d", n)
	}
	w = webReq(t, s, "POST", "/api/decisions", s.cfg.Token, `{"source":"bogus","shell":"web","options":["a"],"chosen":[0]}`)
	if w.Code != http.StatusBadRequest || decisionsLogLines(t, dir) != 1 {
		t.Fatalf("bad row: %d %s", w.Code, w.Body.String())
	}
	if w := webReq(t, s, "POST", "/api/decisions", "wrong-token", webDecisionBody); w.Code == http.StatusOK {
		t.Fatalf("an unauthenticated post must not record: %d", w.Code)
	}
	if decisionsLogLines(t, dir) != 1 {
		t.Fatal("an unauthenticated post wrote a row")
	}
}

func TestWebDecisionIncognitoWritesNothing(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("COMMANDEM_SUPPORT_DIR", dir)
	clearDecisionEnv(t)
	s := newTestWebServer(t)
	body := strings.Replace(webDecisionBody, `"privacy":"standard"`, `"privacy":"incognito"`, 1)
	w := webReq(t, s, "POST", "/api/decisions", s.cfg.Token, body)
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"skipped"`) || decisionsLogLines(t, dir) != 0 {
		t.Fatalf("incognito: %d %s", w.Code, w.Body.String())
	}
}

func TestWebDecisionReadScopeDeviceIsBlocked(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("COMMANDEM_SUPPORT_DIR", dir)
	clearDecisionEnv(t)
	s := newTestWebServer(t)
	token, _, err := mintDeviceTokenWithScope("reader", "read")
	if err != nil {
		t.Fatal(err)
	}
	w := webReq(t, s, "POST", "/api/decisions", token, webDecisionBody)
	if !webRouteBlockedByScope(w) || decisionsLogLines(t, dir) != 0 {
		t.Fatalf("read device: %d %s", w.Code, w.Body.String())
	}
}

func lastDecisionRow(t *testing.T, dir string) string {
	t.Helper()
	b, _ := os.ReadFile(filepath.Join(dir, decisions.FileName))
	ls := strings.Split(strings.TrimSpace(string(b)), "\n")
	return ls[len(ls)-1]
}

// The server stamps provenance; a client cannot name its own origin, id or time.
func TestWebDecisionStrictDecodeAndOrigin(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("COMMANDEM_SUPPORT_DIR", dir)
	clearDecisionEnv(t)
	s := newTestWebServer(t)
	for name, body := range map[string]string{
		"unknown field": strings.Replace(webDecisionBody, `"shell":"web"`, `"shell":"web","bogus":1`, 1),
		"forged origin": strings.Replace(webDecisionBody, `"shell":"web"`, `"shell":"web","origin":"tty"`, 1),
		"forged id":     strings.Replace(webDecisionBody, `"shell":"web"`, `"shell":"web","id":"d-00000000"`, 1),
		"trailing data": webDecisionBody + `{"x":1}`,
		"null privacy":  strings.Replace(webDecisionBody, `"privacy":"standard"`, `"privacy":null`, 1),
		"empty privacy": strings.Replace(webDecisionBody, `"privacy":"standard"`, `"privacy":""`, 1),
		"no privacy":    strings.Replace(webDecisionBody, `"privacy":"standard",`, ``, 1),
		"wrong type":    strings.Replace(webDecisionBody, `"chosen":[0]`, `"chosen":"0"`, 1),
	} {
		if w := webReq(t, s, "POST", "/api/decisions", s.cfg.Token, body); w.Code != http.StatusBadRequest {
			t.Errorf("%s: want 400, got %d %s", name, w.Code, w.Body.String())
		}
	}
	if decisionsLogLines(t, dir) != 0 {
		t.Fatal("a rejected body wrote a row")
	}
	w := webReq(t, s, "POST", "/api/decisions", s.cfg.Token, webDecisionBody)
	if w.Code != http.StatusOK || !strings.Contains(lastDecisionRow(t, dir), `"origin":"web:`) {
		t.Fatalf("origin: %d %s", w.Code, lastDecisionRow(t, dir))
	}
}
