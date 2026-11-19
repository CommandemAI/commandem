package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/registry"
)

// mcpTestProject registers a bare (non-git) working dir and returns its name.
// `mcp add` only writes JSON -- it never needs a git repo.
func mcpTestProject(t *testing.T, name string) string {
	t.Helper()
	home := os.Getenv("HOME")
	dir := filepath.Join(home, name)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := registry.Register(registry.ProjectConfig{Name: name, WorkingDir: dir}); err != nil {
		t.Fatalf("register: %v", err)
	}
	return dir
}

func readMCPServers(t *testing.T, dir string) map[string]any {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(dir, ".mcp.json"))
	if err != nil {
		t.Fatal(err)
	}
	var root map[string]any
	if err := json.Unmarshal(b, &root); err != nil {
		t.Fatalf("not valid JSON: %v\n%s", err, b)
	}
	servers, _ := root["mcpServers"].(map[string]any)
	if servers == nil {
		t.Fatalf("no mcpServers in %s", b)
	}
	return servers
}

// Every preset named in the Mission spec exists, resolves via
// mcpCatalogLookup, and carries the exact transport/URL/command the
// deep-dive research verified against each server's own README/OpenAPI spec.
func TestMCPCatalogNewPresetsExist(t *testing.T) {
	cases := []struct {
		name       string
		wantRemote bool
		wantURL    string
		wantCmd    []string
		wantSource string
		wantEnv    []string
	}{
		{"playwright", false, "", []string{"npx", "-y", "@playwright/mcp@0.0.86"}, "official", nil},
		{"chrome-devtools", false, "", []string{"npx", "-y", "chrome-devtools-mcp@1.13.0"}, "official", nil},
		{"context7", true, "https://mcp.context7.com/mcp", nil, "official", nil},
		{"github-readonly", true, "https://api.githubcopilot.com/mcp/readonly", nil, "official", nil},
		{"linear", true, "https://mcp.linear.app/mcp", nil, "official", nil},
		{"linear-readonly", true, "https://mcp.linear.app/mcp/readonly", nil, "official", nil},
		{"gitlab", true, "https://{{host}}/api/v4/mcp", nil, "official", nil},
		{"supabase", true, "https://mcp.supabase.com/mcp?read_only=true", nil, "official", nil},
		{"sentry", true, "https://mcp.sentry.dev/mcp", nil, "official", nil},
		{"slack", false, "", []string{"npx", "-y", "@zencoderai/slack-mcp-server@0.0.1"}, "community", []string{"SLACK_BOT_TOKEN", "SLACK_TEAM_ID"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			e := mcpCatalogLookup(tc.name)
			if e == nil {
				t.Fatalf("preset %q not found in mcpCatalog", tc.name)
			}
			if e.Remote != tc.wantRemote {
				t.Errorf("Remote = %v, want %v", e.Remote, tc.wantRemote)
			}
			if tc.wantURL != "" && e.URL != tc.wantURL {
				t.Errorf("URL = %q, want %q", e.URL, tc.wantURL)
			}
			if tc.wantCmd != nil {
				if len(e.Command) != len(tc.wantCmd) {
					t.Fatalf("Command = %v, want %v", e.Command, tc.wantCmd)
				}
				for i, c := range tc.wantCmd {
					if e.Command[i] != c {
						t.Errorf("Command[%d] = %q, want %q", i, e.Command[i], c)
					}
				}
			}
			if e.Source != tc.wantSource {
				t.Errorf("Source = %q, want %q", e.Source, tc.wantSource)
			}
			if tc.wantEnv != nil {
				if len(e.EnvVars) != len(tc.wantEnv) {
					t.Fatalf("EnvVars = %v, want %v", e.EnvVars, tc.wantEnv)
				}
				for i, v := range tc.wantEnv {
					if e.EnvVars[i] != v {
						t.Errorf("EnvVars[%d] = %q, want %q", i, e.EnvVars[i], v)
					}
				}
			}
			if e.DocsURL == "" {
				t.Error("DocsURL must not be empty")
			}
			if e.Description == "" {
				t.Error("Description must not be empty")
			}
		})
	}
	// github keeps its pre-existing (full-access) shape unchanged; only
	// github-readonly is new.
	if g := mcpCatalogLookup("github"); g == nil || g.URL != "https://api.githubcopilot.com/mcp/" {
		t.Errorf("existing github preset regressed: %+v", g)
	}
}

