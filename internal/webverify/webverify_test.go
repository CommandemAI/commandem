package webverify

import (
	"bufio"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

// fakeChromeEnv, when set in the environment, tells TestMain that this
// process invocation IS the "chrome" binary (a re-exec of the compiled test
// binary), not a `go test` run. Checking it before anything calls
// flag.Parse() is the standard os/exec "helper process" pattern: the
// Chrome-shaped argv inspectChrome launches us with never reaches testing's
// own flag set.
const fakeChromeEnv = "COMMANDEM_WEBVERIFY_FAKE_CHROME"

func TestMain(m *testing.M) {
	if scenario := os.Getenv(fakeChromeEnv); scenario != "" {
		runFakeChrome(scenario)
		os.Exit(0)
	}
	os.Exit(m.Run())
}

// selfAsFakeChrome arms this same test binary to answer as "chrome" (over the
// DevTools pipe protocol inspectChrome speaks) the next time it is re-exec'd,
// and returns the path inspectChrome/Verify should launch.
func selfAsFakeChrome(t *testing.T, scenario string) string {
	t.Helper()
	t.Setenv(fakeChromeEnv, scenario)
	return os.Args[0]
}

// runFakeChrome answers the DevTools pipe protocol (fd 3 in, fd 4 out) well
// enough to drive inspectChrome through its real success and failure paths
// without an installed browser. Each scenario scripts one behavior.
func runFakeChrome(scenario string) {
	in := os.NewFile(3, "fake-chrome-in")
	out := os.NewFile(4, "fake-chrome-out")
	reader := bufio.NewReader(in)
	write := func(v map[string]any) {
		b, err := json.Marshal(v)
		if err != nil {
			return
		}
		b = append(b, 0)
		_, _ = out.Write(b)
	}
	const loaderID = "LOADER1"
	for {
		frame, err := readFrame(reader, maxProtocolFrame)
		if err != nil {
			return
		}
		var msg struct {
			ID        int             `json:"id"`
			Method    string          `json:"method"`
			SessionID string          `json:"sessionId,omitempty"`
			Params    json.RawMessage `json:"params,omitempty"`
		}
		if json.Unmarshal(frame, &msg) != nil {
			continue
		}
		switch msg.Method {
		case "Target.createTarget":
			if scenario == "target-error" {
				write(map[string]any{"id": msg.ID, "error": map[string]any{"code": -1, "message": "no such target"}})
				continue
			}
			if scenario == "early-event" {
				// An unsolicited event arriving before diagnostic collection
				// starts (collect==false) must be silently ignored.
				write(map[string]any{"method": "Runtime.consoleAPICalled", "params": map[string]any{"type": "error", "args": []map[string]any{{"value": "too-early"}}}})
			}
			write(map[string]any{"id": msg.ID, "result": map[string]any{"targetId": "T1"}})
		case "Target.attachToTarget":
			if scenario == "attach-error" {
				write(map[string]any{"id": msg.ID, "error": map[string]any{"code": -1, "message": "attach refused"}})
				continue
			}
			write(map[string]any{"id": msg.ID, "result": map[string]any{"sessionId": "S1"}})
		case "Runtime.enable":
			if scenario == "runtime-enable-error" {
				write(map[string]any{"id": msg.ID, "sessionId": msg.SessionID, "error": map[string]any{"code": -1, "message": "runtime enable refused"}})
				continue
			}
			write(map[string]any{"id": msg.ID, "sessionId": msg.SessionID, "result": map[string]any{}})
		case "Page.setLifecycleEventsEnabled":
			if scenario == "lifecycle-error" {
				write(map[string]any{"id": msg.ID, "sessionId": msg.SessionID, "error": map[string]any{"code": -1, "message": "lifecycle events refused"}})
				continue
			}
			write(map[string]any{"id": msg.ID, "sessionId": msg.SessionID, "result": map[string]any{}})
		case "Emulation.setDeviceMetricsOverride":
			if scenario == "metrics-error" {
				write(map[string]any{"id": msg.ID, "sessionId": msg.SessionID, "error": map[string]any{"code": -1, "message": "metrics override refused"}})
				continue
			}
			write(map[string]any{"id": msg.ID, "sessionId": msg.SessionID, "result": map[string]any{}})
		case "Page.enable":
			write(map[string]any{"id": msg.ID, "sessionId": msg.SessionID, "result": map[string]any{}})
		case "Page.navigate":
			switch scenario {
			case "navigate-error":
				write(map[string]any{"id": msg.ID, "sessionId": msg.SessionID, "result": map[string]any{"errorText": "net::ERR_NAME_NOT_RESOLVED"}})
			case "navigate-no-loader":
				write(map[string]any{"id": msg.ID, "sessionId": msg.SessionID, "result": map[string]any{}})
			case "navigate-timeout":
				// Acks with a loaderId but deliberately never emits the
				// lifecycle "load" event, so waitForLoad must hit ctx.Done().
				write(map[string]any{"id": msg.ID, "sessionId": msg.SessionID, "result": map[string]any{"loaderId": loaderID}})
			default:
				if scenario == "diagnostics" || scenario == "diagnostics-overflow" {
					n := 1
					if scenario == "diagnostics-overflow" {
						n = maxDiagnostics + 3
					}
					for i := 0; i < n; i++ {
						write(map[string]any{
							"method": "Runtime.consoleAPICalled", "sessionId": msg.SessionID,
							"params": map[string]any{"type": "error", "args": []map[string]any{{"value": fmt.Sprintf("boom-%d", i)}}},
						})
					}
				}
				write(map[string]any{"method": "Page.lifecycleEvent", "sessionId": msg.SessionID, "params": map[string]any{"name": "load", "loaderId": loaderID}})
				write(map[string]any{"id": msg.ID, "sessionId": msg.SessionID, "result": map[string]any{"loaderId": loaderID}})
			}
		case "Runtime.evaluate":
			write(map[string]any{"id": msg.ID, "sessionId": msg.SessionID, "result": map[string]any{"result": map[string]any{"value": scenario != "blank"}}})
		case "Page.captureScreenshot":
			switch scenario {
			case "screenshot-invalid":
				write(map[string]any{"id": msg.ID, "sessionId": msg.SessionID, "result": map[string]any{"data": base64.StdEncoding.EncodeToString([]byte("not a png"))}})
			case "screenshot-error":
				write(map[string]any{"id": msg.ID, "sessionId": msg.SessionID, "error": map[string]any{"code": -1, "message": "capture failed"}})
			default:
				write(map[string]any{"id": msg.ID, "sessionId": msg.SessionID, "result": map[string]any{"data": base64.StdEncoding.EncodeToString(onePixelPNG())}})
			}
		default:
			write(map[string]any{"id": msg.ID, "sessionId": msg.SessionID, "result": map[string]any{}})
		}
	}
}

func onePixelPNG() []byte {
	img := image.NewRGBA(image.Rect(0, 0, 1, 1))
	img.Set(0, 0, color.RGBA{R: 255, G: 255, B: 255, A: 255})
	var buf bytes.Buffer
	_ = png.Encode(&buf, img)
	return buf.Bytes()
}

func TestValidateURL(t *testing.T) {
	for _, good := range []string{"http://127.0.0.1:3000", "http://localhost:3000", "http://[::1]:3000"} {
		if err := ValidateURL(good); err != nil {
			t.Fatalf("ValidateURL(%q): %v", good, err)
		}
	}
	for _, bad := range []string{"", "localhost:3000", "file:///tmp/index.html", "ftp://127.0.0.1/file", "https://user:secret@example.invalid", "https://example.invalid/app"} {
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

func TestDisplayURLReturnsPlaceholderForUnparsable(t *testing.T) {
	if got := DisplayURL("http://[::1"); got != "<invalid URL>" {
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

func TestVerifyWrapsLivenessRequestError(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("ok"))
	}))
	url := server.URL
	server.Close() // nothing is listening anymore.
	_, err := Verify(context.Background(), url, Options{EvidenceDir: t.TempDir()})
	if err == nil || !strings.Contains(err.Error(), "liveness request for") {
		t.Fatalf("Verify = %v", err)
	}
}

func TestVerifyTimesOutDuringLivenessRequest(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		time.Sleep(200 * time.Millisecond)
		_, _ = w.Write([]byte("ok"))
	}))
	defer server.Close()
	_, err := Verify(context.Background(), server.URL, Options{EvidenceDir: t.TempDir(), Timeout: 20 * time.Millisecond})
	if err == nil || !strings.Contains(err.Error(), "liveness request for") {
		t.Fatalf("Verify = %v", err)
	}
}

