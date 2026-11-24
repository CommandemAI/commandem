package account

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/CommandemAI/commandem/internal/serverteam"
)

const (
	ProviderGoogle = "google"
	ProviderGitHub = "github"
	ProviderApple  = "apple"

	providerBodyLimit = 1 << 20
)

// providerOrder is the order sign-in choices are shown in.
var providerOrder = []string{ProviderApple, ProviderGoogle, ProviderGitHub}

var providerLabel = map[string]string{ProviderApple: "Apple", ProviderGoogle: "Google", ProviderGitHub: "GitHub"}

// refusal is a sign-in the provider's answer does not support (as opposed
// to the provider being unreachable). The reason goes to the server log.
type refusal struct{ reason string }

func (e *refusal) Error() string { return "sign-in refused: " + e.reason }

func refuse(format string, a ...any) error { return &refusal{fmt.Sprintf(format, a...)} }

// verified is what a provider proved: its own id for the person and an
// email it asserts the person controls.
type verified struct{ Subject, Email string }

type provider interface {
	// formPost reports that the provider returns to the callback with a
	// cross-site POST (Apple), not a GET.
	formPost() bool
	authURL(ctx context.Context, redirect, state, nonce, challenge string) (string, error)
	complete(ctx context.Context, redirect, code, verifier, nonce string) (verified, error)
}

func httpsURL(raw string) bool {
	u, err := url.Parse(raw)
	return err == nil && u.Scheme == "https" && u.Host != "" && u.User == nil && u.Fragment == ""
}

func withQuery(endpoint string, q url.Values) (string, error) {
	u, err := url.Parse(endpoint)
	if err != nil {
		return "", err
	}
	merged := u.Query()
	for k, v := range q {
		merged[k] = v
	}
	u.RawQuery = merged.Encode()
	return u.String(), nil
}

// postForm posts a form and decodes a JSON object from a 200 response.
func postForm(ctx context.Context, client *http.Client, endpoint string, form url.Values, into any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, strings.NewReader(form.Encode()))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")
	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("token endpoint: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return refuse("token endpoint returned HTTP %d", resp.StatusCode)
	}
	if json.NewDecoder(io.LimitReader(resp.Body, providerBodyLimit)).Decode(into) != nil {
		return refuse("token endpoint returned no JSON")
	}
	return nil
}

// OIDCProvider configures Google or Apple.
type OIDCProvider struct {
	Issuer   string // default: the provider's public issuer
	ClientID string
	// ClientSecret is the static secret (Google).
	ClientSecret []byte
	// Apple signs a short client secret for each exchange instead: the
	// developer Team ID, the Key ID and the PEM of the .p8 key.
	AppleTeamID, AppleKeyID string
	AppleKeyPEM             []byte
}

type oidcProvider struct {
	name     string
	c        OIDCProvider
	verifier *serverteam.IDVerifier
	client   *http.Client
	now      func() time.Time
	appleKey *ecdsa.PrivateKey
}

func newOIDCProvider(name string, c OIDCProvider, client *http.Client, now func() time.Time) (*oidcProvider, error) {
	label := providerLabel[name]
	if c.Issuer == "" {
		c.Issuer = map[string]string{ProviderGoogle: "https://accounts.google.com", ProviderApple: "https://appleid.apple.com"}[name]
	}
	// The verifier is team mode's reviewed one: discovery, the key cache
	// and its staleness limit, the algorithm allow-list, and the iss, aud,
	// azp, exp, iat, nbf, nonce and sub checks.
	verifier, err := serverteam.NewIDVerifier(c.Issuer, c.ClientID, client, now)
	if err != nil {
		return nil, fmt.Errorf("%s sign-in: %w", label, err)
	}
	p := &oidcProvider{name: name, c: c, verifier: verifier, client: client, now: now}
	switch {
	case name == ProviderApple:
		if c.AppleTeamID == "" || c.AppleKeyID == "" || len(c.ClientSecret) != 0 {
			return nil, errors.New("Apple sign-in needs the Team ID, the Key ID and the .p8 key (it has no static client secret)")
		}
		if p.appleKey, err = parseP8(c.AppleKeyPEM); err != nil {
			return nil, fmt.Errorf("Apple sign-in key: %w", err)
		}
	case len(c.ClientSecret) == 0:
		return nil, fmt.Errorf("%s sign-in needs its client secret", label)
	}
	return p, nil
}

