package main

import (
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/decisions"
)

const webDecisionBody = `{"source":"chat_option","shell":"web","project":"Commandem","options":["Fix both","Fix one"],"recommended":0,"chosen":[0]}`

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
	s := newTestWebServer(t)
	body := strings.Replace(webDecisionBody, `"shell":"web"`, `"shell":"web","privacy":"incognito"`, 1)
	w := webReq(t, s, "POST", "/api/decisions", s.cfg.Token, body)
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"skipped"`) || decisionsLogLines(t, dir) != 0 {
		t.Fatalf("incognito: %d %s", w.Code, w.Body.String())
	}
}

func TestWebDecisionReadScopeDeviceIsBlocked(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("COMMANDEM_SUPPORT_DIR", dir)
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
