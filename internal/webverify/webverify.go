// Package webverify verifies one running web page through an installed Chrome.
// It combines an ordinary HTTP liveness request with browser-native JavaScript
// diagnostics and a durable screenshot. The DevTools transport is Chrome's
// private debugging pipe: no listening port, browser service, or user profile.
package webverify

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/CommandemAI/commandem/internal/webshot"
)

const (
	defaultTimeout    = 30 * time.Second
	defaultSettle     = 500 * time.Millisecond
	maxDiagnosticLen  = 500
	maxDiagnostics    = 8
	maxScreenshotSize = 12 << 20
	maxProtocolFrame  = 20 << 20
	maxEvidenceFiles  = 50
)

// Options controls one verification. Zero values choose bounded defaults.
type Options struct {
	Timeout        time.Duration
	Settle         time.Duration
	EvidenceDir    string
	EvidencePrefix string
	Width          int
	Height         int
	// AllowRemote permits an operator-authored non-loopback URL. It is off by
	// default because the verified page is agent-authored and may itself make
	// network requests outside the unattended worker's egress floor.
	AllowRemote bool
}

// Diagnostic is a browser-side failure observed through the Runtime domain.
type Diagnostic struct {
	Kind    string `json:"kind"` // console_error | exception
	Message string `json:"message"`
	URL     string `json:"url,omitempty"`
	Line    int    `json:"line,omitempty"`
}

// Result is the bounded evidence from one verification attempt.
type Result struct {
	RequestedURL       string       `json:"requested_url"`
	FinalURL           string       `json:"final_url"`
	StatusCode         int          `json:"status_code"`
	Screenshot         string       `json:"screenshot,omitempty"`
	Diagnostics        []Diagnostic `json:"diagnostics,omitempty"`
	DiagnosticsOmitted int          `json:"diagnostics_omitted,omitempty"`
	MeaningfulContent  bool         `json:"meaningful_content"`
	NetworkScope       string       `json:"network_scope"`
	Passed             bool         `json:"passed"`
}

// ValidateURL applies the safe default: only a literal loopback address or
// localhost may be verified. Use ValidateURLWithPolicy for an explicit remote
// opt-in.
func ValidateURL(raw string) error {
	return ValidateURLWithPolicy(raw, false)
}

// ValidateURLWithPolicy rejects anything other than an absolute HTTP(S) URL
// and keeps remote network access opt-in.
func ValidateURLWithPolicy(raw string, allowRemote bool) error {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u == nil || u.Scheme == "" || u.Host == "" {
		return errors.New("--verify-url requires an absolute http:// or https:// URL")
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return errors.New("--verify-url supports only http:// and https:// URLs")
	}
	if u.User != nil {
		return errors.New("--verify-url refuses credentials embedded in the URL")
	}
	if !allowRemote && !isLoopbackHost(u.Hostname()) {
		return errors.New("--verify-url defaults to loopback; use --allow-remote-verify-url to verify a remote host")
	}
	return nil
}