func parseP8(data []byte) (*ecdsa.PrivateKey, error) {
	block, _ := pem.Decode(data)
	if block == nil {
		return nil, errors.New("not a PEM file")
	}
	parsed, err := x509.ParsePKCS8PrivateKey(block.Bytes)
	if err != nil {
		return nil, err
	}
	key, ok := parsed.(*ecdsa.PrivateKey)
	if !ok || key.Curve != elliptic.P256() {
		return nil, errors.New("not a P-256 key")
	}
	return key, nil
}

// signES256 returns a compact JWT signed with key.
func signES256(key *ecdsa.PrivateKey, kid string, claims any) (string, error) {
	header, _ := json.Marshal(map[string]string{"alg": "ES256", "kid": kid, "typ": "JWT"})
	payload, err := json.Marshal(claims)
	if err != nil {
		return "", err
	}
	body := b64.EncodeToString(header) + "." + b64.EncodeToString(payload)
	digest := sha256.Sum256([]byte(body))
	r, s, err := ecdsa.Sign(rand.Reader, key, digest[:])
	if err != nil {
		return "", err
	}
	sig := make([]byte, 64)
	r.FillBytes(sig[:32])
	s.FillBytes(sig[32:])
	return body + "." + b64.EncodeToString(sig), nil
}

func (p *oidcProvider) formPost() bool { return p.name == ProviderApple }

func (p *oidcProvider) authURL(ctx context.Context, redirect, state, nonce, challenge string) (string, error) {
	authorization, _, err := p.verifier.Endpoints(ctx)
	if err != nil {
		return "", err
	}
	q := url.Values{"response_type": {"code"}, "client_id": {p.c.ClientID}, "redirect_uri": {redirect},
		"scope": {"openid email"}, "state": {state}, "nonce": {nonce},
		"code_challenge": {challenge}, "code_challenge_method": {"S256"}}
	if p.formPost() {
		// Apple requires form_post whenever a scope is requested.
		q.Set("response_mode", "form_post")
	}
	return withQuery(authorization, q)
}

func (p *oidcProvider) secret() (string, error) {
	if p.appleKey == nil {
		return string(p.c.ClientSecret), nil
	}
	now := p.now()
	return signES256(p.appleKey, p.c.AppleKeyID, map[string]any{"iss": p.c.AppleTeamID, "iat": now.Unix(),
		"exp": now.Add(5 * time.Minute).Unix(), "aud": p.c.Issuer, "sub": p.c.ClientID})
}

func (p *oidcProvider) complete(ctx context.Context, redirect, code, verifier, nonce string) (verified, error) {
	_, tokenEndpoint, err := p.verifier.Endpoints(ctx)
	if err != nil {
		return verified{}, err
	}
	secret, err := p.secret()
	if err != nil {
		return verified{}, err
	}
	var out struct {
		IDToken string `json:"id_token"`
	}
	form := url.Values{"grant_type": {"authorization_code"}, "code": {code}, "redirect_uri": {redirect},
		"client_id": {p.c.ClientID}, "client_secret": {secret}, "code_verifier": {verifier}}
	if err := postForm(ctx, p.client, tokenEndpoint, form, &out); err != nil {
		return verified{}, err
	}
	if out.IDToken == "" {
		return verified{}, refuse("token endpoint returned no ID token")
	}
	claims, refused, err := p.verifier.Verify(ctx, out.IDToken, nonce)
	if err != nil {
		if refused {
			return verified{}, &refusal{err.Error()}
		}
		return verified{}, err
	}
	if !claims.EmailVerified || claims.Email == "" {
		// An unverified email is whatever the person typed at the provider.
		return verified{}, refuse("the provider did not assert a verified email")
	}
	return verified{Subject: claims.Subject, Email: claims.Email}, nil
}

