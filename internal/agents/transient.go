package agents

import "strings"

// transientChatErrorPatterns are substrings of a provider/CLI diagnostic that
// name an INFRASTRUCTURE failure -- DNS, connection refused/reset, timeout, a
// mid-stream drop, or a 5xx/"overloaded" capacity response -- as opposed to
// anything about the REQUEST (auth, invalid request, refusal, quota
// exhaustion, context overflow). This distinction is the whole point: a
// transient failure should back off and resume the same session; a terminal
// one should surface and stop (retrying an invalid API key or a safety
// refusal forever would be dishonest, not resilient).
//
// Trigger: 2026-10-13, a real ~80-minute DNS/network outage (01:03-02:22)
// stranded every live chat session with "API Error: Can't reach the API
// server -- check your internet or DNS (ENOTFOUND)" and no recovery -- the
// whole proxy process exited (claude's own process died reaching for the
// API) and nothing resumed it even after connectivity returned. Lowercase
// substrings, matched against the SAME diagnostic text the `error` event
// already carries (claude's `result.result`/`errors[]` on an is_error result,
// or its stderr/exit detail when the process itself dies) -- never the live
// conversation content, so an unrelated mention of "timeout" in a tool's
// output is not in scope (this only runs on text already classified as an
// error).
var transientChatErrorPatterns = []string{
	// DNS / connection, POSIX errno names claude's own Node runtime surfaces
	// verbatim (observed live) and their prose equivalents.
	"enotfound", "econnrefused", "econnreset", "etimedout", "eai_again",
	"econnaborted", "epipe", "ehostunreach", "enetunreach", "enetdown",
	"could not resolve host", "getaddrinfo", "name resolution",
	"no internet connection", "internet or dns", "check your internet",
	"can't reach the api", "cannot reach the api", "unable to reach the api",
	"failed to reach", "could not connect",
	"fetch failed", "network error", "network connection was lost",
	"socket hang up", "connection refused", "connection reset",
	"connection error", "connect error", "connect timeout", "connect etimedout",
	"request timed out", "timed out while reaching",
	// A stream that just stops mid-turn (claude's own TCP connection to the
	// API dropped after headers, not a declared error).
	"stream disconnected before completion", "transport closed", "transport error",
	"the server disconnected", "socket closed",
	// 5xx / overloaded capacity responses. Multi-word phrases on purpose
	// (never a bare "500"/"502"/"503"), so an unrelated number elsewhere in a
	// diagnostic can never misfire -- mirrors the deliberate word-boundary
	// care quotaerror.go takes with its own 429 regex.
	"500 internal server error", "502 bad gateway", "503 service unavailable",
	"504 gateway timeout", "529 overloaded",
	"service unavailable", "bad gateway", "gateway timeout",
	"overloaded_error", "overloaded",
}

// IsTransientChatError reports whether msg names an infrastructure failure
// that is reasonable to retry (vs a terminal one that is not). It never
// matches a quota/credits exhaustion message (ClassifyQuotaError owns that
// domain and the two vocabularies are disjoint by construction) or a context-
// overflow/refusal message (the Swift side's ChatCapacityError/refusal
// handling owns those; see ChatCapacityError.swift's parallel pattern lists).
func IsTransientChatError(msg string) bool {
	if msg == "" {
		return false
	}
	lower := strings.ToLower(msg)
	for _, p := range transientChatErrorPatterns {
		if strings.Contains(lower, p) {
			return true
		}
	}
	return false
}
