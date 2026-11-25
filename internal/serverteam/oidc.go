package serverteam

import (
	"context"
	"crypto"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/hmac"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
)

const (
	oidcBodyLimit    = 1 << 20
	maxIDToken       = 16 << 10
	clockLeeway      = 60 * time.Second
	discoveryMaxAge  = time.Hour
	jwksMaxAge       = time.Hour
	jwksMinRefetch   = time.Minute
	jwksFetchTimeout = 10 * time.Second
	// discoveryRetry is how long a failed discovery fetch is remembered, so
	// requests during an issuer outage fail at once instead of each waiting
	// on its own fetch.
	discoveryRetry = 30 * time.Second
	// jwksStaleMax is the longest a cached key set is trusted while the
	// issuer's key endpoint cannot be read. A key the issuer withdrew must
	// not stay good for as long as that endpoint happens to fail.
	jwksStaleMax = 24 * time.Hour
)

// errSignIn is returned for every ID token or exchange failure. The cause is
// kept for the server log and tests; the browser only sees "sign-in failed".
type signInError struct{ reason string }

func (e *signInError) Error() string { return "sign-in failed: " + e.reason }

func signInErr(format string, a ...any) error { return &signInError{fmt.Sprintf(format, a...)} }

type discovery struct {
	Issuer        string `json:"issuer"`
	Authorization string `json:"authorization_endpoint"`
	Token         string `json:"token_endpoint"`
	JWKS          string `json:"jwks_uri"`
}

type oidcProvider struct {
	issuer, clientID, redirectURL, scopes string
	clientSecret                          []byte
	client                                *http.Client
	now                                   func() time.Time

	mu       sync.Mutex
	doc      *discovery
	docAt    time.Time
	docErr   error         // the last discovery failure, kept for discoveryRetry
	docErrAt time.Time     //
	docWait  chan struct{} // closed when the one discovery fetch in flight ends
	keys     map[string]crypto.PublicKey
	keysAt   time.Time
	keysTry  time.Time
	keysErr  error         // the last key-set fetch failure
	keysWait chan struct{} // closed when the one key-set fetch in flight ends
	keyFetch int           // counts JWKS fetches; read by tests
}

type identity struct {
	Subject, Email string
	Groups         []string
}

func httpsURL(raw string) bool {
	u, err := url.Parse(raw)
	return err == nil && u.Scheme == "https" && u.Host != "" && u.User == nil && u.Fragment == ""
}

func (p *oidcProvider) getJSON(ctx context.Context, target string, into any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/json")
	resp, err := p.client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("issuer returned HTTP %d", resp.StatusCode)
	}
	return json.NewDecoder(io.LimitReader(resp.Body, oidcBodyLimit)).Decode(into)
}

