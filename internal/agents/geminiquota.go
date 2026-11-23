package agents

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/CommandemAI/commandem/internal/store"
	"github.com/CommandemAI/commandem/internal/support"
)

const geminiQuotaDiagnostic = "you exceeded your current quota, please check your plan and billing details"
const geminiQuotaNotice = "Gemini usage limit reached. Check your plan and billing details."

func geminiQuotaExceeded(diagnostic string) bool {
	return strings.Contains(strings.ToLower(diagnostic), geminiQuotaDiagnostic)
}

func geminiLimitPath(account string) string {
	if account == "" {
		account = "default"
	}
	digest := sha256.Sum256([]byte(account))
	return support.Path("gemini_limits", hex.EncodeToString(digest[:]))
}

// GeminiLimitAt returns the last observed limit for this account. Gemini does
// not report a reset for this error. A later successful turn clears the record.
func GeminiLimitAt(account string) time.Time {
	data, err := os.ReadFile(geminiLimitPath(account))
	if err != nil {
		return time.Time{}
	}
	stamp, err := time.Parse(time.RFC3339, strings.TrimSpace(string(data)))
	if err != nil {
		return time.Time{}
	}
	return stamp
}

// finishGeminiQuotaTurn records only a provider diagnostic from the admitted
// turn, never the transcript or the provider's raw error text.
func finishGeminiQuotaTurn(account string, err error) error {
	if err == nil {
		_ = os.Remove(geminiLimitPath(account))
		return nil
	}
	if !geminiQuotaExceeded(finalProviderDiagnostic(err)) {
		return err
	}
	_ = store.WriteAtomic(geminiLimitPath(account), []byte(time.Now().UTC().Format(time.RFC3339)), 0o600)
	if account == "" {
		account = "default"
	}
	return &QuotaExhaustedError{
		Provider: "gemini", Account: account, Window: "unknown", Detail: geminiQuotaNotice,
	}
}

// Store only the observation timestamp and flag, never the error text (which
// can contain credentials). This is a transient 429 signal, not a daily cap.
func RecordGeminiQuotaObservation(message string, success bool, now time.Time) {
	exhausted := strings.Contains(message, "429") || strings.Contains(strings.ToLower(message), "resource_exhausted")
	if !success && !exhausted {
		return
	}
	value := "0"
	if exhausted {
		value = "1"
	}
	_ = store.WriteAtomic(support.Path("gemini_quota_observation"), []byte(value+" "+strconv.FormatInt(now.Unix(), 10)), 0o600)
}
func GeminiQuotaObservation() (bool, time.Time) {
	b, err := os.ReadFile(support.Path("gemini_quota_observation"))
	if err != nil {
		return false, time.Time{}
	}
	fields := strings.Fields(string(b))
	if len(fields) != 2 || (fields[0] != "0" && fields[0] != "1") {
		return false, time.Time{}
	}
	unix, err := strconv.ParseInt(fields[1], 10, 64)
	if err != nil {
		return false, time.Time{}
	}
	return fields[0] == "1", time.Unix(unix, 0)
}

// GeminiMessageIsIneligible matches the two wordings seen live for the same
// rejection: the headless path (exit 41 + stderr) carries the
// "IneligibleTierError" token, while the ACP path (session/new, 2026-11-05)
// carries only "This client is no longer supported for Gemini Code Assist".
func GeminiMessageIsIneligible(message string) bool {
	return strings.Contains(message, "IneligibleTierError") ||
		strings.Contains(message, "no longer supported for Gemini Code Assist")
}

// RecordGeminiIneligibleObservation flags a distinct, non-transient gemini
// failure class seen live 2026-10-13: Google rejecting a consumer OAuth
// login with "IneligibleTierError" (the account isn't eligible for this
// CLI's free tier). Unlike quota exhaustion this does NOT clear on retry --
// it needs a different account/auth path (Antigravity, or an API key; see
// docs/known-limitations.md) -- so it is stored in its own file rather than
// folded into GeminiQuotaObservation's transient 429 signal. Only the
// timestamp is stored, never the error text (which can embed account
// details), matching RecordGeminiQuotaObservation's discipline. A message
// that doesn't match this exact error class is not recorded here at all --
// a generic failure is not evidence of ineligibility.
func RecordGeminiIneligibleObservation(message string, now time.Time) {
	if !GeminiMessageIsIneligible(message) {
		return
	}
	_ = store.WriteAtomic(support.Path("gemini_ineligible_observation"),
		[]byte(strconv.FormatInt(now.Unix(), 10)), 0o600)
}

func GeminiIneligibleObservation() (bool, time.Time) {
	b, err := os.ReadFile(support.Path("gemini_ineligible_observation"))
	if err != nil {
		return false, time.Time{}
	}
	unix, err := strconv.ParseInt(strings.TrimSpace(string(b)), 10, 64)
	if err != nil {
		return false, time.Time{}
	}
	return true, time.Unix(unix, 0)
}

// ClearGeminiIneligibleObservation drops the recorded rejection after a turn
// succeeds: the latest evidence is then a working route, and a stale failure
// must not keep reporting an account as rejected.
func ClearGeminiIneligibleObservation() {
	_ = os.Remove(support.Path("gemini_ineligible_observation"))
}
