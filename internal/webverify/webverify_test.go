package webverify

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func TestValidateURL(t *testing.T) {
	for _, good := range []string{"http://127.0.0.1:3000", "http://localhost:3000", "http://[::1]:3000"} {
		if err := ValidateURL(good); err != nil {
			t.Fatalf("ValidateURL(%q): %v", good, err)
		}
	}
	for _, bad := range []string{"", "localhost:3000", "file:///tmp/index.html", "https://user:secret@example.invalid", "https://example.invalid/app"} {
		if err := ValidateURL(bad); err == nil {
			t.Fatalf("ValidateURL(%q) succeeded", bad)
		}
	}
	if err := ValidateURLWithPolicy("https://example.invalid/app", true); err != nil {
		t.Fatalf("explicit remote opt-in was refused: %v", err)
	}
}

func TestDisplayURLRedactsQueryFragmentAndCredentials(t *testing.T) {
	got := DisplayURL("https://user:secret@example.invalid/app?token=secret#private")
	if got != "https://example.invalid/app" {
		t.Fatalf("DisplayURL = %q", got)
	}
}

func TestDiagnosticFromMessageSeparatesConsoleSeverity(t *testing.T) {
	params := func(kind string) json.RawMessage {
		return json.RawMessage(`{"type":"` + kind + `","args":[{"type":"string","value":"message"}],"stackTrace":{"callFrames":[{"url":"http://127.0.0.1/app.js","lineNumber":4}]}}`)
	}
	if _, ok := diagnosticFromMessage(protocolMessage{Method: "Runtime.consoleAPICalled", Params: params("log")}); ok {
		t.Fatal("console.log must not fail browser verification")
	}
	d, ok := diagnosticFromMessage(protocolMessage{Method: "Runtime.consoleAPICalled", Params: params("error")})
	if !ok || d.Kind != "console_error" || d.Message != `"message"` || d.Line != 5 {
		t.Fatalf("console.error diagnostic = %#v ok=%v", d, ok)
	}
}

func TestDiagnosticFromException(t *testing.T) {
	params := json.RawMessage(`{"exceptionDetails":{"text":"Uncaught","url":"http://127.0.0.1/app.js","lineNumber":8,"exception":{"description":"Error: broken"}}}`)
	d, ok := diagnosticFromMessage(protocolMessage{Method: "Runtime.exceptionThrown", Params: params})
	if !ok || d.Kind != "exception" || d.Message != "Error: broken" || d.Line != 9 {
		t.Fatalf("exception diagnostic = %#v ok=%v", d, ok)
	}
}

func TestReadFrameBoundsAndTerminates(t *testing.T) {
	r := bufio.NewReaderSize(strings.NewReader("{\"id\":1}\x00next\x00"), 4)
	frame, err := readFrame(r, 20)
	if err != nil || string(frame) != `{"id":1}` {
		t.Fatalf("readFrame = %q, %v", frame, err)
	}
	if _, err := readFrame(bufio.NewReaderSize(strings.NewReader("toolong\x00"), 2), 3); err == nil {
		t.Fatal("oversize frame succeeded")
	}
}

func TestReadProtocolUnblocksOnContextWhenConsumerIsFull(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	out := make(chan protocolMessage)
	errs := make(chan error, 1)
	done := make(chan struct{})
	go func() {
		readProtocol(ctx, strings.NewReader("{\"id\":1}\x00"), out, errs)
		close(done)
	}()
	cancel()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("readProtocol stayed blocked after cancellation")
	}
}

func TestProtocolCallTimesOutAndMalformedInputFailsClosed(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Millisecond)
	defer cancel()
	c := &protocolClient{ctx: ctx, toChrome: &strings.Builder{}, messages: make(chan protocolMessage), errors: make(chan error)}
	if err := c.call("", "Runtime.enable", nil, nil); err == nil || !strings.Contains(err.Error(), "deadline exceeded") {
		t.Fatalf("call timeout = %v", err)
	}

	ctx2, cancel2 := context.WithCancel(context.Background())
	defer cancel2()
	out := make(chan protocolMessage, 1)
	errs := make(chan error, 1)
	go readProtocol(ctx2, strings.NewReader("not-json\x00"), out, errs)
	select {
	case err := <-errs:
		if !strings.Contains(err.Error(), "malformed DevTools message") {
			t.Fatalf("malformed error = %v", err)
		}
	case <-time.After(time.Second):
		t.Fatal("malformed protocol input did not fail closed")
	}
}

func TestVerifyRejectsNon2xxBeforeBrowser(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "not ready", http.StatusServiceUnavailable)
	}))
	defer server.Close()
	result, err := Verify(context.Background(), server.URL, Options{EvidenceDir: t.TempDir()})
	if err == nil || !strings.Contains(err.Error(), "HTTP 503") || result.StatusCode != 503 {
		t.Fatalf("Verify = %#v, %v", result, err)
	}
}