// discover returns the issuer's discovery document, cached for an hour. A
// stale copy is used if a refresh fails. One fetch runs at a time, outside
// the mutex; other callers wait for it and share its result, and a failure
// is remembered for discoveryRetry.
func (p *oidcProvider) discover(ctx context.Context) (*discovery, error) {
	p.mu.Lock()
	for {
		now := p.now()
		if p.doc != nil && now.Sub(p.docAt) < discoveryMaxAge {
			defer p.mu.Unlock()
			return p.doc, nil
		}
		if p.docErr != nil && now.Sub(p.docErrAt) < discoveryRetry {
			defer p.mu.Unlock()
			if p.doc != nil {
				return p.doc, nil
			}
			return nil, p.docErr
		}
		if p.docWait == nil {
			break
		}
		wait := p.docWait
		p.mu.Unlock()
		select {
		case <-wait:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
		p.mu.Lock()
	}
	wait := make(chan struct{})
	p.docWait = wait
	p.mu.Unlock()

	// The fetch serves every waiting caller, so it does not end when the
	// request that started it goes away. The HTTP client's timeout bounds it.
	var doc discovery
	err := p.getJSON(context.WithoutCancel(ctx), strings.TrimSuffix(p.issuer, "/")+"/.well-known/openid-configuration", &doc)
	if err == nil && doc.Issuer != p.issuer {
		err = errors.New("discovery document names a different issuer")
	}
	if err == nil && !(httpsURL(doc.Authorization) && httpsURL(doc.Token) && httpsURL(doc.JWKS)) {
		err = errors.New("discovery document endpoints must be https URLs")
	}

	p.mu.Lock()
	defer p.mu.Unlock()
	p.docWait = nil
	close(wait)
	if err != nil {
		p.docErr, p.docErrAt = fmt.Errorf("OIDC discovery: %w", err), p.now()
		if p.doc != nil {
			return p.doc, nil
		}
		return nil, p.docErr
	}
	p.doc, p.docAt, p.docErr = &doc, p.now(), nil
	return p.doc, nil
}

type jwk struct {
	Kty string `json:"kty"`
	Kid string `json:"kid"`
	Use string `json:"use"`
	N   string `json:"n"`
	E   string `json:"e"`
	Crv string `json:"crv"`
	X   string `json:"x"`
	Y   string `json:"y"`
}

func (k jwk) public() crypto.PublicKey {
	b64 := base64.RawURLEncoding.DecodeString
	switch k.Kty {
	case "RSA":
		n, err1 := b64(k.N)
		e, err2 := b64(k.E)
		if err1 != nil || err2 != nil || len(e) == 0 || len(e) > 4 {
			return nil
		}
		exponent := 0
		for _, b := range e {
			exponent = exponent<<8 | int(b)
		}
		key := &rsa.PublicKey{N: new(big.Int).SetBytes(n), E: exponent}
		if key.N.BitLen() < 2048 || exponent < 3 || exponent%2 == 0 {
			return nil
		}
		return key
	case "EC":
		x, err1 := b64(k.X)
		y, err2 := b64(k.Y)
		if k.Crv != "P-256" || err1 != nil || err2 != nil || len(x) != 32 || len(y) != 32 {
			return nil
		}
		// ParseUncompressedPublicKey rejects points that are not on the curve.
		key, err := ecdsa.ParseUncompressedPublicKey(elliptic.P256(), append(append([]byte{4}, x...), y...))
		if err != nil {
			return nil
		}
		return key
	}
	return nil
}

// key returns the signing key for kid. An unknown kid triggers one JWKS
// fetch, at most once a minute, so a rotated key is picked up without letting
// a caller drive fetches. The same minute applies when no keys are cached
// (startup, or after the stale drop). One fetch runs at a time, outside the
// mutex, so a slow key endpoint never holds up /auth/login; other callers
// wait for it and share its result.
func (p *oidcProvider) key(ctx context.Context, kid string) (crypto.PublicKey, error) {
	doc, err := p.discover(ctx)
	if err != nil {
		return nil, err
	}
	p.mu.Lock()
	lookup := func() crypto.PublicKey {
		if kid == "" && len(p.keys) == 1 {
			for _, only := range p.keys {
				return only
			}
		}
		return p.keys[kid]
	}
	for {
		now := p.now()
		fresh := p.keys != nil && now.Sub(p.keysAt) < jwksMaxAge
		if key := lookup(); key != nil && fresh {
			p.mu.Unlock()
			return key, nil
		}
		if p.keysWait != nil {
			wait := p.keysWait
			p.mu.Unlock()
			select {
			case <-wait:
			case <-ctx.Done():
				return nil, ctx.Err()
			}
			p.mu.Lock()
			continue
		}
		if p.keysTry.IsZero() || now.Sub(p.keysTry) >= jwksMinRefetch {
			break
		}
		defer p.mu.Unlock()
		return p.keyAfterFetchLocked(lookup)
	}
	wait := make(chan struct{})
	p.keysWait = wait
	p.keysTry = p.now()
	p.keyFetch++
	p.mu.Unlock()

	// The fetch serves every waiting caller, so it does not end when the
	// request that started it goes away; the timeout bounds it.
	fetchCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), jwksFetchTimeout)
	var set struct {
		Keys []jwk `json:"keys"`
	}
	err = p.getJSON(fetchCtx, doc.JWKS, &set)
	cancel()

	p.mu.Lock()
	defer p.mu.Unlock()
	p.keysWait = nil
	close(wait)
	if err == nil {
		keys := map[string]crypto.PublicKey{}
		for _, k := range set.Keys {
			if k.Use != "" && k.Use != "sig" {
				continue
			}
			if public := k.public(); public != nil {
				keys[k.Kid] = public
			}
		}
		p.keys, p.keysAt, p.keysErr = keys, p.now(), nil
	} else {
		p.keysErr = fmt.Errorf("OIDC signing keys: %w", err)
	}
	return p.keyAfterFetchLocked(lookup)
}

