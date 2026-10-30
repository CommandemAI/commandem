package clitracking

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"
)

const (
	DefaultFetchTimeout = 10 * time.Second
	MaxResponseBytes    = int64(1 << 20)
)

var (
	ErrNoLatestSource      = errors.New("CLI has no latest-version source")
	ErrUnsupportedPlatform = errors.New("CLI latest-version platform is not qualified")
	ErrInvalidSource       = errors.New("invalid CLI latest-version source")
	ErrTransport           = errors.New("CLI latest-version request failed")
	ErrHTTPStatus          = errors.New("CLI latest-version HTTP status refused")
	ErrResponseTooLarge    = errors.New("CLI latest-version response exceeds limit")
	ErrInvalidResponse     = errors.New("invalid CLI latest-version response")
	ErrNonStableRelease    = errors.New("CLI stable channel returned a draft or prerelease")
)

type HTTPDoer interface {
	Do(*http.Request) (*http.Response, error)
}

type FetchOptions struct {
	Client HTTPDoer
	// URLOverride enables local HTTP fixtures; it is not an installer URL.
	URLOverride  string
	Timeout      time.Duration
	MaxBodyBytes int64
}

type Latest struct {
	Version   string
	SourceURL string
}

// FetchLatest performs one bounded metadata request. Absence, HTTP failure,
// malformed metadata, and context cancellation are errors, never "current".
// No provider credentials, executable discovery, artifact fetch or update is
// involved. A caller-supplied HTTPDoer must honor the request's context.
func FetchLatest(ctx context.Context, target Target, options FetchOptions) (Latest, error) {
	source := target.LatestSource
	if source.Kind == SourceNone || source.URL == "" {
		if source.Reason == "unsupported_platform" {
			return Latest{}, ErrUnsupportedPlatform
		}
		return Latest{}, ErrNoLatestSource
	}
	if !knownSourceKind(source.Kind) {
		return Latest{}, ErrInvalidSource
	}
	if ctx.Err() != nil {
		return Latest{}, fmt.Errorf("%w: %w", ErrTransport, ctx.Err())
	}
	timeout := options.Timeout
	if timeout <= 0 || timeout > DefaultFetchTimeout {
		timeout = DefaultFetchTimeout
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	address := source.URL
	if options.URLOverride != "" {
		address = options.URLOverride
	}
	parsed, err := url.Parse(address)
	if err != nil || parsed.Host == "" || parsed.User != nil || (parsed.Scheme != "https" && (options.URLOverride == "" || parsed.Scheme != "http")) {
		return Latest{}, ErrInvalidSource
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return Latest{}, ErrInvalidSource
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "commandem-cli-tracking")
	client := options.Client
	if client == nil {
		client = &http.Client{Timeout: timeout, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	}
	response, err := client.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return Latest{}, fmt.Errorf("%w: %w", ErrTransport, ctx.Err())
		}
		return Latest{}, ErrTransport
	}
	if response == nil || response.Body == nil {
		return Latest{}, ErrInvalidResponse
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return Latest{}, fmt.Errorf("%w: %d", ErrHTTPStatus, response.StatusCode)
	}
	limit := options.MaxBodyBytes
	if limit <= 0 || limit > MaxResponseBytes {
		limit = MaxResponseBytes
	}
	data, err := io.ReadAll(io.LimitReader(response.Body, limit+1))
	if err != nil {
		if ctx.Err() != nil {
			return Latest{}, fmt.Errorf("%w: %w", ErrTransport, ctx.Err())
		}
		return Latest{}, ErrTransport
	}
	if int64(len(data)) > limit {
		return Latest{}, ErrResponseTooLarge
	}
	if ctx.Err() != nil {
		return Latest{}, fmt.Errorf("%w: %w", ErrTransport, ctx.Err())
	}
	version, err := ParseLatest(source, data)
	if err != nil {
		return Latest{}, err
	}
	return Latest{Version: version, SourceURL: source.URL}, nil
}

func knownSourceKind(kind SourceKind) bool {
	return kind == SourceNPM || kind == SourcePyPI || kind == SourceGitHub || kind == SourceAntigravity
}

