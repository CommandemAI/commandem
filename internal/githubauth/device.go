// Package githubauth implements GitHub's OAuth DEVICE FLOW for a public client
// (no client secret -- the same flow `gh` uses), plus token verification. It
// backs verified submitter identity for the recipe registry: a `recipe publish`
// authenticates the human via GitHub, and the registry resolves the verified
// login server-side by calling GitHub with the token, so provenance is real
// rather than a self-claimed string.
//
// Endpoints are package vars so tests can point them at an httptest server; no
// network or real GitHub app is needed to exercise the flow.
package githubauth

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

var (
	deviceCodeURL  = "https://github.com/login/device/code"
	accessTokenURL = "https://github.com/login/oauth/access_token"
	userAPIURL     = "https://api.github.com/user"
	// minPollInterval floors GitHub's requested poll interval (its contract is
	// whole seconds). Lowered in tests so the flow runs without a real wait.
	minPollInterval = time.Second
)

// DeviceAuth is the device-flow prompt shown to the user.
type DeviceAuth struct {
	UserCode        string
	VerificationURI string
	interval        time.Duration
	deviceCode      string
	expires         time.Time
}

// StartDeviceFlow requests a device+user code for the given public OAuth app
// client id and scope (e.g. "read:user"). The caller shows UserCode +
// VerificationURI to the user, then calls PollToken.
func StartDeviceFlow(ctx context.Context, clientID, scope string) (*DeviceAuth, error) {
	if clientID == "" {
		return nil, fmt.Errorf("no GitHub OAuth client id (set COMMANDEM_GITHUB_CLIENT_ID)")
	}
	form := url.Values{"client_id": {clientID}, "scope": {scope}}
	var out struct {
		DeviceCode      string `json:"device_code"`
		UserCode        string `json:"user_code"`
		VerificationURI string `json:"verification_uri"`
		ExpiresIn       int    `json:"expires_in"`
		Interval        int    `json:"interval"`
		Error           string `json:"error"`
	}
	if err := postForm(ctx, deviceCodeURL, form, &out); err != nil {
		return nil, err
	}
	if out.Error != "" || out.DeviceCode == "" {
		return nil, fmt.Errorf("github device flow: %s", orUnknown(out.Error))
	}
	iv := time.Duration(out.Interval) * time.Second
	if iv < minPollInterval {
		iv = minPollInterval
	}
	return &DeviceAuth{
		UserCode:        out.UserCode,
		VerificationURI: out.VerificationURI,
		interval:        iv,
		deviceCode:      out.DeviceCode,
		expires:         time.Now().Add(time.Duration(max(out.ExpiresIn, 300)) * time.Second),
	}, nil
}

// PollToken polls GitHub until the user authorizes (or the code expires / the
// context is cancelled), honoring the flow's interval + slow_down backoff.
func PollToken(ctx context.Context, clientID string, d *DeviceAuth) (string, error) {
	interval := d.interval
	for {
		select {
		case <-ctx.Done():
			return "", ctx.Err()
		case <-time.After(interval):
		}
		if time.Now().After(d.expires) {
			return "", fmt.Errorf("github device code expired; run publish again")
		}
		form := url.Values{
			"client_id":   {clientID},
			"device_code": {d.deviceCode},
			"grant_type":  {"urn:ietf:params:oauth:grant-type:device_code"},
		}
		var out struct {
			AccessToken string `json:"access_token"`
			Error       string `json:"error"`
		}
		if err := postForm(ctx, accessTokenURL, form, &out); err != nil {
			return "", err
		}
		switch out.Error {
		case "":
			if out.AccessToken != "" {
				return out.AccessToken, nil
			}
		case "authorization_pending":
			// keep polling
		case "slow_down":
			interval += 5 * time.Second
		case "access_denied":
			return "", fmt.Errorf("github authorization denied")
		case "expired_token":
			return "", fmt.Errorf("github device code expired; run publish again")
		default:
			return "", fmt.Errorf("github device flow: %s", out.Error)
		}
	}
}

// VerifyToken resolves a GitHub access token to its verified login by calling
// GitHub's /user endpoint. The registry uses it server-side, so a submitter
// identity is authenticated, not self-claimed. An empty/invalid token errors.
func VerifyToken(ctx context.Context, token string) (login string, err error) {
	if strings.TrimSpace(token) == "" {
		return "", fmt.Errorf("empty github token")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, userAPIURL, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Accept", "application/vnd.github+json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("github rejected the token (status %d)", resp.StatusCode)
	}
	var u struct {
		Login string `json:"login"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&u); err != nil {
		return "", err
	}
	if u.Login == "" {
		return "", fmt.Errorf("github /user returned no login")
	}
	return u.Login, nil
}

func postForm(ctx context.Context, endpoint string, form url.Values, out any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, strings.NewReader(form.Encode()))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	return json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(out)
}

func orUnknown(s string) string {
	if s == "" {
		return "unexpected empty response"
	}
	return s
}
