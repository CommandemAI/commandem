package webverify

import (
	"bufio"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"
)

func TestValidateURL(t *testing.T) {
	for _, good := range []string{"http://127.0.0.1:3000", "https://example.invalid/app"} {
		if err := ValidateURL(good); err != nil {
			t.Fatalf("ValidateURL(%q): %v", good, err)
		}
	}
	for _, bad := range []string{"", "localhost:3000", "file:///tmp/index.html", "https://user:secret@example.invalid"} {
		if err := ValidateURL(bad); err == nil {
			t.Fatalf("ValidateURL(%q) succeeded", bad)
		}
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

func TestFormatResultIsBoundedAndActionable(t *testing.T) {
	result := Result{FinalURL: "http://127.0.0.1:3000/", StatusCode: 200, Screenshot: "/tmp/shot.png", Diagnostics: []Diagnostic{{Kind: "console_error", Message: "broken", URL: "http://127.0.0.1/app.js", Line: 7}}, DiagnosticsOmitted: 2}
	text := FormatResult(result, context.DeadlineExceeded)
	for _, want := range []string{"browser gate failed", "HTTP", "screenshot: /tmp/shot.png", "console_error: broken", "2 additional"} {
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
}
