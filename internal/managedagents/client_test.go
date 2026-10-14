package managedagents

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// newTestClient wires a Client at srv with a fixed, obviously-fake API key
// so no test can accidentally depend on (or leak) a real credential.
func newTestClient(srv *httptest.Server) *Client {
	c := NewClient(EnvCredential("MANAGEDAGENTS_TEST_KEY"))
	c.BaseURL = srv.URL
	return c
}

func withTestKey(t *testing.T, value string) {
	t.Helper()
	t.Setenv("MANAGEDAGENTS_TEST_KEY", value)
}

// TestHeadersSentOnEveryRequest is the M1 acceptance test "the beta header
// and version are sent". It asserts on a plain JSON GET (GetAgent).
func TestHeadersSentOnEveryRequest(t *testing.T) {
	withTestKey(t, "sk-ant-test-12345")
	var gotKey, gotVersion, gotBeta string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotKey = r.Header.Get("x-api-key")
		gotVersion = r.Header.Get("anthropic-version")
		gotBeta = r.Header.Get("anthropic-beta")
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"id":"agent_1","name":"x","model":{"id":"claude-opus-5-5"},"version":1}`))
	}))
	defer srv.Close()

	c := newTestClient(srv)
	if _, err := c.GetAgent(context.Background(), "agent_1"); err != nil {
		t.Fatalf("GetAgent: %v", err)
	}
	if gotKey != "sk-ant-test-12345" {
		t.Errorf("x-api-key = %q, want the resolved credential", gotKey)
	}
	if gotVersion != apiVersion {
		t.Errorf("anthropic-version = %q, want %q", gotVersion, apiVersion)
	}
	if gotBeta != betaHeader {
		t.Errorf("anthropic-beta = %q, want %q", gotBeta, betaHeader)
	}
}

// TestHeadersSentOnStreamRequest is the streaming half of the same
// acceptance test: the SSE connection must carry the same two headers, not
// just ordinary JSON calls.
func TestHeadersSentOnStreamRequest(t *testing.T) {
	withTestKey(t, "sk-ant-test-stream")
	var gotKey, gotVersion, gotBeta, gotAccept string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotKey = r.Header.Get("x-api-key")
		gotVersion = r.Header.Get("anthropic-version")
		gotBeta = r.Header.Get("anthropic-beta")
		gotAccept = r.Header.Get("accept")
		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	c := newTestClient(srv)
	stream, err := c.StreamSession(context.Background(), "sesn_1")
	if err != nil {
		t.Fatalf("StreamSession: %v", err)
	}
	defer stream.Close()
	if gotKey != "sk-ant-test-stream" || gotVersion != apiVersion || gotBeta != betaHeader {
		t.Errorf("stream headers = (key=%q version=%q beta=%q)", gotKey, gotVersion, gotBeta)
	}
	if gotAccept != "text/event-stream" {
		t.Errorf("accept = %q, want text/event-stream", gotAccept)
	}
}

// TestCredentialNeverLoggedOrReturnedInError asserts the negative: an error
// path (an unset env var) never echoes the (non-)value, and a resolved key
// never appears verbatim in any error this package constructs along a
// failing request.
func TestCredentialNeverLoggedOrReturnedInError(t *testing.T) {
	t.Setenv("MANAGEDAGENTS_TEST_KEY_UNSET", "")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Fatal("no request should reach the server when credential resolution fails")
	}))
	defer srv.Close()
	c := NewClient(EnvCredential("MANAGEDAGENTS_TEST_KEY_UNSET"))
	c.BaseURL = srv.URL
	_, err := c.GetAgent(context.Background(), "agent_1")
	if err == nil {
		t.Fatal("expected a credential-resolution error")
	}
	if strings.Contains(err.Error(), "MANAGEDAGENTS_TEST_KEY_UNSET=") {
		t.Errorf("error should not echo the raw env assignment: %v", err)
	}

	// Now with a real-looking secret: trigger a server-side API error and
	// confirm it never appears in the returned error text either.
	withTestKey(t, "sk-ant-super-secret-value")
	srv2 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		w.Write([]byte(`{"type":"error","error":{"type":"internal_error","message":"boom"}}`))
	}))
	defer srv2.Close()
	c2 := newTestClient(srv2)
	_, err2 := c2.GetAgent(context.Background(), "agent_1")
	if err2 == nil {
		t.Fatal("expected an API error")
	}
	if strings.Contains(err2.Error(), "sk-ant-super-secret-value") {
		t.Errorf("error leaked the credential: %v", err2)
	}
}

func TestEnvCredentialResolve(t *testing.T) {
	withTestKey(t, "abc123")
	v, err := EnvCredential("MANAGEDAGENTS_TEST_KEY").Resolve(context.Background())
	if err != nil || v != "abc123" {
		t.Fatalf("Resolve() = (%q, %v), want (abc123, nil)", v, err)
	}

	t.Setenv("MANAGEDAGENTS_TEST_KEY_EMPTY", "")
	if _, err := EnvCredential("MANAGEDAGENTS_TEST_KEY_EMPTY").Resolve(context.Background()); err == nil {
		t.Error("expected an error for an unset/empty env var")
	}

	if _, err := EnvCredential("not a valid name").Resolve(context.Background()); err == nil {
		t.Error("expected an error for an invalid env var name")
	}
}

func TestKeychainCredentialResolve(t *testing.T) {
	k := KeychainCredential{Item: "anthropic-managed-agents", Read: func(item string) (string, error) {
		if item != "anthropic-managed-agents" {
			t.Fatalf("Read called with %q", item)
		}
		return "kc-secret", nil
	}}
	v, err := k.Resolve(context.Background())
	if err != nil || v != "kc-secret" {
		t.Fatalf("Resolve() = (%q, %v), want (kc-secret, nil)", v, err)
	}

	// No reader configured: must fail, never panic.
	noReader := KeychainCredential{Item: "x"}
	if _, err := noReader.Resolve(context.Background()); err == nil {
		t.Error("expected an error with no Read configured")
	}

	empty := KeychainCredential{Item: "x", Read: func(string) (string, error) { return "", nil }}
	if _, err := empty.Resolve(context.Background()); err == nil {
		t.Error("expected an error for an empty Keychain value")
	}
}

func TestParseCredentialRef(t *testing.T) {
	src, err := ParseCredentialRef("ANTHROPIC_API_KEY", nil)
	if err != nil {
		t.Fatalf("ParseCredentialRef(env) error: %v", err)
	}
	if _, ok := src.(EnvCredential); !ok {
		t.Errorf("ParseCredentialRef(env) = %T, want EnvCredential", src)
	}

	src, err = ParseCredentialRef("keychain:anthropic-console", func(string) (string, error) { return "x", nil })
	if err != nil {
		t.Fatalf("ParseCredentialRef(keychain) error: %v", err)
	}
	kc, ok := src.(KeychainCredential)
	if !ok || kc.Item != "anthropic-console" {
		t.Errorf("ParseCredentialRef(keychain) = %#v, want KeychainCredential{Item: anthropic-console}", src)
	}

	if _, err := ParseCredentialRef("keychain:", nil); err == nil {
		t.Error("expected an error for an empty keychain item")
	}
	if _, err := ParseCredentialRef("not valid!", nil); err == nil {
		t.Error("expected an error for an invalid ref")
	}
}

func TestAPIErrorMessageParsesAnthropicEnvelope(t *testing.T) {
	withTestKey(t, "sk-ant-test")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		w.Write([]byte(`{"type":"error","error":{"type":"invalid_request_error","message":"model is required"}}`))
	}))
	defer srv.Close()
	c := newTestClient(srv)
	_, err := c.GetAgent(context.Background(), "agent_1")
	if err == nil {
		t.Fatal("expected an error")
	}
	apiErr, ok := err.(*APIError)
	if !ok {
		t.Fatalf("err = %T, want *APIError", err)
	}
	if apiErr.StatusCode != http.StatusBadRequest {
		t.Errorf("StatusCode = %d, want 400", apiErr.StatusCode)
	}
	if !strings.Contains(apiErr.Message, "model is required") {
		t.Errorf("Message = %q, want it to contain the API's message", apiErr.Message)
	}
}

func TestResponseErrorDoesNotEchoCredential(t *testing.T) {
	const canary = "synthetic-m1-error-canary"
	withTestKey(t, canary)
	for _, status := range []int{409, 500} {
		for _, stream := range []bool{false, true} {
			name := "json"
			if stream {
				name = "stream"
			}
			if status == 409 {
				name += "-409"
			} else {
				name += "-500"
			}
			t.Run(name, func(t *testing.T) {
				delivered := false
				srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					if r.Header.Get("x-api-key") != canary {
						t.Error("fake credential header not delivered")
					}
					delivered = true
					w.WriteHeader(status)
					w.Write([]byte(`{"error":{"message":"` + canary + `"}}`))
				}))
				defer srv.Close()
				c := newTestClient(srv)
				var err error
				if stream {
					_, err = c.StreamSession(context.Background(), "session_fake")
				} else {
					_, err = c.GetAgent(context.Background(), "agent_fake")
				}
				if !delivered {
					t.Fatal("echo treatment not delivered")
				}
				if err == nil {
					t.Fatal("expected failure response")
				}
				if strings.Contains(err.Error(), canary) {
					t.Fatal("returned error echoed the synthetic credential")
				}
			})
		}
	}
}