// GOLDEN: each preset that needs no extra flag renders the exact expected
// .mcp.json fragment. These exercise mcp add end to end through the real
// cobra command tree (execVerb), the same way the binary runs it.
func TestMCPCatalogPresetsRenderExactFragment(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)

	cases := []struct {
		preset string
		args   []string // extra flags beyond `mcp add <project> <preset>`
		want   map[string]any
	}{
		{"playwright", nil, map[string]any{
			"command": "npx", "args": []any{"-y", "@playwright/mcp@0.0.86"},
		}},
		{"chrome-devtools", nil, map[string]any{
			"command": "npx", "args": []any{"-y", "chrome-devtools-mcp@1.13.0"},
		}},
		{"github-readonly", []string{"--bearer", "ghp_test"}, map[string]any{
			"type": "http", "url": "https://api.githubcopilot.com/mcp/readonly",
			"headers": map[string]any{"Authorization": "Bearer ghp_test"},
		}},
		{"linear-readonly", []string{"--bearer", "linear_test"}, map[string]any{
			"type": "http", "url": "https://mcp.linear.app/mcp/readonly",
			"headers": map[string]any{"Authorization": "Bearer linear_test"},
		}},
		{"linear", []string{"--bearer", "linear_test"}, map[string]any{
			"type": "http", "url": "https://mcp.linear.app/mcp",
			"headers": map[string]any{"Authorization": "Bearer linear_test"},
		}},
		{"supabase", []string{"--bearer", "sbp_test"}, map[string]any{
			"type": "http", "url": "https://mcp.supabase.com/mcp?read_only=true",
			"headers": map[string]any{"Authorization": "Bearer sbp_test"},
		}},
		{"sentry", []string{"--header", "Authorization: Sentry-Bearer sentry_test"}, map[string]any{
			"type": "http", "url": "https://mcp.sentry.dev/mcp",
			"headers": map[string]any{"Authorization": "Sentry-Bearer sentry_test"},
		}},
		{"gitlab", []string{"--bearer", "glpat_test", "--host", "gitlab.example.com"}, map[string]any{
			"type": "http", "url": "https://gitlab.example.com/api/v4/mcp",
			"headers": map[string]any{"Authorization": "Bearer glpat_test"},
		}},
		{"slack", []string{"--env", "SLACK_BOT_TOKEN", "--env", "SLACK_TEAM_ID"}, map[string]any{
			"command": "npx", "args": []any{"-y", "@zencoderai/slack-mcp-server@0.0.1"},
			"env": map[string]any{"SLACK_BOT_TOKEN": "${SLACK_BOT_TOKEN}", "SLACK_TEAM_ID": "${SLACK_TEAM_ID}"},
		}},
	}
	for _, tc := range cases {
		t.Run(tc.preset, func(t *testing.T) {
			proj := "proj-" + strings.ReplaceAll(tc.preset, "-", "")
			dir := mcpTestProject(t, proj)
			args := append([]string{"mcp", "add", proj, tc.preset}, tc.args...)
			code, out := execVerb(t, args...)
			if code != 0 {
				t.Fatalf("mcp add %s exit %d: %s", tc.preset, code, out)
			}
			servers := readMCPServers(t, dir)
			got, ok := servers[tc.preset]
			if !ok {
				t.Fatalf("server %q not written: %v", tc.preset, servers)
			}
			// Round-trip both sides through JSON so map value types line up
			// (e.g. []string vs []any) before comparing; encoding/json
			// marshals map keys in sorted order, so a byte compare is a
			// valid structural-equality check here.
			gotJSON, _ := json.Marshal(got)
			wantJSON, _ := json.Marshal(tc.want)
			var gotNorm, wantNorm any
			_ = json.Unmarshal(gotJSON, &gotNorm)
			_ = json.Unmarshal(wantJSON, &wantNorm)
			gotCanon, _ := json.Marshal(gotNorm)
			wantCanon, _ := json.Marshal(wantNorm)
			if string(gotCanon) != string(wantCanon) {
				t.Errorf("fragment mismatch:\n got  %s\n want %s", gotCanon, wantCanon)
			}
		})
	}
}

