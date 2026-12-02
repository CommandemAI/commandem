package teamclient

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/CommandemAI/commandem/internal/teamkeys"
)

const maxResponse = 16 << 20

// Request headers of a device-signed request (C2 contract). The signature
// covers the server origin, method, request URI, body hash, time and a
// nonce, so no cookie or bearer token exists on this Mac.
const (
	headerDevice     = "Commandem-Device"
	headerTime       = "Commandem-Time"
	headerNonce      = "Commandem-Nonce"
	headerBodyDigest = "Commandem-Body-SHA256"
	headerSignature  = "Commandem-Signature"
)

// NormalizeServer returns the origin (scheme://host[:port]) a request is
// signed for. https is required; plain http is accepted for loopback only.
func NormalizeServer(raw string) (string, error) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Host == "" || u.User != nil || (u.Path != "" && u.Path != "/") || u.RawQuery != "" || u.Fragment != "" {
		return "", fmt.Errorf("expected a server address like https://team.example, got %q", raw)
	}
	switch u.Scheme {
	case "https":
	case "http":
		host := u.Hostname()
		if ip := net.ParseIP(host); host != "localhost" && (ip == nil || !ip.IsLoopback()) {
			return "", errors.New("plain http is only allowed for localhost; use https")
		}
	default:
		return "", fmt.Errorf("expected an https server address, got %q", raw)
	}
	return u.Scheme + "://" + strings.ToLower(u.Host), nil
}

// APIError is a refusal from the team server.
type APIError struct {
	Status int
	Msg    string
}

func (e *APIError) Error() string {
	return fmt.Sprintf("team server answered %d: %s", e.Status, strings.TrimSpace(e.Msg))
}

// IsStatus reports whether err is an APIError with this status.
func IsStatus(err error, status int) bool {
	var ae *APIError
	return errors.As(err, &ae) && ae.Status == status
}

// Client signs every request with the device key.
type Client struct {
	Server string // origin from NormalizeServer
	Device *teamkeys.DeviceKeys
	HTTP   *http.Client
	Now    func() time.Time
}

// NewClient returns a client for server, signing with dev.
func NewClient(server string, dev *teamkeys.DeviceKeys) *Client {
	return &Client{Server: server, Device: dev, HTTP: &http.Client{Timeout: 30 * time.Second}, Now: time.Now}
}

// Response is a successful (2xx or 304) answer.
type Response struct {
	Status int
	Body   []byte
	Header http.Header
}

// Do sends one signed request. requestURI is the path and query, signed as
// given. A non-2xx answer (other than 304) is an *APIError.
func (c *Client) Do(ctx context.Context, method, requestURI string, body []byte) (*Response, error) {
	return c.do(ctx, method, requestURI, body, nil, true)
}

// DoUnsigned sends a request with no device signature (enrollment only).
func (c *Client) DoUnsigned(ctx context.Context, method, requestURI string, body []byte) (*Response, error) {
	return c.do(ctx, method, requestURI, body, nil, false)
}

func (c *Client) do(ctx context.Context, method, requestURI string, body []byte, extra map[string]string, sign bool) (*Response, error) {
	req, err := http.NewRequestWithContext(ctx, method, c.Server+requestURI, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	req.Header.Set("Accept", "application/json")
	for k, v := range extra {
		req.Header.Set(k, v)
	}
	if sign {
		now := time.Now()
		if c.Now != nil {
			now = c.Now()
		}
		sig, err := c.Device.SignRequest(c.Server, method, requestURI, body, now)
		if err != nil {
			return nil, err
		}
		req.Header.Set(headerDevice, sig.Device)
		req.Header.Set(headerTime, strconv.FormatInt(sig.Timestamp, 10))
		req.Header.Set(headerNonce, base64.StdEncoding.EncodeToString(sig.Nonce))
		req.Header.Set(headerSignature, base64.StdEncoding.EncodeToString(sig.Signature))
		// The signature covers the body's hash; the server verifies it
		// against this declared digest before reading the body.
		sum := sha256.Sum256(body)
		req.Header.Set(headerBodyDigest, base64.StdEncoding.EncodeToString(sum[:]))
	}
	hc := c.HTTP
	if hc == nil {
		hc = http.DefaultClient
	}
	resp, err := hc.Do(req)
	if err != nil {
		return nil, fmt.Errorf("could not reach the team server: %w", err)
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxResponse+1))
	if err != nil {
		return nil, fmt.Errorf("could not read the team server answer: %w", err)
	}
	if len(data) > maxResponse {
		return nil, errors.New("team server answer is over the size limit")
	}
	if resp.StatusCode >= 300 && resp.StatusCode != http.StatusNotModified {
		return nil, &APIError{Status: resp.StatusCode, Msg: limitText(string(data), 300)}
	}
	return &Response{Status: resp.StatusCode, Body: data, Header: resp.Header}, nil
}

func limitText(s string, n int) string {
	s = strings.Map(func(r rune) rune {
		if r < 0x20 && r != '\n' {
			return -1
		}
		return r
	}, s)
	if len(s) > n {
		return s[:n]
	}
	return s
}
