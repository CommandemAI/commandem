package agents

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// defaultGeminiFirstResponseTimeout bounds how long a turn may show no model
// output at all. Live check 2026-11-11: with a valid API key both the
// unwatched and the watched turn printed the session event and then stayed
// silent for 120-150s until the harness killed them, with no error. Gemini CLI
// retries a failed model call (up to 10 attempts, 5-30s apart, in the 0.66
// bundle) without printing anything to the stream, so a quota/rate-limit or
// network failure looks like a hang. Only the wait for the FIRST model event
// is bounded; a long tool run or generation after it is legitimate.
const defaultGeminiFirstResponseTimeout = 90 * time.Second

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

// geminiNoResponseError is the explicit replacement for the silent hang. It
// names the likely mechanism as a hypothesis and the concrete next steps.
func geminiNoResponseError(wait time.Duration, workingDir string) error {
	msg := fmt.Sprintf("Gemini sent no response for %s after the turn started, so Commandem stopped it. "+
		"The CLI retries a failed model call silently, so a quota or rate-limit (429) or network problem on the API key is the likely cause. "+
		"Try another model with --model, check the key's quota, and run `commandem model --agent gemini --check-account --json`",
		wait.Round(time.Second))
	if note := geminiWorkspaceAuthConflict(workingDir); note != "" {
		msg += ". " + note
	}
	return fmt.Errorf("%s", msg)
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
