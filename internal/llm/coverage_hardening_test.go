package llm

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// isolateHome gives a test its own HOME + COMMANDEM_HOME so privacygate's
// registry/receipt reads and any tier/grade cache never touch real state
// (CLAUDE.md: tests touching this area must isolate HOME).
func isolateHome(t *testing.T) string {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("COMMANDEM_HOME", home)
	return home
}

// argEchoScript prints every argv entry space-separated, so a test can assert
// on exactly what a provider's CLI invocation builds without a real binary.
const argEchoScript = "#!/bin/sh\nfor a in \"$@\"; do printf '%s ' \"$a\"; done\n"

// failScript exits non-zero with a stable stderr message, exercising each
// provider's CLI-failure error-formatting branch.
const failScript = "#!/bin/sh\necho boom >&2\nexit 1\n"

func fakeBin(t *testing.T, name, script string) string {
	t.Helper()
	bin := filepath.Join(t.TempDir(), name)
	writeExec(t, bin, script)
	return bin
}

// --- claude CLI -------------------------------------------------------------
//
// claudebin.Path()'s COMMANDEM_CLAUDE_BIN override only short-circuits when it
// names an EXISTING executable; a missing override falls through to the real
// search (documented in claudebin.go). So every claude test here points the
// override at a real, executable fake -- never at a missing path -- to avoid
// any chance of silently running the real `claude` CLI.

func TestQueryClaudeConfiguredSuccess(t *testing.T) {
	isolateHome(t)
	bin := fakeBin(t, "claude", argEchoScript+"/bin/cat\n")
	t.Setenv("COMMANDEM_CLAUDE_BIN", bin)

	out, err := queryClaudeConfigured("audit this", 100, QueryOptions{Model: "haiku", Effort: "low"})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"--model haiku", "--effort low", "audit this"} {
		if !strings.Contains(out, want) {
			t.Errorf("claude invocation %q missing %q", out, want)
		}
	}

	// queryClaude is the unconfigured wrapper; claudeProvider.Query is the
	// Provider-interface entry point into the same path.
	out2, err := queryClaude("hi", 10, "sonnet")
	if err != nil || !strings.Contains(out2, "hi") {
		t.Errorf("queryClaude = %q, %v", out2, err)
	}
	out3, err := (claudeProvider{model: "opus"}).Query("hello", 10)
	if err != nil || !strings.Contains(out3, "--model opus") {
		t.Errorf("claudeProvider.Query = %q, %v", out3, err)
	}
}

func TestRunClaudeCLIFailure(t *testing.T) {
	isolateHome(t)
	bin := fakeBin(t, "claude", failScript)
	t.Setenv("COMMANDEM_CLAUDE_BIN", bin)

	_, err := queryClaudeConfigured("audit", 10, QueryOptions{})
	if err == nil || !strings.Contains(err.Error(), "claude failed: boom") {
		t.Fatalf("expected a formatted claude failure, got %v", err)
	}
}

func TestQueryClaudeStructuredConfigured(t *testing.T) {
	isolateHome(t)
	bin := fakeBin(t, "claude", argEchoScript+"/bin/cat\n")
	t.Setenv("COMMANDEM_CLAUDE_BIN", bin)

	schema := map[string]any{"type": "object"}
	out, err := queryClaudeStructuredConfigured("review", 10, QueryOptions{Model: "haiku"}, schema)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"--json-schema", `"type":"object"`, "--model haiku", "review"} {
		if !strings.Contains(out, want) {
			t.Errorf("structured claude invocation %q missing %q", out, want)
		}
	}

	out2, err := (claudeProvider{}).QueryStructured("review", schema, 10)
	if err != nil || !strings.Contains(out2, "review") {
		t.Errorf("claudeProvider.QueryStructured = %q, %v", out2, err)
	}
}

// --- gemini CLI --------------------------------------------------------------

