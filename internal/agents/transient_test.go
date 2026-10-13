package agents

import "testing"

// TestChatFailureClassificationTextPrefersTheTail pins the audit's finding
// #6: classification must not be fooled by unrelated noise (an MCP server's
// own "connection refused" logging, say) ahead of claude's real, final, and
// possibly terminal diagnostic. Red before the fix: IsTransientChatError on
// the FULL multi-line blob matched "connection refused" and misclassified a
// genuinely terminal auth failure as transient.
func TestChatFailureClassificationTextPrefersTheTail(t *testing.T) {
	noisy := "some-mcp-server: connection refused to its own backend\n" +
		"API Error: 401 Unauthorized. Invalid API key."
	got := ChatFailureClassificationText(noisy)
	if got != "API Error: 401 Unauthorized. Invalid API key." {
		t.Fatalf("ChatFailureClassificationText = %q, want the last line only", got)
	}
	if IsTransientChatError(got) {
		t.Fatalf("the tail-classified text misclassified a terminal auth error as transient: %q", got)
	}
	// The reverse must still work: a transient error as the tail of noisy
	// stderr is still caught.
	alsoNoisy := "some unrelated startup banner\nAPI Error: Can't reach the API server -- check your internet or DNS (ENOTFOUND)"
	if !IsTransientChatError(ChatFailureClassificationText(alsoNoisy)) {
		t.Fatalf("a real transient error on the last line should still classify transient")
	}
	// Single-line input (the common case) is unaffected.
	if ChatFailureClassificationText("fetch failed") != "fetch failed" {
		t.Fatalf("single-line input should pass through unchanged")
	}
	// Trailing blank lines must not swallow the real last line.
	if got := ChatFailureClassificationText("fetch failed\n\n\n"); got != "fetch failed" {
		t.Fatalf("trailing blank lines should be skipped, got %q", got)
	}
}

// TestIsTransientChatError pins the transient-vs-terminal boundary: a real
// DNS/connection/timeout/5xx diagnostic must retry; an auth, invalid-request,
// refusal, quota, or context-overflow one must not (those stay on their own
// dedicated, already-shipped recovery paths -- resending them is dishonest,
// not resilient).
func TestIsTransientChatError(t *testing.T) {
	transient := []string{
		"API Error: Can't reach the API server -- check your internet or DNS (ENOTFOUND)",
		"request to https://api.anthropic.com/v1/messages failed, reason: getaddrinfo ENOTFOUND api.anthropic.com",
		"Error: connect ECONNREFUSED 127.0.0.1:443",
		"read ECONNRESET",
		"Error: connect ETIMEDOUT",
		"fetch failed",
		"TypeError: fetch failed",
		"network error while making the request",
		"API Error: 529 overloaded",
		"upstream connect error or disconnect/reset before headers. reset reason: connection failure",
		"the server disconnected before the turn completed",
		"stream disconnected before completion",
		"503 Service Unavailable",
		"Error: socket hang up",
		"could not resolve host: api.anthropic.com",
	}
	for _, msg := range transient {
		if !IsTransientChatError(msg) {
			t.Errorf("IsTransientChatError(%q) = false, want true", msg)
		}
	}

	terminal := []string{
		"API Error: 401 Unauthorized. Invalid API key.",
		"API Error: Claude Code is unable to respond to this request, which appears to violate our Usage Policy. Request ID: req_011CddAk",
		"invalid_request_error: messages: at least one message is required",
		"usage limit reached. resets 9am (America/New_York)",
		"quota exceeded for this billing period",
		"prompt is too long: 215000 tokens > 200000 maximum",
		"No conversation found with session ID: abc-123",
		"permission denied",
		"model not found: claude-bogus",
		"", // empty must never match
	}
	for _, msg := range terminal {
		if IsTransientChatError(msg) {
			t.Errorf("IsTransientChatError(%q) = true, want false", msg)
		}
	}
}

// Quota and transient vocabularies must stay disjoint: a quota refusal must
// never ALSO read as a network failure (it would otherwise race the two
// recovery paths against each other -- the quota-hold banner vs. an
// unwanted reconnect spin).
func TestTransientAndQuotaVocabulariesAreDisjoint(t *testing.T) {
	quotaMessages := []string{
		"You've hit your usage limit · resets 9am (America/New_York)",
		"quota exceeded",
		"quota exhausted",
		"rate limit exceeded",
		"too many requests",
		"RESOURCE_EXHAUSTED: quota is unavailable",
	}
	for _, msg := range quotaMessages {
		if IsTransientChatError(msg) {
			t.Errorf("quota message %q misclassified as transient network error", msg)
		}
	}
}