func TestVerifyEndToEndSucceedsWithFakeChrome(t *testing.T) {
	chrome := selfAsFakeChrome(t, "happy")
	t.Setenv("COMMANDEM_CHROME", chrome)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("ok"))
	}))
	defer server.Close()
	result, err := Verify(context.Background(), server.URL, Options{EvidenceDir: t.TempDir(), Settle: 100 * time.Millisecond})
	if err != nil {
		t.Fatalf("Verify: %v\n%s", err, FormatResult(result, err))
	}
	if !result.Passed || result.Screenshot == "" || result.StatusCode != 200 {
		t.Fatalf("result = %#v", result)
	}
	if info, statErr := os.Stat(result.Screenshot); statErr != nil || info.Size() == 0 {
		t.Fatalf("screenshot missing: %v", statErr)
	}
}

func TestVerifyEndToEndReportsDiagnosticsWithFakeChrome(t *testing.T) {
	chrome := selfAsFakeChrome(t, "diagnostics")
	t.Setenv("COMMANDEM_CHROME", chrome)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("ok"))
	}))
	defer server.Close()
	result, err := Verify(context.Background(), server.URL, Options{EvidenceDir: t.TempDir(), Settle: 100 * time.Millisecond})
	if err == nil || !strings.Contains(err.Error(), "1 JavaScript error") {
		t.Fatalf("Verify = %#v, %v", result, err)
	}
	if result.Passed {
		t.Fatal("a page with a console error must not pass")
	}
}