// `commandem mcp catalog --json` surfaces transport/auth/read-only/source/
// docs-url for every preset -- the machine-readable facets a client needs to
// render the marketplace without re-deriving them from prose.
func TestMCPCatalogJSONFacets(t *testing.T) {
	code, out := execVerb(t, "mcp", "catalog", "--json")
	if code != 0 {
		t.Fatalf("mcp catalog --json exit %d: %s", code, out)
	}
	var payload struct {
		Servers []map[string]any `json:"servers"`
	}
	if err := json.Unmarshal([]byte(out), &payload); err != nil {
		t.Fatalf("not valid JSON: %v\n%s", err, out)
	}
	byName := map[string]map[string]any{}
	for _, s := range payload.Servers {
		byName[s["name"].(string)] = s
	}

	gh, ok := byName["github-readonly"]
	if !ok {
		t.Fatal("github-readonly missing from --json catalog")
	}
	if gh["transport"] != "http" {
		t.Errorf("github-readonly transport = %v, want http", gh["transport"])
	}
	if gh["auth"] != "token" {
		t.Errorf("github-readonly auth = %v, want token", gh["auth"])
	}
	if gh["read_only"] != true {
		t.Errorf("github-readonly read_only = %v, want true", gh["read_only"])
	}
	if gh["source"] != "official" {
		t.Errorf("github-readonly source = %v, want official", gh["source"])
	}
	if gh["docs_url"] == "" || gh["docs_url"] == nil {
		t.Error("github-readonly docs_url empty")
	}

	pw, ok := byName["playwright"]
	if !ok {
		t.Fatal("playwright missing from --json catalog")
	}
	if pw["transport"] != "stdio" {
		t.Errorf("playwright transport = %v, want stdio", pw["transport"])
	}
	if pw["auth"] != "none" {
		t.Errorf("playwright auth = %v, want none", pw["auth"])
	}

	sl, ok := byName["slack"]
	if !ok {
		t.Fatal("slack missing from --json catalog")
	}
	if sl["source"] != "community" {
		t.Errorf("slack source = %v, want community", sl["source"])
	}
	if sl["auth"] != "env" {
		t.Errorf("slack auth = %v, want env", sl["auth"])
	}
	envVars, _ := sl["env_vars"].([]any)
	if len(envVars) != 2 {
		t.Errorf("slack env_vars = %v, want 2 entries", envVars)
	}

	gl, ok := byName["gitlab"]
	if !ok {
		t.Fatal("gitlab missing from --json catalog")
	}
	if gl["requires_host"] != true {
		t.Errorf("gitlab requires_host = %v, want true", gl["requires_host"])
	}
	if pw["requires_host"] == true {
		t.Error("playwright must not require a host")
	}
}

// The terse (non-JSON) `mcp catalog` printer must show TokenHint whenever
// it's set, not only when NeedsToken is true -- Context7's optional-but-
// beneficial free-tier key was previously invisible outside --json.
func TestMCPCatalogPrintsOptionalTokenHint(t *testing.T) {
	code, out := execVerb(t, "mcp", "catalog")
	if code != 0 {
		t.Fatalf("mcp catalog exit %d: %s", code, out)
	}
	e := mcpCatalogLookup("context7")
	if e == nil || e.NeedsToken {
		t.Fatal("test assumption broken: context7 must exist with NeedsToken=false")
	}
	if e.TokenHint == "" {
		t.Fatal("test assumption broken: context7 must carry a TokenHint")
	}
	if !strings.Contains(out, e.TokenHint) {
		t.Errorf("mcp catalog did not print context7's optional TokenHint:\n%s", out)
	}
}

