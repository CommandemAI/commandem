package main

import (
	"context"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/CommandemAI/commandem/internal/credentialroute"
	"github.com/CommandemAI/commandem/internal/provider"
	"github.com/CommandemAI/commandem/internal/registry"
)

var geminiKeyEnv = [...]string{"GEMINI_API_KEY", "GOOGLE_AI_STUDIO_API_KEY", "GEMINI_ENTERPRISE_AGENT_PLATFORM_API_KEY"}

type fleetUsageJSON struct {
	fleetUsageReport
	GeminiKeyConfigured bool `json:"gemini_key_configured"`
}

func fleetUsageWire(ctx context.Context, report fleetUsageReport) fleetUsageJSON {
	return fleetUsageJSON{fleetUsageReport: report, GeminiKeyConfigured: geminiKeyConfigured(ctx)}
}

var geminiKeychainItemPresent = provider.KeychainItemPresent

// geminiKeyConfigured reports configuration, not provider authentication.
// Do not fetch credential values or make provider/vault network requests here.
func geminiKeyConfigured(ctx context.Context) bool {
	for _, name := range geminiKeyEnv {
		if os.Getenv(name) != "" {
			return true
		}
	}

	ctx, cancel := context.WithTimeout(ctx, time.Second)
	defer cancel()
	profiles, _ := provider.Load()
	for _, p := range profiles {
		if p.Family != "gemini" {
			continue
		}
		if item, ok := strings.CutPrefix(p.CredentialRef, "keychain:"); ok {
			if geminiKeychainItemPresent(ctx, item) {
				return true
			}
		} else if p.CredentialRef != "" && os.Getenv(p.CredentialRef) != "" {
			return true
		}
	}

	routes := credentialroute.Default()
	registered, err := routes.List()
	if err != nil || len(registered) == 0 {
		return false
	}
	byName := make(map[string]credentialroute.Route, len(registered))
	for _, route := range registered {
		byName[route.Name] = route
	}
	projects, _, _ := registry.LoadFromCollect(registry.Dir())
	for _, project := range projects {
		specs, err := credentialroute.ParseEnvList(project.Credentials.Env)
		if err != nil {
			continue
		}
		for _, spec := range specs {
			route, ok := byName[spec.Name]
			if !ok || !slices.Contains(geminiKeyEnv[:], spec.Env) || !routes.HasConfiguredGrant(route, credentialroute.Request{
				Project: project.Name, Root: project.WorkingDir, Agent: "gemini",
			}) {
				continue
			}
			if item, ok := strings.CutPrefix(route.Reference, "keychain:"); !ok || geminiKeychainItemPresent(ctx, item) {
				return true
			}
		}
	}
	return false
}
