package policy

import (
	"os"
	"testing"
)

// Mission m-7d8da19f task 4: the owner's Claude chat fallback model, read from
// the global policy.toml ([claude_chat] fallback_model). Default off.
func TestClaudeChatFallbackModel(t *testing.T) {
	cases := []struct {
		name, body, want string
		note             bool
	}{
		{"missing file is off", "", "", false},
		{"unset is off", "[claude_chat]\n", "", false},
		{"alias", "[claude_chat]\nfallback_model = \"sonnet\"\n", "sonnet", false},
		{"list is kept for claude to try in order", "[claude_chat]\nfallback_model = \"sonnet, haiku\"\n", "sonnet,haiku", false},
		{"unsafe value is refused and noted", "[claude_chat]\nfallback_model = \"sonnet --dangerously-skip-permissions\"\n", "", true},
		{"invalid toml is off and noted", "[claude_chat\n", "", true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Setenv("COMMANDEM_SUPPORT_DIR", t.TempDir())
			if c.body != "" {
				if err := os.WriteFile(GlobalPath(), []byte(c.body), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			got, note := ClaudeChatFallbackModel()
			if got != c.want || (note != "") != c.note {
				t.Fatalf("got %q note %q, want %q note=%t", got, note, c.want, c.note)
			}
		})
	}
}