// keyAfterFetchLocked ends a lookup that could not be answered from a fresh
// cache: it applies the stale-key drop and reports the match or the cause.
func (p *oidcProvider) keyAfterFetchLocked(lookup func() crypto.PublicKey) (crypto.PublicKey, error) {
	if p.keys != nil && p.now().Sub(p.keysAt) >= jwksStaleMax {
		p.keys = nil
		return nil, fmt.Errorf("OIDC signing keys: the cached keys are older than %s and the issuer's key set could not be read", jwksStaleMax)
	}
	if key := lookup(); key != nil {
		return key, nil
	}
	if p.keys == nil {
		if p.keysErr != nil {
			return nil, p.keysErr
		}
		return nil, errors.New("OIDC signing keys are not available yet; try again shortly")
	}
	return nil, signInErr("no signing key matches the ID token")
}

type audience []string

func (a *audience) UnmarshalJSON(data []byte) error {
	var one string
	if json.Unmarshal(data, &one) == nil {
		*a = audience{one}
		return nil
	}
	return json.Unmarshal(data, (*[]string)(a))
}

// looseBool accepts true and "true": some issuers send email_verified as a string.
type looseBool bool

func (b *looseBool) UnmarshalJSON(data []byte) error {
	*b = looseBool(string(data) == "true" || string(data) == `"true"`)
	return nil
}

type idClaims struct {
	Issuer        string    `json:"iss"`
	Subject       string    `json:"sub"`
	Audience      audience  `json:"aud"`
	Party         string    `json:"azp"`
	Expiry        *float64  `json:"exp"`
	IssuedAt      *float64  `json:"iat"`
	NotBefore     *float64  `json:"nbf"`
	Nonce         string    `json:"nonce"`
	Email         string    `json:"email"`
	EmailVerified looseBool `json:"email_verified"`
}

func unix(seconds float64) time.Time { return time.Unix(int64(seconds), 0) }

// verifyIDToken checks the signature and the iss, aud, azp, exp, iat, nbf,
// nonce and sub claims. It returns the raw claims for the caller's own
// email and group checks.
func (p *oidcProvider) verifyIDToken(ctx context.Context, token, nonce string) (idClaims, map[string]json.RawMessage, error) {
	var claims idClaims
	parts := strings.Split(token, ".")
	if len(token) > maxIDToken || len(parts) != 3 {
		return claims, nil, signInErr("malformed ID token")
	}
	headerJSON, err1 := base64.RawURLEncoding.DecodeString(parts[0])
	payload, err2 := base64.RawURLEncoding.DecodeString(parts[1])
	signature, err3 := base64.RawURLEncoding.DecodeString(parts[2])
	var header struct {
		Alg string `json:"alg"`
		Kid string `json:"kid"`
	}
	if err1 != nil || err2 != nil || err3 != nil || json.Unmarshal(headerJSON, &header) != nil {
		return claims, nil, signInErr("malformed ID token")
	}
	// The algorithm allow-list is fixed here; "none" and HMAC algorithms are
	// never accepted, whatever the token header or the key set says.
	if header.Alg != "RS256" && header.Alg != "ES256" {
		return claims, nil, signInErr("unsupported ID token algorithm")
	}
	key, err := p.key(ctx, header.Kid)
	if err != nil {
		return claims, nil, err
	}
	digest := sha256.Sum256([]byte(parts[0] + "." + parts[1]))
	valid := false
	switch public := key.(type) {
	case *rsa.PublicKey:
		valid = header.Alg == "RS256" && rsa.VerifyPKCS1v15(public, crypto.SHA256, digest[:], signature) == nil
	case *ecdsa.PublicKey:
		valid = header.Alg == "ES256" && len(signature) == 64 &&
			ecdsa.Verify(public, digest[:], new(big.Int).SetBytes(signature[:32]), new(big.Int).SetBytes(signature[32:]))
	}
	if !valid {
		return claims, nil, signInErr("bad ID token signature")
	}
	var raw map[string]json.RawMessage
	if json.Unmarshal(payload, &claims) != nil || json.Unmarshal(payload, &raw) != nil {
		return claims, nil, signInErr("malformed ID token claims")
	}
	now := p.now()
	switch {
	case claims.Issuer != p.issuer:
		return claims, nil, signInErr("wrong issuer")
	case !contains(claims.Audience, p.clientID):
		return claims, nil, signInErr("wrong audience")
	case len(claims.Audience) > 1 && claims.Party == "", claims.Party != "" && claims.Party != p.clientID:
		return claims, nil, signInErr("wrong authorized party")
	case claims.Expiry == nil || !now.Before(unix(*claims.Expiry).Add(clockLeeway)):
		return claims, nil, signInErr("ID token expired")
	case claims.IssuedAt != nil && unix(*claims.IssuedAt).After(now.Add(clockLeeway)):
		return claims, nil, signInErr("ID token issued in the future")
	case claims.NotBefore != nil && unix(*claims.NotBefore).After(now.Add(clockLeeway)):
		return claims, nil, signInErr("ID token not yet valid")
	case nonce == "" || !hmac.Equal([]byte(claims.Nonce), []byte(nonce)):
		return claims, nil, signInErr("nonce mismatch")
	case claims.Subject == "":
		return claims, nil, signInErr("ID token has no subject")
	}
	return claims, raw, nil
}