// --- env-var reference mechanism (Scope item 1) ---

// A preset declaring EnvVars writes ONLY a "${NAME}" reference per name --
// never a literal value -- when given the matching --env NAME flags.
func TestMCPAddEnvRefsNeverLiteral(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	dir := mcpTestProject(t, "slackproj")

	code, out := execVerb(t, "mcp", "add", "slackproj", "slack",
		"--env", "SLACK_BOT_TOKEN", "--env", "SLACK_TEAM_ID")
	if code != 0 {
		t.Fatalf("mcp add slack exit %d: %s", code, out)
	}
	servers := readMCPServers(t, dir)
	s, _ := servers["slack"].(map[string]any)
	env, _ := s["env"].(map[string]any)
	if env["SLACK_BOT_TOKEN"] != "${SLACK_BOT_TOKEN}" || env["SLACK_TEAM_ID"] != "${SLACK_TEAM_ID}" {
		t.Fatalf("env refs wrong: %+v", env)
	}
	raw, _ := os.ReadFile(filepath.Join(dir, ".mcp.json"))
	if strings.Contains(string(raw), "xoxb") {
		t.Fatalf("a literal-looking secret leaked into .mcp.json:\n%s", raw)
	}
}

// SEEDED SECRET TEST: a caller who passes NAME=VALUE (a real-looking secret)
// on the command line must be refused outright, and nothing is written to
// .mcp.json -- commandem must never persist a secret value to disk.
func TestMCPAddRefusesLiteralSecretOnCommandLine(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	dir := mcpTestProject(t, "slackproj2")

	// Shaped like a real credential (long, opaque) without matching any
	// vendor token pattern -- the refusal must trigger on the NAME=VALUE
	// SHAPE itself, not on recognizing a specific vendor's token format.
	const seededSecret = "fixture-not-a-real-credential-0000000000"
	code, out := execVerb(t, "mcp", "add", "slackproj2", "slack",
		"--env", "SLACK_BOT_TOKEN="+seededSecret, "--env", "SLACK_TEAM_ID=T1")
	if code == 0 {
		t.Fatalf("expected refusal for a NAME=VALUE --env, got exit 0: %s", out)
	}
	if !strings.Contains(out, "never writes a secret") && !strings.Contains(out, "NAME=VALUE") {
		t.Errorf("refusal message doesn't explain why: %s", out)
	}
	if _, err := os.Stat(filepath.Join(dir, ".mcp.json")); err == nil {
		raw, _ := os.ReadFile(filepath.Join(dir, ".mcp.json"))
		if strings.Contains(string(raw), seededSecret) {
			t.Fatalf("the seeded secret value was written to .mcp.json:\n%s", raw)
		}
	}
}

// A declared-EnvVars preset with no --env at all refuses, naming the
// required vars -- the same UX class as NeedsToken-without-bearer.
func TestMCPAddMissingEnvVarsRefuses(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	mcpTestProject(t, "slackproj3")

	code, out := execVerb(t, "mcp", "add", "slackproj3", "slack")
	if code == 0 {
		t.Fatalf("expected refusal with no --env, got exit 0: %s", out)
	}
	for _, want := range []string{"SLACK_BOT_TOKEN", "SLACK_TEAM_ID"} {
		if !strings.Contains(out, want) {
			t.Errorf("refusal doesn't name required var %q: %s", want, out)
		}
	}
}

// A partial --env (one of two required vars) still refuses and names only
// the missing one.
func TestMCPAddPartialEnvVarsRefusesNamingMissing(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	mcpTestProject(t, "slackproj4")

	code, out := execVerb(t, "mcp", "add", "slackproj4", "slack", "--env", "SLACK_BOT_TOKEN")
	if code == 0 {
		t.Fatalf("expected refusal with a partial --env, got exit 0: %s", out)
	}
	if !strings.Contains(out, "SLACK_TEAM_ID") {
		t.Errorf("refusal doesn't name the missing var: %s", out)
	}
	if strings.Contains(out, "add --env SLACK_BOT_TOKEN --env SLACK_TEAM_ID") {
		t.Errorf("refusal re-demands an already-supplied var: %s", out)
	}
}