func TestQueryGeminiCLIConfiguredAtSuccess(t *testing.T) {
	bin := fakeBin(t, "gemini", argEchoScript)
	out, err := queryGeminiCLIConfiguredAt(bin, "find bugs", "gemini-3-pro", "")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"--model gemini-3-pro", "-p find bugs"} {
		if !strings.Contains(out, want) {
			t.Errorf("gemini CLI invocation %q missing %q", out, want)
		}
	}

	// Direct wrappers over the same path.
	out2, err := queryGeminiCLI(bin, "hello")
	if err != nil || !strings.Contains(out2, "hello") {
		t.Errorf("queryGeminiCLI = %q, %v", out2, err)
	}
	out3, err := queryGeminiCLIConfigured(bin, "hello", "gemini-flash-latest")
	if err != nil || !strings.Contains(out3, "gemini-flash-latest") {
		t.Errorf("queryGeminiCLIConfigured = %q, %v", out3, err)
	}
}

func TestQueryGeminiCLIConfiguredAtEnvBridging(t *testing.T) {
	envScript := "#!/bin/sh\nprintf 'KEY=%s TRUST=%s' \"$GEMINI_API_KEY\" \"$GEMINI_CLI_TRUST_WORKSPACE\"\n"
	bin := fakeBin(t, "gemini", envScript)
	t.Setenv("GEMINI_API_KEY", "")
	t.Setenv("GOOGLE_AI_STUDIO_API_KEY", "studio-key")
	t.Setenv("GEMINI_CLI_TRUST_WORKSPACE", "")

	out, err := queryGeminiCLIConfiguredAt(bin, "p", "", "")
	if err != nil {
		t.Fatal(err)
	}
	if out != "KEY=studio-key TRUST=true" {
		t.Errorf("env bridging = %q", out)
	}
}

func TestQueryGeminiCLIConfiguredAtFailure(t *testing.T) {
	bin := fakeBin(t, "gemini", failScript)
	_, err := queryGeminiCLIConfiguredAt(bin, "p", "", "")
	if err == nil || !strings.Contains(err.Error(), "gemini CLI failed: boom") {
		t.Fatalf("expected a formatted gemini CLI failure, got %v", err)
	}
}

func TestQueryGeminiConfiguredCLIFallback(t *testing.T) {
	t.Setenv("GEMINI_API_KEY", "")
	t.Setenv("GOOGLE_AI_STUDIO_API_KEY", "")
	t.Setenv("GEMINI_ENTERPRISE_AGENT_PLATFORM_API_KEY", "")

	bin := fakeBin(t, "gemini", argEchoScript)
	t.Setenv("COMMANDEM_GEMINI_BIN", bin)

	out, err := queryGeminiConfigured("p", 10, QueryOptions{})
	if err != nil || !strings.Contains(out, "-p p") {
		t.Errorf("queryGeminiConfigured CLI fallback = %q, %v", out, err)
	}

	// geminiProvider.Query / queryGemini are the unconfigured entry points
	// into the exact same no-creds-use-CLI decision.
	out2, err := queryGemini("p2", 10)
	if err != nil || !strings.Contains(out2, "p2") {
		t.Errorf("queryGemini = %q, %v", out2, err)
	}
	out3, err := (geminiProvider{}).Query("p3", 10)
	if err != nil || !strings.Contains(out3, "p3") {
		t.Errorf("geminiProvider.Query = %q, %v", out3, err)
	}
}

func TestQueryGeminiConfiguredNoCredsNoCLI(t *testing.T) {
	t.Setenv("GEMINI_API_KEY", "")
	t.Setenv("GOOGLE_AI_STUDIO_API_KEY", "")
	t.Setenv("GEMINI_ENTERPRISE_AGENT_PLATFORM_API_KEY", "")
	// A set-but-missing override fails CLOSED for gemini (unlike claude), so
	// this is deterministic regardless of a real gemini CLI on the host PATH.
	t.Setenv("COMMANDEM_GEMINI_BIN", filepath.Join(t.TempDir(), "missing-gemini"))

	_, err := queryGeminiConfigured("p", 10, QueryOptions{})
	if err == nil || !strings.Contains(err.Error(), "no gemini credentials") {
		t.Fatalf("expected no-credentials error, got %v", err)
	}
}

