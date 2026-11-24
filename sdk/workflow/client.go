// Package workflow submits source-signed feedback to Commandem Server.
//
// PREVIEW: this package ships with the 1.2.0 beta preview and makes no
// source-compatibility promise before SDK 1.0. The server it talks to is a
// loopback-only preview (one owner, one source, one project, one workflow).
// The wire format (schema_version 1) is additive-only; the Go API may change.
//
// The package never retries, never follows redirects, never reads keys from
// the environment or disk (the caller passes the key), never logs a key or
// payload, and refuses plain HTTP to a non-loopback host. Shared wire vectors
// live in testdata/wire-vectors.json.
package workflow

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"
)

const (
	schemaVersion = 1
	maxBody       = 32 << 10
)

var identifier = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,127}$`)

// Client submits feedback from one configured source. It is safe for concurrent use.
// Construct a client with NewClient.
type Client struct {
	endpoint string
	source   string
	sign     func([]byte) string
	http     *http.Client
}

// Receipt is the gateway's acknowledgment that feedback is pending review.
type Receipt struct {
	SchemaVersion int    `json:"schema_version"`
	ID            string `json:"receipt_id"`
	Status        string `json:"status"`
}

// HTTPError reports a gateway response other than HTTP 202 Accepted.
// Error text omits the response body.
type HTTPError struct {
	StatusCode int
}

func (e *HTTPError) Error() string {
	return fmt.Sprintf("workflow: gateway returned HTTP %d", e.StatusCode)
}

type feedbackEvent struct {
	SchemaVersion int             `json:"schema_version"`
	ID            string          `json:"id"`
	Source        string          `json:"source"`
	Type          string          `json:"type"`
	Payload       feedbackPayload `json:"payload"`
}

type feedbackPayload struct {
	Message string `json:"message"`
}

// NewClient configures an HTTPS gateway URL or a plain HTTP URL with a loopback
// IP. It appends /v1/events to the base URL's path. The source and key must match
// the gateway configuration. The key must be at least 32 bytes and is copied.
// A nil httpClient uses a 15-second timeout. Requests never follow redirects.
func NewClient(baseURL, source string, key []byte, httpClient *http.Client) (*Client, error) {
	base, err := url.Parse(baseURL)
	if err != nil || base.Hostname() == "" || base.User != nil || base.ForceQuery || base.RawQuery != "" || base.Fragment != "" {
		return nil, errors.New("workflow: invalid gateway URL")
	}
	if base.Scheme != "https" && (base.Scheme != "http" || !net.ParseIP(base.Hostname()).IsLoopback()) {
		return nil, errors.New("workflow: gateway URL must use HTTPS or a loopback HTTP address")
	}
	if !identifier.MatchString(source) || len(key) < 32 {
		return nil, errors.New("workflow: a valid source and a signing key of at least 32 bytes are required")
	}
	if httpClient == nil {
		httpClient = &http.Client{Timeout: 15 * time.Second}
	}
	client := *httpClient
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	secret := bytes.Clone(key)
	return &Client{
		endpoint: base.JoinPath("v1/events").String(),
		source:   source,
		sign: func(body []byte) string {
			mac := hmac.New(sha256.New, secret)
			mac.Write(body)
			return "sha256=" + hex.EncodeToString(mac.Sum(nil))
		},
		http: &client,
	}, nil
}

// SubmitFeedback stages a message for owner review. The caller supplies a stable
// event ID. Reuse the same ID and message when retrying an uncertain submission.
func (c *Client) SubmitFeedback(ctx context.Context, id, message string) (Receipt, error) {
	if !identifier.MatchString(id) || !utf8.ValidString(message) || strings.TrimSpace(message) == "" {
		return Receipt{}, errors.New("workflow: a valid event ID and a nonblank UTF-8 message are required")
	}
	if len(message) > maxBody {
		return Receipt{}, errors.New("workflow: event exceeds 32 KiB")
	}
	body, err := json.Marshal(feedbackEvent{
		SchemaVersion: schemaVersion,
		ID:            id,
		Source:        c.source,
		Type:          "feedback",
		Payload:       feedbackPayload{Message: message},
	})
	if err != nil {
		return Receipt{}, err
	}
	if len(body) > maxBody {
		return Receipt{}, errors.New("workflow: event exceeds 32 KiB")
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, c.endpoint, bytes.NewReader(body))
	if err != nil {
		return Receipt{}, err
	}
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("X-Commandem-Signature", c.sign(body))
	response, err := c.http.Do(request)
	if err != nil {
		return Receipt{}, err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusAccepted {
		return Receipt{}, &HTTPError{StatusCode: response.StatusCode}
	}
	data, err := io.ReadAll(io.LimitReader(response.Body, maxBody+1))
	if err != nil {
		return Receipt{}, err
	}
	var receipt Receipt
	if len(data) > maxBody || json.Unmarshal(data, &receipt) != nil || receipt.SchemaVersion != schemaVersion ||
		strings.TrimSpace(receipt.ID) == "" || receipt.Status != "pending_review" {
		return Receipt{}, errors.New("workflow: invalid gateway receipt")
	}
	return receipt, nil
}
