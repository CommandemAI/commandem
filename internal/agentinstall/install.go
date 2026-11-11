package agentinstall

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const (
	registryTimeout   = 10 * time.Second
	maxRegistryBytes  = 4 << 20
	MaxScriptBytes    = 4 << 20
	scriptTimeout     = 30 * time.Second
	receiptFileName   = "cli-installs.jsonl"
	maxReceiptVersion = 128
)

var (
	ErrRegistry = errors.New("registry lookup failed")
	ErrScript   = errors.New("script download failed")
)

// Release is what the registry reports as current. Publisher is the npm user
// that published that version, as the registry states it; not verified.
type Release struct {
	Version   string
	Publisher string
	SourceURL string
}

// RegistryURL is the public latest-version document for an npm package.
func RegistryURL(pkg string) string { return "https://registry.npmjs.org/" + pkg + "/latest" }

// validHTTPURL accepts https always and http only for an explicit override
// (tests, a private mirror): the caller decides when an override applies.
func validHTTPURL(raw string, allowHTTP bool) (*url.URL, error) {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" || u.User != nil || (u.Scheme != "https" && !(allowHTTP && u.Scheme == "http")) {
		return nil, errors.New("invalid URL")
	}
	return u, nil
}

func client() *http.Client {
	return &http.Client{Timeout: scriptTimeout, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
}

// FetchRelease performs one bounded GET of an npm "latest" document.
func FetchRelease(ctx context.Context, address string, allowHTTP bool) (Release, error) {
	if _, err := validHTTPURL(address, allowHTTP); err != nil {
		return Release{}, ErrRegistry
	}
	ctx, cancel := context.WithTimeout(ctx, registryTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return Release{}, ErrRegistry
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "commandem-agent-setup")
	resp, err := client().Do(req)
	if err != nil || resp == nil {
		return Release{}, ErrRegistry
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return Release{}, fmt.Errorf("%w: HTTP %d", ErrRegistry, resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxRegistryBytes+1))
	if err != nil || len(data) > maxRegistryBytes {
		return Release{}, ErrRegistry
	}
	var doc struct {
		Version string `json:"version"`
		NPMUser struct {
			Name string `json:"name"`
		} `json:"_npmUser"`
	}
	if json.Unmarshal(data, &doc) != nil || !ValidVersion(doc.Version) {
		return Release{}, ErrRegistry
	}
	return Release{Version: doc.Version, Publisher: doc.NPMUser.Name, SourceURL: address}, nil
}

// ValidVersion is deliberately strict: the value reaches an argv element, so
// only semver-looking characters pass.
func ValidVersion(v string) bool {
	if v == "" || len(v) > maxReceiptVersion || v[0] < '0' || v[0] > '9' {
		return false
	}
	for _, r := range v {
		switch {
		case r >= '0' && r <= '9', r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r == '.', r == '-', r == '+':
		default:
			return false
		}
	}
	return true
}

// PublisherNote compares the catalog's expectation with the registry report.
// It informs; it is never a verification.
func PublisherNote(expected, reported string) string {
	switch {
	case expected == "" && reported == "":
		return "publisher not reported by the registry and not pinned in the catalog"
	case expected == "":
		return "registry reports publisher " + reported + " (not pinned in the catalog)"
	case reported == "":
		return "expected publisher " + expected + "; the registry did not report one"
	case strings.EqualFold(expected, reported):
		return "publisher " + reported + " matches the catalog"
	default:
		return "WARNING: registry reports publisher " + reported + " but the catalog expects " + expected
	}
}

// OwningNPM finds the npm to use and the prefix it owns (the directory above
// its bin/), the same prefix rule the guarded updater applies to an installed
// package. The path is NOT symlink-resolved: Homebrew's bin/npm resolves into a
// versioned Cellar directory that is not the prefix.
func OwningNPM(lookPath func(string) (string, error)) (npm, prefix string, err error) {
	p, err := lookPath("npm")
	if err != nil || !filepath.IsAbs(p) || filepath.Base(p) != "npm" {
		return "", "", errors.New("npm not found on PATH")
	}
	prefix = filepath.Dir(filepath.Dir(p))
	if prefix == "/" || prefix == "." || prefix == "" {
		return "", "", errors.New("npm prefix could not be determined")
	}
	return p, prefix, nil
}

// NPMInstallArgv is the exact argv, pinned to one version, no shell.
func NPMInstallArgv(npm, prefix, pkg, version string) []string {
	return []string{npm, "install", "--global", "--prefix", prefix, pkg + "@" + version}
}

// NPMUninstallArgv is the rollback shown to the owner after an install.
func NPMUninstallArgv(npm, prefix, pkg string) []string {
	return []string{npm, "uninstall", "--global", "--prefix", prefix, pkg}
}

// Script is a downloaded installer held in a private temp directory.
type Script struct {
	Dir    string
	Path   string
	Size   int64
	SHA256 string
}

// DownloadScript fetches an installer into a new private directory, bounded by
// MaxScriptBytes, hashing as it writes. It never executes the file.
func DownloadScript(ctx context.Context, address string, allowHTTP bool) (Script, error) {
	if _, err := validHTTPURL(address, allowHTTP); err != nil {
		return Script{}, ErrScript
	}
	ctx, cancel := context.WithTimeout(ctx, scriptTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return Script{}, ErrScript
	}
	req.Header.Set("User-Agent", "commandem-agent-setup")
	resp, err := client().Do(req)
	if err != nil || resp == nil {
		return Script{}, ErrScript
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return Script{}, fmt.Errorf("%w: HTTP %d", ErrScript, resp.StatusCode)
	}
	dir, err := os.MkdirTemp("", "commandem-agent-install-")
	if err != nil {
		return Script{}, ErrScript
	}
	path := filepath.Join(dir, "install.sh")
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0700)
	if err != nil {
		_ = os.RemoveAll(dir)
		return Script{}, ErrScript
	}
	h := sha256.New()
	n, err := io.Copy(io.MultiWriter(f, h), io.LimitReader(resp.Body, MaxScriptBytes+1))
	closeErr := f.Close()
	if err != nil || closeErr != nil || n > MaxScriptBytes || n == 0 {
		_ = os.RemoveAll(dir)
		return Script{}, ErrScript
	}
	return Script{Dir: dir, Path: path, Size: n, SHA256: hex.EncodeToString(h.Sum(nil))}, nil
}

// Receipt is one durable install record. It holds no secrets and no output.
type Receipt struct {
	SchemaVersion int      `json:"schema_version"`
	Agent         string   `json:"agent"`
	Method        string   `json:"method"`
	Source        string   `json:"source"`
	Version       string   `json:"version,omitempty"`
	SHA256        string   `json:"sha256,omitempty"`
	Command       []string `json:"command,omitempty"`
	Rollback      []string `json:"rollback,omitempty"`
	Binary        string   `json:"binary,omitempty"`
	Result        string   `json:"result"`
	Time          string   `json:"time"`
}

// ReceiptPath is the install journal; it sits beside the clis maintenance
// directory, not inside it, so update-receipt readers never see these lines.
func ReceiptPath(supportDir string) string { return filepath.Join(supportDir, receiptFileName) }