func isLoopbackHost(host string) bool {
	host = strings.TrimSuffix(strings.ToLower(strings.TrimSpace(host)), ".")
	if host == "localhost" {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

// DisplayURL removes query and fragment values before a verifier URL reaches
// logs, prompts, or receipts. The full operator-authored URL is used only for
// the request and browser navigation; auth-like query parameters are never
// echoed as evidence.
func DisplayURL(raw string) string {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u == nil {
		return "<invalid URL>"
	}
	u.User = nil
	u.RawQuery = ""
	u.ForceQuery = false
	u.Fragment = ""
	u.RawFragment = ""
	return u.String()
}

// Verify requires a final 2xx HTTP response, then loads that URL in a fresh
// browser profile, records JavaScript errors, and writes a screenshot. A result
// is returned even when browser diagnostics reject the page so callers can
// report the exact evidence to the next agent turn.
func Verify(ctx context.Context, raw string, opts Options) (Result, error) {
	var result Result
	raw = strings.TrimSpace(raw)
	result.RequestedURL = DisplayURL(raw)
	result.NetworkScope = "loopback"
	if opts.AllowRemote {
		result.NetworkScope = "remote"
	}
	if err := ValidateURLWithPolicy(raw, opts.AllowRemote); err != nil {
		return result, err
	}
	timeout := opts.Timeout
	if timeout <= 0 {
		timeout = defaultTimeout
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, raw, nil)
	if err != nil {
		return result, fmt.Errorf("browser verify: build liveness request: %w", err)
	}
	req.Header.Set("User-Agent", "commandem-browser-verify/1")
	// A redirect is a new navigation authority. Refuse it rather than letting
	// an apparently local verification silently become remote.
	client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	}}
	resp, err := client.Do(req)
	if err != nil {
		message := strings.ReplaceAll(err.Error(), raw, DisplayURL(raw))
		return result, fmt.Errorf("browser verify: liveness request for %s: %s", DisplayURL(raw), clip(message, 1000))
	}
	navigationURL := resp.Request.URL.String()
	result.FinalURL = DisplayURL(navigationURL)
	result.StatusCode = resp.StatusCode
	_ = resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return result, fmt.Errorf("browser verify: %s returned HTTP %d (need 2xx)", result.FinalURL, resp.StatusCode)
	}

	chrome, ok := webshot.ChromePath()
	if !ok {
		return result, errors.New("browser verify: no headless browser found (install Google Chrome, or set COMMANDEM_CHROME to a chrome/chromium binary)")
	}
	shot, err := evidencePath(opts)
	if err != nil {
		return result, err
	}
	diagnostics, omitted, meaningful, err := inspectChrome(ctx, chrome, navigationURL, shot, opts)
	result.Diagnostics = diagnostics
	result.DiagnosticsOmitted = omitted
	result.MeaningfulContent = meaningful
	if info, statErr := os.Stat(shot); statErr == nil && info.Size() > 0 {
		result.Screenshot = shot
	} else {
		_ = os.Remove(shot)
	}
	if err != nil {
		return result, err
	}
	if len(diagnostics) > 0 || omitted > 0 {
		return result, fmt.Errorf("browser verify: page emitted %d JavaScript error(s)", len(diagnostics)+omitted)
	}
	if !meaningful {
		return result, errors.New("browser verify: page rendered no meaningful content")
	}
	result.Passed = true
	return result, nil
}

func evidencePath(opts Options) (string, error) {
	dir := strings.TrimSpace(opts.EvidenceDir)
	if dir == "" {
		return "", errors.New("browser verify: evidence directory is unavailable")
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", fmt.Errorf("browser verify: create evidence directory: %w", err)
	}
	pruneEvidence(dir, maxEvidenceFiles-1)
	prefix := safePrefix(opts.EvidencePrefix)
	if prefix == "" {
		prefix = "page"
	}
	f, err := os.CreateTemp(dir, prefix+"-*.png")
	if err != nil {
		return "", fmt.Errorf("browser verify: create evidence path: %w", err)
	}
	path := f.Name()
	if err := f.Close(); err != nil {
		return "", fmt.Errorf("browser verify: close evidence path: %w", err)
	}
	return path, nil
}

func pruneEvidence(dir string, keep int) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	type artifact struct {
		path string
		when time.Time
	}
	var artifacts []artifact
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(strings.ToLower(entry.Name()), ".png") {
			continue
		}
		info, err := entry.Info()
		if err == nil {
			artifacts = append(artifacts, artifact{path: filepath.Join(dir, entry.Name()), when: info.ModTime()})
		}
	}
	sort.Slice(artifacts, func(i, j int) bool { return artifacts[i].when.After(artifacts[j].when) })
	if keep < 0 {
		keep = 0
	}
	if len(artifacts) <= keep {
		return
	}
	for _, artifact := range artifacts[keep:] {
		_ = os.Remove(artifact.path)
	}
}

func safePrefix(s string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(strings.TrimSpace(s)) {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9':
			b.WriteRune(r)
		case b.Len() > 0 && b.String()[b.Len()-1] != '-':
			b.WriteByte('-')
		}
		if b.Len() >= 48 {
			break
		}
	}
	return strings.Trim(b.String(), "-")
}

type protocolMessage struct {
	ID        int             `json:"id,omitempty"`
	Method    string          `json:"method,omitempty"`
	SessionID string          `json:"sessionId,omitempty"`
	Params    json.RawMessage `json:"params,omitempty"`
	Result    json.RawMessage `json:"result,omitempty"`
	Error     *protocolError  `json:"error,omitempty"`
}

type protocolError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

type protocolClient struct {
	ctx      context.Context
	toChrome io.Writer
	messages <-chan protocolMessage
	errors   <-chan error
	nextID   int
	handle   func(protocolMessage)
}

