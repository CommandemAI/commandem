package llm

import (
	"context"
	"fmt"
	"os"

	"github.com/CommandemAI/commandem/internal/provider"
)

func profileEnv() string {
	if name := os.Getenv("COMMANDEM_LLM_PROFILE"); name != "" {
		return name
	}
	return os.Getenv("POLARIS_LLM_PROFILE")
}

type profileProvider struct{ profile provider.Profile }

func resolveProfile(name string) (Provider, error) {
	p, err := provider.Get(name)
	if err != nil {
		return nil, err
	}
	if p.Family != "openai-compatible" {
		return nil, fmt.Errorf("profile %q: only openai-compatible is supported by the local adapter", name)
	}
	return profileProvider{p}, nil
}
func (p profileProvider) Name() string { return "profile:" + p.profile.Name }
func (p profileProvider) Available() bool {
	_, err := provider.Credential(p.profile)
	return err == nil && p.profile.DefaultModel != ""
}

// Profiles may point at paid APIs; use the existing OpenAI estimate rather
// than claiming the zero cost of the legacy local-only endpoint.
func (p profileProvider) CostPerMillionTokens() float64 {
	return openaiProvider{}.CostPerMillionTokens()
}
func (p profileProvider) Query(prompt string, maxTokens int) (string, error) {
	return provider.Complete(context.Background(), p.profile, prompt, maxTokens)
}
