package agentaccount

import (
	"errors"
	"regexp"
	"strings"

	"github.com/CommandemAI/commandem/internal/provider"
)

const CopilotTokenEnv = "COPILOT_GITHUB_TOKEN"

var copilotTokenPattern = regexp.MustCompile(`^github_pat_[A-Za-z0-9_]{1,512}$`)

// CopilotToken reads a named account's token from Commandem's own Keychain
// service. Never fall back to the ambient Copilot login for a named account.
func CopilotToken(account string) (string, error) {
	if !validName.MatchString(account) || strings.EqualFold(account, DefaultName) {
		return "", errors.New("a named Copilot account is required")
	}
	token, err := provider.Credential(provider.Profile{CredentialRef: "keychain:copilot-account." + strings.ToLower(account)})
	if err != nil || !copilotTokenPattern.MatchString(token) {
		return "", errors.New("This Copilot account needs a token. Paste a GitHub fine-grained token in Account and sign-in.")
	}
	return token, nil
}