// GitHubProvider configures GitHub, which is OAuth2 and not OIDC: there is
// no ID token, so the person's id and verified primary email are read from
// its API with the access token, which is then discarded.
type GitHubProvider struct {
	ClientID     string
	ClientSecret []byte
	// WebURL and APIURL default to https://github.com and
	// https://api.github.com.
	WebURL, APIURL string
}

type githubProvider struct {
	c      GitHubProvider
	client *http.Client
}

func newGitHubProvider(c GitHubProvider, client *http.Client) (*githubProvider, error) {
	if c.WebURL == "" {
		c.WebURL = "https://github.com"
	}
	if c.APIURL == "" {
		c.APIURL = "https://api.github.com"
	}
	c.WebURL, c.APIURL = strings.TrimSuffix(c.WebURL, "/"), strings.TrimSuffix(c.APIURL, "/")
	if c.ClientID == "" || len(c.ClientSecret) == 0 || !httpsURL(c.WebURL) || !httpsURL(c.APIURL) {
		return nil, errors.New("GitHub sign-in needs a client id, a client secret and https URLs")
	}
	return &githubProvider{c: c, client: client}, nil
}

func (p *githubProvider) formPost() bool { return false }

func (p *githubProvider) authURL(_ context.Context, redirect, state, _, challenge string) (string, error) {
	return withQuery(p.c.WebURL+"/login/oauth/authorize", url.Values{"client_id": {p.c.ClientID},
		"redirect_uri": {redirect}, "scope": {"user:email"}, "state": {state}, "allow_signup": {"true"},
		"code_challenge": {challenge}, "code_challenge_method": {"S256"}})
}

func (p *githubProvider) api(ctx context.Context, token, path string, into any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, p.c.APIURL+path, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("X-GitHub-Api-Version", "2022-11-28")
	resp, err := p.client.Do(req)
	if err != nil {
		return fmt.Errorf("GitHub API: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return refuse("GitHub API %s returned HTTP %d", path, resp.StatusCode)
	}
	decoder := json.NewDecoder(io.LimitReader(resp.Body, providerBodyLimit))
	decoder.UseNumber()
	if decoder.Decode(into) != nil {
		return refuse("GitHub API %s returned no JSON", path)
	}
	return nil
}

func (p *githubProvider) complete(ctx context.Context, redirect, code, verifier, _ string) (verified, error) {
	var granted struct {
		AccessToken string `json:"access_token"`
		TokenType   string `json:"token_type"`
		Error       string `json:"error"`
	}
	form := url.Values{"client_id": {p.c.ClientID}, "client_secret": {string(p.c.ClientSecret)}, "code": {code},
		"redirect_uri": {redirect}, "code_verifier": {verifier}}
	if err := postForm(ctx, p.client, p.c.WebURL+"/login/oauth/access_token", form, &granted); err != nil {
		return verified{}, err
	}
	// GitHub answers 200 with an "error" field when it refuses a code.
	if granted.Error != "" || granted.AccessToken == "" || !strings.EqualFold(granted.TokenType, "bearer") {
		return verified{}, refuse("GitHub returned no access token")
	}
	var user struct {
		ID json.Number `json:"id"`
	}
	if err := p.api(ctx, granted.AccessToken, "/user", &user); err != nil {
		return verified{}, err
	}
	// The numeric id is the stable subject. The login can be renamed and
	// then taken by someone else, so it is never used.
	if id, err := strconv.ParseInt(user.ID.String(), 10, 64); err != nil || id <= 0 {
		return verified{}, refuse("GitHub returned no user id")
	}
	var emails []struct {
		Email    string `json:"email"`
		Primary  bool   `json:"primary"`
		Verified bool   `json:"verified"`
	}
	if err := p.api(ctx, granted.AccessToken, "/user/emails", &emails); err != nil {
		return verified{}, err
	}
	for _, e := range emails {
		if e.Primary {
			if !e.Verified || e.Email == "" {
				break
			}
			return verified{Subject: user.ID.String(), Email: e.Email}, nil
		}
	}
	return verified{}, refuse("the GitHub account has no verified primary email")
}