func (c *protocolClient) call(sessionID, method string, params any, dst any) error {
	c.nextID++
	id := c.nextID
	wire := map[string]any{"id": id, "method": method}
	if sessionID != "" {
		wire["sessionId"] = sessionID
	}
	if params != nil {
		wire["params"] = params
	}
	b, err := json.Marshal(wire)
	if err != nil {
		return err
	}
	b = append(b, 0)
	if _, err := c.toChrome.Write(b); err != nil {
		return fmt.Errorf("browser verify: DevTools write %s: %w", method, err)
	}
	for {
		select {
		case <-c.ctx.Done():
			return fmt.Errorf("browser verify: DevTools %s: %w", method, c.ctx.Err())
		case err := <-c.errors:
			return fmt.Errorf("browser verify: DevTools %s: %w", method, err)
		case msg := <-c.messages:
			if msg.ID != id {
				if c.handle != nil {
					c.handle(msg)
				}
				continue
			}
			if msg.Error != nil {
				return fmt.Errorf("browser verify: DevTools %s: %s (%d)", method, msg.Error.Message, msg.Error.Code)
			}
			if dst != nil && len(msg.Result) > 0 {
				if err := json.Unmarshal(msg.Result, dst); err != nil {
					return fmt.Errorf("browser verify: decode DevTools %s response: %w", method, err)
				}
			}
			return nil
		}
	}
}

func chromeArguments(profile string, opts Options) []string {
	args := []string{
		"--headless=new", "--disable-gpu", "--disable-dev-shm-usage",
		"--hide-scrollbars", "--no-first-run", "--no-default-browser-check",
		"--disable-background-networking", "--disable-component-update", "--disable-sync",
		"--metrics-recording-only", "--user-data-dir=" + profile, "--remote-debugging-pipe",
	}
	if !opts.AllowRemote {
		args = append(args, "--host-resolver-rules=MAP * ~NOTFOUND, EXCLUDE localhost, EXCLUDE 127.0.0.1, EXCLUDE ::1")
	}
	// Chrome's process sandbox works normally on macOS. Some Linux CI/root
	// environments still require the legacy escape hatch; never weaken the
	// production platform for their sake.
	if runtime.GOOS != "darwin" {
		args = append(args, "--no-sandbox")
	}
	args = append(args, "about:blank")
	return args
}

func waitForLoad(client *protocolClient, loaderID string, loaded map[string]bool) error {
	for !loaded[loaderID] {
		select {
		case <-client.ctx.Done():
			return fmt.Errorf("browser verify: wait for page load: %w", client.ctx.Err())
		case err := <-client.errors:
			return fmt.Errorf("browser verify: wait for page load: %w", err)
		case msg := <-client.messages:
			client.handle(msg)
		}
	}
	return nil
}

func collectFor(client *protocolClient, duration time.Duration) error {
	timer := time.NewTimer(duration)
	defer timer.Stop()
	for {
		select {
		case <-client.ctx.Done():
			return client.ctx.Err()
		case err := <-client.errors:
			return err
		case msg := <-client.messages:
			client.handle(msg)
		case <-timer.C:
			return nil
		}
	}
}

func readProtocol(ctx context.Context, r io.Reader, out chan<- protocolMessage, errs chan<- error) {
	reader := bufio.NewReader(r)
	for {
		frame, err := readFrame(reader, maxProtocolFrame)
		if err != nil {
			select {
			case errs <- err:
			case <-ctx.Done():
			}
			return
		}
		var msg protocolMessage
		if err := json.Unmarshal(frame, &msg); err != nil {
			select {
			case errs <- fmt.Errorf("malformed DevTools message: %w", err):
			case <-ctx.Done():
			}
			return
		}
		select {
		case out <- msg:
		case <-ctx.Done():
			return
		}
	}
}

func readFrame(r *bufio.Reader, limit int) ([]byte, error) {
	var out []byte
	for {
		part, err := r.ReadSlice(0)
		if len(out)+len(part) > limit {
			return nil, fmt.Errorf("DevTools message exceeds %d bytes", limit)
		}
		out = append(out, part...)
		if err == nil {
			return out[:len(out)-1], nil
		}
		if !errors.Is(err, bufio.ErrBufferFull) {
			return nil, err
		}
	}
}