func TestVerifyRejectsInvalidURLBeforeAnyRequest(t *testing.T) {
	_, err := Verify(context.Background(), "not a url", Options{EvidenceDir: t.TempDir()})
	if err == nil || !strings.Contains(err.Error(), "--verify-url") {
		t.Fatalf("Verify = %v", err)
	}
}

func TestVerifyRecordsRemoteNetworkScope(t *testing.T) {
	chrome := selfAsFakeChrome(t, "happy")
	t.Setenv("COMMANDEM_CHROME", chrome)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("ok"))
	}))
	defer server.Close()
	// AllowRemote only widens which hosts are accepted; a loopback httptest
	// server stays the target so the test is still hermetic.
	result, err := Verify(context.Background(), server.URL, Options{EvidenceDir: t.TempDir(), Settle: 50 * time.Millisecond, AllowRemote: true})
	if err != nil {
		t.Fatalf("Verify: %v", err)
	}
	if result.NetworkScope != "remote" {
		t.Fatalf("NetworkScope = %q, want remote", result.NetworkScope)
	}
}

func TestVerifyPropagatesEvidencePathFailure(t *testing.T) {
	chrome := selfAsFakeChrome(t, "happy")
	t.Setenv("COMMANDEM_CHROME", chrome)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("ok"))
	}))
	defer server.Close()
	_, err := Verify(context.Background(), server.URL, Options{EvidenceDir: ""})
	if err == nil || !strings.Contains(err.Error(), "evidence directory is unavailable") {
		t.Fatalf("Verify = %v", err)
	}
}

func TestVerifyPropagatesChromeInspectionErrorAndLeavesNoScreenshot(t *testing.T) {
	chrome := selfAsFakeChrome(t, "target-error")
	t.Setenv("COMMANDEM_CHROME", chrome)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("ok"))
	}))
	defer server.Close()
	result, err := Verify(context.Background(), server.URL, Options{EvidenceDir: t.TempDir()})
	if err == nil || !strings.Contains(err.Error(), "no such target") {
		t.Fatalf("Verify = %#v, %v", result, err)
	}
	if result.Passed || result.Screenshot != "" {
		t.Fatalf("result = %#v", result)
	}
}

func TestVerifyReportsBlankContentWithScreenshotRetained(t *testing.T) {
	chrome := selfAsFakeChrome(t, "blank")
	t.Setenv("COMMANDEM_CHROME", chrome)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("ok"))
	}))
	defer server.Close()
	result, err := Verify(context.Background(), server.URL, Options{EvidenceDir: t.TempDir(), Settle: 50 * time.Millisecond})
	if err == nil || !strings.Contains(err.Error(), "no meaningful content") {
		t.Fatalf("Verify = %#v, %v", result, err)
	}
	if result.Passed || result.Screenshot == "" {
		t.Fatalf("result = %#v", result)
	}
}

func TestInspectChromeHappyPath(t *testing.T) {
	chrome := selfAsFakeChrome(t, "happy")
	shot := filepath.Join(t.TempDir(), "shot.png")
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	diags, omitted, meaningful, err := inspectChrome(ctx, chrome, "http://127.0.0.1:0/page", shot, Options{Settle: 100 * time.Millisecond})
	if err != nil {
		t.Fatalf("inspectChrome: %v", err)
	}
	if len(diags) != 0 || omitted != 0 || !meaningful {
		t.Fatalf("diags=%v omitted=%d meaningful=%v", diags, omitted, meaningful)
	}
	info, statErr := os.Stat(shot)
	if statErr != nil || info.Size() == 0 {
		t.Fatalf("screenshot not written: %v", statErr)
	}
}

