package agentaccount

import (
	"bytes"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf8"
)

const (
	maxNativeStatusBytes = 1024
	maxKeyStatusSuffix   = 256
	maxGeminiSettings    = 64 << 10
)

// StatusEvidence distinguishes a native status assertion from local selected
// configuration. A nil LoggedIn is unknown, never an inferred sign-in/out.
type StatusEvidence struct {
	LoggedIn    *bool
	BillingKind string
	Method      string
	Configured  *bool
	Evidence    string
	// Fix is a one-line owner action; non-nil StatePrivate=false pairs with it.
	Fix          string
	StatePrivate *bool
}

func (s StatusEvidence) Report(agent, account string) map[string]any {
	report := map[string]any{"agent": agent, "logged_in": s.LoggedIn, "billing_kind": s.BillingKind}
	if account != "" {
		report["account"] = account
	}
	if s.Method != "" {
		report["method"] = s.Method
	}
	if s.Configured != nil {
		report["configured"] = *s.Configured
	}
	if s.Evidence != "" {
		report["evidence"] = s.Evidence
	}
	if s.StatePrivate != nil {
		report["state_dir_private"] = *s.StatePrivate
	}
	if s.Fix != "" {
		report["fix"] = s.Fix
	}
	return report
}

// GrokSummary words the credential-file evidence without claiming more than it
// proves: Grok has no status command, so a present auth.json is "signed in
// (not verified)", never a confirmed session.
func GrokSummary(loggedIn any) string {
	if p, ok := loggedIn.(*bool); ok && p != nil {
		if *p {
			return "signed in (not verified)"
		}
		return "not signed in"
	}
	return "unknown"
}

// CodexStatus interprets one exit-zero status response, not credentials or a
// subsequent turn's actual meter. Literals are pinned to installed CLI 0.160.0
// in design-777-profile-status.md. No dynamic API-key suffix is retained.
func CodexStatus(output []byte) StatusEvidence {
	status := StatusEvidence{BillingKind: "unknown"}
	if len(output) > maxNativeStatusBytes || !utf8.Valid(output) {
		return status
	}
	line := strings.TrimSuffix(string(output), "\n")
	if len(line) != len(output) {
		line = strings.TrimSuffix(line, "\r")
	}
	kind := ""
	if line == "Logged in using ChatGPT" {
		kind = BillingSubscription
	} else if suffix, ok := strings.CutPrefix(line, "Logged in using an API key - "); ok {
		if len(suffix) == 0 || len(suffix) > maxKeyStatusSuffix || suffix != strings.TrimSpace(suffix) {
			return status
		}
		for _, value := range []byte(suffix) {
			if value < 0x20 || value > 0x7e {
				return status
			}
		}
		kind = BillingAPICredits
	}
	if kind != "" {
		known := true
		status.LoggedIn, status.BillingKind = &known, kind
	}
	return status
}

// GeminiStatus reads only the selected profile's settings. No CLI, credential,
// project/system settings or other profile is consulted. All read/decode errors
// yield unknown configuration without returning their paths or native content.
func GeminiStatus(profileHome string) StatusEvidence {
	configured := false
	status := StatusEvidence{BillingKind: "unknown", Configured: &configured, Evidence: "profile_settings"}
	if profileHome == "" {
		var err error
		profileHome, err = geminiDefaultHome()
		if err != nil {
			return status
		}
	}
	if !filepath.IsAbs(profileHome) {
		return status
	}
	data, ok := readGeminiStatusSettings(profileHome)
	if !ok {
		return status
	}
	method := geminiConfiguredMethod(data)
	if method != "" {
		configured = true
		status.Method = method
	}
	return status
}

// grokAuthFileName is the credential cache Grok stores at the resolved home,
// per its own user guide ("Credential storage",
// ~/.grok/docs/user-guide/02-authentication.md): "Grok stores credentials
// in ~/.grok/auth.json and reuses them across sessions... Tokens in
// ~/.grok/auth.json ... are written with owner-only permissions (0600 on
// Unix)." GrokStatus below checks only this path's EXISTENCE and MTIME --
// it never opens or reads the file's contents, so a cached-but-expired
// token still reads as "signed in" (an honest, disclosed limit: existence
// proves a credential was minted at some point, not that it is still
// valid).
const grokAuthFileName = "auth.json"

