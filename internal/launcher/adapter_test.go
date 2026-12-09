package launcher

import (
	"sort"
	"testing"

	"github.com/CommandemAI/commandem/internal/agents"
)

type stubAdapter struct{ name string }

func (s stubAdapter) Name() string { return s.name }
func (s stubAdapter) LaunchArgs(*Floor, agents.ChatOpts) ([]string, []string, error) {
	return nil, nil, nil
}
func (s stubAdapter) Bridge() ApprovalBridge                      { return nil }
func (s stubAdapter) StateDirs() []StateDir                       { return nil }
func (s stubAdapter) ProtectedFiles() []string                    { return nil }
func (s stubAdapter) Credentials() []string                       { return nil }
func (s stubAdapter) ModelHosts() []string                        { return nil }
func (s stubAdapter) NativeSandboxOff() string                    { return "" }
func (s stubAdapter) Disclosure(*Floor, agents.ChatOpts) []string { return nil }

var _ EngineAdapter = stubAdapter{}

func TestRegistry(t *testing.T) {
	Register(stubAdapter{"zz-test"})
	if a, ok := Lookup("zz-test"); !ok || a.Name() != "zz-test" {
		t.Fatalf("lookup failed: %v %v", a, ok)
	}
	if _, ok := Lookup("nope"); ok {
		t.Fatal("unknown engine found")
	}
	names := Names()
	if !sort.StringsAreSorted(names) {
		t.Fatalf("unsorted: %v", names)
	}
	found := false
	for _, n := range names {
		found = found || n == "zz-test"
	}
	if !found {
		t.Fatalf("names missing: %v", names)
	}
}