func diagnosticFromMessage(msg protocolMessage) (Diagnostic, bool) {
	switch msg.Method {
	case "Runtime.consoleAPICalled":
		var params struct {
			Type string `json:"type"`
			Args []struct {
				Value       any    `json:"value"`
				Description string `json:"description"`
			} `json:"args"`
			StackTrace struct {
				CallFrames []struct {
					URL        string `json:"url"`
					LineNumber int    `json:"lineNumber"`
				} `json:"callFrames"`
			} `json:"stackTrace"`
		}
		if json.Unmarshal(msg.Params, &params) != nil || params.Type != "error" {
			return Diagnostic{}, false
		}
		var values []string
		for _, arg := range params.Args {
			if arg.Value != nil {
				if b, err := json.Marshal(arg.Value); err == nil {
					values = append(values, string(b))
				}
			} else if arg.Description != "" {
				values = append(values, arg.Description)
			}
		}
		d := Diagnostic{Kind: "console_error", Message: clip(strings.Join(values, " "), maxDiagnosticLen)}
		if len(params.StackTrace.CallFrames) > 0 {
			d.URL = clip(DisplayURL(params.StackTrace.CallFrames[0].URL), maxDiagnosticLen)
			d.Line = params.StackTrace.CallFrames[0].LineNumber + 1
		}
		if d.Message == "" {
			d.Message = "console.error"
		}
		return d, true
	case "Runtime.exceptionThrown":
		var params struct {
			ExceptionDetails struct {
				Text       string `json:"text"`
				URL        string `json:"url"`
				LineNumber int    `json:"lineNumber"`
				Exception  struct {
					Description string `json:"description"`
				} `json:"exception"`
			} `json:"exceptionDetails"`
		}
		if json.Unmarshal(msg.Params, &params) != nil {
			return Diagnostic{}, false
		}
		message := params.ExceptionDetails.Exception.Description
		if message == "" {
			message = params.ExceptionDetails.Text
		}
		return Diagnostic{
			Kind: "exception", Message: clip(message, maxDiagnosticLen),
			URL: clip(DisplayURL(params.ExceptionDetails.URL), maxDiagnosticLen), Line: params.ExceptionDetails.LineNumber + 1,
		}, true
	default:
		return Diagnostic{}, false
	}
}

func FormatResult(result Result, verifyErr error) string {
	var b strings.Builder
	if verifyErr == nil {
		fmt.Fprintf(&b, "browser gate passed: HTTP %d; no JavaScript errors", result.StatusCode)
	} else {
		fmt.Fprintf(&b, "browser gate failed: %v", verifyErr)
	}
	if result.FinalURL != "" {
		fmt.Fprintf(&b, "\nurl: %s", result.FinalURL)
	}
	if result.StatusCode != 0 {
		fmt.Fprintf(&b, "\nHTTP status: %d", result.StatusCode)
	}
	if result.NetworkScope != "" {
		fmt.Fprintf(&b, "\nnetwork scope: %s", result.NetworkScope)
	}
	if result.Screenshot != "" {
		fmt.Fprintf(&b, "\nscreenshot: %s", result.Screenshot)
	}
	for _, diagnostic := range result.Diagnostics {
		fmt.Fprintf(&b, "\n- %s: %s", diagnostic.Kind, diagnostic.Message)
		if diagnostic.URL != "" {
			fmt.Fprintf(&b, " (%s", diagnostic.URL)
			if diagnostic.Line > 0 {
				fmt.Fprintf(&b, ":%d", diagnostic.Line)
			}
			b.WriteByte(')')
		}
	}
	if result.DiagnosticsOmitted > 0 {
		fmt.Fprintf(&b, "\n- %d additional browser error(s) omitted", result.DiagnosticsOmitted)
	}
	return b.String()
}

func clip(s string, n int) string {
	s = strings.TrimSpace(s)
	if len(s) <= n {
		return s
	}
	return s[:n] + "…"
}

func withChromeLog(err error, log string) error {
	log = clip(log, 1000)
	if log == "" {
		return err
	}
	return fmt.Errorf("%w; Chrome: %s", err, log)
}

type boundedBuffer struct {
	mu    sync.Mutex
	buf   bytes.Buffer
	limit int
}

func (b *boundedBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	n := len(p)
	if b.buf.Len() < b.limit {
		remaining := b.limit - b.buf.Len()
		if len(p) > remaining {
			p = p[:remaining]
		}
		_, _ = b.buf.Write(p)
	}
	return n, nil
}

func (b *boundedBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}
