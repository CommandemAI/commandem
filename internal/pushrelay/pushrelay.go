// Package pushrelay is the Mac side of the Commandem push relay (see
// workers/push-relay): a wake signer and a small HTTP client. A wake carries
// no content. It says "look at your Mac" and an opaque Mac identifier; the
// phone then fetches the details from the Mac over the owner's own transport.
package pushrelay

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// signingVersion prefixes the canonical text. It must match the Worker.
const signingVersion = "commandem-wake-v1"

// Pairing is what the phone hands the Mac during pairing.
type Pairing struct {
	RelayURL string `json:"relay_url"`
	DeviceID string `json:"device_id"`
	// MacID is this Mac's opaque identifier, as registered with the relay.
	MacID string `json:"mac_id"`
	// WakeKey is 32 bytes, hex, derived by the phone for this Mac only.
	WakeKey string `json:"wake_key"`
}

// Ready reports whether the pairing holds everything a wake needs. A phone
// that never stored relay info is skipped, not an error.
func (p Pairing) Ready() bool {
	return p.RelayURL != "" && p.DeviceID != "" && p.MacID != "" && len(p.WakeKey) == 64
}

// Canonical returns the exact text that is signed: fixed field order, LF
// separated, no trailing newline.
func Canonical(deviceID, macID string, ts int64, nonce string) string {
	return strings.Join([]string{signingVersion, deviceID, macID, strconv.FormatInt(ts, 10), nonce}, "\n")
}

// Sign returns the lowercase hex HMAC-SHA256 of the canonical text under the
// hex wake key.
func Sign(wakeKeyHex, deviceID, macID string, ts int64, nonce string) (string, error) {
	key, err := hex.DecodeString(wakeKeyHex)
	if err != nil || len(key) != 32 {
		return "", errors.New("pushrelay: wake key must be 32 bytes of hex")
	}
	m := hmac.New(sha256.New, key)
	m.Write([]byte(Canonical(deviceID, macID, ts, nonce)))
	return hex.EncodeToString(m.Sum(nil)), nil
}

// DeriveWakeKey is the phone-side derivation, kept here as the reference and
// for tests: HMAC-SHA256(device_secret, mac_id), hex.
func DeriveWakeKey(deviceSecret []byte, macID string) string {
	m := hmac.New(sha256.New, deviceSecret)
	m.Write([]byte(macID))
	return hex.EncodeToString(m.Sum(nil))
}

// Client posts signed wakes to a relay.
type Client struct {
	HTTP *http.Client     // default: 10 second timeout
	Now  func() time.Time // default: time.Now
	// Rand supplies nonce bytes; default crypto/rand.
	Rand io.Reader
}

// Error is a relay refusal. Code is the short code from the response body.
type Error struct {
	Status int
	Code   string
}

func (e *Error) Error() string {
	return fmt.Sprintf("pushrelay: relay answered %d (%s)", e.Status, e.Code)
}

// Gone reports that the relay dropped the device (its push token is dead).
func (e *Error) Gone() bool { return e.Status == http.StatusGone }

// RateLimited reports a 429 from the relay.
func (e *Error) RateLimited() bool { return e.Status == http.StatusTooManyRequests }

// validRelayURL accepts https, or plain http only for a loopback host (tests
// and local development). A wake signature protects integrity, but the Mac
// still should not send even a content-free nudge over cleartext.
func validRelayURL(raw string) (*url.URL, error) {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return nil, errors.New("pushrelay: bad relay url")
	}
	if u.Scheme == "https" {
		return u, nil
	}
	if u.Scheme == "http" {
		if ip := net.ParseIP(u.Hostname()); (ip != nil && ip.IsLoopback()) || u.Hostname() == "localhost" {
			return u, nil
		}
	}
	return nil, errors.New("pushrelay: relay url must be https")
}

// Wake sends one signed wake for the pairing.
func (c *Client) Wake(ctx context.Context, p Pairing) error {
	if !p.Ready() {
		return errors.New("pushrelay: pairing incomplete")
	}
	base, err := validRelayURL(p.RelayURL)
	if err != nil {
		return err
	}
	now, rnd, hc := c.Now, c.Rand, c.HTTP
	if now == nil {
		now = time.Now
	}
	if rnd == nil {
		rnd = rand.Reader
	}
	if hc == nil {
		hc = &http.Client{Timeout: 10 * time.Second}
	}
	nb := make([]byte, 16)
	if _, err := io.ReadFull(rnd, nb); err != nil {
		return err
	}
	nonce := hex.EncodeToString(nb)
	ts := now().Unix()
	sig, err := Sign(p.WakeKey, p.DeviceID, p.MacID, ts, nonce)
	if err != nil {
		return err
	}
	body, _ := json.Marshal(struct {
		DeviceID string `json:"device_id"`
		MacID    string `json:"mac_id"`
		TS       int64  `json:"ts"`
		Nonce    string `json:"nonce"`
	}{p.DeviceID, p.MacID, ts, nonce})
	endpoint := strings.TrimRight(base.String(), "/") + "/v1/wake"
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Signature", sig)
	resp, err := hc.Do(req)
	if err != nil {
		return fmt.Errorf("pushrelay: %w", err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
	if resp.StatusCode == http.StatusOK {
		return nil
	}
	var out struct {
		Code string `json:"code"`
	}
	_ = json.Unmarshal(raw, &out)
	return &Error{Status: resp.StatusCode, Code: out.Code}
}