func contains(list []string, want string) bool {
	for _, item := range list {
		if item == want {
			return true
		}
	}
	return false
}

func (p *oidcProvider) authURL(ctx context.Context, state, nonce, challenge string) (string, error) {
	doc, err := p.discover(ctx)
	if err != nil {
		return "", err
	}
	u, err := url.Parse(doc.Authorization)
	if err != nil {
		return "", err
	}
	q := u.Query()
	q.Set("response_type", "code")
	q.Set("client_id", p.clientID)
	q.Set("redirect_uri", p.redirectURL)
	q.Set("scope", p.scopes)
	q.Set("state", state)
	q.Set("nonce", nonce)
	q.Set("code_challenge", challenge)
	q.Set("code_challenge_method", "S256")
	u.RawQuery = q.Encode()
	return u.String(), nil
}

// exchange trades the authorization code and PKCE verifier for an ID token.
func (p *oidcProvider) exchange(ctx context.Context, code, verifier string) (string, error) {
	doc, err := p.discover(ctx)
	if err != nil {
		return "", err
	}
	form := url.Values{"grant_type": {"authorization_code"}, "code": {code},
		"redirect_uri": {p.redirectURL}, "client_id": {p.clientID}, "code_verifier": {verifier}}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, doc.Token, strings.NewReader(form.Encode()))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")
	if len(p.clientSecret) != 0 {
		req.SetBasicAuth(url.QueryEscape(p.clientID), url.QueryEscape(string(p.clientSecret)))
	}
	resp, err := p.client.Do(req)
	if err != nil {
		return "", fmt.Errorf("OIDC token endpoint: %w", err)
	}
	defer resp.Body.Close()
	var out struct {
		IDToken string `json:"id_token"`
	}
	if resp.StatusCode != http.StatusOK {
		return "", signInErr("token endpoint returned HTTP %d", resp.StatusCode)
	}
	if json.NewDecoder(io.LimitReader(resp.Body, oidcBodyLimit)).Decode(&out) != nil || out.IDToken == "" {
		return "", signInErr("token endpoint returned no ID token")
	}
	return out.IDToken, nil
}

// groups reads a claim that is a string or a list of strings.
func groups(raw map[string]json.RawMessage, claim string) []string {
	var many []string
	if json.Unmarshal(raw[claim], &many) == nil {
		return many
	}
	var one string
	if json.Unmarshal(raw[claim], &one) == nil && one != "" {
		return []string{one}
	}
	return nil
}
