package collabsync

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"
)

func ghEnvironmentValue(environment []string, key string) string {
	for _, item := range environment {
		name, value, _ := strings.Cut(item, "=")
		if name == key {
			return value
		}
	}
	return ""
}

func TestAccountGHRunnerPinsReviewedAccountWithoutAmbientOverrides(t *testing.T) {
	var calls []GHCommand
	execute := func(_ context.Context, command GHCommand, environment []string) (GHResult, error) {
		calls = append(calls, command)
		if ghEnvironmentValue(environment, "GH_HOST") != "github.com" || ghEnvironmentValue(environment, "GH_PROMPT_DISABLED") != "1" {
			t.Fatal("host or noninteractive setting not pinned")
		}
		for _, key := range []string{"GITHUB_TOKEN", "GH_ENTERPRISE_TOKEN", "GITHUB_ENTERPRISE_TOKEN", "GH_DEBUG", "DEBUG"} {
			if ghEnvironmentValue(environment, key) != "" {
				t.Fatalf("ambient %s survived", key)
			}
		}
		if ghEnvironmentValue(environment, "GH_CONFIG_DIR") != "/fixture/config" {
			t.Fatal("stored-account configuration was not retained")
		}
		if len(calls) == 1 {
			if ghEnvironmentValue(environment, "GH_TOKEN") != "" || !reflect.DeepEqual(command.Args, []string{"auth", "token", "--hostname", "github.com", "--user", "reviewed-login"}) {
				t.Fatal("credential lookup did not target the reviewed stored login")
			}
			return GHResult{Stdout: []byte("fixture-credential\n")}, nil
		}
		if ghEnvironmentValue(environment, "GH_TOKEN") != "fixture-credential" {
			t.Fatal("verified credential was not pinned")
		}
		if len(calls) == 2 {
			if !reflect.DeepEqual(command.Args, []string{"api", "--hostname", "github.com", "--method", "GET", "user", "--jq", ".login"}) {
				t.Fatal("credential identity was not verified before delivery")
			}
			return GHResult{Stdout: []byte("Reviewed-Login\n")}, nil
		}
		if !reflect.DeepEqual(command.Args, []string{"api", "--hostname", "github.com", "--method", "POST", "repos/fixture/project/issues/1/comments", "--input", "-"}) || string(command.Stdin) != "fixture body" {
			t.Fatal("delivery command or stdin changed")
		}
		return GHResult{Stdout: []byte(`{"id":17}`)}, nil
	}
	inherited := []string{"GH_TOKEN=ambient", "GITHUB_TOKEN=ambient", "GH_ENTERPRISE_TOKEN=ambient", "GITHUB_ENTERPRISE_TOKEN=ambient", "GH_HOST=other.example", "GH_PROMPT_DISABLED=0", "GH_DEBUG=api", "DEBUG=1", "GH_CONFIG_DIR=/fixture/config"}
	runner, err := accountGHRunnerWithExecutor(context.Background(), "reviewed-login", execute, inherited)
	if err != nil {
		t.Fatal(err)
	}
	// Simulate an active-account/environment change between preview and sends.
	inherited[0] = "GH_TOKEN=another-account"
	for range 2 {
		_, err := runner.Run(context.Background(), GHCommand{Args: []string{"api", "--method", "POST", "repos/fixture/project/issues/1/comments", "--input", "-"}, Stdin: []byte("fixture body")})
		if err != nil {
			t.Fatal(err)
		}
	}
	if len(calls) != 4 {
		t.Fatalf("calls = %d, want two auth checks and two pinned deliveries", len(calls))
	}
}

func TestAccountGHRunnerRejectsUnverifiedCredentialsWithoutLeakingOutput(t *testing.T) {
	for _, tc := range []struct {
		name        string
		token       GHResult
		tokenErr    error
		identity    GHResult
		identityErr error
		calls       int
	}{
		{name: "unavailable", token: GHResult{ExitCode: 1, Stderr: []byte("fixture-secret")}, calls: 1},
		{name: "token process error", tokenErr: errors.New("fixture-secret"), calls: 1},
		{name: "blank", calls: 1},
		{name: "malformed", token: GHResult{Stdout: []byte("fixture-secret\nextra")}, calls: 1},
		{name: "wrong identity", token: GHResult{Stdout: []byte("fixture-secret")}, identity: GHResult{Stdout: []byte("other-login")}, calls: 2},
		{name: "identity failure", token: GHResult{Stdout: []byte("fixture-secret")}, identity: GHResult{ExitCode: 1, Stderr: []byte("fixture-secret")}, calls: 2},
		{name: "identity process error", token: GHResult{Stdout: []byte("fixture-secret")}, identityErr: errors.New("fixture-secret"), calls: 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			calls := 0
			runner, err := accountGHRunnerWithExecutor(context.Background(), "reviewed-login", func(context.Context, GHCommand, []string) (GHResult, error) {
				calls++
				if calls == 1 {
					return tc.token, tc.tokenErr
				}
				return tc.identity, tc.identityErr
			}, nil)
			if err == nil || runner != nil || calls != tc.calls {
				t.Fatalf("runner created or incorrect auth-call count: err=%v calls=%d", err, calls)
			}
			if strings.Contains(err.Error(), "fixture-secret") || strings.Contains(err.Error(), "other-login") {
				t.Fatal("provider credential/output escaped through the error")
			}
		})
	}
}

func TestAccountGHRunnerRejectsInvalidLoginsBeforeInvokingGH(t *testing.T) {
	for _, login := range []string{"", "name@example.invalid", "-leading", "trailing-", "two--hyphens", "space name", strings.Repeat("a", 40)} {
		_, err := accountGHRunnerWithExecutor(context.Background(), login, func(context.Context, GHCommand, []string) (GHResult, error) {
			t.Fatal("invalid login invoked gh")
			return GHResult{}, nil
		}, nil)
		if err == nil {
			t.Fatalf("invalid login %q accepted", login)
		}
	}
}

func TestAccountGHRunnerRejectsCredentialAndHostOverrides(t *testing.T) {
	runner := &accountGHRunner{execute: func(context.Context, GHCommand, []string) (GHResult, error) {
		t.Fatal("unsafe command invoked gh")
		return GHResult{}, nil
	}}
	for _, args := range [][]string{
		nil, {"auth", "switch"}, {"api"},
		{"api", "--hostname", "other.example", "user"},
		{"api", "--hostname=other.example", "user"},
		{"api", "-H", "Authorization: fixture", "user"},
		{"api", "-HAuthorization:fixture", "user"},
		{"api", "--header=Authorization:fixture", "user"},
		{"api", "https://other.example/user"},
		{"api", "//other.example/user"},
	} {
		if _, err := runner.Run(context.Background(), GHCommand{Args: args}); err == nil {
			t.Fatalf("unsafe args accepted: %v", args)
		}
	}
}
