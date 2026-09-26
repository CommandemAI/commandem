package llm

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/CommandemAI/commandem/internal/provider"
)

func TestProfileRouting(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	t.Setenv("COMMANDEM_LLM_PROFILE", "")
	t.Setenv("POLARIS_LLM_PROFILE", "")
	t.Setenv("PROFILE_KEY", "fixture-key")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Error(err)
		}
		if body["model"] != "tiny" || r.URL.Path != "/v1/chat/completions" || r.Header.Get("Authorization") != "Bearer fixture-key" {
			t.Error("profile transport did not use configured endpoint, model and credential")
		}
		w.Write([]byte(`{"choices":[{"message":{"content":"profile response"}}]}`))
	}))
	defer srv.Close()
	if err := provider.Save(provider.Profile{Name: "Fixture", Family: "openai-compatible", BaseURL: srv.URL + "/v1", CredentialRef: "PROFILE_KEY", DefaultModel: "tiny"}); err != nil {
		t.Fatal(err)
	}
	check := func(name string) {
		t.Helper()
		p, err := Resolve(name)
		if err != nil {
			t.Fatal(err)
		}
		if !p.Available() {
			t.Fatal("unavailable")
		}
		got, err := p.Query("hello", 8)
		if err != nil || got != "profile response" {
			t.Fatalf("query %q: %v", got, err)
		}
	}
	check("profile:Fixture")
	t.Setenv("POLARIS_LLM_PROFILE", "Fixture")
	check("local")
	if _, err := Resolve("profile:missing"); err == nil {
		t.Fatal("missing profile silently fell back")
	}
}

// Explicit profile selection must not inherit the legacy endpoint's readiness
// or zero-cost estimate. This regression check needs no socket or provider CLI.
func TestProfileConfiguredResolution(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	t.Setenv("COMMANDEM_LLM_PROFILE", "")
	t.Setenv("POLARIS_LLM_PROFILE", "missing")
	t.Setenv("COMMANDEM_LOCAL_LLM_URL", "")
	p := provider.Profile{Name: "Fixture", Family: "openai-compatible", BaseURL: "https://example.invalid/v1", DefaultModel: "tiny"}
	if err := provider.Save(p); err != nil {
		t.Fatal(err)
	}
	selected, err := ResolveConfigured("local", QueryOptions{Model: "profile:Fixture"})
	if err != nil {
		t.Fatal(err)
	}
	if !selected.Available() || selected.Name() != "profile:Fixture" || selected.CostPerMillionTokens() == 0 {
		t.Fatal("explicit profile inherited legacy local readiness or cost")
	}
	if _, err := ResolveConfigured("local", QueryOptions{Model: "profile:missing"}); err == nil {
		t.Fatal("missing profile accepted")
	}
	p.DefaultModel = ""
	if err := provider.Save(p); err != nil {
		t.Fatal(err)
	}
	t.Setenv("POLARIS_LLM_PROFILE", "Fixture")
	selected, err = ResolveConfigured("local", QueryOptions{Model: "override"})
	if err != nil || !selected.Available() {
		t.Fatalf("explicit model override unavailable: %v", err)
	}
	p.Family = "anthropic"
	if err := provider.Save(p); err != nil {
		t.Fatal(err)
	}
	if selected, err := Resolve("profile:Fixture"); err != nil || selected.Name() != "profile:Fixture" {
		t.Fatalf("Anthropic profile resolution = %v, %v", selected, err)
	}
}

func TestAPIProfileAgentRoutesMissionProviderAndPreservesName(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	t.Setenv("PROFILE_KEY", "fixture-key")
	requestedModel := ""
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Error(err)
		}
		requestedModel, _ = body["model"].(string)
		w.Write([]byte(`{"choices":[{"message":{"content":"mission response"}}]}`))
	}))
	defer srv.Close()
	if err := provider.Save(provider.Profile{Name: "TeamCase", Family: "openai-compatible",
		BaseURL: srv.URL + "/v1", CredentialRef: "PROFILE_KEY", DefaultModel: "default-model"}); err != nil {
		t.Fatal(err)
	}
	selected, err := ResolveConfigured("api:TeamCase", QueryOptions{Model: "mission-model", Project: "Fixture"})
	if err != nil || !selected.Available() || selected.Name() != "profile:TeamCase" {
		t.Fatalf("selected = %T %v, %v", selected, selected, err)
	}
	got, err := selected.Query("plan it", 12)
	if err != nil || got != "mission response" || requestedModel != "mission-model" {
		t.Fatalf("query = %q model=%q err=%v", got, requestedModel, err)
	}
	for _, opts := range []QueryOptions{{Effort: "high"}, {Thinking: "on"}, {Account: "other"}} {
		if _, err := ResolveConfigured("api:TeamCase", opts); err == nil {
			t.Fatalf("unsupported API profile override accepted: %+v", opts)
		}
	}
}