// ParseLatest accepts exactly one JSON value and validates the source's used
// fields. Versions retain prerelease and build identifiers; a GitHub stable
// endpoint returning an explicitly non-stable release is refused separately.
// Antigravity's version is metadata only, not verification of its artifact.
func ParseLatest(source LatestSource, data []byte) (string, error) {
	var document struct {
		Name       string `json:"name"`
		Version    string `json:"version"`
		TagName    string `json:"tag_name"`
		Draft      *bool  `json:"draft"`
		Prerelease *bool  `json:"prerelease"`
		Info       *struct {
			Name    string `json:"name"`
			Version string `json:"version"`
		} `json:"info"`
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	if decoder.Decode(&document) != nil {
		return "", ErrInvalidResponse
	}
	var extra any
	if decoder.Decode(&extra) != io.EOF {
		return "", ErrInvalidResponse
	}
	version := ""
	switch source.Kind {
	case SourceNPM:
		if source.Package == "" || document.Name != source.Package {
			return "", ErrInvalidResponse
		}
		version = document.Version
	case SourcePyPI:
		if document.Info == nil || source.Package == "" || canonicalPackage(document.Info.Name) != canonicalPackage(source.Package) {
			return "", ErrInvalidResponse
		}
		version = document.Info.Version
	case SourceGitHub:
		if document.Draft == nil || document.Prerelease == nil {
			return "", ErrInvalidResponse
		}
		if *document.Draft || *document.Prerelease {
			return "", ErrNonStableRelease
		}
		version = document.TagName
	case SourceAntigravity:
		version = document.Version
	default:
		return "", ErrInvalidSource
	}
	return NormalizeVersion(version)
}

var versionRE = regexp.MustCompile(`^(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)(?:-([0-9A-Za-z-]+(?:\.[0-9A-Za-z-]+)*))?(?:\+([0-9A-Za-z-]+(?:\.[0-9A-Za-z-]+)*))?$`)

// NormalizeVersion removes only an optional tag prefix "v". It never extracts
// the first three digits from prose or silently drops a prerelease/build tag.
func NormalizeVersion(version string) (string, error) {
	version = strings.TrimPrefix(version, "v")
	parts := versionRE.FindStringSubmatch(version)
	if parts == nil {
		return "", ErrInvalidResponse
	}
	for _, identifier := range strings.Split(parts[4], ".") {
		if len(identifier) > 1 && identifier[0] == '0' && strings.Trim(identifier, "0123456789") == "" {
			return "", ErrInvalidResponse
		}
	}
	return version, nil
}

func canonicalPackage(name string) string {
	return strings.NewReplacer("_", "-", ".", "-").Replace(strings.ToLower(name))
}

// CompareVersions implements SemVer precedence, including numeric prerelease
// identifiers of arbitrary length. Build metadata does not affect precedence.
// Invalid input returns an error rather than treating a malformed part as 0.
func CompareVersions(a, b string) (int, error) {
	a, err := NormalizeVersion(a)
	if err != nil {
		return 0, err
	}
	b, err = NormalizeVersion(b)
	if err != nil {
		return 0, err
	}
	left, right := versionRE.FindStringSubmatch(a), versionRE.FindStringSubmatch(b)
	for i := 1; i <= 3; i++ {
		if order := compareNumeric(left[i], right[i]); order != 0 {
			return order, nil
		}
	}
	if left[4] == right[4] {
		return 0, nil
	}
	if left[4] == "" {
		return 1, nil
	}
	if right[4] == "" {
		return -1, nil
	}
	lp, rp := strings.Split(left[4], "."), strings.Split(right[4], ".")
	for i := 0; i < len(lp) && i < len(rp); i++ {
		ln, rn := strings.Trim(lp[i], "0123456789") == "", strings.Trim(rp[i], "0123456789") == ""
		switch {
		case ln && rn:
			if order := compareNumeric(lp[i], rp[i]); order != 0 {
				return order, nil
			}
		case ln:
			return -1, nil
		case rn:
			return 1, nil
		default:
			if order := strings.Compare(lp[i], rp[i]); order != 0 {
				return order, nil
			}
		}
	}
	if len(lp) < len(rp) {
		return -1, nil
	}
	return 1, nil
}

func compareNumeric(a, b string) int {
	if len(a) < len(b) {
		return -1
	}
	if len(a) > len(b) {
		return 1
	}
	return strings.Compare(a, b)
}
