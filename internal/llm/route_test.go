package llm

import "testing"

// These lock the LOCAL-first routing contract that `commandem commit` / `testgap`
// rely on. They only assert the deterministically-controllable paths (local
// availability is a pure env check), not the cloud fallbacks (claude's
// availability is a PATH lookup, machine-dependent).

func TestRouteLocalRequiredButUnconfigured(t *testing.T) {
	t.Setenv("COMMANDEM_LOCAL_LLM_URL", "")
	if _, _, err := Route(RoutePref{Local: true}); err == nil {
		t.Error("Local-required routing must error when no local URL is configured")
	}
}

func TestRouteLocalRequiredConfigured(t *testing.T) {
	t.Setenv("COMMANDEM_LOCAL_LLM_URL", "http://localhost:11434/v1")
	p, _, err := Route(RoutePref{Local: true})
	if err != nil {
		t.Fatalf("Local-required routing errored with a local URL set: %v", err)
	}
	if p.Name() != "local" {
		t.Errorf("Local-required routing chose %q, want local", p.Name())
	}
}

// Cost-first ordering (Quality "low") puts local first, so a configured local
// model is always chosen ahead of any cloud provider -- the local-first default.
func TestRouteCostFirstPrefersLocal(t *testing.T) {
	t.Setenv("COMMANDEM_LOCAL_LLM_URL", "http://localhost:11434/v1")
	p, why, err := Route(RoutePref{Quality: "low"})
	if err != nil {
		t.Fatalf("cost-first routing errored: %v", err)
	}
	if p.Name() != "local" {
		t.Errorf("cost-first with local configured chose %q, want local (%s)", p.Name(), why)
	}
}