// A manual (non-preset) stdio add also accepts --env, writing a reference.
func TestMCPAddManualStdioAcceptsEnv(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	dir := mcpTestProject(t, "manualenv")

	code, out := execVerb(t, "mcp", "add", "manualenv", "my-server", "--env", "MY_TOKEN",
		"--", "my-mcp-server", "--flag")
	if code != 0 {
		t.Fatalf("mcp add exit %d: %s", code, out)
	}
	servers := readMCPServers(t, dir)
	s, _ := servers["my-server"].(map[string]any)
	env, _ := s["env"].(map[string]any)
	if env["MY_TOKEN"] != "${MY_TOKEN}" {
		t.Fatalf("env ref wrong: %+v", env)
	}
}

// --- host templating (Scope item 2) ---

func TestMCPAddHostTemplatingSubstitutes(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	dir := mcpTestProject(t, "gitlabproj")

	code, out := execVerb(t, "mcp", "add", "gitlabproj", "gitlab", "--bearer", "tok", "--host", "gitlab.example.com")
	if code != 0 {
		t.Fatalf("mcp add gitlab exit %d: %s", code, out)
	}
	servers := readMCPServers(t, dir)
	s, _ := servers["gitlab"].(map[string]any)
	if s["url"] != "https://gitlab.example.com/api/v4/mcp" {
		t.Fatalf("url = %v, want substituted host", s["url"])
	}
}

func TestMCPAddHostRequiredForGitlab(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	mcpTestProject(t, "gitlabproj2")

	code, out := execVerb(t, "mcp", "add", "gitlabproj2", "gitlab", "--bearer", "tok")
	if code == 0 {
		t.Fatalf("expected refusal with no --host, got exit 0: %s", out)
	}
	if !strings.Contains(out, "--host") {
		t.Errorf("refusal doesn't mention --host: %s", out)
	}
}

// Bad --host values are refused outright, and nothing is written. These are
// exactly the shapes that would let a crafted --host redirect the request or
// inject a path/query into the hardcoded https://{{host}}/api/v4/mcp template.
func TestMCPAddHostValidationRefusesBadValues(t *testing.T) {
	bad := []string{
		"http://evil.com",         // embeds its own scheme
		"evil.com/api/v4/mcp?x=1", // path + query injection
		"evil.com#frag",           // fragment injection
		"user@evil.com",           // userinfo injection
		"evil.com\nSet-Cookie: x", // control character / header injection shape
		"",                        // empty
		"evil .com",               // whitespace
	}
	for _, h := range bad {
		t.Run(h, func(t *testing.T) {
			home := t.TempDir()
			t.Setenv("HOME", home)
			dir := mcpTestProject(t, "gitlabbad")
			code, out := execVerb(t, "mcp", "add", "gitlabbad", "gitlab", "--bearer", "tok", "--host", h)
			if code == 0 {
				t.Fatalf("expected refusal for --host %q, got exit 0: %s", h, out)
			}
			if _, err := os.Stat(filepath.Join(dir, ".mcp.json")); err == nil {
				raw, _ := os.ReadFile(filepath.Join(dir, ".mcp.json"))
				if strings.Contains(string(raw), "gitlab") {
					t.Fatalf("a bad --host value still produced a gitlab entry:\n%s", raw)
				}
			}
		})
	}
}

// A preset with no {{host}} placeholder (e.g. github-readonly) refuses --host
// outright rather than silently ignoring it.
func TestMCPAddHostRefusedForNonTemplatedPreset(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	mcpTestProject(t, "ghproj")

	code, out := execVerb(t, "mcp", "add", "ghproj", "github-readonly", "--bearer", "tok", "--host", "example.com")
	if code == 0 {
		t.Fatalf("expected refusal, got exit 0: %s", out)
	}
	if !strings.Contains(out, "no configurable host") {
		t.Errorf("refusal doesn't explain why: %s", out)
	}
}

