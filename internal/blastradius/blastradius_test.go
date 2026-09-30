package blastradius

import (
	"bufio"
	"context"
	"encoding/json"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

// ---- pure framing round-trip -----------------------------------------

func TestReadMessageFramingRoundTrip(t *testing.T) {
	pr, pw := io.Pipe()
	s := &session{w: pw}
	go func() {
		_ = s.writeFrame(map[string]any{"jsonrpc": "2.0", "id": 7, "method": "ping"})
		pw.Close()
	}()
	body, err := readMessage(bufio.NewReader(pr))
	if err != nil {
		t.Fatalf("readMessage: %v", err)
	}
	var got map[string]any
	if err := json.Unmarshal(body, &got); err != nil {
		t.Fatalf("body not JSON: %v (%s)", err, body)
	}
	if got["method"] != "ping" || got["id"].(float64) != 7 {
		t.Fatalf("framed frame did not round-trip: %v", got)
	}
}

func TestReadMessageMissingContentLength(t *testing.T) {
	r := bufio.NewReader(strings.NewReader("X-Foo: bar\r\n\r\n{}"))
	if _, err := readMessage(r); err == nil {
		t.Fatal("expected error when Content-Length is missing")
	}
}

// ---- transport: handshake, references, notification demux ------------

// fakeGopls speaks just enough LSP: it answers initialize/shutdown/references,
// ignores notifications, and -- to exercise the reader's demux -- emits an
// unsolicited notification AND a server->client request after initialize, then
// asserts the client replied to that request (otherwise a real server could
// block). It returns after `exit` or a read error, closing its write end so
// the client's reader unblocks.
func fakeGopls(t *testing.T, r io.Reader, w *io.PipeWriter, refs []location, sawServerReqReply chan<- bool) {
	defer w.Close()
	br := bufio.NewReader(r)
	write := func(v any) {
		b, _ := json.Marshal(v)
		_, _ = w.Write([]byte("Content-Length: " + strconv.Itoa(len(b)) + "\r\n\r\n"))
		_, _ = w.Write(b)
	}
	const serverReqID = 9999
	for {
		body, err := readMessage(br)
		if err != nil {
			return
		}
		var env struct {
			ID     json.RawMessage `json:"id"`
			Method string          `json:"method"`
			Result json.RawMessage `json:"result"`
		}
		_ = json.Unmarshal(body, &env)
		hasID := len(env.ID) > 0 && string(env.ID) != "null"

		// A frame with an id but no method is the client's reply to our
		// server->client request -- confirm it and move on.
		if env.Method == "" && hasID {
			var id int
			if json.Unmarshal(env.ID, &id) == nil && id == serverReqID {
				select {
				case sawServerReqReply <- true:
				default:
				}
			}
			continue
		}

		switch env.Method {
		case "initialize":
			write(map[string]any{"jsonrpc": "2.0", "id": env.ID, "result": map[string]any{"capabilities": map[string]any{}}})
			// Now interleave the two message kinds the reader must survive:
			write(map[string]any{"jsonrpc": "2.0", "method": "window/logMessage", "params": map[string]any{"type": 3, "message": "loading"}})
			write(map[string]any{"jsonrpc": "2.0", "id": serverReqID, "method": "client/registerCapability", "params": map[string]any{}})
		case "textDocument/references":
			write(map[string]any{"jsonrpc": "2.0", "id": env.ID, "result": refs})
		case "shutdown":
			write(map[string]any{"jsonrpc": "2.0", "id": env.ID, "result": nil})
		case "exit":
			return
		default:
			// initialized / didOpen notifications: ignore
		}
	}
}

func TestSessionHandshakeAndReferences(t *testing.T) {
	dir := t.TempDir()
	// Real files back the References read (didOpen needs the target's text) +
	// the caller snippet extraction.
	if err := os.WriteFile(filepath.Join(dir, "target.go"), []byte("package m\n\nfunc Target() int { return 0 }\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	caller := filepath.Join(dir, "caller.go")
	if err := os.WriteFile(caller, []byte("package m\n\nfunc use() { Target() }\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	refs := []location{{
		URI:   pathToURI(caller),
		Range: lspRange{Start: position{Line: 2, Character: 12}, End: position{Line: 2, Character: 18}},
	}}

	c2sR, c2sW := io.Pipe()
	s2cR, s2cW := io.Pipe()
	sawReply := make(chan bool, 1)
	go fakeGopls(t, c2sR, s2cW, refs, sawReply)

	sess := &Session{s: newSession(s2cR, c2sW), dir: dir}
	// CORRECTION (this comment replaces an earlier, WRONG diagnosis that
	// blamed machine load and removed this deadline entirely -- that fix
	// was itself wrong and made things worse; see below). This was a REAL
	// deadlock, not a load-sensitive flake: a 10-minute go-test panic dump
	// (once the deadline was removed) showed fakeGopls blocked writing the
	// "textDocument/references" result while the client's readLoop was
	// blocked writing ITS OWN queued reply to the earlier unsolicited
	// registerCapability server-request -- each waiting on the other to
	// read, neither doing so. Root cause: readLoop used to answer a
	// server->client request INLINE (lsp.go), sharing the session's write
	// mutex with any client-initiated call() on the same session; if a
	// server push races a new client request, both writers can end up
	// blocked with no reader. Fixed at the source: readLoop now replies
	// from its own goroutine, so it is never blocked writing and is always
	// available to drain the other side. This test's io.Pipe has zero
	// buffer (unlike a real gopls's OS pipe, which usually absorbs the
	// race silently), so it reproduces the race deterministically -- an
	// asset, not a flake. 10s is restored as a fast-fail backstop for any
	// future regression; it is not what fixes this test.
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	if err := sess.initialize(ctx, dir); err != nil {
		t.Fatalf("initialize: %v", err)
	}
	got, err := sess.References(ctx, "target.go", 0, 5)
	if err != nil {
		t.Fatalf("References: %v", err)
	}
	if len(got) != 1 {
		t.Fatalf("want 1 reference, got %d: %+v", len(got), got)
	}
	if got[0].File != "caller.go" {
		t.Errorf("File = %q, want caller.go", got[0].File)
	}
	if got[0].Line != "3" { // LSP 0-based line 2 -> 1-based display "3"
		t.Errorf("Line = %q, want 3", got[0].Line)
	}
	if !strings.Contains(got[0].Snippet, "Target()") {
		t.Errorf("Snippet = %q, want the caller source line", got[0].Snippet)
	}

	// The client must have answered the server->client request; if it hadn't,
	// a real server could deadlock. (The References round-trip above already
	// implies the reader survived the interleaved notification.)
	select {
	case <-sawReply:
	case <-time.After(2 * time.Second):
		t.Error("client never replied to the server->client request (demux/deadlock risk)")
	}
	_ = sess.Close()
}

// ---- diff parsing + go/parser symbol extraction (pure) ---------------

func TestChangedLinesByFile(t *testing.T) {
	diff := "--- a/foo.go\n+++ b/foo.go\n@@ -1,2 +1,3 @@\n package m\n+var X = 1\n func F() {}\n"
	got := changedLinesByFile(diff)
	lines := got["foo.go"]
	if lines == nil {
		t.Fatalf("no lines recorded for foo.go: %v", got)
	}
	// New side: line1 "package m" (context), line2 "+var X" (added),
	// line3 " func F" (context). The added line 2 must be marked.
	if !lines[2] {
		t.Errorf("added new-side line 2 not marked: %v", lines)
	}
}

func TestChangedGoSymbolsFindsOnlyTouchedFunc(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not on PATH")
	}
	dir := t.TempDir()
	git := func(args ...string) {
		c := exec.Command("git", append([]string{"-C", dir}, args...)...)
		c.Env = append(os.Environ(),
			"GIT_AUTHOR_NAME=x", "GIT_AUTHOR_EMAIL=x@x",
			"GIT_COMMITTER_NAME=x", "GIT_COMMITTER_EMAIL=x@x")
		if out, err := c.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	file := filepath.Join(dir, "sample.go")
	orig := "package sample\n\nfunc Alpha() int {\n\treturn 1\n}\n\nfunc Beta() int {\n\treturn 2\n}\n"
	os.WriteFile(file, []byte(orig), 0o644)
	git("init", "-q")
	git("add", "-A")
	git("commit", "-qm", "base")
	// Change only Beta's body.
	changed := strings.Replace(orig, "\treturn 2\n", "\treturn 22\n", 1)
	os.WriteFile(file, []byte(changed), 0o644)
	out, err := exec.Command("git", "-C", dir, "diff").Output()
	if err != nil {
		t.Fatal(err)
	}

	syms := ChangedGoSymbols(dir, string(out))
	if len(syms) != 1 {
		t.Fatalf("want exactly 1 changed symbol (Beta), got %d: %+v", len(syms), syms)
	}
	s := syms[0]
	if s.Name != "Beta" || s.File != "sample.go" {
		t.Fatalf("symbol = %+v, want Beta in sample.go", s)
	}
	// DefLine/DefCol must point at the NAME identifier (0-based LSP coords).
	fileLines := strings.Split(changed, "\n")
	if s.DefLine < 0 || s.DefLine >= len(fileLines) {
		t.Fatalf("DefLine %d out of range", s.DefLine)
	}
	nameLine := fileLines[s.DefLine]
	if s.DefCol < 0 || s.DefCol > len(nameLine) || !strings.HasPrefix(nameLine[s.DefCol:], "Beta") {
		t.Errorf("DefLine/DefCol (%d,%d) does not point at 'Beta': line=%q", s.DefLine, s.DefCol, nameLine)
	}
}

// ---- real gopls integration (skips cleanly when absent) --------------

func TestReferencesRealGopls(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping real-gopls integration test in -short mode")
	}
	if goplsPath() == "" {
		t.Skip("gopls not resolvable (not on PATH, no ~/go/bin/gopls, no " + goplsBinEnv + ")")
	}
	dir := t.TempDir()
	write := func(name, body string) {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("go.mod", "module example.com/m\n\ngo 1.21\n")
	write("lib.go", "package m\n\nfunc Target() int {\n\treturn 1\n}\n")
	write("main.go", "package m\n\nfunc caller() int {\n\treturn Target()\n}\n")

	// Anchor the query on the 'Target' identifier in lib.go (0-based coords).
	line0, col0 := findSymbolPos(t, filepath.Join(dir, "lib.go"), "Target")

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	refs, err := References(ctx, dir, "lib.go", line0, col0)
	if err != nil {
		t.Fatalf("References against real gopls: %v", err)
	}
	if len(refs) == 0 {
		t.Fatalf("gopls found no callers of Target; expected the call in main.go")
	}
	found := false
	for _, r := range refs {
		if strings.HasSuffix(r.File, "main.go") {
			found = true
		}
	}
	if !found {
		t.Errorf("expected a caller in main.go, got %+v", refs)
	}
}

// findSymbolPos returns the 0-based (line, column) of the first occurrence of
// name after a "func " on its line -- enough for these single-decl fixtures.
func findSymbolPos(t *testing.T, path, name string) (int, int) {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	for i, line := range strings.Split(string(b), "\n") {
		if strings.HasPrefix(line, "func ") {
			if c := strings.Index(line, name); c >= 0 {
				return i, c
			}
		}
	}
	t.Fatalf("symbol %q not found in %s", name, path)
	return 0, 0
}