func TestQueryGeminiConfiguredNamedProfile(t *testing.T) {
	t.Setenv("COMMANDEM_GEMINI_BIN", filepath.Join(t.TempDir(), "missing-gemini"))
	_, err := queryGeminiConfigured("p", 10, QueryOptions{agentHome: t.TempDir()})
	if err == nil || !strings.Contains(err.Error(), "named Gemini Profiles require the gemini CLI") {
		t.Fatalf("expected named-profile-requires-CLI error, got %v", err)
	}

	bin := fakeBin(t, "gemini", argEchoScript)
	t.Setenv("COMMANDEM_GEMINI_BIN", bin)
	out, err := queryGeminiConfigured("p", 10, QueryOptions{agentHome: t.TempDir()})
	if err != nil || !strings.Contains(out, "-p p") {
		t.Errorf("named profile CLI call = %q, %v", out, err)
	}
}

// --- gemini HTTP (geminiPost is URL-parameterized, so this never touches the
// real Gemini API: every request lands on an httptest.Server). -------------

func TestGeminiPostSuccess(t *testing.T) {
	var gotBody map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := json.NewDecoder(r.Body).Decode(&gotBody); err != nil {
			t.Fatal(err)
		}
		w.Write([]byte(`{"candidates":[{"content":{"parts":[{"text":"hi there"}]}}]}`))
	}))
	defer srv.Close()

	out, err := geminiPost(srv.URL, "ping", 10)
	if err != nil {
		t.Fatal(err)
	}
	if out != "hi there" {
		t.Errorf("geminiPost = %q", out)
	}
	cfg, ok := gotBody["generationConfig"].(map[string]any)
	if !ok {
		t.Fatalf("generationConfig missing: %+v", gotBody)
	}
	// Thinking-model headroom: a small cap is floored to 2048.
	if cfg["maxOutputTokens"].(float64) != 2048 {
		t.Errorf("maxOutputTokens = %v, want floored to 2048", cfg["maxOutputTokens"])
	}
	contents, ok := gotBody["contents"].([]any)
	if !ok || len(contents) != 1 {
		t.Fatalf("contents = %+v", gotBody["contents"])
	}
	first := contents[0].(map[string]any)
	if first["role"] != "user" {
		t.Errorf("role = %v, want user", first["role"])
	}

	// A cap already above the floor passes through unchanged.
	gotBody = nil
	if _, err := geminiPost(srv.URL, "ping", 5000); err != nil {
		t.Fatal(err)
	}
	cfg = gotBody["generationConfig"].(map[string]any)
	if cfg["maxOutputTokens"].(float64) != 5000 {
		t.Errorf("maxOutputTokens = %v, want unchanged 5000", cfg["maxOutputTokens"])
	}
}

func TestGeminiPostNonOKStatus(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		w.Write([]byte("boom"))
	}))
	defer srv.Close()

	_, err := geminiPost(srv.URL, "ping", 10)
	if err == nil || !strings.Contains(err.Error(), "gemini API error (HTTP 500)") || !strings.Contains(err.Error(), "boom") {
		t.Fatalf("expected a formatted gemini API error, got %v", err)
	}
}

func TestGeminiPostBadJSON(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte("not json"))
	}))
	defer srv.Close()

	if _, err := geminiPost(srv.URL, "ping", 10); err == nil {
		t.Error("expected a parse error for malformed gemini response body")
	}
}

func TestGeminiPostRequestError(t *testing.T) {
	// Port 0's listener is immediately closed, so this connection is refused
	// fast -- no real network reachability required.
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := l.Addr().String()
	l.Close()

	_, err = geminiPost("http://"+addr, "ping", 10)
	if err == nil || !strings.Contains(err.Error(), "gemini request:") {
		t.Fatalf("expected a request error, got %v", err)
	}
}

// --- OpenAI-compatible HTTP (queryOpenAICompatible is URL-parameterized) ---

