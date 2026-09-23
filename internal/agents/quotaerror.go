package agents

import (
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// QuotaExhaustedError is the provider-neutral, durable classification for a
// turn refused because the selected Profile has no quota. Detail preserves the
// provider's diagnostic; ResetAt is populated only when the provider supplied
// enough information to derive an absolute RFC3339 timestamp.
type QuotaExhaustedError struct {
	Provider string
	Account  string
	Window   string
	ResetAt  string
	Detail   string
}

func (e *QuotaExhaustedError) Error() string {
	if e == nil {
		return "quota exhausted"
	}
	if strings.TrimSpace(e.Detail) != "" {
		return e.Detail
	}
	return fmt.Sprintf("%s quota exhausted for Profile %q", e.Provider, e.Account)
}

// QuotaResetAt is intentionally a tiny interface method: the autopilot loop
// can classify the stop without importing provider execution machinery.
func (e *QuotaExhaustedError) QuotaResetAt() string { return e.ResetAt }

var (
	rfc3339ResetPattern = regexp.MustCompile(`(?i)reset(?:s|ting)?(?:\s+at|\s*[:=])?\s*["']?([0-9]{4}-[0-9]{2}-[0-9]{2}T[0-9]{2}:[0-9]{2}(?::[0-9]{2}(?:\.[0-9]+)?)?(?:Z|[+-][0-9]{2}:[0-9]{2}))`)
	unixResetPattern    = regexp.MustCompile(`(?i)resets?At["']?\s*[:=]\s*["']?([0-9]{10,13})`)
	clockResetPattern   = regexp.MustCompile(`(?i)reset(?:s|ting)?\s+at\s+([0-9]{1,2}):([0-9]{2})(?:\s*([ap])\.?m\.?)?`)
)

// ClassifyQuotaError converts only provider-capacity failures. Authentication,
// network, policy, and ordinary execution errors remain unchanged.
func ClassifyQuotaError(provider, account string, err error) error {
	if err == nil {
		return nil
	}
	var existing *QuotaExhaustedError
	if errors.As(err, &existing) {
		return err
	}
	detail := err.Error()
	lower := strings.ToLower(detail)
	quota := strings.Contains(lower, "usage limit") ||
		strings.Contains(lower, "quota exhausted") ||
		strings.Contains(lower, "quota exceeded") ||
		strings.Contains(lower, "quota is unavailable") ||
		strings.Contains(lower, "rate limit exceeded") ||
		strings.Contains(lower, "too many requests") ||
		strings.Contains(lower, "no credits remaining")
	if !quota {
		return err
	}
	return &QuotaExhaustedError{
		Provider: provider,
		Account:  account,
		Window:   quotaWindow(detail),
		ResetAt:  quotaResetAt(detail, time.Now()),
		Detail:   detail,
	}
}

// QuotaWindow returns the provider window identity carried by a typed refusal.
// Unknown is explicit so Monitor can deduplicate without guessing by timestamp.
func QuotaWindowOf(err error) string {
	var q *QuotaExhaustedError
	if errors.As(err, &q) && q.Window != "" {
		return q.Window
	}
	return "unknown"
}

func quotaWindow(detail string) string {
	lower := strings.ToLower(detail)
	switch {
	case strings.Contains(lower, "5-hour") || strings.Contains(lower, "5 hour") || strings.Contains(lower, "five-hour"):
		return "five_hour"
	case strings.Contains(lower, "7-day") || strings.Contains(lower, "7 day") || strings.Contains(lower, "weekly"):
		return "seven_day"
	case strings.Contains(lower, "daily") || strings.Contains(lower, "per day"):
		return "daily"
	default:
		return "unknown"
	}
}

// QuotaDetails unwraps the typed classification for receipts and failover.
func QuotaDetails(err error) (provider, account, resetAt string, ok bool) {
	var q *QuotaExhaustedError
	if !errors.As(err, &q) {
		return "", "", "", false
	}
	return q.Provider, q.Account, q.ResetAt, true
}

func quotaResetAt(detail string, now time.Time) string {
	if match := rfc3339ResetPattern.FindStringSubmatch(detail); len(match) == 2 {
		if stamp, err := time.Parse(time.RFC3339, match[1]); err == nil {
			return stamp.UTC().Format(time.RFC3339)
		}
	}
	if match := unixResetPattern.FindStringSubmatch(detail); len(match) == 2 {
		if raw, err := strconv.ParseInt(match[1], 10, 64); err == nil {
			if raw > 9999999999 {
				raw /= 1000
			}
			return time.Unix(raw, 0).UTC().Format(time.RFC3339)
		}
	}
	if match := clockResetPattern.FindStringSubmatch(detail); len(match) == 4 {
		hour, herr := strconv.Atoi(match[1])
		minute, merr := strconv.Atoi(match[2])
		if herr == nil && merr == nil && hour <= 23 && minute <= 59 {
			if suffix := strings.ToLower(match[3]); suffix != "" {
				if hour < 1 || hour > 12 {
					return ""
				}
				if suffix == "p" && hour != 12 {
					hour += 12
				} else if suffix == "a" && hour == 12 {
					hour = 0
				}
			}
			candidate := time.Date(now.Year(), now.Month(), now.Day(), hour, minute, 0, 0, now.Location())
			if !candidate.After(now) {
				candidate = candidate.AddDate(0, 0, 1)
			}
			return candidate.UTC().Format(time.RFC3339)
		}
	}
	return ""
}
