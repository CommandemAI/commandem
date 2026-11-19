package main

import (
	"testing"

	"github.com/CommandemAI/commandem/internal/registry"
)

func TestResolveEnvironment_NoneDeclared(t *testing.T) {
	cfg := registry.ProjectConfig{Name: "P", DeployCommand: "echo ship", HealthURL: "https://x"}

	// Bare deploy (no --env) resolves to the implicit production synthesis.
	env, err := resolveEnvironment(cfg, "")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if env.Name != "production" || env.DeployCommand != "echo ship" || env.HealthURL != "https://x" {
		t.Errorf("implicit env = %#v", env)
	}

	// --env production is an accepted no-op alias.
	if env, err := resolveEnvironment(cfg, "production"); err != nil || env.DeployCommand != "echo ship" {
		t.Errorf("--env production: env=%#v err=%v", env, err)
	}

	// Any OTHER --env name on a project with none declared is refused.
	if _, err := resolveEnvironment(cfg, "staging"); err == nil {
		t.Error("expected an error for --env staging on a project with no declared environments")
	}
}

func TestResolveEnvironment_Declared(t *testing.T) {
	cfg := registry.ProjectConfig{Name: "P", Environments: []registry.Environment{
		{Name: "staging", DeployCommand: "echo staging"},
		{Name: "production", DeployCommand: "echo prod"},
	}}

	// OWNER DECISION 2026-10-28: bare deploy (no --env) REFUSES once any
	// environment is declared -- there is no implicit default.
	if _, err := resolveEnvironment(cfg, ""); err == nil {
		t.Error("expected bare deploy (no --env) to refuse once environments are declared")
	}

	env, err := resolveEnvironment(cfg, "staging")
	if err != nil || env.DeployCommand != "echo staging" {
		t.Errorf("--env staging: env=%#v err=%v", env, err)
	}
	// Case-insensitive match.
	if env, err := resolveEnvironment(cfg, "STAGING"); err != nil || env.Name != "staging" {
		t.Errorf("--env STAGING: env=%#v err=%v", env, err)
	}
	if _, err := resolveEnvironment(cfg, "nonexistent"); err == nil {
		t.Error("expected an error for an unknown --env name")
	}
}

func TestResolveNamedEnvironment(t *testing.T) {
	none := registry.ProjectConfig{Name: "P"}
	if _, err := resolveNamedEnvironment(none, "staging"); err == nil {
		t.Error("expected an error: nothing to promote between on a project with no declared environments")
	}

	cfg := registry.ProjectConfig{Name: "P", Environments: []registry.Environment{
		{Name: "staging"}, {Name: "production"},
	}}
	if _, err := resolveNamedEnvironment(cfg, "staging"); err != nil {
		t.Errorf("unexpected error: %v", err)
	}
	if _, err := resolveNamedEnvironment(cfg, "qa"); err == nil {
		t.Error("expected an error for an unknown environment name")
	}
}

func TestShortSHA(t *testing.T) {
	if got := shortSHA("abcdef1234567890"); got != "abcdef1" {
		t.Errorf("shortSHA = %q, want abcdef1", got)
	}
	if got := shortSHA("abc"); got != "abc" {
		t.Errorf("shortSHA of a short string should be unchanged: %q", got)
	}
}
