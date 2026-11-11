package agents

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

// defaultGeminiFirstResponseTimeout bounds how long a turn may show no model
// output at all. Live check 2026-11-11: with a valid API key a turn went
// silent for 120-150s with no error. Gemini CLI retries a failed model call
// (up to 10 attempts, 5-30s apart, in the 0.66 bundle) without printing
// anything to the stream. Only the wait for the FIRST model event is bounded;
// a long tool run or generation after it is legitimate.
//
// Why 150s and not 90s: a working model (gemini-3.8-flash, n=1) took ~89s to
// its first token, so 90s sat on the edge and could stop a healthy turn. A CLI
// that is merely slow prints nothing, so silence alone cannot be told apart
// from a failing call; what CAN be told apart is a CLI that reports failed
// attempts on stderr, which is stopped early (geminiRetryLoopAttempts) instead
// of waiting out the whole budget.
const defaultGeminiFirstResponseTimeout = 150 * time.Second

// geminiRetryLoopAttempts is how many "Attempt N failed" lines on stderr mark
// the CLI as stuck in a failing-call loop rather than slow. The CLI backs off
// 5-30s between attempts, so this trips after roughly 20-60s, while one or two
// failed attempts followed by a success (slow but working) never trip it.
const geminiRetryLoopAttempts = 3

// geminiFirstResponseTimeout reads COMMANDEM_GEMINI_FIRST_RESPONSE_TIMEOUT
// (seconds, 0 disables). Anything unparsable falls back to the default.
func geminiFirstResponseTimeout() time.Duration {
	v := strings.TrimSpace(os.Getenv("COMMANDEM_GEMINI_FIRST_RESPONSE_TIMEOUT"))
	if v == "" {
		return defaultGeminiFirstResponseTimeout
	}
	secs, err := strconv.ParseFloat(v, 64)
	if err != nil || secs < 0 {
		return defaultGeminiFirstResponseTimeout
	}
	return time.Duration(secs * float64(time.Second))
}

// geminiStderrNoise are lines the CLI prints on every start; they say nothing
// about a failure and crowd the useful text out of an error excerpt.
var geminiStderrNoise = []string{
	"Warning: 256-color support not detected. Using a terminal with at least 256-color support is recommended for a better visual experience.",
	"YOLO mode is enabled. All tool calls will be automatically approved.",
	"Ripgrep is not available. Falling back to GrepTool.",
	"Loaded cached credentials.",
}

var geminiStackLine = regexp.MustCompile(`(?m)^[ \t]+at .*$`)

// geminiCleanStderr drops the start-up noise and stack frames and collapses
// the rest to one line, so an error excerpt shows the actual failure.
func geminiCleanStderr(raw string) string {
	raw = geminiStackLine.ReplaceAllString(raw, "")
	for _, n := range geminiStderrNoise {
		raw = strings.ReplaceAll(raw, n, "")
	}
	return strings.Join(strings.Fields(raw), " ")
}

var (
	geminiRetiredRe     = regexp.MustCompile(`(?i)models/([A-Za-z0-9._-]+) is no longer available`)
	geminiReplacementRe = regexp.MustCompile(`(?i)(?:use|to use) models/([A-Za-z0-9._-]+)`)
	geminiAttemptRe     = regexp.MustCompile(`Attempt (\d+) failed`)
	geminiQuotaRe       = regexp.MustCompile(`(?i)\b429\b|RESOURCE_EXHAUSTED|quota|rate.?limit`)
)

type geminiStderrFacts struct {
	retiredModel, replacement string
	fetchFailed, rateLimited  bool
	attempts                  int
}

func analyzeGeminiStderr(raw string) geminiStderrFacts {
	var f geminiStderrFacts
	if m := geminiRetiredRe.FindStringSubmatch(raw); m != nil {
		f.retiredModel = m[1]
		if r := geminiReplacementRe.FindStringSubmatch(raw); r != nil {
			f.replacement = r[1]
		}
	}
	f.fetchFailed = strings.Contains(raw, "fetch failed")
	f.rateLimited = geminiQuotaRe.MatchString(raw)
	for _, m := range geminiAttemptRe.FindAllStringSubmatch(raw, -1) {
		if n, err := strconv.Atoi(m[1]); err == nil && n > f.attempts {
			f.attempts = n
		}
	}
	return f
}