func TestInspectChromeCollectsAndCapsDiagnostics(t *testing.T) {
	chrome := selfAsFakeChrome(t, "diagnostics-overflow")
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	diags, omitted, _, err := inspectChrome(ctx, chrome, "http://127.0.0.1:0/page", filepath.Join(t.TempDir(), "shot.png"), Options{Settle: 150 * time.Millisecond})
	if err != nil {
		t.Fatalf("inspectChrome: %v", err)
	}
	if len(diags) != maxDiagnostics || omitted != 3 {
		t.Fatalf("diags=%d omitted=%d", len(diags), omitted)
	}
}

func TestInspectChromeReportsBlankContent(t *testing.T) {
	chrome := selfAsFakeChrome(t, "blank")
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	_, _, meaningful, err := inspectChrome(ctx, chrome, "http://127.0.0.1:0/page", filepath.Join(t.TempDir(), "shot.png"), Options{Settle: 50 * time.Millisecond})
	if err != nil {
		t.Fatalf("inspectChrome: %v", err)
	}
	if meaningful {
		t.Fatal("blank page must not report meaningful content")
	}
}

func TestInspectChromeFailsWhenTargetCreationErrors(t *testing.T) {
	chrome := selfAsFakeChrome(t, "target-error")
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	_, _, _, err := inspectChrome(ctx, chrome, "http://127.0.0.1:0/page", filepath.Join(t.TempDir(), "shot.png"), Options{})
	if err == nil || !strings.Contains(err.Error(), "no such target") {
		t.Fatalf("inspectChrome = %v", err)
	}
}

func TestInspectChromeFailsOnNavigationError(t *testing.T) {
	chrome := selfAsFakeChrome(t, "navigate-error")
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	_, _, _, err := inspectChrome(ctx, chrome, "http://127.0.0.1:0/page", filepath.Join(t.TempDir(), "shot.png"), Options{})
	if err == nil || !strings.Contains(err.Error(), "Chrome navigation failed") {
		t.Fatalf("inspectChrome = %v", err)
	}
}

func TestInspectChromeFailsWhenNoLoaderIDReturned(t *testing.T) {
	chrome := selfAsFakeChrome(t, "navigate-no-loader")
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	_, _, _, err := inspectChrome(ctx, chrome, "http://127.0.0.1:0/page", filepath.Join(t.TempDir(), "shot.png"), Options{})
	if err == nil || !strings.Contains(err.Error(), "no document loader") {
		t.Fatalf("inspectChrome = %v", err)
	}
}

func TestInspectChromeTimesOutWaitingForLoad(t *testing.T) {
	chrome := selfAsFakeChrome(t, "navigate-timeout")
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	_, _, _, err := inspectChrome(ctx, chrome, "http://127.0.0.1:0/page", filepath.Join(t.TempDir(), "shot.png"), Options{})
	if err == nil || !strings.Contains(err.Error(), "wait for page load") {
		t.Fatalf("inspectChrome = %v", err)
	}
}

func TestInspectChromeFailsOnInvalidScreenshotPayload(t *testing.T) {
	chrome := selfAsFakeChrome(t, "screenshot-invalid")
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	_, _, _, err := inspectChrome(ctx, chrome, "http://127.0.0.1:0/page", filepath.Join(t.TempDir(), "shot.png"), Options{Settle: 50 * time.Millisecond})
	if err == nil || !strings.Contains(err.Error(), "invalid screenshot payload") {
		t.Fatalf("inspectChrome = %v", err)
	}
}

func TestInspectChromeFailsOnScreenshotError(t *testing.T) {
	chrome := selfAsFakeChrome(t, "screenshot-error")
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	_, _, _, err := inspectChrome(ctx, chrome, "http://127.0.0.1:0/page", filepath.Join(t.TempDir(), "shot.png"), Options{Settle: 50 * time.Millisecond})
	if err == nil || !strings.Contains(err.Error(), "capture failed") {
		t.Fatalf("inspectChrome = %v", err)
	}
}

func TestInspectChromeIgnoresMessagesBeforeCollectionStarts(t *testing.T) {
	chrome := selfAsFakeChrome(t, "early-event")
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	diags, omitted, meaningful, err := inspectChrome(ctx, chrome, "http://127.0.0.1:0/page", filepath.Join(t.TempDir(), "shot.png"), Options{Settle: 100 * time.Millisecond})
	if err != nil {
		t.Fatalf("inspectChrome: %v", err)
	}
	if len(diags) != 0 || omitted != 0 || !meaningful {
		t.Fatalf("a stray pre-navigation event must not be collected: diags=%v omitted=%d meaningful=%v", diags, omitted, meaningful)
	}
}

