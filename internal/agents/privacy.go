package agents

import "github.com/CommandemAI/commandem/internal/privacygate"

// privacyPreflight is the single agents-package path into the Data Use Gate.
// Callers place it immediately before provider process creation or, for a
// persistent chat, before writing each new user payload to that process.
func privacyPreflight(opts ChatOpts, provider, prompt string, opaqueWorkspace bool) error {
	_, err := privacygate.Check(privacygate.Request{
		Project:         opts.Project,
		WorkingDir:      opts.WorkingDir,
		Provider:        provider,
		Account:         opts.Account,
		Prompt:          prompt,
		Unattended:      opts.Unattended,
		Acknowledged:    opts.PrivacyAcknowledged,
		OpaqueWorkspace: opaqueWorkspace,
		PrivacyMode:     opts.PrivacyMode,
	})
	return err
}
