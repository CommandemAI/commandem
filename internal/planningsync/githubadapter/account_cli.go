package githubadapter

import (
	"context"
	"errors"
	"strings"

	"github.com/CommandemAI/commandem/internal/collabsync"
)

// NewAccountGHCLI uses one verified stored github.com login for all discovery
// queries without changing gh's active account. It grants no write evidence.
func NewAccountGHCLI(ctx context.Context, login string) (Runner, error) {
	runner, err := collabsync.NewAccountGHRunner(ctx, login)
	if err != nil {
		return nil, err
	}
	return accountGHCLI{runner: runner, login: login}, nil
}

type accountGHCLI struct {
	runner collabsync.GHRunner
	login  string
}

func (r accountGHCLI) verifiedGitHubLogin() string { return r.login }

func (r accountGHCLI) Run(ctx context.Context, args ...string) ([]byte, error) {
	if !accountDiscoveryQuery(args) {
		return nil, errors.New("account-bound GitHub discovery accepts known read queries only")
	}
	result, err := r.runner.Run(ctx, collabsync.GHCommand{Args: args})
	if err != nil || result.ExitCode != 0 {
		return nil, errors.New("account-bound GitHub capability query failed")
	}
	return result.Stdout, nil
}

// Constrain the discovery facade to the exact read shapes it implements. A
// GraphQL HTTP POST is allowed only for our fixed repository query, not for an
// arbitrary mutation supplied through the generic Runner interface.
func accountDiscoveryQuery(args []string) bool {
	if len(args) < 2 || args[0] != "api" {
		return false
	}
	if len(args) == 4 && args[1] == "user" && args[2] == "--jq" && args[3] == ".login" {
		return true
	}
	if len(args) == 8 && args[1] == "graphql" && args[2] == "-F" && args[4] == "-F" && args[6] == "-f" && args[7] == "query="+projectQuery {
		owner, ownerOK := strings.CutPrefix(args[3], "owner=")
		name, nameOK := strings.CutPrefix(args[5], "name=")
		return ownerOK && nameOK && validGitHubPathPart(owner) && validGitHubPathPart(name)
	}
	const suffix = "/milestones?state=all&per_page=100"
	if len(args) == 2 && strings.HasPrefix(args[1], "repos/") && strings.HasSuffix(args[1], suffix) {
		repository := strings.TrimSuffix(strings.TrimPrefix(args[1], "repos/"), suffix)
		owner, name, err := splitRepository(repository)
		return err == nil && validGitHubPathPart(owner) && validGitHubPathPart(name)
	}
	return false
}
