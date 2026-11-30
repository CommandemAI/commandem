package playstore

import (
	"bytes"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"
)

// Endpoints (androidpublisher v3, edits resource):
//
//	POST   .../applications/{pkg}/edits                      edits.insert
//	POST   .../edits/{id}:commit                             edits.commit
//	DELETE .../edits/{id}                                    edits.delete
//	GET/PATCH .../edits/{id}/details                         edits.details
//	GET/PUT   .../edits/{id}/listings/{lang}                 edits.listings
//	GET/DELETE .../edits/{id}/listings/{lang}/{imageType}    edits.images list/deleteall
//	POST   /upload/.../edits/{id}/listings/{lang}/{imageType}  edits.images.upload
//
// https://developers.google.com/android-publisher/api-ref/rest/v3/edits
// https://developers.google.com/android-publisher/api-ref/rest/v3/edits.images
const (
	DefaultBaseURL   = "https://androidpublisher.googleapis.com"
	publisherScope   = "https://www.googleapis.com/auth/androidpublisher"
	defaultTokenURI  = "https://oauth2.googleapis.com/token"
	errBodyLimit     = 200
	uploadMediaQuery = "?uploadType=media"
)

// ServiceAccount is a parsed Google service-account key. The private key
// never leaves this struct: it has no String or JSON method and no error
// path formats it.
type ServiceAccount struct {
	Email    string
	TokenURI string
	key      *rsa.PrivateKey
}

// ParseServiceAccount reads a service-account JSON key file's bytes.
func ParseServiceAccount(b []byte) (ServiceAccount, error) {
	var raw struct {
		ClientEmail string `json:"client_email"`
		PrivateKey  string `json:"private_key"`
		TokenURI    string `json:"token_uri"`
	}
	if err := json.Unmarshal(b, &raw); err != nil {
		return ServiceAccount{}, errors.New("service account key is not valid JSON")
	}
	if raw.ClientEmail == "" || raw.PrivateKey == "" {
		return ServiceAccount{}, errors.New("service account key lacks client_email or private_key")
	}
	blk, _ := pem.Decode([]byte(raw.PrivateKey))
	if blk == nil {
		return ServiceAccount{}, errors.New("service account private_key is not PEM")
	}
	k, err := x509.ParsePKCS8PrivateKey(blk.Bytes)
	rk, ok := k.(*rsa.PrivateKey)
	if err != nil || !ok {
		return ServiceAccount{}, errors.New("service account private_key is not a valid PKCS#8 RSA key")
	}
	uri := raw.TokenURI
	if uri == "" {
		uri = defaultTokenURI
	}
	u, err := url.Parse(uri)
	if err != nil || (u.Scheme != "https" && !(u.Scheme == "http" && (u.Hostname() == "127.0.0.1" || u.Hostname() == "localhost"))) {
		return ServiceAccount{}, errors.New("service account token_uri must be https")
	}
	return ServiceAccount{Email: raw.ClientEmail, TokenURI: uri, key: rk}, nil
}

// LoadServiceAccountFile reads a key file, refusing one other users can read.
func LoadServiceAccountFile(path string) (ServiceAccount, error) {
	st, err := os.Stat(path)
	if err != nil {
		return ServiceAccount{}, err
	}
	if st.Mode().Perm()&0o077 != 0 {
		return ServiceAccount{}, fmt.Errorf("%s is readable by other users (mode %o); chmod 600 it", path, st.Mode().Perm())
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return ServiceAccount{}, err
	}
	return ParseServiceAccount(b)
}

func b64(b []byte) string { return base64.RawURLEncoding.EncodeToString(b) }

// signJWT builds the RS256 assertion for the OAuth jwt-bearer grant.
func (sa ServiceAccount) signJWT(now time.Time) (string, error) {
	head, _ := json.Marshal(map[string]string{"alg": "RS256", "typ": "JWT"})
	claims, _ := json.Marshal(map[string]any{"iss": sa.Email, "scope": publisherScope, "aud": sa.TokenURI,
		"iat": now.Unix(), "exp": now.Add(time.Hour).Unix()})
	in := b64(head) + "." + b64(claims)
	h := sha256.Sum256([]byte(in))
	sig, err := rsa.SignPKCS1v15(rand.Reader, sa.key, crypto.SHA256, h[:])
	if err != nil {
		return "", errors.New("could not sign the token request")
	}
	return in + "." + b64(sig), nil
}

