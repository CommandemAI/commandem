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
	// Claude CLI 2.1.x session refusal (observed 2026-09-24 07:18, a detached
	// autopilot log): "You've hit your session limit · resets 9am
	// (America/New_York)". No "at", minutes optional, am/pm REQUIRED (so
	// "resets 5 times" can never read as a clock), IANA zone optional.
	meridiemResetPattern = regexp.MustCompile(`(?i)resets?\s+([0-9]{1,2})(?::([0-9]{2}))?\s*([ap])\.?m\.?(?:\s*\(([A-Za-z]+(?:/[A-Za-z0-9_+-]+)+)\))?`)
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
	// Commandem's own concurrency refusal is never a provider quota, whatever
	// its wording happens to contain (it once said "chat session limit").
	var busy *ErrBusy
	if errors.As(err, &busy) {
		return err
	}
	detail := err.Error()
	// Antigravity uses the same transport status for model and account
	// limits. Only its explicit subscription refusal can justify failover.
	if provider == "antigravity" {
		if quota := classifyAntigravityQuota(account, detail, time.Now()); quota != nil {
			return quota
		}
		return err
	}
	lower := strings.ToLower(detail)
	if !quotaMarked(lower) {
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

// quotaMarkers is the shared table for providers without a scope-specific matcher.
// It is a single table on purpose: three providers reach this function and a
// marker known for one of them (gemini's bare 429 / RESOURCE_EXHAUSTED) was
// previously recorded as telemetry for that provider alone, so the same
// exhaustion produced a typed refusal on codex and an untyped failure on
// gemini. Markers are lowercase substrings; add a provider's wording here
// rather than branching on the provider, so the classification stays uniform.
//
// CAPACITY is a disjoint failure class, deliberately absent from this table:
// "at capacity" (codex), HTTP 529 / "overloaded" (claude) name the PROVIDER
// BACKEND being momentarily overloaded, not this Profile's own quota -- see
// CapacityError / ClassifyCapacityError (capacityerror.go) for that
// classification and why gemini's RESOURCE_EXHAUSTED/429 stays quota-only
// rather than moving there too.
var quotaMarkers = []string{
	"usage limit",          // claude (and the converted blocked rate_limit_event)
	"session limit",        // claude CLI 2.1.x: "You've hit your session limit · resets 9am (...)"
	"quota exhausted",      //
	"quota exceeded",       // codex / gemini
	"quota is unavailable", //
	"rate limit exceeded",  //
	"rate limit reached",   // Grok ACP rate-limit fixture
	"too many requests",    // HTTP 429, spelled out
	"no credits remaining", //
	"resource_exhausted",   // gemini gRPC status
}

// quotaStatus429 matches gemini's bare status code, which it surfaces without
// any of the prose above. Anchored on word boundaries so an unrelated number
// (a line offset, a hash fragment) cannot be read as exhaustion.
var quotaStatus429 = regexp.MustCompile(`\b429\b`)

func quotaMarked(lower string) bool {
	for _, marker := range quotaMarkers {
		if strings.Contains(lower, marker) {
			return true
		}
	}
	return quotaStatus429.MatchString(lower)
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
	case strings.Contains(lower, "5-hour") || strings.Contains(lower, "5 hour") || strings.Contains(lower, "five-hour") ||
		strings.Contains(lower, "session limit"): // claude's "session" IS the 5-hour window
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
	if match := meridiemResetPattern.FindStringSubmatch(detail); len(match) == 5 {
		hour, herr := strconv.Atoi(match[1])
		minute := 0
		if match[2] != "" {
			minute, _ = strconv.Atoi(match[2])
		}
		if herr != nil || hour < 1 || hour > 12 || minute > 59 {
			return ""
		}
		if strings.ToLower(match[3]) == "p" && hour != 12 {
			hour += 12
		} else if strings.ToLower(match[3]) == "a" && hour == 12 {
			hour = 0
		}
		// The named zone wins over the local one: the CLI states the reset in
		// the account's zone, which need not be this machine's (a node).
		loc := now.Location()
		if match[4] != "" {
			if l, err := time.LoadLocation(match[4]); err == nil {
				loc = l
			}
		}
		local := now.In(loc)
		candidate := time.Date(local.Year(), local.Month(), local.Day(), hour, minute, 0, 0, loc)
		if !candidate.After(local) {
			candidate = candidate.AddDate(0, 0, 1)
		}
		return candidate.UTC().Format(time.RFC3339)
	}
	return ""
}