func TestInspectChromeFailsWhenAttachErrors(t *testing.T) {
	chrome := selfAsFakeChrome(t, "attach-error")
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	_, _, _, err := inspectChrome(ctx, chrome, "http://127.0.0.1:0/page", filepath.Join(t.TempDir(), "shot.png"), Options{})
	if err == nil || !strings.Contains(err.Error(), "attach refused") {
		t.Fatalf("inspectChrome = %v", err)
	}
}

func TestInspectChromeFailsWhenRuntimeEnableErrors(t *testing.T) {
	chrome := selfAsFakeChrome(t, "runtime-enable-error")
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	_, _, _, err := inspectChrome(ctx, chrome, "http://127.0.0.1:0/page", filepath.Join(t.TempDir(), "shot.png"), Options{})
	if err == nil || !strings.Contains(err.Error(), "runtime enable refused") {
		t.Fatalf("inspectChrome = %v", err)
	}
}

func TestInspectChromeFailsWhenLifecycleEventsEnableErrors(t *testing.T) {
	chrome := selfAsFakeChrome(t, "lifecycle-error")
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	_, _, _, err := inspectChrome(ctx, chrome, "http://127.0.0.1:0/page", filepath.Join(t.TempDir(), "shot.png"), Options{})
	if err == nil || !strings.Contains(err.Error(), "lifecycle events refused") {
		t.Fatalf("inspectChrome = %v", err)
	}
}

func TestInspectChromeFailsWhenDeviceMetricsOverrideErrors(t *testing.T) {
	chrome := selfAsFakeChrome(t, "metrics-error")
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	_, _, _, err := inspectChrome(ctx, chrome, "http://127.0.0.1:0/page", filepath.Join(t.TempDir(), "shot.png"), Options{})
	if err == nil || !strings.Contains(err.Error(), "metrics override refused") {
		t.Fatalf("inspectChrome = %v", err)
	}
}

func TestInspectChromeFailsWhenChromeBinaryMissing(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_, _, _, err := inspectChrome(ctx, filepath.Join(t.TempDir(), "does-not-exist-binary"), "http://127.0.0.1:0/page", filepath.Join(t.TempDir(), "shot.png"), Options{})
	if err == nil || !strings.Contains(err.Error(), "start Chrome") {
		t.Fatalf("inspectChrome = %v", err)
	}
}

func TestInspectChromeFailsWhenTempProfileDirUnavailable(t *testing.T) {
	t.Setenv("TMPDIR", filepath.Join(t.TempDir(), "does-not-exist"))
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_, _, _, err := inspectChrome(ctx, "irrelevant", "http://127.0.0.1:0/page", filepath.Join(t.TempDir(), "shot.png"), Options{})
	if err == nil || !strings.Contains(err.Error(), "temp profile") {
		t.Fatalf("inspectChrome = %v", err)
	}
}

func TestEvidencePathRequiresDirectory(t *testing.T) {
	if _, err := evidencePath(Options{}); err == nil {
		t.Fatal("empty EvidenceDir must fail")
	}
}

func TestEvidencePathCreatesDirAndSanitizesPrefix(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "nested", "evidence")
	path, err := evidencePath(Options{EvidenceDir: dir, EvidencePrefix: "My Page!!"})
	if err != nil {
		t.Fatalf("evidencePath: %v", err)
	}
	if info, statErr := os.Stat(dir); statErr != nil || !info.IsDir() {
		t.Fatalf("evidence dir not created: %v", statErr)
	}
	if !strings.HasPrefix(filepath.Base(path), "my-page-") || !strings.HasSuffix(path, ".png") {
		t.Fatalf("evidencePath = %q", path)
	}
	if filepath.Dir(path) != dir {
		t.Fatalf("evidencePath wrote outside the evidence dir: %q", path)
	}
}

