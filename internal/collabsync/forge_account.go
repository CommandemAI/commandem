package collabsync

import (
	"context"
	"errors"
	"os"
	"regexp"
	"strings"
)

// NewAccountGHRunner resolves one stored github.com account without changing
// gh's active account. Credentials remain in process memory; every request is
// made with the same credential after verifying the provider's /user identity.
// Profile is a connection label, not a claim of isolated GH_CONFIG_DIR routing.
func NewAccountGHRunner(ctx context.Context, login string) (GHRunner, error) {
	return accountGHRunnerWithExecutor(ctx, login, func(ctx context.Context, command GHCommand, environment []string) (GHResult, error) {
		return (ExecGHRunner{environment: environment}).Run(ctx, command)
	}, os.Environ())
}

type ghAccountExecutor func(context.Context, GHCommand, []string) (GHResult, error)

type accountGHRunner struct {
	execute     ghAccountExecutor
	environment []string
}

var githubAccountLogin = regexp.MustCompile(`^[A-Za-z0-9](?:[A-Za-z0-9-]{0,37}[A-Za-z0-9])?$`)

func accountGHRunnerWithExecutor(ctx context.Context, login string, execute ghAccountExecutor, inherited []string) (GHRunner, error) {
	if !githubAccountLogin.MatchString(login) || strings.Contains(login, "--") {
		return nil, errors.New("the reviewed GitHub account must be a login, not an email or credential")
	}
	environment := githubAccountEnvironment(inherited)
	credential, err := execute(ctx, GHCommand{Args: []string{"auth", "token", "--hostname", "github.com", "--user", login}}, environment)
	if err != nil || credential.ExitCode != 0 {
		return nil, errors.New("stored credentials for the reviewed GitHub account are unavailable; sign in with gh auth login")
	}
	token := strings.TrimSpace(string(credential.Stdout))
	if token == "" || strings.ContainsAny(token, "\r\n\t ") {
		return nil, errors.New("the reviewed GitHub account returned an invalid credential")
	}
	environment = append(environment, "GH_TOKEN="+token)
	identity, err := execute(ctx, GHCommand{Args: []string{"api", "--hostname", "github.com", "--method", "GET", "user", "--jq", ".login"}}, environment)
	if err != nil || identity.ExitCode != 0 {
		return nil, errors.New("the reviewed GitHub account could not be verified")
	}
	if !strings.EqualFold(strings.TrimSpace(string(identity.Stdout)), login) {
		return nil, errors.New("the resolved GitHub credential does not belong to the reviewed account")
	}
	return &accountGHRunner{execute: execute, environment: environment}, nil
}

func (r *accountGHRunner) Run(ctx context.Context, command GHCommand) (GHResult, error) {
	if len(command.Args) == 0 || command.Args[0] != "api" {
		return GHResult{}, errors.New("the account-bound GitHub runner accepts API requests only")
	}
	for _, arg := range command.Args[1:] {
		if strings.HasPrefix(arg, "--hostname") || strings.HasPrefix(arg, "-H") || strings.HasPrefix(arg, "--header") {
			return GHResult{}, errors.New("the account-bound GitHub runner does not accept host or header overrides")
		}
	}
	if len(command.Args) < 2 {
		return GHResult{}, errors.New("a GitHub API request is required")
	}
	// The adapter supplies only repository-relative endpoints. Absolute URLs
	// could otherwise send the pinned credential to a different server.
	for _, arg := range command.Args[1:] {
		if strings.Contains(arg, "://") || strings.HasPrefix(arg, "//") {
			return GHResult{}, errors.New("the account-bound GitHub runner refuses absolute API endpoints")
		}
	}
	command.Args = append([]string{"api", "--hostname", "github.com"}, command.Args[1:]...)
	return r.execute(ctx, command, r.environment)
}

func githubAccountEnvironment(inherited []string) []string {
	environment := make([]string, 0, len(inherited)+2)
	for _, item := range inherited {
		key, _, _ := strings.Cut(item, "=")
		switch key {
		case "GH_TOKEN", "GITHUB_TOKEN", "GH_ENTERPRISE_TOKEN", "GITHUB_ENTERPRISE_TOKEN", "GH_HOST", "GH_PROMPT_DISABLED", "GH_DEBUG", "DEBUG":
			continue
		}
		environment = append(environment, item)
	}
	return append(environment, "GH_HOST=github.com", "GH_PROMPT_DISABLED=1")
}