// failing reports stderr evidence that the model call is failing, not slow.
func (f geminiStderrFacts) failing() bool {
	return f.retiredModel != "" || f.attempts >= geminiRetryLoopAttempts
}

func geminiStderrFailing(raw string) bool { return analyzeGeminiStderr(raw).failing() }

// geminiRetiredModelError turns Google's "no longer available to new users"
// API error into a plain instruction. Returns nil when the text is not that
// error. The replacement is the one Google's own message names.
func geminiRetiredModelError(texts ...string) error {
	for _, t := range texts {
		f := analyzeGeminiStderr(t)
		if f.retiredModel == "" {
			continue
		}
		fix := "Choose a current model with --model."
		if f.replacement != "" {
			fix = "Retry with --model " + f.replacement + "."
		}
		return fmt.Errorf("Gemini model %s is no longer available to this API key (Google retired it for new users). %s", f.retiredModel, fix)
	}
	return nil
}

// geminiNoResponseError is the explicit replacement for the silent hang. The
// hint follows what stderr actually showed instead of assuming quota.
func geminiNoResponseError(wait time.Duration, workingDir, stderr string) error {
	if err := geminiRetiredModelError(stderr); err != nil {
		return err
	}
	f := analyzeGeminiStderr(stderr)
	var cause string
	switch {
	case f.fetchFailed:
		cause = "The CLI's calls to the Gemini API failed with \"fetch failed\" and it kept retrying. That is a network, proxy or endpoint problem, or a model this key cannot reach, not a shown quota error. Check connectivity, then try another model with --model"
	case f.rateLimited:
		cause = "Stderr shows a quota or rate-limit error (429) for the API key. Wait for the limit to reset, check the key's quota, or try another model with --model"
	case f.attempts > 0:
		cause = "The CLI reported failed model calls and kept retrying. Try another model with --model"
	default:
		cause = "The CLI printed no error, so the model may just be slow to start or the call may be failing silently. Try again, or try another model with --model"
	}
	msg := fmt.Sprintf("Gemini sent no response for %s after the turn started, so Commandem stopped it. %s, and run `commandem model --agent gemini --check-account --json`",
		wait.Round(time.Second), cause)
	if note := geminiWorkspaceAuthConflict(workingDir); note != "" {
		msg += ". " + note
	}
	return fmt.Errorf("%s", msg)
}

// geminiStderrBuf is a mutex-guarded stderr sink so the watchdog can read the
// tail while the process is still running.
type geminiStderrBuf struct {
	mu sync.Mutex
	b  strings.Builder
}

func (w *geminiStderrBuf) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.b.Len() < 64<<10 {
		w.b.Write(p)
	}
	return len(p), nil
}

func (w *geminiStderrBuf) String() string {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.b.String()
}

// acpModelProgress reports whether an ACP message is evidence the model is
// answering. Gemini sends available_commands_update right after session/new,
// before any model call, so counting every message disarmed the watchdog and
// left the watched turn silent forever.
func acpModelProgress(msg acpRPC) bool {
	switch {
	case msg.Method == "session/request_permission":
		return true
	case msg.Method == "":
		return true // a response (the prompt result or error)
	case msg.Method == "session/update":
		var p struct {
			Update struct {
				SessionUpdate string `json:"sessionUpdate"`
			} `json:"update"`
		}
		if json.Unmarshal(msg.Params, &p) != nil {
			return false
		}
		switch p.Update.SessionUpdate {
		case "agent_message_chunk", "agent_thought_chunk", "tool_call", "tool_call_update", "usage_update", "plan":
			return true
		}
	}
	return false
}

// geminiWorkspaceAuthConflict notes a project-level .gemini/settings.json
// that selects a different auth type: the CLI merges workspace settings over
// user settings, so it would defeat the key-route override (geminikeyhome.go).
func geminiWorkspaceAuthConflict(workingDir string) string {
	if workingDir == "" || !GeminiKeyReady() {
		return ""
	}
	b, err := os.ReadFile(filepath.Join(workingDir, ".gemini", "settings.json"))
	if err != nil || len(b) > 64<<10 {
		return ""
	}
	if !strings.Contains(string(b), "selectedType") {
		return ""
	}
	return "This project's .gemini/settings.json sets an auth type, which overrides Commandem's API-key selection"
}