func TestEvidencePathDefaultsPrefixAndPrunesOldArtifacts(t *testing.T) {
	dir := t.TempDir()
	for i := 0; i < maxEvidenceFiles+3; i++ {
		p := filepath.Join(dir, fmt.Sprintf("old-%03d.png", i))
		if err := os.WriteFile(p, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
		when := time.Unix(int64(i), 0)
		if err := os.Chtimes(p, when, when); err != nil {
			t.Fatal(err)
		}
	}
	path, err := evidencePath(Options{EvidenceDir: dir})
	if err != nil {
		t.Fatalf("evidencePath: %v", err)
	}
	if !strings.HasPrefix(filepath.Base(path), "page-") {
		t.Fatalf("default prefix missing: %q", path)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) > maxEvidenceFiles {
		t.Fatalf("pruning did not bound directory: %d entries", len(entries))
	}
}

func TestEvidencePathFailsWhenMkdirFails(t *testing.T) {
	base := t.TempDir()
	blocker := filepath.Join(base, "blocker")
	if err := os.WriteFile(blocker, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(blocker, "evidence") // "blocker" is a file, not a dir.
	if _, err := evidencePath(Options{EvidenceDir: dir}); err == nil {
		t.Fatal("expected a mkdir failure when a path component is a regular file")
	}
}

func TestEvidencePathFailsWhenDirectoryNotWritable(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("running as root bypasses directory permission checks")
	}
	dir := t.TempDir()
	if err := os.Chmod(dir, 0o500); err != nil {
		t.Fatal(err)
	}
	defer os.Chmod(dir, 0o700)
	if _, err := evidencePath(Options{EvidenceDir: dir}); err == nil {
		t.Fatal("expected a create-temp failure in a read-only directory")
	}
}

func TestPruneEvidenceNoopWhenWithinLimit(t *testing.T) {
	dir := t.TempDir()
	for i := 0; i < 3; i++ {
		if err := os.WriteFile(filepath.Join(dir, fmt.Sprintf("s%d.png", i)), []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	pruneEvidence(dir, 10)
	entries, _ := os.ReadDir(dir)
	if len(entries) != 3 {
		t.Fatalf("pruneEvidence removed files when under the limit: %d", len(entries))
	}
}

func TestPruneEvidenceNegativeKeepRemovesEverything(t *testing.T) {
	dir := t.TempDir()
	for i := 0; i < 3; i++ {
		if err := os.WriteFile(filepath.Join(dir, fmt.Sprintf("s%d.png", i)), []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	pruneEvidence(dir, -5)
	entries, _ := os.ReadDir(dir)
	if len(entries) != 0 {
		t.Fatalf("negative keep should remove all artifacts, left %d", len(entries))
	}
}

func TestPruneEvidenceIgnoresUnreadableDirectory(t *testing.T) {
	pruneEvidence(filepath.Join(t.TempDir(), "does-not-exist"), 10) // must not panic
}

func TestPruneEvidenceSkipsNonPNGEntriesAndDirectories(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "notes.txt"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(dir, "subdir.png"), 0o700); err != nil {
		t.Fatal(err)
	}
	pruneEvidence(dir, 0)
	entries, _ := os.ReadDir(dir)
	if len(entries) != 2 {
		t.Fatalf("non-png/dir entries should be left alone, got %d", len(entries))
	}
}

func TestSafePrefixSanitizes(t *testing.T) {
	cases := []struct{ in, want string }{
		{"Hello World!", "hello-world"},
		{"  ---  ", ""},
		{"already-safe-123", "already-safe-123"},
		{"a__b", "a-b"},
		{strings.Repeat("a", 100), strings.Repeat("a", 48)},
		{"", ""},
	}
	for _, c := range cases {
		if got := safePrefix(c.in); got != c.want {
			t.Fatalf("safePrefix(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}

func TestWithChromeLogAppendsNonEmptyLogOnly(t *testing.T) {
	base := errors.New("boom")
	if got := withChromeLog(base, "   "); got != base {
		t.Fatalf("blank log should pass through unchanged: %v", got)
	}
	got := withChromeLog(base, "stderr output")
	if got == base || !strings.Contains(got.Error(), "stderr output") || !errors.Is(got, base) {
		t.Fatalf("withChromeLog = %v", got)
	}
}

func TestClipTruncatesLongStrings(t *testing.T) {
	if got := clip("  short  ", 10); got != "short" {
		t.Fatalf("clip short = %q", got)
	}
	long := strings.Repeat("a", 20)
	if got := clip(long, 5); got != "aaaaa…" {
		t.Fatalf("clip long = %q", got)
	}
}

func TestBoundedBufferTruncatesAtLimit(t *testing.T) {
	b := &boundedBuffer{limit: 5}
	n, err := b.Write([]byte("hello world"))
	if err != nil || n != len("hello world") {
		t.Fatalf("Write = %d, %v", n, err)
	}
	if got := b.String(); got != "hello" {
		t.Fatalf("String = %q", got)
	}
	n2, err2 := b.Write([]byte("more"))
	if err2 != nil || n2 != 4 {
		t.Fatalf("second Write = %d, %v", n2, err2)
	}
	if got := b.String(); got != "hello" {
		t.Fatalf("String after overflow = %q", got)
	}
}

type errWriter struct{}

func (errWriter) Write([]byte) (int, error) { return 0, errors.New("write failed") }

func TestProtocolCallResolvesByIDAndDecodesResult(t *testing.T) {
	toChrome := &strings.Builder{}
	messages := make(chan protocolMessage, 2)
	var handled []protocolMessage
	client := &protocolClient{ctx: context.Background(), toChrome: toChrome, messages: messages, errors: make(chan error), handle: func(m protocolMessage) { handled = append(handled, m) }}
	messages <- protocolMessage{ID: 999, Method: "Other.event"}
	messages <- protocolMessage{ID: 1, Result: json.RawMessage(`{"ok":true}`)}
	var dst struct {
		OK bool `json:"ok"`
	}
	if err := client.call("S1", "Foo.bar", map[string]any{"x": 1}, &dst); err != nil {
		t.Fatalf("call: %v", err)
	}
	if !dst.OK {
		t.Fatal("decode failed")
	}
	if len(handled) != 1 || handled[0].ID != 999 {
		t.Fatalf("handled = %v", handled)
	}
	if !strings.Contains(toChrome.String(), `"sessionId":"S1"`) {
		t.Fatalf("wire missing sessionId: %s", toChrome.String())
	}
}

func TestProtocolCallReturnsServerError(t *testing.T) {
	messages := make(chan protocolMessage, 1)
	messages <- protocolMessage{ID: 1, Error: &protocolError{Code: -32000, Message: "boom"}}
	client := &protocolClient{ctx: context.Background(), toChrome: &strings.Builder{}, messages: messages, errors: make(chan error)}
	if err := client.call("", "Foo.bar", nil, nil); err == nil || !strings.Contains(err.Error(), "boom") {
		t.Fatalf("call = %v", err)
	}
}

func TestProtocolCallDecodeErrorFails(t *testing.T) {
	messages := make(chan protocolMessage, 1)
	messages <- protocolMessage{ID: 1, Result: json.RawMessage(`not-json`)}
	client := &protocolClient{ctx: context.Background(), toChrome: &strings.Builder{}, messages: messages, errors: make(chan error)}
	var dst struct{}
	if err := client.call("", "Foo.bar", nil, &dst); err == nil || !strings.Contains(err.Error(), "decode DevTools") {
		t.Fatalf("call = %v", err)
	}
}

func TestProtocolCallReturnsErrorChannelError(t *testing.T) {
	errs := make(chan error, 1)
	errs <- errors.New("pipe closed")
	client := &protocolClient{ctx: context.Background(), toChrome: &strings.Builder{}, messages: make(chan protocolMessage), errors: errs}
	if err := client.call("", "Foo.bar", nil, nil); err == nil || !strings.Contains(err.Error(), "pipe closed") {
		t.Fatalf("call = %v", err)
	}
}

func TestProtocolCallWriteErrorWraps(t *testing.T) {
	client := &protocolClient{ctx: context.Background(), toChrome: errWriter{}, messages: make(chan protocolMessage), errors: make(chan error)}
	if err := client.call("", "Foo.bar", nil, nil); err == nil || !strings.Contains(err.Error(), "write failed") {
		t.Fatalf("call = %v", err)
	}
}

func TestProtocolCallMarshalErrorFails(t *testing.T) {
	client := &protocolClient{ctx: context.Background(), toChrome: &strings.Builder{}, messages: make(chan protocolMessage), errors: make(chan error)}
	if err := client.call("", "Foo.bar", map[string]any{"bad": func() {}}, nil); err == nil {
		t.Fatal("expected a marshal error for an unmarshalable param")
	}
}

func TestWaitForLoadReturnsImmediatelyWhenAlreadyLoaded(t *testing.T) {
	client := &protocolClient{ctx: context.Background(), messages: make(chan protocolMessage), errors: make(chan error), handle: func(protocolMessage) {}}
	if err := waitForLoad(client, "L1", map[string]bool{"L1": true}); err != nil {
		t.Fatalf("waitForLoad: %v", err)
	}
}

func TestWaitForLoadProcessesMessagesUntilLoaded(t *testing.T) {
	messages := make(chan protocolMessage, 1)
	loaded := map[string]bool{}
	calls := 0
	client := &protocolClient{ctx: context.Background(), messages: messages, errors: make(chan error), handle: func(protocolMessage) {
		calls++
		loaded["L1"] = true
	}}
	messages <- protocolMessage{Method: "Page.lifecycleEvent"}
	if err := waitForLoad(client, "L1", loaded); err != nil {
		t.Fatalf("waitForLoad: %v", err)
	}
	if calls != 1 {
		t.Fatalf("handle calls = %d", calls)
	}
}

func TestWaitForLoadFailsOnContextCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	client := &protocolClient{ctx: ctx, messages: make(chan protocolMessage), errors: make(chan error)}
	if err := waitForLoad(client, "L1", map[string]bool{}); err == nil {
		t.Fatal("expected a context error")
	}
}

func TestWaitForLoadFailsOnReadError(t *testing.T) {
	errs := make(chan error, 1)
	errs <- errors.New("pipe broke")
	client := &protocolClient{ctx: context.Background(), messages: make(chan protocolMessage), errors: errs}
	if err := waitForLoad(client, "L1", map[string]bool{}); err == nil || !strings.Contains(err.Error(), "pipe broke") {
		t.Fatalf("waitForLoad = %v", err)
	}
}

func TestCollectForReturnsOnContextCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	client := &protocolClient{ctx: ctx, messages: make(chan protocolMessage), errors: make(chan error)}
	if err := collectFor(client, time.Second); err == nil {
		t.Fatal("expected a context error")
	}
}

func TestCollectForReturnsOnReadError(t *testing.T) {
	errs := make(chan error, 1)
	errs <- errors.New("boom")
	client := &protocolClient{ctx: context.Background(), messages: make(chan protocolMessage), errors: errs}
	if err := collectFor(client, time.Second); err == nil || err.Error() != "boom" {
		t.Fatalf("collectFor = %v", err)
	}
}

func TestCollectForTimesOutCleanly(t *testing.T) {
	client := &protocolClient{ctx: context.Background(), messages: make(chan protocolMessage), errors: make(chan error)}
	if err := collectFor(client, 10*time.Millisecond); err != nil {
		t.Fatalf("collectFor = %v", err)
	}
}

func TestCollectForProcessesMessagesThenTimesOut(t *testing.T) {
	messages := make(chan protocolMessage, 1)
	processed := 0
	client := &protocolClient{ctx: context.Background(), messages: messages, errors: make(chan error), handle: func(protocolMessage) { processed++ }}
	messages <- protocolMessage{}
	if err := collectFor(client, 30*time.Millisecond); err != nil {
		t.Fatalf("collectFor = %v", err)
	}
	if processed != 1 {
		t.Fatalf("processed = %d", processed)
	}
}

type errReader struct{}

func (errReader) Read([]byte) (int, error) { return 0, errors.New("boom") }

func TestReadFramePropagatesReadError(t *testing.T) {
	r := bufio.NewReader(errReader{})
	if _, err := readFrame(r, 100); err == nil || !strings.Contains(err.Error(), "boom") {
		t.Fatalf("readFrame = %v", err)
	}
}

func TestReadProtocolSendsFrameReadErrorToErrorsChannel(t *testing.T) {
	out := make(chan protocolMessage, 1)
	errs := make(chan error, 1)
	readProtocol(context.Background(), strings.NewReader(""), out, errs)
	select {
	case err := <-errs:
		if !errors.Is(err, io.EOF) {
			t.Fatalf("expected EOF, got %v", err)
		}
	default:
		t.Fatal("expected an error on the errs channel")
	}
}

func TestReadProtocolForwardsWellFormedMessage(t *testing.T) {
	out := make(chan protocolMessage, 1)
	errs := make(chan error, 1)
	readProtocol(context.Background(), strings.NewReader(`{"id":7}`+"\x00"), out, errs)
	select {
	case msg := <-out:
		if msg.ID != 7 {
			t.Fatalf("msg = %#v", msg)
		}
	default:
		t.Fatal("expected a forwarded message")
	}
}

func TestDiagnosticFromMessageEdgeCases(t *testing.T) {
	if _, ok := diagnosticFromMessage(protocolMessage{Method: "Runtime.consoleAPICalled", Params: json.RawMessage(`not-json`)}); ok {
		t.Fatal("malformed console params must not produce a diagnostic")
	}
	if _, ok := diagnosticFromMessage(protocolMessage{Method: "Runtime.exceptionThrown", Params: json.RawMessage(`not-json`)}); ok {
		t.Fatal("malformed exception params must not produce a diagnostic")
	}
	if _, ok := diagnosticFromMessage(protocolMessage{Method: "Network.requestWillBeSent"}); ok {
		t.Fatal("unrelated CDP events must not produce a diagnostic")
	}
	d, ok := diagnosticFromMessage(protocolMessage{Method: "Runtime.consoleAPICalled", Params: json.RawMessage(`{"type":"error","args":[]}`)})
	if !ok || d.Message != "console.error" {
		t.Fatalf("empty-args console.error should default its message, got %#v", d)
	}
	d2, ok := diagnosticFromMessage(protocolMessage{Method: "Runtime.consoleAPICalled", Params: json.RawMessage(`{"type":"error","args":[{"description":"Error object"}]}`)})
	if !ok || d2.Message != "Error object" {
		t.Fatalf("description fallback = %#v", d2)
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
