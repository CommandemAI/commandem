package agents

import (
	"errors"
	"fmt"
	"regexp"
	"strings"

	"github.com/CommandemAI/commandem/internal/agentaccount"
)

// AuthFailureNotice is a content-free final-owner outcome, never provider output.
// Unknown attribution is explicit; this notice never starts login or changes homes.
type AuthFailureNotice struct {
	Agent   string `json:"agent"`
	Profile string `json:"profile,omitempty"`
	Source  string `json:"source"`
	Binding string `json:"binding"`
	Reason  string `json:"reason"`
}

// OnAuthFailureNotice supersedes the legacy callback when installed. Exactly one
// sink receives an outcome. Library users retain the legacy callback unchanged.
var OnAuthFailureNotice func(AuthFailureNotice)

var authProfileName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,47}$`)

func authFailureNotice(agent, profile, source, home string) AuthFailureNotice {
	n := AuthFailureNotice{Agent: agent, Source: "unknown", Binding: "unknown", Reason: "authentication_failed"}
	switch source {
	case "flag", "role", "stored", "env", "default", "registry_home":
	default:
		return n
	}
	if !authProfileName.MatchString(profile) || profile == "env" {
		return n
	}
	// An inherited root may be a proven named registry profile. This changes
	// only attribution, never ChatOpts.Account or the spawn selection.
	if source == "env" && profile == "default" && home != "" {
		profiles, err := agentaccount.List(agent)
		if err != nil {
			return n
		}
		matches := 0
		for _, candidate := range profiles {
			if candidate.Name != "default" && candidate.Home == home {
				n.Profile = candidate.Name
				matches++
			}
		}
		if matches == 1 {
			n.Source = "env"
			n.Binding = "registry_home"
			return n
		}
		n.Profile = ""
		return n
	}
	p, err := agentaccount.Resolve(agent, profile)
	if err != nil {
		return n
	}
	// Resolve(default) reflects inherited overrides; those are not proof that the
	// default identity owns the selected credentials. Never assign that remedy.
	if profile == "default" {
		provider, err := agentaccount.ProviderFor(agent)
		if err != nil || home != "" || p.RuntimeHome(provider.Name) != "" || (source != "default" && source != "flag" && source != "role" && source != "stored") {
			return n
		}
	} else if home == "" || home != p.Home {
		return n
	}
	n.Profile, n.Source = p.Name, source
	n.Binding = "registry_home"
	if p.Name == "default" {
		n.Binding = "native_default"
	}
	if source == "registry_home" {
		n.Source = "unknown"
	}
	return n
}

func (n AuthFailureNotice) Remedy() string {
	if n.Agent == "claude" && strings.Contains(SignInFix("claude"), "setup-token") {
		return SignInFix("claude")
	}
	if n.Reason == "oauth_client_unsupported" {
		return "the provider rejected this OAuth client; verify supported provider authentication before retrying (repeating sign-in is not a proven fix)"
	}
	if n.Profile == "" {
		return "affected account unknown; inspect the selected provider account and sign in to that account before retrying"
	}
	return fmt.Sprintf("run `commandem model --agent %s --account %s --sign-in`, then retry", n.Agent, n.Profile)
}

func emitFinalAuthFailure(agent string, opts ChatOpts, detail string) *AuthFailureNotice {
	if agent != "claude" && agent != "codex" && agent != "gemini" {
		return nil
	}
	text := strings.ToLower(detail)
	// Quota/capacity diagnostics and normal transport failures are separate states.
	if IsCapacityError(detail) || strings.Contains(text, "quota") || strings.Contains(text, "rate limit") {
		return nil
	}
	unsupported := agent == "gemini" && (strings.Contains(text, "unauthorized_client") || strings.Contains(text, "invalid_client") || strings.Contains(text, "unsupported_client") || strings.Contains(text, "unsupported client"))
	if !IsAuthFailure(detail) && !(agent == "gemini" && (strings.Contains(text, "authentication required") || strings.Contains(text, "api key is missing"))) && !unsupported {
		return nil
	}
	n := authFailureNotice(agent, opts.Account, opts.AccountSource, opts.AgentHome)
	if unsupported {
		n.Reason = "oauth_client_unsupported"
	}
	if OnAuthFailureNotice != nil {
		OnAuthFailureNotice(n)
	} else if OnAuthFailure != nil {
		OnAuthFailure(agent, detail)
	}
	return &n
}

// providerFinalFailure marks only a diagnostic read from a successfully started
// provider. Error and Unwrap retain the prior returned diagnostic/cause; local
// preflight, admission, receipt, Start and scanner failures never acquire proof.
type providerFinalFailure struct {
	cause  error
	detail string
}

func (e *providerFinalFailure) Error() string { return e.cause.Error() }
func (e *providerFinalFailure) Unwrap() error { return e.cause }
func nativeProviderFailure(cause error, detail string) error {
	return &providerFinalFailure{cause: cause, detail: detail}
}

func finalProviderDiagnostic(err error) string {
	if err == nil {
		return ""
	}
	var admitted *codexTurnAdmissionFailure
	if errors.As(err, &admitted) {
		switch admitted.state {
		case codexTurnAdmitted:
			// Constructed only at matched thread/turn completion with a native Error.
			return admitted.cause.Error()
		case codexTurnRejected:
			var rejected *codexRPCRejection
			if errors.As(admitted.cause, &rejected) {
				return rejected.message
			}
		}
		return ""
	}
	var native *providerFinalFailure
	if errors.As(err, &native) {
		return native.detail
	}
	var rejected *codexRPCRejection
	if errors.As(err, &rejected) {
		return rejected.message
	}
	return ""
}