// Client talks to the androidpublisher API for one package.
type Client struct {
	BaseURL   string
	UploadURL string
	Package   string
	HTTP      *http.Client
	sa        ServiceAccount
	token     string
	// Attempts bounds tries of an idempotent step that answers HTTP 503, and
	// Backoff is the first wait (doubled each retry). Zero means the defaults.
	Attempts int
	Backoff  time.Duration
}

const (
	defaultAttempts = 4
	defaultBackoff  = time.Second
)

// retry503 runs an idempotent step, retrying only an HTTP 503 (the service
// said it is unavailable, so nothing was applied) with doubling backoff. Do
// not wrap a step that is not safe to repeat (bundles.upload, edits.commit).
func (c *Client) retry503(step func() error) error {
	n, wait := c.Attempts, c.Backoff
	if n <= 0 {
		n = defaultAttempts
	}
	if wait <= 0 {
		wait = defaultBackoff
	}
	for i := 1; ; i++ {
		err := step()
		var ae *APIError
		if err == nil || !errors.As(err, &ae) || ae.Status != 503 || i >= n {
			return err
		}
		time.Sleep(wait)
		wait *= 2
	}
}

// NewClient builds a client; hc may be nil.
func NewClient(sa ServiceAccount, pkg string, hc *http.Client) *Client {
	if hc == nil {
		hc = &http.Client{Timeout: 5 * time.Minute}
	}
	return &Client{BaseURL: DefaultBaseURL, UploadURL: DefaultBaseURL, Package: pkg, HTTP: hc, sa: sa}
}

func (c *Client) accessToken() (string, error) {
	if c.token != "" {
		return c.token, nil
	}
	jwt, err := c.sa.signJWT(time.Now())
	if err != nil {
		return "", err
	}
	form := url.Values{"grant_type": {"urn:ietf:params:oauth:grant-type:jwt-bearer"}, "assertion": {jwt}}
	resp, err := c.HTTP.PostForm(c.sa.TokenURI, form)
	if err != nil {
		return "", fmt.Errorf("token request failed: %w", scrubURLError(err))
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<16))
	var tr struct {
		AccessToken string `json:"access_token"`
		Error       string `json:"error"`
	}
	_ = json.Unmarshal(body, &tr)
	if resp.StatusCode != 200 || tr.AccessToken == "" {
		code := tr.Error
		if code == "" {
			code = "no error code"
		}
		return "", fmt.Errorf("token request refused: HTTP %d (%s)", resp.StatusCode, safeToken(code))
	}
	c.token = tr.AccessToken
	return c.token, nil
}

// safeToken keeps only an OAuth error code's characters.
func safeToken(s string) string {
	var b strings.Builder
	for _, r := range s {
		if r == '_' || r == ' ' || r == '-' || (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
		}
	}
	if b.Len() > 60 {
		return b.String()[:60]
	}
	return b.String()
}

func scrubURLError(err error) error {
	var ue *url.Error
	if errors.As(err, &ue) {
		return ue.Err
	}
	return err
}

// APIError is a non-2xx answer.
type APIError struct {
	Status  int
	Message string
}

func (e *APIError) Error() string {
	return fmt.Sprintf("androidpublisher: HTTP %d: %s", e.Status, e.Message)
}

func (c *Client) do(method, rawURL, ctype string, body []byte, out any) error {
	tok, err := c.accessToken()
	if err != nil {
		return err
	}
	req, err := http.NewRequest(method, rawURL, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+tok)
	if ctype != "" {
		req.Header.Set("Content-Type", ctype)
	}
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return fmt.Errorf("androidpublisher %s: %w", method, scrubURLError(err))
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if resp.StatusCode/100 != 2 {
		var e struct {
			Error struct{ Message string } `json:"error"`
		}
		_ = json.Unmarshal(data, &e)
		msg := e.Error.Message
		if msg == "" {
			msg = http.StatusText(resp.StatusCode)
		}
		if len(msg) > errBodyLimit {
			msg = msg[:errBodyLimit]
		}
		return &APIError{Status: resp.StatusCode, Message: msg}
	}
	if out != nil && len(data) > 0 {
		return json.Unmarshal(data, out)
	}
	return nil
}

