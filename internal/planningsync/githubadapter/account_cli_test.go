package githubadapter

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/collabsync"
)

type accountDiscoveryGH struct {
	result collabsync.GHResult
	err    error
	calls  int
}

func (f *accountDiscoveryGH) Run(context.Context, collabsync.GHCommand) (collabsync.GHResult, error) {
	f.calls++
	return f.result, f.err
}

func TestAccountDiscoveryFacadeRefusesWritesAndArbitraryQueriesBeforeGH(t *testing.T) {
	gh := &accountDiscoveryGH{}
	runner := accountGHCLI{runner: gh, login: "fixture-bot"}
	for _, args := range [][]string{
		nil, {"auth", "switch"},
		{"api", "--method", "PATCH", "repos/owner/private/issues/1", "--input", "-"},
		{"api", "graphql", "-f", "query=mutation{deleteIssue}"},
		{"api", "graphql", "-F", "owner=owner", "-F", "name=private", "-f", "query=mutation{}"},
		{"api", "user", "--jq", ".login", "--hostname", "other.example"},
		{"api", "https://other.example/user"},
	} {
		if _, err := runner.Run(context.Background(), args...); err == nil {
			t.Fatalf("unsafe query accepted: %v", args)
		}
	}
	if gh.calls != 0 {
		t.Fatal("unsupported or mutable query reached gh")
	}
}

func TestAccountDiscoveryRequiresThePinnedIdentityBeforeRepositoryReads(t *testing.T) {
	gh := &accountDiscoveryGH{result: collabsync.GHResult{Stdout: []byte("other-login")}}
	_, err := Discover(context.Background(), accountGHCLI{runner: gh, login: "fixture-bot"}, "owner/private", "work-account", "release")
	if err == nil || gh.calls != 1 || !strings.Contains(err.Error(), "selected stored account") {
		t.Fatalf("mismatch: calls=%d err=%v", gh.calls, err)
	}
	if strings.Contains(err.Error(), "other-login") {
		t.Fatal("provider identity output escaped through error")
	}
}

func TestAccountDiscoveryQueryFailureDoesNotEchoProviderOutput(t *testing.T) {
	for _, tc := range []accountDiscoveryGH{
		{result: collabsync.GHResult{ExitCode: 1, Stderr: []byte("fixture-private-output")}},
		{err: errors.New("fixture-private-output")},
	} {
		runner := accountGHCLI{runner: &tc, login: "fixture-bot"}
		_, err := runner.Run(context.Background(), "api", "user", "--jq", ".login")
		if err == nil || strings.Contains(err.Error(), "fixture-private-output") {
			t.Fatalf("unsafe query failure: %v", err)
		}
	}
}
