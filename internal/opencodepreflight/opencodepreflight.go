// Package opencodepreflight enforces the owner's OpenCode policy: OpenCode runs
// only on the GitHub Copilot subscription. The check is pure (inputs in, verdict
// out) so it can be tested with fixtures; ReadIntegrations is the one reader and
// selects only the integration column of the credential table, never a secret.
package opencodepreflight

import (
	"context"
	"fmt"
	"os/exec"
	"strings"
	"time"
)

const (
	// QualifiedVersion is the only OpenCode release whose help text is pinned
	// in test/fixtures/opencode-v2.4.4.
	QualifiedVersion = "v2.4.4"
	DisplayName      = "OpenCode"
	// AllowedIntegration is the one credential integration the owner permits.
	AllowedIntegration = "github-copilot"
	ModelPrefix        = "github-copilot/"
)

// RefusedEnv lists provider key variables that must be absent (or empty) in the
// spawn environment. Any other NAME ending in _API_KEY is refused as well.
var RefusedEnv = []string{
	"OPENAI_API_KEY", "ANTHROPIC_API_KEY", "OPENROUTER_API_KEY", "GROQ_API_KEY",
	"GEMINI_API_KEY", "GOOGLE_API_KEY", "GOOGLE_GENERATIVE_AI_API_KEY",
	"MISTRAL_API_KEY", "DEEPSEEK_API_KEY", "XAI_API_KEY", "TOGETHER_API_KEY",
	"FIREWORKS_API_KEY", "COHERE_API_KEY", "PERPLEXITY_API_KEY", "CEREBRAS_API_KEY",
	"AZURE_OPENAI_API_KEY", "AWS_ACCESS_KEY_ID", "AWS_SECRET_ACCESS_KEY", "AWS_BEARER_TOKEN_BEDROCK",
}

// Input is everything the verdict depends on.
type Input struct {
	Integrations []string // integration column of each credential row
	Env          []string // KEY=VALUE spawn environment
	Model        string   // provider/model; empty means the engine default
}

// Result is the verdict. Reason never contains a credential or env value.
type Result struct {
	OK     bool
	Reason string
}

func refuse(format string, a ...any) Result {
	return Result{Reason: "OpenCode runs only on the GitHub Copilot subscription: " + fmt.Sprintf(format, a...)}
}

// Check refuses everything except exactly one github-copilot credential, no key
// env vars, and (when set) a github-copilot/ model.
func Check(in Input) Result {
	copilot := 0
	for _, i := range in.Integrations {
		if i == AllowedIntegration {
			copilot++
			continue
		}
		return refuse("credential integration %q is not allowed", i)
	}
	if copilot != 1 {
		return refuse("expected exactly one %s credential, found %d", AllowedIntegration, copilot)
	}
	refused := map[string]bool{}
	for _, n := range RefusedEnv {
		refused[n] = true
	}
	for _, kv := range in.Env {
		name, val, _ := strings.Cut(kv, "=")
		if val == "" {
			continue
		}
		if refused[name] || strings.HasSuffix(name, "_API_KEY") {
			return refuse("environment variable %s is set (value not shown)", name)
		}
	}
	if in.Model != "" && !strings.HasPrefix(in.Model, ModelPrefix) {
		return refuse("model must start with %s", ModelPrefix)
	}
	return Result{OK: true}
}

// ParseIntegrations splits the one-column output of the credential query.
func ParseIntegrations(out string) []string {
	var r []string
	for _, l := range strings.Split(out, "\n") {
		if l = strings.TrimSpace(l); l != "" {
			r = append(r, l)
		}
	}
	return r
}

// ReadIntegrations lists integration_id for every row of table credential,
// read-only, and requires the github-copilot row to be flagged active. It
// selects no other column: never value, label or any token. (v2.4.4 names the
// column integration_id and has an active flag.)
func ReadIntegrations(dbPath string) ([]string, error) {
	run := func(q string) (string, error) {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		out, err := exec.CommandContext(ctx, "sqlite3", "-readonly", dbPath, q).Output()
		return string(out), err
	}
	out, err := run("SELECT integration_id FROM credential;")
	if err != nil {
		return nil, fmt.Errorf("read credential integrations: %w", err)
	}
	ids := ParseIntegrations(out)
	n, err := run("SELECT count(*) FROM credential WHERE integration_id='" + AllowedIntegration + "' AND active=1;")
	if err != nil {
		return nil, fmt.Errorf("read credential active flag: %w", err)
	}
	for _, id := range ids {
		if id == AllowedIntegration && strings.TrimSpace(n) != "1" {
			return nil, fmt.Errorf("the %s credential is not the active one", AllowedIntegration)
		}
	}
	return ids, nil
}
