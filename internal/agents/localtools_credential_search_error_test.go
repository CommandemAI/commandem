package agents

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/localchat"
)

// A failing rg can print valid matches before reporting an unreadable path.
// These are synthetic payloads from an owned fake executable, not credentials
// or a provider. The real handleLocalTool -> prepare -> localSearch path must
// not deliver credential-shaped file contents even when the result is an error.
func TestLocalCredentialSearchErrorWithholdsPartialHits(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("requires the POSIX shell and TERM signal fixture")
	}
	const sensitive = "SYNTHETIC_CREDENTIAL_CONTENT_DO_NOT_DELIVER"
	const pemSensitive = "SYNTHETIC_PEM_CONTENT_DO_NOT_DELIVER"
	const healthy = "synthetic-readable-result"
	cases := []struct {
		name      string
		finish    string
		wantError bool
		noMatches bool
	}{
		{name: "exit_zero", finish: "exit 0"},
		{name: "exit_one", finish: "exit 1", noMatches: true},
		{name: "exit_two", finish: "exit 2", wantError: true},
		{name: "signal_term", finish: "kill -TERM \"$$\"", wantError: true},
	}
	for _, tc := range cases {
		for _, provider := range []string{"local", "api"} {
			t.Run(tc.name+"/"+provider, func(t *testing.T) {
				root := localToolFixture(t)
				dir := t.TempDir()
				witness := filepath.Join(dir, "invocation")
				t.Setenv("COMMANDEM_CREDENTIAL_RG_WITNESS", witness)
				script := `#!/bin/sh
seen=0
for arg in "$@"; do
    if [ "$arg" = "synthetic-search-query" ]; then seen=1; fi
done
[ "$seen" -eq 1 ] || exit 97
printf 'query-observed\n' > "$COMMANDEM_CREDENTIAL_RG_WITNESS"
printf '%s\n' '.env:1:` + sensitive + `' 'safe.txt:2:` + healthy + `'
printf '%s\n' 'nested/fixture.pem:3:` + pemSensitive + `' >&2
` + tc.finish + "\n"
				fake := filepath.Join(dir, "rg")
				if err := os.WriteFile(fake, []byte(script), 0o700); err != nil {
					t.Fatal(err)
				}
				previous := ripgrepBin
				ripgrepBin = func() string { return fake }
				t.Cleanup(func() { ripgrepBin = previous })
				opts := ChatOpts{Project: "fixture", WorkingDir: root, Mode: "default", InteractiveApproval: true}
				if provider == "api" {
					opts.toolGrantProvider = "api:synthetic-fixture"
				}
				ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
				defer cancel()
				result := handleLocalTool(ctx, opts,
					localchat.ToolCall{ID: "synthetic-search", Name: "search", Arguments: `{"query":"synthetic-search-query","path":"."}`},
					func(ChatEvent) {})
				if err := ctx.Err(); err != nil {
					t.Fatalf("fake rg did not close within its bound: %v", err)
				}
				observed, err := os.ReadFile(witness)
				if err != nil || string(observed) != "query-observed\n" {
					t.Fatalf("fake rg request was not delivered: %q, %v", observed, err)
				}
				if result.IsError != tc.wantError {
					t.Errorf("error = %v, want %v; text=%q", result.IsError, tc.wantError, result.Text)
				}
				if strings.Contains(result.Text, sensitive) || strings.Contains(result.Text, pemSensitive) {
					t.Errorf("credential-shaped partial hits reached returned tool text: %q", result.Text)
				}
				switch {
				case tc.noMatches:
					if result.Text != "No matches found." {
						t.Errorf("exit one lost its named no-match result: %q", result.Text)
					}
				case tc.wantError:
					if !strings.HasPrefix(result.Text, "Search failed:") {
						t.Errorf("failure lost its named error: %q", result.Text)
					}
				default:
					if !strings.Contains(result.Text, healthy) || !strings.Contains(result.Text, "withheld by Commandem") {
						t.Errorf("healthy results or credential-withholding disclosure missing: %q", result.Text)
					}
				}
			})
		}
	}
}
