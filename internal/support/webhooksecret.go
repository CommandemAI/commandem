package support

import (
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
)

// SlackWebhookSecretPath is the 0600 file holding the Slack Incoming Webhook
// URL. Both `commandem prefs slack_webhook_url <URL>` and `commandem slack
// --install` write it, so the URL lives in one owner-only file and never in
// settings.toml (0644) or a launchd plist / systemd unit (0644, and its argv
// is visible to every local user via `ps`).
func SlackWebhookSecretPath() string { return Path("slack_webhook.secret") }

// ValidateSlackWebhookURL accepts only an absolute https URL with a host. The
// error never echoes the URL: it is a secret.
func ValidateSlackWebhookURL(raw string) error {
	if raw == "" {
		return errors.New("slack webhook URL is empty")
	}
	if strings.ContainsAny(raw, " \t\r\n") {
		return errors.New("slack webhook URL must not contain whitespace")
	}
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return errors.New("slack webhook URL is not an absolute URL")
	}
	if u.Scheme != "https" {
		return errors.New("slack webhook URL must use https")
	}
	return nil
}

// LooksLikeURL reports whether a value is a raw URL rather than a reference,
// so callers can route it to secret storage instead of a plaintext setting.
func LooksLikeURL(v string) bool {
	return strings.Contains(v, "://")
}

// ValidateSecretRef checks a pref that must hold a REFERENCE to a secret
// (`file:<absolute path>` or `keychain:<item>`), never the secret. Empty is
// valid (unset). A raw URL is refused with a pointer to the safe path, and the
// error never echoes the value.
func ValidateSecretRef(key, ref string) error {
	if ref == "" {
		return nil
	}
	if LooksLikeURL(ref) {
		return fmt.Errorf("%s must be a file:<path> or keychain:<item> reference, not the secret itself "+
			"(`commandem prefs %s <https URL>` stores the URL in a 0600 file for you)", key, key)
	}
	if strings.ContainsAny(ref, "\r\n") {
		return fmt.Errorf("invalid %s (must be a single line)", key)
	}
	switch {
	case strings.HasPrefix(ref, "file:"):
		if !filepath.IsAbs(strings.TrimPrefix(ref, "file:")) {
			return fmt.Errorf("invalid %s: file reference must be an absolute path", key)
		}
	case strings.HasPrefix(ref, "keychain:"):
		if strings.TrimSpace(strings.TrimPrefix(ref, "keychain:")) == "" {
			return fmt.Errorf("invalid %s: keychain reference names no item", key)
		}
	default:
		return fmt.Errorf("invalid %s: want file:<absolute path> or keychain:<item>", key)
	}
	return nil
}

// WriteSlackWebhookSecret validates the URL and atomically writes it to
// SlackWebhookSecretPath with mode 0600, returning the path. (internal/store
// imports this package, so the tmp+rename is local: os.CreateTemp creates the
// temp file 0600, so the secret is never briefly world-readable.)
func WriteSlackWebhookSecret(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if err := ValidateSlackWebhookURL(raw); err != nil {
		return "", err
	}
	path := SlackWebhookSecretPath()
	if path == "" {
		return "", errors.New("cannot resolve the commandem support directory")
	}
	// This writer bypasses internal/store (which imports this package), so it
	// must call the test-write guard itself: a test that forgets to isolate
	// COMMANDEM_HOME would otherwise overwrite the owner's real webhook file.
	if err := GuardTestWrite(path); err != nil {
		return "", err
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", fmt.Errorf("create support dir: %w", err)
	}
	tmp, err := os.CreateTemp(dir, ".slack_webhook-*.tmp")
	if err != nil {
		return "", fmt.Errorf("write slack webhook file: %w", err)
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName) // no-op after a successful rename
	if err := tmp.Chmod(0o600); err != nil {
		tmp.Close()
		return "", fmt.Errorf("restrict slack webhook file: %w", err)
	}
	if _, err := tmp.WriteString(raw + "\n"); err != nil {
		tmp.Close()
		return "", fmt.Errorf("write slack webhook file: %w", err)
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return "", fmt.Errorf("write slack webhook file: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return "", fmt.Errorf("write slack webhook file: %w", err)
	}
	if err := os.Rename(tmpName, path); err != nil {
		return "", fmt.Errorf("write slack webhook file: %w", err)
	}
	return path, nil
}

// ReadSlackWebhookFile reads and validates a webhook URL from a file.
func ReadSlackWebhookFile(path string) (string, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return "", fmt.Errorf("read slack webhook file: %w", err)
	}
	raw := strings.TrimSpace(string(data))
	if err := ValidateSlackWebhookURL(raw); err != nil {
		return "", fmt.Errorf("%s: %w", path, err)
	}
	return raw, nil
}