func TestQueryOpenAICompatibleSuccess(t *testing.T) {
	var gotAuth string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("Authorization")
		var body map[string]any
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Fatal(err)
		}
		if body["model"] != "test-model" {
			t.Errorf("model = %v", body["model"])
		}
		w.Write([]byte(`{"choices":[{"message":{"content":"the answer"}}]}`))
	}))
	defer srv.Close()

	out, err := queryOpenAICompatible(srv.URL, "test-key", "test-model", "prompt", 10)
	if err != nil {
		t.Fatal(err)
	}
	if out != "the answer" {
		t.Errorf("queryOpenAICompatible = %q", out)
	}
	if gotAuth != "Bearer test-key" {
		t.Errorf("Authorization header = %q", gotAuth)
	}

	// An empty key omits the header entirely (most local servers need none).
	gotAuth = "unset"
	if _, err := queryOpenAICompatible(srv.URL, "", "test-model", "prompt", 10); err != nil {
		t.Fatal(err)
	}
	if gotAuth != "" {
		t.Errorf("Authorization header with no key = %q, want empty", gotAuth)
	}
}

func TestQueryOpenAICompatibleNonOK(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		w.Write([]byte("rate limited"))
	}))
	defer srv.Close()

	_, err := queryOpenAICompatible(srv.URL, "k", "m", "p", 10)
	if err == nil || !strings.Contains(err.Error(), "HTTP 429") || !strings.Contains(err.Error(), "rate limited") {
		t.Fatalf("expected a formatted API error, got %v", err)
	}
}

func TestQueryOpenAICompatibleBuildRequestError(t *testing.T) {
	// A control character in the URL makes http.NewRequest fail validation --
	// the "build request" branch, reached before any socket is opened.
	_, err := queryOpenAICompatible("http://example.com/\n", "k", "m", "p", 10)
	if err == nil || !strings.Contains(err.Error(), "build request:") {
		t.Fatalf("expected a build-request error, got %v", err)
	}
}

func TestQueryOpenAICompatibleConnectionRefused(t *testing.T) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := l.Addr().String()
	l.Close()

	_, err = queryOpenAICompatible("http://"+addr, "k", "m", "p", 10)
	if err == nil || !strings.Contains(err.Error(), "request:") {
		t.Fatalf("expected a connection error, got %v", err)
	}
}

// --- local provider (env-controlled base URL; never a hardcoded host) -----

func TestQueryLocalSuccess(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"choices":[{"message":{"content":"local answer"}}]}`))
	}))
	defer srv.Close()
	t.Setenv("COMMANDEM_LOCAL_LLM_URL", srv.URL)
	t.Setenv("COMMANDEM_LOCAL_LLM_MODEL", "")

	out, err := queryLocal("p", 10)
	if err != nil || out != "local answer" {
		t.Errorf("queryLocal = %q, %v", out, err)
	}
	if localModel() != "local-model" {
		t.Errorf("localModel default = %q", localModel())
	}

	t.Setenv("COMMANDEM_LOCAL_LLM_MODEL", "qwen3")
	if localModel() != "qwen3" {
		t.Errorf("localModel override = %q", localModel())
	}

	out2, err := (localProvider{}).Query("p2", 10)
	if err != nil || out2 != "local answer" {
		t.Errorf("localProvider.Query = %q, %v", out2, err)
	}
}

func TestQueryLocalMissingURL(t *testing.T) {
	t.Setenv("COMMANDEM_LOCAL_LLM_URL", "")
	_, err := queryLocal("p", 10)
	if err == nil || !strings.Contains(err.Error(), "COMMANDEM_LOCAL_LLM_URL not set") {
		t.Fatalf("expected a missing-URL error, got %v", err)
	}
}

// --- codex / openai CLI -----------------------------------------------------

func TestQueryOpenAIConfiguredUsesCLI(t *testing.T) {
	bin := fakeBin(t, "codex", argEchoScript)
	t.Setenv("COMMANDEM_CODEX_BIN", bin)

	out, err := queryOpenAIConfigured("audit", 10, QueryOptions{Model: "gpt-6", Effort: "high"})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"-m gpt-6", "model_reasoning_effort=high", "audit"} {
		if !strings.Contains(out, want) {
			t.Errorf("codex invocation %q missing %q", out, want)
		}
	}

	out2, err := queryOpenAI("hi", 10)
	if err != nil || !strings.Contains(out2, "hi") {
		t.Errorf("queryOpenAI = %q, %v", out2, err)
	}
	out3, err := (openaiProvider{}).Query("hi2", 10)
	if err != nil || !strings.Contains(out3, "hi2") {
		t.Errorf("openaiProvider.Query = %q, %v", out3, err)
	}
	out4, err := queryCodexCLI(bin, "hi3")
	if err != nil || !strings.Contains(out4, "hi3") {
		t.Errorf("queryCodexCLI = %q, %v", out4, err)
	}
}

func TestQueryCodexCLIConfiguredFailure(t *testing.T) {
	bin := fakeBin(t, "codex", failScript)
	_, err := queryCodexCLIConfigured(bin, "p", QueryOptions{})
	if err == nil || !strings.Contains(err.Error(), "codex CLI failed: boom") {
		t.Fatalf("expected a formatted codex failure, got %v", err)
	}
}

func TestQueryOpenAIConfiguredNoCLINoKey(t *testing.T) {
	t.Setenv("COMMANDEM_CODEX_BIN", filepath.Join(t.TempDir(), "missing-codex"))
	t.Setenv("OPENAI_API_KEY", "")
	_, err := queryOpenAIConfigured("p", 10, QueryOptions{})
	if err == nil || !strings.Contains(err.Error(), "neither codex CLI nor OPENAI_API_KEY available") {
		t.Fatalf("expected a no-provider error, got %v", err)
	}
}

func TestQueryOpenAIConfiguredEffortRequiresCLI(t *testing.T) {
	t.Setenv("COMMANDEM_CODEX_BIN", filepath.Join(t.TempDir(), "missing-codex"))
	t.Setenv("OPENAI_API_KEY", "dummy-key")
	_, err := queryOpenAIConfigured("p", 10, QueryOptions{Effort: "high"})
	if err == nil || !strings.Contains(err.Error(), "Codex effort/thinking controls require the codex CLI") {
		t.Fatalf("expected an effort-requires-CLI error, got %v", err)
	}
}

func TestQueryOpenAIStructuredConfiguredUsesCLI(t *testing.T) {
	bin := fakeBin(t, "codex", `#!/bin/sh
