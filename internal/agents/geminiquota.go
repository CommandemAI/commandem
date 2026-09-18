package agents

import (
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/CommandemAI/commandem/internal/store"
	"github.com/CommandemAI/commandem/internal/support"
)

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
