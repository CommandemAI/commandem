package llm

import "testing"

func TestRoleRoutePrefer(t *testing.T) {
	old := resolveForRoute
	t.Cleanup(func() { resolveForRoute = old })
	available := true
	resolveForRoute = func(name string) (Provider, error) { return &fakeProvider{name: name, avail: available, cost: 2}, nil }
	for _, tc := range []struct{ prefer, want string }{{"gemini", "gemini"}, {"codex", "openai"}, {"claude", "claude"}} {
		p, _, err := Route(RoutePref{Prefer: tc.prefer, Quality: "low"})
		if err != nil || p.Name() != tc.want {
			t.Fatalf("%s: %v %v", tc.prefer, p, err)
		}
	}
	if _, _, err := Route(RoutePref{Prefer: "claude", Local: true}); err == nil {
		t.Fatal("preference bypassed local constraint")
	}
	if _, _, err := Route(RoutePref{Prefer: "claude", MaxCost: 1}); err == nil {
		t.Fatal("preference bypassed cost constraint")
	}
	available = false
	if _, _, err := Route(RoutePref{Prefer: "gemini"}); err == nil {
		t.Fatal("unavailable preference silently fell back")
	}
}
