package agentcapabilities

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/llm"
	"github.com/CommandemAI/commandem/internal/providerparity"
)

// Every endpoint commandem probes by default has an entry, with the label it
// shows, and no entry exists for an endpoint it does not probe: a new default
// server cannot ship without a row.
func TestConfiguredServersCoverEveryDefaultEndpoint(t *testing.T) {
	servers := ConfiguredServers()
	if len(servers) == 0 {
		t.Fatal("the configured-server table is empty")
	}
	byEndpoint := map[string]ConfiguredServer{}
	for _, s := range servers {
		byEndpoint[s.Endpoint] = s
	}
	for _, ep := range llm.DefaultLocalEndpoints() {
		s, ok := byEndpoint[ep]
		if !ok {
			t.Errorf("default endpoint %s has no configured-server entry", ep)
			continue
		}
		if want := llm.LocalServerName(ep); s.Label != want {
			t.Errorf("%s: label %q, llm.LocalServerName says %q", ep, s.Label, want)
		}
		delete(byEndpoint, ep)
	}
	for ep := range byEndpoint {
		t.Errorf("entry for %s, an endpoint llm.DefaultLocalEndpoints does not probe", ep)
	}
}

// Grades are honest: only the known levels, documentation-only claims are
// never Supported, a fixture claim names a test that exists, and nothing is
// marked verified on a real server without that being recorded as live.
func TestConfiguredServerClaimsAreHonest(t *testing.T) {
	root := repoRoot(t)
	for _, s := range ConfiguredServers() {
		if s.LiveVerified {
			t.Errorf("%s: LiveVerified needs a recorded real-server run; none exists", s.Kind)
		}
		for _, c := range s.Claims {
			id := s.Kind + "/" + c.Feature
			if !knownLevel(c.Level) {
				t.Errorf("%s: unknown level %q", id, c.Level)
			}
			switch c.Basis {
			case Documentation:
				if c.Level == providerparity.Supported {
					t.Errorf("%s: a documentation-only claim cannot be Supported", id)
				}
			case Fixture:
				pkg, name, ok := strings.Cut(c.Test, ".Test")
				if !ok {
					t.Errorf("%s: fixture claim needs a <pkg>.TestName reference, got %q", id, c.Test)
					continue
				}
				name = "Test" + name
				found := false
				entries, _ := os.ReadDir(filepath.Join(root, pkg))
				re := regexp.MustCompile(`(?m)^func ` + name + `\(`)
				for _, e := range entries {
					if strings.HasSuffix(e.Name(), "_test.go") {
						if raw, err := os.ReadFile(filepath.Join(root, pkg, e.Name())); err == nil && re.Match(raw) {
							found = true
						}
					}
				}
				if !found {
					t.Errorf("%s: cited test %s does not exist in %s", id, name, pkg)
				}
			default:
				t.Errorf("%s: basis must be documentation or fixture, got %q", id, c.Basis)
			}
		}
	}
}

// The claims depend on specific source facts; if one disappears the row is
// stale and this fails until the table is re-graded.
func TestConfiguredServerAnchorsMatchLocalEngineSource(t *testing.T) {
	root := repoRoot(t)
	for _, a := range []struct{ file, want, why string }{
		{"internal/localchat/localchat.go", "`json:\"reasoning_content\"`", "reasoning_content field read (lm-studio, vllm, llama-cpp rows)"},
		{"internal/localchat/localchat.go", "`json:\"reasoning\"`", "reasoning field read (ollama row)"},
		{"internal/localchat/localchat.go", "usageReported = true", "usage reported only when the server sends it (usage_report rows)"},
		{"internal/localchat/qwen_tool_text.go", `family == "qwen3-coder"`, "text tool fallback model family (text_tool_fallback rows)"},
	} {
		raw, err := os.ReadFile(filepath.Join(root, a.file))
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(raw), a.want) {
			t.Errorf("%s no longer contains %s: %s is stale", a.file, a.want, a.why)
		}
	}
	// The model-scoped claim names the family the code special-cases.
	for _, s := range ConfiguredServers() {
		for _, c := range s.Claims {
			if c.Model != "" && c.Model != "qwen3-coder" {
				t.Errorf("%s/%s: model %q has no source anchor", s.Kind, c.Feature, c.Model)
			}
		}
	}
}

// The docs carry exactly the generated table, so a changed row cannot leave a
// stale page behind.
func TestConfiguredServerDocsCarryTheGeneratedTable(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join(repoRoot(t), "docs", "agent-capability-matrix.md"))
	if err != nil {
		t.Fatal(err)
	}
	doc := string(raw)
	i, j := strings.Index(doc, ConfiguredServersBegin), strings.Index(doc, ConfiguredServersEnd)
	if i < 0 || j < i {
		t.Fatalf("docs/agent-capability-matrix.md lacks the %q ... %q block", ConfiguredServersBegin, ConfiguredServersEnd)
	}
	got := strings.TrimSpace(doc[i+len(ConfiguredServersBegin) : j])
	if want := strings.TrimSpace(RenderConfiguredServers()); got != want {
		t.Fatalf("the docs table is stale; replace it with:\n%s", want)
	}
}