// GrokStatus reports whether grok's own documented credential-cache file
// exists at the resolved home. The installed CLI (verified against 1.0.62's
// --help, `doctor --json`, and `inspect --json`) exposes no status/whoami
// subcommand: `doctor` reports terminal/clipboard/color/input support and
// `inspect` reports project/permission/MCP configuration -- neither names a
// logged-in/out field, and `usage`/`sessions` need a session id or started
// session rather than reporting account state. So a stat of the documented
// credential path is the most reliable non-secret signal available without
// starting one. profileHome is the resolved GROK_HOME (see
// Profile.RuntimeHome); an empty value falls back to the ambient GROK_HOME
// environment variable, then grok's own documented default (~/.grok,
// user-guide/05-configuration.md) -- the same resolution grok itself
// performs, so the check matches whatever `grok login` would actually
// touch. No CLI is run and no network call is made.
func GrokStatus(profileHome string) StatusEvidence {
	status := StatusEvidence{BillingKind: "unknown", Evidence: "no_status_command"}
	home := strings.TrimSpace(profileHome)
	if home == "" {
		if env := strings.TrimSpace(os.Getenv("GROK_HOME")); env != "" {
			home = env
		} else {
			h, err := os.UserHomeDir()
			if err != nil {
				return status
			}
			home = filepath.Join(h, ".grok")
		}
	}
	if !filepath.IsAbs(home) {
		return status
	}
	if info, err := os.Lstat(home); err == nil && info.IsDir() && info.Mode()&os.ModeSymlink == 0 && info.Mode().Perm()&0077 != 0 {
		// Chat refuses a group/world-accessible Grok state directory. Report it
		// here so a signed-in install does not look healthy; never chmod.
		notPrivate := false
		status.StatePrivate, status.Fix = &notPrivate, "chmod 700 "+filepath.Clean(home)
	}
	root, err := os.OpenRoot(home)
	if err != nil {
		if os.IsNotExist(err) {
			loggedOut := false
			status.LoggedIn, status.Evidence = &loggedOut, "home_directory_absent"
		}
		return status
	}
	defer root.Close()
	info, err := root.Lstat(grokAuthFileName)
	if err != nil {
		if os.IsNotExist(err) {
			loggedOut := false
			status.LoggedIn, status.Evidence = &loggedOut, "auth_json_absent"
		}
		return status
	}
	if !info.Mode().IsRegular() {
		// A symlink or other non-regular entry at the documented path is
		// ambiguous, never guessed as signed in.
		return status
	}
	loggedIn := true
	status.LoggedIn = &loggedIn
	status.Method = "credential_file"
	status.Evidence = "auth_json_mtime:" + info.ModTime().UTC().Format(time.RFC3339)
	return status
}

func readGeminiStatusSettings(profileHome string) ([]byte, bool) {
	profile, err := os.OpenRoot(profileHome)
	if err != nil {
		return nil, false
	}
	defer profile.Close()
	directory, err := profile.Lstat(".gemini")
	if err != nil || !directory.IsDir() || directory.Mode()&os.ModeSymlink != 0 {
		return nil, false
	}
	settings, err := profile.OpenRoot(".gemini")
	if err != nil {
		return nil, false
	}
	defer settings.Close()
	openedDirectory, err := settings.Stat(".")
	if err != nil || !os.SameFile(directory, openedDirectory) {
		return nil, false
	}
	before, err := settings.Lstat("settings.json")
	if err != nil || !before.Mode().IsRegular() || before.Size() > maxGeminiSettings {
		return nil, false
	}
	file, err := settings.Open("settings.json")
	if err != nil {
		return nil, false
	}
	defer file.Close()
	opened, err := file.Stat()
	if err != nil || !opened.Mode().IsRegular() || !os.SameFile(before, opened) || opened.Size() > maxGeminiSettings {
		return nil, false
	}
	data, err := io.ReadAll(io.LimitReader(file, maxGeminiSettings+1))
	if err != nil || len(data) > maxGeminiSettings {
		return nil, false
	}
	after, err := settings.Lstat("settings.json")
	if err != nil || !after.Mode().IsRegular() || !os.SameFile(before, after) || before.Size() != after.Size() || !before.ModTime().Equal(after.ModTime()) {
		return nil, false
	}
	currentDirectory, err := profile.Lstat(".gemini")
	if err != nil || !currentDirectory.IsDir() || !os.SameFile(directory, currentDirectory) {
		return nil, false
	}
	return data, true
}

func geminiConfiguredMethod(data []byte) string {
	if !utf8.Valid(data) {
		return ""
	}
	root, ok := statusObject(data)
	if !ok {
		return ""
	}
	legacy := root["selectedAuthType"]
	var current json.RawMessage
	if raw, exists := root["security"]; exists {
		security, valid := statusObject(raw)
		if !valid {
			return ""
		}
		if raw, exists := security["auth"]; exists {
			auth, valid := statusObject(raw)
			if !valid {
				return ""
			}
			current = auth["selectedType"]
		}
	}
	method := ""
	for _, raw := range []json.RawMessage{legacy, current} {
		if raw == nil {
			continue
		}
		var value string
		if json.Unmarshal(raw, &value) != nil {
			return ""
		}
		switch value {
		case "oauth-personal", "gemini-api-key", "vertex-ai":
		default:
			return ""
		}
		if method != "" && method != value {
			return ""
		}
		method = value
	}
	return method
}

// Reject duplicate keys at the selector's object levels rather than silently
// accepting a contradictory last value. Unrelated settings are not projected.
func statusObject(data []byte) (map[string]json.RawMessage, bool) {
	decoder := json.NewDecoder(bytes.NewReader(data))
	token, err := decoder.Token()
	if err != nil || token != json.Delim('{') {
		return nil, false
	}
	fields := make(map[string]json.RawMessage)
	for decoder.More() {
		token, err := decoder.Token()
		if err != nil {
			return nil, false
		}
		key, ok := token.(string)
		if !ok || fields[key] != nil {
			return nil, false
		}
		var raw json.RawMessage
		if decoder.Decode(&raw) != nil {
			return nil, false
		}
		fields[key] = raw
	}
	if token, err = decoder.Token(); err != nil || token != json.Delim('}') {
		return nil, false
	}
	if _, err := decoder.Token(); err != io.EOF {
		return nil, false
	}
	return fields, true
}