func (c *Client) editsURL() string {
	return c.BaseURL + "/androidpublisher/v3/applications/" + url.PathEscape(c.Package) + "/edits"
}

// InsertEdit opens an edit (edits.insert).
func (c *Client) InsertEdit() (string, error) {
	var out struct{ ID string }
	if err := c.retry503(func() error { return c.do("POST", c.editsURL(), "application/json", []byte("{}"), &out) }); err != nil {
		return "", err
	}
	if out.ID == "" {
		return "", errors.New("androidpublisher returned an edit without an id")
	}
	return out.ID, nil
}

// DeleteEdit discards an uncommitted edit.
func (c *Client) DeleteEdit(id string) error {
	return c.retry503(func() error { return c.do("DELETE", c.editsURL()+"/"+url.PathEscape(id), "", nil, nil) })
}

// Commit publishes an edit.
func (c *Client) Commit(id string) error {
	return c.do("POST", c.editsURL()+"/"+url.PathEscape(id)+":commit", "application/json", []byte("{}"), nil)
}

// Details mirrors AppDetails.
type Details struct {
	DefaultLanguage string `json:"defaultLanguage,omitempty"`
	ContactEmail    string `json:"contactEmail,omitempty"`
	ContactPhone    string `json:"contactPhone,omitempty"`
	ContactWebsite  string `json:"contactWebsite,omitempty"`
}

func (c *Client) GetDetails(edit string) (Details, error) {
	var d Details
	err := c.do("GET", c.editsURL()+"/"+edit+"/details", "", nil, &d)
	return d, err
}

func (c *Client) PatchDetails(edit string, d Details) error {
	b, _ := json.Marshal(d)
	return c.do("PATCH", c.editsURL()+"/"+edit+"/details", "application/json", b, nil)
}

type remoteListing struct {
	Language         string `json:"language,omitempty"`
	Title            string `json:"title"`
	ShortDescription string `json:"shortDescription"`
	FullDescription  string `json:"fullDescription"`
	Video            string `json:"video,omitempty"`
}

// GetListing returns nil when the language has no listing yet.
func (c *Client) GetListing(edit, lang string) (*remoteListing, error) {
	var l remoteListing
	err := c.do("GET", c.editsURL()+"/"+edit+"/listings/"+url.PathEscape(lang), "", nil, &l)
	var ae *APIError
	if errors.As(err, &ae) && ae.Status == 404 {
		return nil, nil
	}
	return &l, err
}

func (c *Client) PutListing(edit, lang string, l Listing) error {
	b, _ := json.Marshal(remoteListing{Language: lang, Title: l.Title, ShortDescription: l.ShortDescription,
		FullDescription: l.FullDescription, Video: l.Video})
	return c.do("PUT", c.editsURL()+"/"+edit+"/listings/"+url.PathEscape(lang), "application/json", b, nil)
}

// RemoteImage is one image the API reports (edits.images.list).
type RemoteImage struct {
	ID     string `json:"id"`
	SHA1   string `json:"sha1"`
	SHA256 string `json:"sha256"`
}

func (c *Client) ListImages(edit, lang, typ string) ([]RemoteImage, error) {
	var out struct{ Images []RemoteImage }
	err := c.do("GET", c.editsURL()+"/"+edit+"/listings/"+url.PathEscape(lang)+"/"+typ, "", nil, &out)
	return out.Images, err
}

func (c *Client) DeleteAllImages(edit, lang, typ string) error {
	return c.do("DELETE", c.editsURL()+"/"+edit+"/listings/"+url.PathEscape(lang)+"/"+typ, "", nil, nil)
}

func (c *Client) UploadImage(edit, lang, typ, path string) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	u := c.UploadURL + "/upload/androidpublisher/v3/applications/" + url.PathEscape(c.Package) + "/edits/" + edit +
		"/listings/" + url.PathEscape(lang) + "/" + typ + uploadMediaQuery
	return c.do("POST", u, "image/png", data, nil)
}