// --- Sentry's non-standard auth header (Scope item 3 detail) ---

// mcpHeadersFromFlags must let a caller set an ARBITRARY header name/value
// pair via --header, not just literally "Authorization: Bearer <token>" --
// Sentry's scheme is "Sentry-Bearer", which --bearer cannot produce.
func TestMCPHeadersFromFlagsArbitraryHeaderName(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	dir := mcpTestProject(t, "sentryproj")

	code, out := execVerb(t, "mcp", "add", "sentryproj", "sentry",
		"--header", "Authorization: Sentry-Bearer my-sentry-token")
	if code != 0 {
		t.Fatalf("mcp add sentry exit %d: %s", code, out)
	}
	servers := readMCPServers(t, dir)
	s, _ := servers["sentry"].(map[string]any)
	headers, _ := s["headers"].(map[string]any)
	if headers["Authorization"] != "Sentry-Bearer my-sentry-token" {
		t.Fatalf("header = %v, want the Sentry-Bearer scheme preserved verbatim", headers["Authorization"])
	}
}

// --bearer alone (the generic shorthand) produces the WRONG scheme for
// Sentry -- documented here as a regression guard on the TokenHint's advice,
// not a desired behavior: it proves why the hint tells users to use --header
// instead.
func TestMCPBearerShorthandWrongForSentry(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	dir := mcpTestProject(t, "sentryproj2")

	code, out := execVerb(t, "mcp", "add", "sentryproj2", "sentry", "--bearer", "my-sentry-token")
	if code != 0 {
		t.Fatalf("mcp add sentry exit %d: %s", code, out)
	}
	servers := readMCPServers(t, dir)
	s, _ := servers["sentry"].(map[string]any)
	headers, _ := s["headers"].(map[string]any)
	if headers["Authorization"] == "Sentry-Bearer my-sentry-token" {
		t.Fatal("--bearer should not magically produce Sentry's non-standard scheme")
	}
	if headers["Authorization"] != "Bearer my-sentry-token" {
		t.Fatalf("unexpected header: %v", headers["Authorization"])
	}
	e := mcpCatalogLookup("sentry")
	if !strings.Contains(e.TokenHint, "Sentry-Bearer") || !strings.Contains(e.TokenHint, "--header") {
		t.Error("sentry's TokenHint must steer users to --header, not --bearer")
	}
}

// Presets must pin an exact version: `@latest` or an unversioned package runs
// whatever was published last, on the owner's machine, with their tokens.
func TestMCPCatalogCommandsArePinned(t *testing.T) {
	for _, e := range mcpCatalog {
		if e.Remote {
			continue
		}
		if len(e.Command) == 0 {
			t.Errorf("%s: stdio preset has no command", e.Name)
			continue
		}
		runner := e.Command[0]
		if runner != "npx" && runner != "uvx" {
			continue
		}
		pkg := ""
		for _, a := range e.Command[1:] {
			if !strings.HasPrefix(a, "-") {
				pkg = a
				break
			}
		}
		if pkg == "" {
			t.Errorf("%s: no package in %v", e.Name, e.Command)
			continue
		}
		if strings.Contains(pkg, "@latest") {
			t.Errorf("%s: %q uses @latest; pin an exact version", e.Name, pkg)
		}
		ver := ""
		if runner == "uvx" {
			if i := strings.Index(pkg, "=="); i >= 0 {
				ver = pkg[i+2:]
			}
		} else if i := strings.LastIndex(pkg, "@"); i > 0 {
			ver = pkg[i+1:]
		}
		if ver == "" || ver[0] < '0' || ver[0] > '9' {
			t.Errorf("%s: %q has no exact version", e.Name, pkg)
		}
	}
}