for i in "$@"; do
  if [ "$prev" = "--output-schema" ]; then
    cat "$i"
    exit 0
  fi
  prev="$i"
done
exit 1
`)
	t.Setenv("COMMANDEM_CODEX_BIN", bin)
	schema := map[string]any{"type": "object"}
	out, err := queryOpenAIStructuredConfigured("p", 10, QueryOptions{}, schema)
	if err != nil {
		t.Fatal(err)
	}
	var got map[string]any
	if err := json.Unmarshal([]byte(out), &got); err != nil {
		t.Fatalf("output %q did not round-trip the schema: %v", out, err)
	}

	out2, err := (openaiProvider{}).QueryStructured("p", schema, 10)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal([]byte(out2), &got); err != nil {
		t.Fatalf("openaiProvider.QueryStructured output %q did not round-trip: %v", out2, err)
	}
}

func TestQueryOpenAIStructuredConfiguredErrors(t *testing.T) {
	t.Setenv("COMMANDEM_CODEX_BIN", filepath.Join(t.TempDir(), "missing-codex"))
	t.Setenv("OPENAI_API_KEY", "")
	if _, err := queryOpenAIStructuredConfigured("p", 10, QueryOptions{}, map[string]any{}); err == nil {
		t.Error("expected a no-provider error")
	}
	t.Setenv("OPENAI_API_KEY", "dummy")
	_, err := queryOpenAIStructuredConfigured("p", 10, QueryOptions{Effort: "high"}, map[string]any{})
	if err == nil || !strings.Contains(err.Error(), "Codex effort/thinking controls require the codex CLI") {
		t.Fatalf("expected an effort-requires-CLI error, got %v", err)
	}
}

// --- antigravity CLI ---------------------------------------------------------

func TestQueryAntigravitySuccess(t *testing.T) {
	bin := fakeBin(t, "agy", argEchoScript)
	t.Setenv("COMMANDEM_ANTIGRAVITY_BIN", bin)

	out, err := queryAntigravity("find bugs", QueryOptions{Model: "gemini-3-pro", Effort: "high"})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"--mode plan", "--model gemini-3-pro", "--effort high", "-p find bugs"} {
		if !strings.Contains(out, want) {
			t.Errorf("antigravity invocation %q missing %q", out, want)
		}
	}

	out2, err := (antigravityProvider{}).Query("hi", 10)
	if err != nil || !strings.Contains(out2, "hi") {
		t.Errorf("antigravityProvider.Query = %q, %v", out2, err)
	}
	if (antigravityProvider{}).CostPerMillionTokens() != 0 {
		t.Error("antigravity cost should be 0")
	}
}

func TestQueryAntigravityFailure(t *testing.T) {
	bin := fakeBin(t, "agy", failScript)
	t.Setenv("COMMANDEM_ANTIGRAVITY_BIN", bin)
	_, err := queryAntigravity("p", QueryOptions{})
	if err == nil || !strings.Contains(err.Error(), "Antigravity failed: boom") {
		t.Fatalf("expected a formatted antigravity failure, got %v", err)
	}
}

// --- configuredProvider.Query: every switch case ---------------------------
//
// configuredProvider.Query was measured at 12.5% coverage: the "openai" case
// is exercised elsewhere, but claude/gemini/local/antigravity/apple were not.
// Each sub-test drives it through ResolveConfigured so the real dispatch
// (not a hand-built struct) is what is under test.

func TestConfiguredProviderQueryClaudeCase(t *testing.T) {
	isolateHome(t)
	bin := fakeBin(t, "claude", argEchoScript+"/bin/cat\n")
	t.Setenv("COMMANDEM_CLAUDE_BIN", bin)

	p, err := ResolveConfigured("claude", QueryOptions{Model: "haiku", WorkingDir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	out, err := p.Query("review", 10)
	if err != nil || !strings.Contains(out, "--model haiku") {
		t.Errorf("configured claude Query = %q, %v", out, err)
	}
}

func TestConfiguredProviderQueryGeminiCase(t *testing.T) {
	isolateHome(t)
	t.Setenv("GEMINI_API_KEY", "")
	t.Setenv("GOOGLE_AI_STUDIO_API_KEY", "")
	t.Setenv("GEMINI_ENTERPRISE_AGENT_PLATFORM_API_KEY", "")
	bin := fakeBin(t, "gemini", argEchoScript)
	t.Setenv("COMMANDEM_GEMINI_BIN", bin)

	p, err := ResolveConfigured("gemini", QueryOptions{WorkingDir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	out, err := p.Query("review", 10)
	if err != nil || !strings.Contains(out, "review") {
		t.Errorf("configured gemini Query = %q, %v", out, err)
	}
}

func TestConfiguredProviderQueryLocalCase(t *testing.T) {
	isolateHome(t)
	t.Setenv("COMMANDEM_LLM_PROFILE", "")
	t.Setenv("POLARIS_LLM_PROFILE", "")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"choices":[{"message":{"content":"local ok"}}]}`))
	}))
	defer srv.Close()
	t.Setenv("COMMANDEM_LOCAL_LLM_URL", srv.URL)

	p, err := ResolveConfigured("local", QueryOptions{Model: "qwen3", WorkingDir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	out, err := p.Query("review", 10)
	if err != nil || out != "local ok" {
		t.Errorf("configured local Query = %q, %v", out, err)
	}

	// Without a configured URL, the "local" case returns its own named error
	// rather than silently falling through.
	t.Setenv("COMMANDEM_LOCAL_LLM_URL", "")
	p2, err := ResolveConfigured("local", QueryOptions{WorkingDir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	_, err = p2.Query("review", 10)
	if err == nil || !strings.Contains(err.Error(), "COMMANDEM_LOCAL_LLM_URL not set") {
		t.Fatalf("expected missing-URL error, got %v", err)
	}
}

func TestConfiguredProviderQueryAntigravityCase(t *testing.T) {
	isolateHome(t)
	bin := fakeBin(t, "agy", argEchoScript)
	t.Setenv("COMMANDEM_ANTIGRAVITY_BIN", bin)

	p, err := ResolveConfigured("antigravity", QueryOptions{Model: "gemini-3-pro", WorkingDir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	out, err := p.Query("review", 10)
	if err != nil || !strings.Contains(out, "--model gemini-3-pro") {
		t.Errorf("configured antigravity Query = %q, %v", out, err)
	}
}

func TestConfiguredProviderQueryAppleDefaultCase(t *testing.T) {
	isolateHome(t)
	helper := fakeBin(t, "commandem-generate", "#!/bin/sh\ncat > /dev/null\nprintf 'on-device reply'\n")
	t.Setenv("COMMANDEM_GENERATE_HELPER", helper)

	p, err := ResolveConfigured("apple", QueryOptions{WorkingDir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	out, err := p.Query("review", 10)
	if err != nil || out != "on-device reply" {
		t.Errorf("configured apple (default case) Query = %q, %v", out, err)
	}
}

// --- apple on-device provider ----------------------------------------------

func TestAppleProviderQuerySuccess(t *testing.T) {
	helper := fakeBin(t, "commandem-generate", "#!/bin/sh\ncat > /dev/null\nprintf 'on-device reply'\n")
	t.Setenv("COMMANDEM_GENERATE_HELPER", helper)

	out, err := (appleProvider{}).Query("hello", 0)
	if err != nil || out != "on-device reply" {
		t.Errorf("appleProvider.Query = %q, %v", out, err)
	}
	if AppleHelperPath() != helper {
		t.Errorf("AppleHelperPath() = %q, want %q", AppleHelperPath(), helper)
	}
}

func TestAppleProviderQueryMissingHelper(t *testing.T) {
	t.Setenv("COMMANDEM_GENERATE_HELPER", filepath.Join(t.TempDir(), "does-not-exist"))
	_, err := (appleProvider{}).Query("hello", 0)
	if err == nil || !strings.Contains(err.Error(), "commandem-generate helper not found") {
		t.Fatalf("expected missing-helper error, got %v", err)
	}
}

func TestAppleProviderQueryFailure(t *testing.T) {
	helper := fakeBin(t, "commandem-generate", "#!/bin/sh\necho boom >&2\nexit 1\n")
	t.Setenv("COMMANDEM_GENERATE_HELPER", helper)
	_, err := (appleProvider{}).Query("hello", 0)
	if err == nil || !strings.Contains(err.Error(), "boom") {
		t.Fatalf("expected a formatted helper failure, got %v", err)
	}
}

// --- structured-provider decorators -----------------------------------------

func TestConfiguredStructuredFullSurface(t *testing.T) {
	isolateHome(t)
	bin := fakeBin(t, "claude", argEchoScript+"/bin/cat\n")
	t.Setenv("COMMANDEM_CLAUDE_BIN", bin)

	cs := configuredStructured{configured: configuredProvider{
		base:  claudeProvider{},
		agent: "claude",
		opts:  QueryOptions{WorkingDir: t.TempDir()},
	}}
	if cs.Name() != "claude" {
		t.Errorf("Name() = %q", cs.Name())
	}
	_ = cs.Available()
	if cs.CostPerMillionTokens() <= 0 {
		t.Error("CostPerMillionTokens should be positive")
	}
	if out, err := cs.Query("hi", 10); err != nil || !strings.Contains(out, "hi") {
		t.Errorf("Query = %q, %v", out, err)
	}
	schema := map[string]any{"type": "object"}
	if out, err := cs.QueryStructured("hi", schema, 10); err != nil || !strings.Contains(out, "hi") {
		t.Errorf("QueryStructured = %q, %v", out, err)
	}

	// A configured agent outside claude/openai hits the explicit "does not
	// support structured output" branch.
	unsupported := configuredStructured{configured: configuredProvider{base: geminiProvider{}, agent: "gemini"}}
	if _, err := unsupported.QueryStructured("hi", schema, 10); err == nil || !strings.Contains(err.Error(), "does not support structured output") {
		t.Fatalf("expected an unsupported-agent error, got %v", err)
	}
}

func TestGuardedStructuredFullSurface(t *testing.T) {
	isolateHome(t)
	bin := fakeBin(t, "claude", argEchoScript+"/bin/cat\n")
	t.Setenv("COMMANDEM_CLAUDE_BIN", bin)

	sp, ok := AsStructuredProvider(guardedProvider{
		base: configuredProvider{base: claudeProvider{}, agent: "claude"},
		opts: QueryOptions{Project: "fixture", WorkingDir: t.TempDir()},
	})
	if !ok {
		t.Fatal("expected a structured provider")
	}
	if sp.Name() != "claude" || sp.CostPerMillionTokens() <= 0 {
		t.Errorf("Name/CostPerMillionTokens unexpected: %q %v", sp.Name(), sp.CostPerMillionTokens())
	}
	_ = sp.Available()
	if out, err := sp.Query("hi", 10); err != nil || !strings.Contains(out, "hi") {
		t.Errorf("Query = %q, %v", out, err)
	}
	schema := map[string]any{"type": "object"}
	if out, err := sp.QueryStructured("hi", schema, 10); err != nil || !strings.Contains(out, "hi") {
		t.Errorf("QueryStructured = %q, %v", out, err)
	}

	// The privacy gate guards QueryStructured exactly like Query.
	secret := "AKIA" + strings.Repeat("6", 16)
	if _, err := sp.QueryStructured("token="+secret, schema, 10); err == nil || !strings.Contains(err.Error(), "privacy gate blocked launch") {
		t.Fatalf("expected a privacy refusal, got %v", err)
	}
}

// --- router accuracy helpers --------------------------------------------

func TestBenchProviderQueryMustNeverRun(t *testing.T) {
	if _, err := (benchProvider{name: "x"}).Query("p", 1); err == nil {
		t.Error("benchProvider.Query must always error -- the benchmark must never call a model")
	}
}

func TestRenderRouterMarkdown(t *testing.T) {
	rep := runRouterBenchmark(routerCorpus, benchFleet())
	md := renderRouterMarkdown(rep)
	for _, want := range []string{
		"# Router accuracy", "## The fixed fleet", "## Headline", "## Per required-tier breakdown",
		"## Cost-quality frontier", "## Per-task detail", "## Interpretation (honest)",
	} {
		if !strings.Contains(md, want) {
			t.Errorf("rendered markdown missing section %q", want)
		}
	}
}

func TestMdEscape(t *testing.T) {
	if got := mdEscape("a|b\nc"); got != `a\|b c` {
		t.Errorf("mdEscape = %q", got)
	}
}

// --- local-model discovery ---------------------------------------------

func TestDefaultLocalEndpoints(t *testing.T) {
	eps := DefaultLocalEndpoints()
	if len(eps) != 4 {
		t.Fatalf("len(DefaultLocalEndpoints()) = %d, want 4", len(eps))
	}
	for _, want := range []string{":11434", ":1234", ":8000", ":8080"} {
		found := false
		for _, ep := range eps {
			if strings.Contains(ep, want) {
				found = true
			}
		}
		if !found {
			t.Errorf("no default endpoint contains %q: %v", want, eps)
		}
	}
}

// TestDiscoverLocalIsBoundedAndConsistent is environment-agnostic (the dev
// machine may or may not have a real local server running on a default port):
// it only asserts DiscoverLocal returns promptly and that its two return
// values are internally consistent, never that nothing is found.
func TestDiscoverLocalIsBoundedAndConsistent(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	url, models, found := DiscoverLocal(ctx)
	if found {
		if url == "" || len(models) == 0 {
			t.Errorf("found=true but url=%q models=%v", url, models)
		}
		isDefault := false
		for _, ep := range DefaultLocalEndpoints() {
			if ep == url {
				isDefault = true
			}
		}
		if !isDefault {
			t.Errorf("found url %q is not one of the default endpoints", url)
		}
	} else if url != "" || models != nil {
		t.Errorf("found=false but url=%q models=%v", url, models)
	}
}

// --- misc small helpers --------------------------------------------------

func TestConfiguredProviderCostPerMillionTokens(t *testing.T) {
	cp := configuredProvider{base: claudeProvider{model: "opus"}, agent: "claude"}
	if cp.CostPerMillionTokens() != 15.0 {
		t.Errorf("configuredProvider.CostPerMillionTokens = %v, want 15.0", cp.CostPerMillionTokens())
	}
}

func TestLoadAvg1DoesNotPanic(t *testing.T) {
	if LoadAvg1() < 0 {
		t.Error("LoadAvg1 should never be negative")
	}
}
