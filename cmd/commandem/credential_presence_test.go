package main

import (
	"context"
	"errors"
	"testing"

	"github.com/CommandemAI/commandem/internal/credentialroute"
)

func TestCredentialAddPresenceRefusesWhenHelperSelfCheckFails(t *testing.T) {
	opGateFixtureEnv(t)
	old := presenceAvailable
	defer func() { presenceAvailable = old }()
	presenceAvailable = func(context.Context) error { return errors.New("presence_helper_unavailable") }
	code, _ := execVerb(t, "provider", "credential-add", "vault", "--credential-ref", "keychain:vault", "--presence", "required", "--json")
	if code == 0 {
		t.Fatal("presence route saved although the helper self-check failed")
	}
	if routes, err := credentialroute.Default().List(); err != nil || len(routes) != 0 {
		t.Fatalf("a refused add left state behind: %v %v", routes, err)
	}
	if code, _ := execVerb(t, "provider", "credential-add", "plain", "--credential-ref", "keychain:plain", "--json"); code != 0 {
		t.Fatal("a plain route must not depend on the helper")
	}
	presenceAvailable = func(context.Context) error { return nil }
	if code, _ := execVerb(t, "provider", "credential-add", "vault", "--credential-ref", "keychain:vault", "--presence", "required", "--json"); code != 0 {
		t.Fatal("presence route refused although the helper self-check passed")
	}
}
