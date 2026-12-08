package agentaccount

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// SameAccountGroup names the profiles of one provider that are signed in as the
// same account. It carries a fingerprint (a short hash, never the identifier),
// the profile names, and the owner step. It never carries a token, an email or
// the account identifier itself.
type SameAccountGroup struct {
	Provider    string   `json:"provider"`
	Accounts    []string `json:"accounts"`
	Fingerprint string   `json:"fingerprint"`
	OwnerStep   string   `json:"owner_step"`
}

// fingerprintLen is the number of hex characters kept: enough to tell accounts
// apart on one machine, too short to be useful as a credential or to reverse.
const fingerprintLen = 12

// Fingerprint returns a non-secret, comparable fingerprint of the account a
// provider home is signed in as, or ("", false) when no identifier is
// available. Two providers have one today:
//   - codex: the ChatGPT account identifier in the home's auth.json, either the
//     tokens.account_id field or the chatgpt_account_id claim inside the id_token;
//   - claude: oauthAccount.accountUuid plus organizationUuid in the home's
//     .claude.json (non-secret identifiers; one user can hold a subscription
//     organization and a prepaid Console organization, which are different
//     logins with different quotas, so the organization is part of the identity; the default home's file sits beside ~/.claude as ~/.claude.json).
//
// The file is read, the identifier hashed in memory (scoped by provider), and
// nothing else is kept, logged or returned; token values are never stored.
// Unknown is never the same as equal: callers must not group unknowns.
func Fingerprint(agent, home string) (string, bool) {
	agent = strings.ToLower(strings.TrimSpace(agent))
	if strings.TrimSpace(home) == "" {
		return "", false
	}
	var id string
	switch agent {
	case "codex":
		id = codexAccountID(filepath.Join(home, "auth.json"))
	case "claude":
		id = claudeAccountUUID(home)
	case "antigravity":
		id = antigravityAccountID(home)
	}
	if id == "" {
		return "", false
	}
	sum := sha256.Sum256([]byte("commandem/account-fingerprint/v1\x00" + agent + "\x00" + id))
	return hex.EncodeToString(sum[:])[:fingerprintLen], true
}

// antigravityAccountID reads only the active account name from the home's
// .gemini/google_accounts.json. Antigravity keeps its tokens in a keychain that
// Commandem never reads, so this record is the one non-secret sign-in
// identifier. Unverified against every agy release: when the file is absent or
// has no active entry the account is unknown and never grouped.
func antigravityAccountID(home string) string {
	raw, err := os.ReadFile(filepath.Join(home, ".gemini", "google_accounts.json"))
	if err != nil {
		return ""
	}
	var file struct {
		Active string `json:"active"`
	}
	if json.Unmarshal(raw, &file) != nil {
		return ""
	}
	return strings.ToLower(strings.TrimSpace(file.Active))
}

// claudeAccountUUID reads only oauthAccount.accountUuid from a Claude config
// home's .claude.json. The default home (~/.claude) keeps its file next to it.
func claudeAccountUUID(home string) string {
	candidates := []string{filepath.Join(home, ".claude.json")}
	if filepath.Base(home) == ".claude" {
		candidates = append(candidates, filepath.Join(filepath.Dir(home), ".claude.json"))
	}
	for _, path := range candidates {
		raw, err := os.ReadFile(path)
		if err != nil {
			continue
		}
		var file struct {
			OAuthAccount struct {
				AccountUUID string `json:"accountUuid"`
				OrgUUID     string `json:"organizationUuid"`
			} `json:"oauthAccount"`
		}
		if json.Unmarshal(raw, &file) != nil {
			continue
		}
		if id := strings.TrimSpace(file.OAuthAccount.AccountUUID); id != "" {
			if org := strings.TrimSpace(file.OAuthAccount.OrgUUID); org != "" {
				id += "\x00org\x00" + org
			}
			return id
		}
	}
	return ""
}

// codexAccountID extracts only the account identifier from an auth.json. The
// decoded structs name just the fields needed, so tokens are not retained.
func codexAccountID(path string) string {
	raw, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	var file struct {
		Tokens struct {
			AccountID string `json:"account_id"`
			IDToken   string `json:"id_token"`
		} `json:"tokens"`
	}
	if json.Unmarshal(raw, &file) != nil {
		return ""
	}
	if id := strings.TrimSpace(file.Tokens.AccountID); id != "" {
		return id
	}
	return idTokenAccountID(file.Tokens.IDToken)
}

// idTokenAccountID reads the chatgpt_account_id claim from a JWT payload. The
// signature is not checked: this is a local comparison key, not authentication.
func idTokenAccountID(jwt string) string {
	parts := strings.Split(jwt, ".")
	if len(parts) < 2 {
		return ""
	}
	payload, err := base64.RawURLEncoding.DecodeString(strings.TrimRight(parts[1], "="))
	if err != nil {
		return ""
	}
	var claims struct {
		Auth struct {
			AccountID string `json:"chatgpt_account_id"`
		} `json:"https://api.openai.com/auth"`
	}
	if json.Unmarshal(payload, &claims) != nil {
		return ""
	}
	return strings.TrimSpace(claims.Auth.AccountID)
}

// SameAccountGroups lists, for one provider, the groups of two or more profiles
// (the default included) whose homes are signed in as the same account. Profiles
// with no available identifier are unknown and are never grouped.
func SameAccountGroups(agent string) ([]SameAccountGroup, error) {
	profiles, err := List(agent)
	if err != nil {
		return nil, err
	}
	// Inside a chat lane on a managed account the provider variable points
	// the DEFAULT profile at that account's own home. That is one directory
	// seen under two names, not two logins: grouping it made default borrow
	// the managed account's usage capture (2026-12-06, usage --fleet showed
	// default at share's 98% and reset) and filed a false duplicate step.
	homes := map[string]bool{}
	for _, p := range profiles {
		if !strings.EqualFold(p.Name, DefaultName) {
			homes[filepath.Clean(p.Home)] = true
		}
	}
	byFingerprint := map[string][]Profile{}
	for _, p := range profiles {
		if strings.EqualFold(p.Name, DefaultName) && homes[filepath.Clean(p.Home)] {
			continue
		}
		if fp, ok := Fingerprint(agent, p.Home); ok {
			byFingerprint[fp] = append(byFingerprint[fp], p)
		}
	}
	var out []SameAccountGroup
	for fp, members := range byFingerprint {
		if len(members) < 2 {
			continue
		}
		names := make([]string, 0, len(members))
		for _, m := range members {
			names = append(names, m.Name)
		}
		out = append(out, SameAccountGroup{
			Provider: strings.ToLower(agent), Accounts: names, Fingerprint: fp,
			OwnerStep: sameAccountOwnerStep(agent, members[len(members)-1].Name),
		})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Accounts[0] < out[j].Accounts[0] })
	return out, nil
}

// sameAccountOwnerStep is the one action that fixes a duplicate: sign one profile
// back in as the account it is meant to be. It is a command line, never a secret.
func sameAccountOwnerStep(agent, name string) string {
	cmd := "commandem model --agent " + strings.ToLower(agent) + " --sign-in"
	if !strings.EqualFold(name, DefaultName) {
		cmd += " --account " + name
	}
	return "Sign " + name + " in as its own account (" + cmd + "), or drop the duplicate profile, then rerun commandem usage --fleet --cached."
}
