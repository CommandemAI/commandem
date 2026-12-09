package launcher

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// engineCredentialFiles lists, per engine, the credential files below the
// engine's home directory. A confined engine may read its own account's
// credentials and no other engine's. The paths are read denials for the floor.
type engineCredentialSpec struct {
	engine  string
	homeEnv string   // env var that relocates the engine home, "" when none
	homeDir string   // default home, relative to the user's home
	files   []string // credential files, relative to the engine home
}

var engineCredentialSpecs = []engineCredentialSpec{
	{engine: "claude", homeEnv: "CLAUDE_CONFIG_DIR", homeDir: ".claude", files: []string{".credentials.json"}},
	{engine: "codex", homeEnv: "CODEX_HOME", homeDir: ".codex", files: []string{"auth.json"}},
	{engine: "gemini", homeDir: ".gemini", files: []string{"oauth_creds.json", "google_accounts.json"}},
	{engine: "antigravity", homeDir: ".antigravity", files: []string{"auth.json", "credentials.json"}},
	{engine: "grok", homeEnv: "GROK_HOME", homeDir: ".grok", files: []string{"auth.json"}},
}

// CredentialDenials returns the absolute credential paths the floor must
// read-deny for a confined chat of engine own: every other engine's
// credentials, never the engine's own. An unknown engine exempts nothing.
// home is the user's home directory and getenv resolves engine-home overrides,
// both passed in so callers and tests never read the real environment.
func CredentialDenials(own, home string, getenv func(string) string) []string {
	var out []string
	for _, spec := range engineCredentialSpecs {
		if spec.engine == own {
			continue
		}
		dir := filepath.Join(home, spec.homeDir)
		if spec.homeEnv != "" && getenv != nil {
			if v := getenv(spec.homeEnv); v != "" && filepath.IsAbs(v) {
				dir = filepath.Clean(v)
			}
		}
		for _, f := range spec.files {
			out = append(out, filepath.Join(dir, f))
		}
	}
	sort.Strings(out)
	return out
}

// alwaysDeniedSupport are support-root entries no grant can expose: tokens,
// push keys, signing material, approvals and the owner policy.
func alwaysDeniedSupport(name string) bool {
	switch name {
	case "apns", "android-signing", "approvals", "policy.toml":
		return true
	}
	return strings.HasSuffix(name, ".tok")
}

// SupportDenials returns the read denials for the support root: every direct
// child except the granted stores. Secrets (*.tok, apns, android-signing,
// approvals, policy.toml) stay denied even when a grant names them. A grant
// must be a direct child of the root; the root itself cannot be granted.
// A missing root yields no denials.
func SupportDenials(support string, grants []string) ([]string, error) {
	if !filepath.IsAbs(support) {
		return nil, fmt.Errorf("support root %q must be absolute", support)
	}
	support = filepath.Clean(support)
	granted := map[string]bool{}
	for _, g := range grants {
		g = filepath.Clean(g)
		rel, err := filepath.Rel(support, g)
		if err != nil || rel == "." || !filepath.IsLocal(rel) {
			return nil, fmt.Errorf("grant %q is not below the support root %s", g, support)
		}
		// A deeper grant exposes only its first path element's subtree, so the
		// top-level child stays readable.
		granted[strings.SplitN(rel, string(filepath.Separator), 2)[0]] = true
	}
	entries, err := os.ReadDir(support)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	var out []string
	for _, e := range entries {
		name := e.Name()
		if granted[name] && !alwaysDeniedSupport(name) {
			continue
		}
		out = append(out, filepath.Join(support, name))
	}
	sort.Strings(out)
	return out, nil
}