func TestVerifyRefusesRedirectBeforeBrowser(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/redirect" {
			http.Redirect(w, r, "/final", http.StatusFound)
			return
		}
		_, _ = w.Write([]byte("healthy"))
	}))
	defer server.Close()
	result, err := Verify(context.Background(), server.URL+"/redirect", Options{EvidenceDir: t.TempDir()})
	if err == nil || !strings.Contains(err.Error(), "HTTP 302") || result.StatusCode != 302 {
		t.Fatalf("redirect Verify = %#v, %v", result, err)
	}
}

func TestChromeArgumentsConfineDefaultNetworkAndKeepMacSandbox(t *testing.T) {
	local := strings.Join(chromeArguments("/tmp/profile", Options{}), " ")
	if !strings.Contains(local, "--host-resolver-rules=") {
		t.Fatalf("local Chrome arguments do not constrain DNS: %s", local)
	}
	remote := strings.Join(chromeArguments("/tmp/profile", Options{AllowRemote: true}), " ")
	if strings.Contains(remote, "--host-resolver-rules=") {
		t.Fatalf("remote opt-in retained loopback resolver wall: %s", remote)
	}
	if runtime.GOOS == "darwin" && strings.Contains(local, "--no-sandbox") {
		t.Fatalf("macOS Chrome sandbox was disabled: %s", local)
	}
}

func TestEvidenceRetentionIsBounded(t *testing.T) {
	dir := t.TempDir()
	for i := 0; i < maxEvidenceFiles+7; i++ {
		path := filepath.Join(dir, fmt.Sprintf("shot-%03d.png", i))
		if err := os.WriteFile(path, []byte("png"), 0o600); err != nil {
			t.Fatal(err)
		}
		when := time.Unix(int64(i), 0)
		if err := os.Chtimes(path, when, when); err != nil {
			t.Fatal(err)
		}
	}
	pruneEvidence(dir, maxEvidenceFiles)
	entries, err := os.ReadDir(dir)
	if err != nil || len(entries) != maxEvidenceFiles {
		t.Fatalf("retained %d artifacts, err=%v", len(entries), err)
	}
}

func TestFormatResultIsBoundedAndActionable(t *testing.T) {
	result := Result{FinalURL: "http://127.0.0.1:3000/", StatusCode: 200, Screenshot: "/tmp/shot.png", NetworkScope: "loopback", Diagnostics: []Diagnostic{{Kind: "console_error", Message: "broken", URL: "http://127.0.0.1/app.js", Line: 7}}, DiagnosticsOmitted: 2}
	text := FormatResult(result, context.DeadlineExceeded)
	for _, want := range []string{"browser gate failed", "HTTP", "network scope: loopback", "screenshot: /tmp/shot.png", "console_error: broken", "2 additional"} {
		if !strings.Contains(text, want) {
			t.Fatalf("FormatResult missing %q:\n%s", want, text)
		}
	}
}

func TestVerifyLiveChrome(t *testing.T) {
	if os.Getenv("COMMANDEM_WEBVERIFY_LIVE") == "" {
		t.Skip("set COMMANDEM_WEBVERIFY_LIVE=1 to launch installed Chrome")
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		if r.URL.Path == "/blank" {
			_, _ = w.Write([]byte(`<html><body></body></html>`))
			return
		}
		if r.URL.Path == "/bad" {
			_, _ = w.Write([]byte(`<script>console.error("broken")</script><h1>bad</h1>`))
			return
		}
		_, _ = w.Write([]byte(`<script>console.log("allowed")</script><h1>healthy</h1>`))
	}))
	defer server.Close()
	good, err := Verify(context.Background(), server.URL+"/good", Options{EvidenceDir: t.TempDir(), Settle: 100 * time.Millisecond})
	if err != nil {
		t.Fatalf("healthy page: %v\n%s", err, FormatResult(good, err))
	}
	if info, statErr := os.Stat(good.Screenshot); statErr != nil || info.Size() == 0 {
		t.Fatalf("healthy screenshot: %v", statErr)
	}
	bad, err := Verify(context.Background(), server.URL+"/bad", Options{EvidenceDir: t.TempDir(), Settle: 100 * time.Millisecond})
	if err == nil || len(bad.Diagnostics) != 1 || bad.Diagnostics[0].Kind != "console_error" {
		t.Fatalf("bad page = %#v, %v", bad, err)
	}
	blank, err := Verify(context.Background(), server.URL+"/blank", Options{EvidenceDir: t.TempDir(), Settle: 100 * time.Millisecond})
	if err == nil || !strings.Contains(err.Error(), "no meaningful content") || blank.Passed {
		t.Fatalf("blank page = %#v, %v", blank, err)
	}
}
