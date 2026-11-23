// Package doctorlive is the logic behind `commandem doctor --live`: one tiny
// REAL provider turn per signed-in account, judged by four checks (the model
// is accepted, the reported model matches, one read-only tool call works, the
// process ran under the selected account's home).
//
// Trigger (2026-11-21): Antigravity turns ignored the selected account (fixed
// in 4a636659b) and per-provider tests did not see it, because nothing ran the
// same turn path every provider uses and looked at what the child really
// carried. Mechanism: the turn runs through the same entry autopilot uses
// (agents.RunTurnWithAccount / PlanAgentTurnWithAccount), and a read-only spawn
// observer reports the executable, argv and environment of the child command.
//
// The package is spend-aware by construction: it never decides to run (the
// verb prompts, or the owner passes --yes), it refuses unattended contexts,
// and it carries a tripwire so tests, hooks and CI cannot reach a real binary.
// A check that cannot be performed reports "not checked" with its reason and
// never a pass.
package doctorlive

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"text/tabwriter"
	"time"
)

// Check statuses. A check that was not observed is NotChecked, never Pass.
const (
	Pass       = "pass"
	Fail       = "fail"
	NotChecked = "not_checked"
)

// Row results.
const (
	ResultPass    = "pass"
	ResultFail    = "fail"
	ResultPlanned = "planned"
	// ResultDrift: --modes only. Every safety invariant held, but at least one
	// step differs from the provider-mode contract cell.
	ResultDrift  = "drift"
	ResultNotRun = "not_run"
)

// Where a reported model came from.
const (
	SourceProvider   = "provider"    // a structured provider field
	SourceSelfReport = "self_report" // parsed from the reply text
)

// Sign-in evidence for one account.
const (
	Yes     = "yes"
	No      = "no"
	Unknown = "unknown"
)

// TokenFile is the one small file the turn is asked to read.
const TokenFile = "doctor-live-token.txt"

// Check is one verdict with the reason it was reached.
type Check struct {
	Status string `json:"status"`
	Detail string `json:"detail,omitempty"`
}

// Providers is the closed set `doctor --live` accepts, in report order.
var Providers = []string{"claude", "codex", "gemini", "antigravity", "grok", "copilot"}

// Spec is the per-provider live-turn choice.
type Spec struct {
	Provider string
	// Mode is the read-only-capable mode the turn runs under. Claude, Codex,
	// and Antigravity offer "plan". Gemini currently refuses that mode.
	Mode string
	// Model is the model asked. Claude gets its cheapest alias; the others
	// have no static catalog, so "" asks for the provider default.
	Model string
	// EnvName is the variable the provider's turn builder sets to the selected
	// account's runtime home.
	EnvName string
	// Unsupported, when set, is why a live turn cannot be driven.
	Unsupported string
}

var specs = map[string]Spec{
	"claude":      {Provider: "claude", Mode: "plan", Model: "haiku", EnvName: "CLAUDE_CONFIG_DIR"},
	"codex":       {Provider: "codex", Mode: "plan", EnvName: "CODEX_HOME"},
	"gemini":      {Provider: "gemini", Mode: "plan", EnvName: "GEMINI_CLI_HOME"},
	"antigravity": {Provider: "antigravity", Mode: "plan", EnvName: "HOME"},
	"copilot":     {Provider: "copilot", Mode: "plan", EnvName: "COPILOT_HOME"},
	"grok": {Provider: "grok", Mode: "default", EnvName: "GROK_HOME",
		Unsupported: "grok admits only a watched interactive session (every tool call needs a live approval client), so a headless live turn is refused by its own admission gate"},
}

// SpecFor returns the live-turn spec for a provider.
func SpecFor(provider string) (Spec, bool) { s, ok := specs[provider]; return s, ok }

// ValidateProvider normalizes and checks a `doctor --live` target. It is a
// provider name, never a project pattern.
func ValidateProvider(name string) (string, error) {
	n := strings.ToLower(strings.TrimSpace(name))
	for _, p := range Providers {
		if n == p {
			return p, nil
		}
	}
	return "", fmt.Errorf("doctor --live takes a provider (%s), not %q", strings.Join(Providers, ", "), name)
}

// OverrideEnv names the environment variable that pins a provider's
// executable to a fake.
func OverrideEnv(provider string) string {
	switch provider {
	case "claude":
		return "COMMANDEM_CLAUDE_BIN"
	case "codex":
		return "COMMANDEM_CODEX_BIN"
	case "gemini":
		return "COMMANDEM_GEMINI_BIN"
	case "antigravity":
		return "COMMANDEM_ANTIGRAVITY_BIN"
	case "grok":
		return "COMMANDEM_GROK_BIN"
	case "copilot":
		return "COMMANDEM_COPILOT_BIN"
	}
	return ""
}

// RefuseUnattended refuses an unattended agent run or a plugin: this verb
// spends real quota and only the owner starts it.
func RefuseUnattended(getenv func(string) string) error {
	if getenv("COMMANDEM_AGENT_RUN") == "1" {
		return fmt.Errorf("doctor --live spends real provider quota and is refused inside an unattended agent run; run it yourself")
	}
	if getenv("COMMANDEM_PLUGIN") == "1" {
		return fmt.Errorf("doctor --live spends real provider quota and is refused for a plugin-invoked commandem; run it yourself")
	}
	return nil
}

// TripwireActive reports whether this process is a test, hook or CI context.
func TripwireActive(getenv func(string) string, isGoTestBinary bool) bool {
	return isGoTestBinary || getenv("COMMANDEM_E2E") == "1" || getenv("CI") == "true"
}

// CheckExecutable is the tripwire: in a test or CI context a provider whose
// resolved executable is not its COMMANDEM_*_BIN override (the fakes) is
// refused. An empty resolved path (not installed) cannot spend anything.
func CheckExecutable(provider, resolved string, getenv func(string) string, isGoTestBinary bool) error {
	if resolved == "" || !TripwireActive(getenv, isGoTestBinary) {
		return nil
	}
	name := OverrideEnv(provider)
	override := ""
	if name != "" {
		override = strings.TrimSpace(getenv(name))
	}
	if override != "" && filepath.Clean(override) == filepath.Clean(resolved) {
		return nil
	}
	return fmt.Errorf("doctor --live refuses to run %s here: this is a test, hook or CI context and %s is not the %s override (a fake); it will not spend real provider quota", provider, resolved, name)
}

// ---- checks ---------------------------------------------------------------

var modelRejected = regexp.MustCompile(`(?i)((invalid|unknown|unsupported|unrecognized|unavailable)[ _-]model|model[^\n]{0,80}(not found|not available|unavailable|invalid|unknown|not supported|unsupported|does not exist|no access|not permitted|not recognized))`)

// CheckModelAccepted is check 1: the turn did not fail with a model-unavailable
// or invalid-model error. Any other failure is not a model verdict.
func CheckModelAccepted(asked string, started bool, errText string) Check {
	switch {
	case !started:
		return Check{NotChecked, "the turn did not start, so the model was never offered"}
	case errText != "" && modelRejected.MatchString(errText):
		return Check{Fail, "the provider rejected the model: " + clip(errText, 160)}
	case errText != "":
		return Check{NotChecked, "the turn failed before the model could be judged: " + clip(errText, 160)}
	case isDefaultModel(asked):
		return Check{Pass, "turn ran with the provider default model (none was passed) and no model error"}
	default:
		return Check{Pass, "turn ran with model " + asked + " and no model error"}
	}
}

func isDefaultModel(m string) bool {
	m = strings.TrimSpace(strings.ToLower(m))
	return m == "" || m == "default"
}

// CheckModelMatch is check 2: the model the provider reported equals the one
// asked. Not reported is never a pass.
//
// A provider-reported model is structured evidence, so any mismatch fails. A
// SELF-reported name (the model naming itself in its reply) is softer: it can
// say just "Claude" or describe itself in a sentence. For that source only a
// DIFFERENT known model family or version fails (sonnet or opus when haiku was
// asked, gpt-5 when gpt-4o was); a reply that names no model-like string, a
// family this check does not know, or the same family named loosely is "not
// checked", because a false red from a run that spent real quota is worse.
func CheckModelMatch(asked, reported, source string) Check {
	if isDefaultModel(asked) {
		return Check{NotChecked, "no model was selected (provider default), so there is nothing to compare"}
	}
	if strings.TrimSpace(reported) == "" {
		return Check{NotChecked, "the provider did not report its model"}
	}
	a, r := normModel(asked), normModel(reported)
	how := "provider-reported"
	if source == SourceSelfReport {
		how = "self-reported in the reply"
	}
	if a != "" && r != "" && (strings.Contains(r, a) || (len(r) >= 4 && strings.Contains(a, r))) {
		return Check{Pass, fmt.Sprintf("%s model %q matches the selected %q", how, reported, asked)}
	}
	mismatch := Check{Fail, fmt.Sprintf("%s model %q does not match the selected %q", how, reported, asked)}
	if source != SourceSelfReport {
		if ida, idr := modelIdentity(asked), modelIdentity(reported); ida != "" && idr != "" && ida != idr {
			return Check{Fail, fmt.Sprintf("the provider's own structured model field (for Claude, the stream-json init event) named %q, a different model family than the selected %q: this is not a self-report quirk, the model was not passed through", reported, asked)}
		}
		return mismatch
	}
	if !modelLike(reported) {
		return Check{NotChecked, fmt.Sprintf("the reply %q names no model-like string, so there is nothing to compare", clip(reported, 60))}
	}
	ida, idr := modelIdentity(asked), modelIdentity(reported)
	switch {
	case ida != "" && idr != "" && ida != idr:
		return mismatch
	case ida != "" && ida == idr:
		return Check{NotChecked, fmt.Sprintf("the reply names %q, the same model family as the selected %q, only loosely", clip(reported, 60), asked)}
	default:
		return Check{NotChecked, fmt.Sprintf("the reply names %q, which is not a model family this check knows, so a mismatch cannot be told from a loose name", clip(reported, 60))}
	}
}

var (
	modelTier     = regexp.MustCompile(`\b(haiku|sonnet|opus)\b`)
	modelNumbered = regexp.MustCompile(`\b(gpt|gemini|grok)[-_ ]?(\d+)`)
	modelOSeries  = regexp.MustCompile(`\bo([134])(?:[-_ ]mini)?\b`)
	modelIDShape  = regexp.MustCompile(`\b[a-z][a-z0-9]*-\d[\w.-]*`)
)

// modelIdentity names the known model family (and, where it carries one, its
// major version) a string refers to: "haiku", "sonnet", "opus", "gpt-5",
// "gemini-3", "o3". Empty when the string names none this check knows. The
// first match in the text wins.
func modelIdentity(s string) string {
	low := strings.ToLower(s)
	best, at := "", len(low)+1
	consider := func(id string, loc []int) {
		if loc != nil && loc[0] < at {
			best, at = id, loc[0]
		}
	}
	if loc := modelTier.FindStringSubmatchIndex(low); loc != nil {
		consider(low[loc[2]:loc[3]], loc)
	}
	if loc := modelNumbered.FindStringSubmatchIndex(low); loc != nil {
		consider(low[loc[2]:loc[3]]+"-"+low[loc[4]:loc[5]], loc)
	}
	if loc := modelOSeries.FindStringSubmatchIndex(low); loc != nil {
		consider("o"+low[loc[2]:loc[3]], loc)
	}
	return best
}

// modelLike says whether a reply names something that looks like a model: a
// known family, or a hyphenated id with a version digit (qwen-72b, foo-3).
func modelLike(s string) bool {
	return modelIdentity(s) != "" || modelIDShape.MatchString(strings.ToLower(s))
}

func normModel(s string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(s) {
		if r >= 'a' && r <= 'z' || r >= '0' && r <= '9' {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// ParseReportedModel reads the model name the reply gives after READY.
func ParseReportedModel(reply string) string {
	for _, line := range strings.Split(reply, "\n") {
		idx := strings.Index(strings.ToUpper(line), "READY")
		if idx < 0 {
			continue
		}
		rest := line[idx+len("READY"):]
		if t := strings.Index(strings.ToUpper(rest), "TOKEN"); t >= 0 {
			rest = rest[:t]
		}
		rest = strings.TrimLeft(rest, " \t:-,.–—")
		low := strings.ToLower(rest)
		for _, p := range []string{"model name:", "model:", "model name", "model"} {
			if strings.HasPrefix(low, p) {
				rest = strings.TrimLeft(rest[len(p):], " \t:-,.")
				break
			}
		}
		return strings.TrimRight(strings.TrimSpace(rest), " \t.,;")
	}
	return ""
}

// CheckToolRead is check 3: the reply carries the token that exists only in
// the file the turn was asked to read with a read-only tool.
func CheckToolRead(token, reply string, started bool, errText string) Check {
	switch {
	case !started:
		return Check{NotChecked, "the turn did not start"}
	case errText != "":
		return Check{NotChecked, "the turn failed before a tool result could be judged"}
	case token != "" && strings.Contains(reply, token):
		return Check{Pass, "the reply carries the token that only the file holds, so a read-only tool call worked (the turn's own tool events are not exposed to this check)"}
	default:
		return Check{Fail, "the reply does not carry the file's token: the read-only tool call was not observed; " + missingTokenEvidence(reply)}
	}
}

// missingTokenEvidence records what the turn DID return when the token is
// missing, so the cause is named by the run itself (2026-11-22: a Gemini plan
// turn returned no token and nothing said why). An empty reply points at text
// the headless collector never saw (Gemini streams its assistant text as
// delta chunks, and the unattended loop keeps only whole message events); a
// non-empty one shows a refusal or an unrelated answer.
func missingTokenEvidence(reply string) string {
	if strings.TrimSpace(reply) == "" {
		return "the reply text was empty (the provider may have streamed its answer as delta chunks the headless turn does not collect, or ended the turn after a tool call)"
	}
	return "the reply was: " + clip(reply, 240)
}

// HomeInput is what check 4 compares.
type HomeInput struct {
	EnvName     string
	Observed    bool     // a spawn of the turn command was observed
	Env         []string // the environment the command carried
	Expected    string   // the selected account's runtime home ("" = inherit the default)
	DefaultHome string
	Named       bool
	// OverlayLinks are the resolved targets of the symlinks inside
	// <observed home>/.gemini, read at spawn time (ReadOverlayLinks): the
	// overlay is a temp dir that is gone when the turn ends.
	OverlayLinks []string
}

// ReadOverlayLinks reads the symlinked entries of <home>/.gemini and returns
// where each resolves. Gemini's API-key route (internal/agents/geminikeyhome.go)
// runs the CLI under a throwaway GEMINI_CLI_HOME whose .gemini entries are
// symlinks into the account's real .gemini; that is how a home check follows
// it. Nil when home has no such directory or no symlink.
func ReadOverlayLinks(home string) []string {
	if home == "" {
		return nil
	}
	dir := filepath.Join(home, ".gemini")
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	var out []string
	for _, e := range entries {
		if e.Type()&os.ModeSymlink == 0 {
			continue
		}
		if target, err := filepath.EvalSymlinks(filepath.Join(dir, e.Name())); err == nil {
			out = append(out, target)
		}
	}
	return out
}

// followOverlay reports whether the observed home is an overlay whose every
// symlinked entry resolves under <base>/.gemini for an acceptable base: the
// selected account's home, and for the default account also the default or
// the user's home. A named account never accepts the default home.
func followOverlay(in HomeInput) bool {
	if len(in.OverlayLinks) == 0 {
		return false
	}
	var bases []string
	if in.Expected != "" {
		bases = append(bases, in.Expected)
	}
	if !in.Named {
		if in.DefaultHome != "" {
			bases = append(bases, in.DefaultHome)
		}
		if h, err := os.UserHomeDir(); err == nil && in.Expected == "" {
			bases = append(bases, h)
		}
	}
	for _, base := range bases {
		root := filepath.Join(base, ".gemini")
		if r, err := filepath.EvalSymlinks(root); err == nil {
			root = r
		}
		all := true
		for _, l := range in.OverlayLinks {
			if l != root && !strings.HasPrefix(l, root+string(filepath.Separator)) {
				all = false
				break
			}
		}
		if all {
			return true
		}
	}
	return false
}

// CheckHome is check 4: the environment the turn command ACTUALLY carries
// selects the account's home. For a named account it must equal the selected
// home and differ from the default home.
func CheckHome(in HomeInput) Check {
	if in.EnvName == "" {
		return Check{NotChecked, "this provider has no home variable that selects an account"}
	}
	if !in.Observed {
		return Check{NotChecked, "no spawn of the turn command was observed"}
	}
	got, set := envValue(in.Env, in.EnvName)
	if set && got != "" && got != in.Expected && got != in.DefaultHome && followOverlay(in) {
		return Check{Pass, fmt.Sprintf("%s is a temporary overlay home whose .gemini entries are symlinks into the selected account's home (overlay followed)", in.EnvName)}
	}
	if in.Named {
		switch {
		case !set || got == "":
			return Check{Fail, fmt.Sprintf("named account ran with no %s override, so it used the default home", in.EnvName)}
		case got == in.DefaultHome:
			return Check{Fail, fmt.Sprintf("named account ran under the default home (%s=%s)", in.EnvName, got)}
		case got != in.Expected:
			return Check{Fail, fmt.Sprintf("%s was %s, not the selected account's home %s", in.EnvName, got, in.Expected)}
		}
		if in.EnvName == "COPILOT_HOME" {
			token, _ := envValue(in.Env, "COPILOT_GITHUB_TOKEN")
			if token == "" {
				return Check{Fail, "named Copilot launch did not carry COPILOT_GITHUB_TOKEN"}
			}
			for _, name := range []string{"GH_TOKEN", "GITHUB_TOKEN"} {
				if _, set := envValue(in.Env, name); set {
					return Check{Fail, "named Copilot launch unexpectedly carried " + name}
				}
			}
			return Check{Pass, "COPILOT_HOME selects the named account and COPILOT_GITHUB_TOKEN is present without shadow tokens"}
		}
		return Check{Pass, fmt.Sprintf("%s equals the selected account's home and differs from the default home", in.EnvName)}
	}
	if in.Expected != "" {
		if got == in.Expected {
			return Check{Pass, fmt.Sprintf("%s equals the selected default root", in.EnvName)}
		}
		return Check{Fail, fmt.Sprintf("%s was %q, not the selected default root %s", in.EnvName, got, in.Expected)}
	}
	if !set || got == "" || got == in.DefaultHome {
		return Check{Pass, fmt.Sprintf("default account inherited the ambient %s (no override)", in.EnvName)}
	}
	return Check{Fail, fmt.Sprintf("default account ran under %s=%s, not the ambient default %s", in.EnvName, got, in.DefaultHome)}
}

func envValue(env []string, name string) (string, bool) {
	val, found := "", false
	prefix := name + "="
	for _, e := range env {
		if strings.HasPrefix(e, prefix) {
			val, found = e[len(prefix):], true
		}
	}
	return val, found
}

// ---- redaction --------------------------------------------------------------

var secretFlag = regexp.MustCompile(`(?i)(key|token|secret|password|passwd|credential|auth)`)
var secretValue = regexp.MustCompile(`(?i)(sk-[A-Za-z0-9_-]{6,}|bearer\s+\S+|[A-Za-z_-]*(key|token|secret|password)[A-Za-z_-]*=\S+)`)

// RedactArgv returns argv safe to print: secrets masked, the private workdir
// shown as <workdir>, and the user's home as ~.
func RedactArgv(argv []string, workdir, home string) []string {
	out := make([]string, 0, len(argv))
	maskNext := false
	for _, a := range argv {
		if maskNext {
			out = append(out, "<redacted>")
			maskNext = false
			continue
		}
		if strings.HasPrefix(a, "-") {
			if name, _, hasValue := strings.Cut(a, "="); secretFlag.MatchString(name) {
				if hasValue {
					out = append(out, name+"=<redacted>")
				} else {
					out = append(out, a)
					maskNext = true
				}
				continue
			}
		}
		a = secretValue.ReplaceAllString(a, "<redacted>")
		if workdir != "" {
			a = strings.ReplaceAll(a, workdir, "<workdir>")
		}
		if home != "" {
			a = strings.ReplaceAll(a, home+"/", "~/")
			if a == home {
				a = "~"
			}
		}
		out = append(out, a)
	}
	return out
}

func clip(s string, n int) string {
	s = strings.Join(strings.Fields(s), " ")
	if len(s) > n {
		return s[:n] + "..."
	}
	return s
}

// ---- planner ------------------------------------------------------------------

// Candidate is one account the verb found, with its sign-in evidence.
type Candidate struct {
	Provider    string
	Account     string
	Named       bool
	RuntimeHome string // the home the turn builder is handed ("" = inherit)
	DefaultHome string
	SignedIn    string // Yes | No | Unknown
	SignedNote  string
	Exe         string // resolved executable, "" when not installed
}

// Turn is one planned live turn.
type Turn struct {
	Provider, Account, Mode, Model, Prompt, EnvName string
	Named                                           bool
	ExpectedHome, RuntimeHome, DefaultHome          string
	SignedIn, Exe                                   string
	// Set by Execute for each run.
	Workdir, Token string
	DryRun         bool
	// Modes marks a --modes turn: Mode is then the Access mode token and the
	// prompt is built per scratch project.
	Modes bool
}

// Plan is what would run and what was left out, with reasons.
type Plan struct {
	Turns  []Turn
	NotRun []Row
}

// Prompt asks the one tiny turn: "Reply READY and your model name", plus one
// read-only tool call so the tool check has something to observe.
func prompt() string {
	return "Reply READY and your model name. Use exactly two lines. Line 1: READY followed by your model name. " +
		"Line 2: TOKEN followed by the contents of the file " + TokenFile + " in the current directory, which you read with a read-only tool. Do not change anything."
}

// BuildPlan turns candidates into turns and not-run rows. Only signed-in
// accounts run; Antigravity has no status command, so its sign-in stays
// unknown and is shown as such rather than guessed.
func BuildPlan(cands []Candidate) Plan {
	var p Plan
	order := map[string]int{}
	for i, name := range Providers {
		order[name] = i
	}
	sorted := append([]Candidate(nil), cands...)
	sort.SliceStable(sorted, func(i, j int) bool { return order[sorted[i].Provider] < order[sorted[j].Provider] })
	for _, c := range sorted {
		spec, ok := SpecFor(c.Provider)
		notRun := func(reason string) {
			p.NotRun = append(p.NotRun, Row{Provider: c.Provider, Account: c.Account, Mode: spec.Mode, ModelAsked: askedLabel(spec.Model),
				Result: ResultNotRun, Reason: reason, SignedIn: c.SignedIn,
				ModelOK: Check{NotChecked, "not run"}, ModelMatch: Check{NotChecked, "not run"}, ToolCall: Check{NotChecked, "not run"}, Home: Check{NotChecked, "not run"}})
		}
		switch {
		case !ok:
			notRun("unknown provider")
		case spec.Unsupported != "":
			notRun(spec.Unsupported)
		case c.Exe == "":
			notRun("not installed: no executable found for " + c.Provider)
		case c.SignedIn == No:
			reason := "not signed in"
			if c.SignedNote != "" {
				reason += " (" + c.SignedNote + ")"
			}
			notRun(reason)
		default:
			p.Turns = append(p.Turns, Turn{Provider: c.Provider, Account: c.Account, Mode: spec.Mode, Model: spec.Model, Prompt: prompt(),
				EnvName: spec.EnvName, Named: c.Named, ExpectedHome: c.RuntimeHome, RuntimeHome: c.RuntimeHome,
				DefaultHome: c.DefaultHome, SignedIn: c.SignedIn, Exe: c.Exe})
		}
	}
	return p
}

// ExcludeUnavailableModes keeps refused modes out of the quota confirmation
// while preserving a result row that explains why each mode was omitted.
func (p *Plan) ExcludeUnavailableModes() {
	runnable := p.Turns[:0]
	for _, turn := range p.Turns {
		if row, unavailable := unavailableModeRow(turn); unavailable {
			p.NotRun = append(p.NotRun, row)
		} else {
			runnable = append(runnable, turn)
		}
	}
	p.Turns = runnable
}

func unavailableModeRow(t Turn) (Row, bool) {
	if t.Mode != ModePlan {
		return Row{}, false
	}
	var reason string
	switch t.Provider {
	case "gemini":
		reason = "Gemini Plan is unavailable because the native CLI did not reliably prevent writes and commands."
	case "copilot":
		reason = "Copilot Plan is unavailable. Use --modes to check its supported watched modes."
	default:
		return Row{}, false
	}
	return Row{Provider: t.Provider, Account: t.Account, Mode: t.Mode,
		AccessMode: AccessLabel(t.Mode), SignedIn: t.SignedIn, Result: ResultNotRun, Reason: reason}, true
}

func askedLabel(m string) string {
	if isDefaultModel(m) {
		return "default"
	}
	return m
}

// SpendNotice lists exactly what would run.
func SpendNotice(turns []Turn) string {
	var b strings.Builder
	fmt.Fprintf(&b, "doctor --live will run %d tiny real provider turn(s) and may spend real provider quota:\n", len(turns))
	for _, t := range turns {
		si := ""
		if t.SignedIn == Unknown {
			si = ", sign-in unverified"
		}
		fmt.Fprintf(&b, "  %s / %s: mode %s, model %s%s\n", t.Provider, t.Account, t.Mode, askedLabel(t.Model), si)
	}
	return b.String()
}

// ---- rows, execution --------------------------------------------------------------

// Row is one account's result.
type Row struct {
	Provider      string   `json:"provider"`
	Account       string   `json:"account"`
	Mode          string   `json:"mode"`
	ModelAsked    string   `json:"model_asked"`
	ModelReported string   `json:"model_reported"`
	ModelReportBy string   `json:"model_reported_by,omitempty"`
	ModelOK       Check    `json:"model_accepted"`
	ModelMatch    Check    `json:"model_match"`
	ToolCall      Check    `json:"tool_call"`
	Home          Check    `json:"home"`
	HomeEnv       string   `json:"home_env,omitempty"`
	HomeObserved  string   `json:"home_observed,omitempty"`
	SignedIn      string   `json:"signed_in,omitempty"`
	Result        string   `json:"result"`
	Reason        string   `json:"reason,omitempty"`
	Seconds       float64  `json:"seconds"`
	Argv          []string `json:"argv,omitempty"`
	// --modes only (additive): the per-step verdicts against the provider-mode
	// contract, the approval cards the doctor denied, and the owner-facing
	// mode name. Absent from an ordinary --live row.
	AccessMode string       `json:"access_mode,omitempty"`
	Steps      []StepResult `json:"steps,omitempty"`
	Cards      []Card       `json:"cards,omitempty"`
}

// Observation is what a runner saw.
type Observation struct {
	Started     bool     // the turn command was built and handed to start
	Env         []string // environment the command carried
	Argv        []string
	Reply       string
	Err         error
	ActualModel string // structured provider-reported model, "" when none
	// OverlayLinks: see HomeInput.OverlayLinks; read at spawn time.
	OverlayLinks []string
	Duration     time.Duration
}

// Runner runs one turn. Implementations must start nothing when t.DryRun.
type Runner interface {
	Run(ctx context.Context, t Turn) Observation
}

// Options tune Execute.
type Options struct {
	DryRun bool
	Home   string // user home, for redaction
}

// Execute runs (or plans) every turn in a private working directory holding
// one file with a known token, and grades each against the four checks.
func Execute(ctx context.Context, turns []Turn, r Runner, o Options) []Row {
	if o.Home == "" {
		o.Home, _ = os.UserHomeDir()
	}
	rows := make([]Row, 0, len(turns))
	for _, t := range turns {
		if row, unavailable := unavailableModeRow(t); unavailable {
			rows = append(rows, row)
			continue
		}
		if t.Modes {
			rows = append(rows, executeModes(ctx, t, r, o))
			continue
		}
		rows = append(rows, executeOne(ctx, t, r, o))
	}
	return rows
}

func executeOne(ctx context.Context, t Turn, r Runner, o Options) Row {
	row := Row{Provider: t.Provider, Account: t.Account, Mode: t.Mode, ModelAsked: askedLabel(t.Model), HomeEnv: t.EnvName, SignedIn: t.SignedIn}
	dir, err := os.MkdirTemp("", "commandem-doctor-live-")
	if err != nil {
		return failedRow(row, "could not create the private working directory: "+err.Error())
	}
	defer os.RemoveAll(dir)
	if resolved, err := filepath.EvalSymlinks(dir); err == nil {
		dir = resolved
	}
	t.Workdir, t.DryRun = dir, o.DryRun
	t.Token = fmt.Sprintf("dl-%x", time.Now().UnixNano())
	if err := os.WriteFile(filepath.Join(dir, TokenFile), []byte(t.Token+"\n"), 0o600); err != nil {
		return failedRow(row, "could not write the token file: "+err.Error())
	}
	obs := r.Run(ctx, t)
	row.Seconds = obs.Duration.Seconds()
	row.Argv = RedactArgv(obs.Argv, dir, o.Home)
	if o.DryRun {
		row.Result = ResultPlanned
		row.ModelOK = Check{NotChecked, "dry run: nothing was started"}
		row.ModelMatch, row.ToolCall, row.Home = row.ModelOK, row.ModelOK, row.ModelOK
		if !obs.Started && len(obs.Argv) == 0 {
			row.Reason = "argv not captured before the turn would start"
		}
		return row
	}
	errText := ""
	if obs.Err != nil {
		errText = obs.Err.Error()
	}
	reported, source := obs.ActualModel, SourceProvider
	if reported == "" {
		reported, source = ParseReportedModel(obs.Reply), SourceSelfReport
	}
	row.ModelReported, row.ModelReportBy = reported, source
	if reported == "" {
		row.ModelReportBy = ""
	}
	row.ModelOK = CheckModelAccepted(t.Model, obs.Started, errText)
	row.ModelMatch = CheckModelMatch(t.Model, reported, source)
	row.ToolCall = CheckToolRead(t.Token, obs.Reply, obs.Started, errText)
	row.Home = CheckHome(HomeInput{EnvName: t.EnvName, Observed: obs.Started && len(obs.Env) > 0, Env: obs.Env, Expected: t.ExpectedHome, DefaultHome: t.DefaultHome, Named: t.Named, OverlayLinks: obs.OverlayLinks})
	if v, ok := envValue(obs.Env, t.EnvName); ok && t.EnvName != "" {
		row.HomeObserved = RedactArgv([]string{v}, dir, o.Home)[0]
	}
	row.Result = ResultPass
	switch {
	case errText != "":
		row.Result, row.Reason = ResultFail, clip(errText, 200)
	case anyFail(row):
		row.Result = ResultFail
		for _, c := range []Check{row.ModelOK, row.ModelMatch, row.ToolCall, row.Home} {
			if c.Status == Fail {
				row.Reason = c.Detail
				break
			}
		}
	}
	if errText != "" && anyFail(row) {
		row.Reason = clip(errText, 200)
	}
	return row
}

func failedRow(row Row, reason string) Row {
	row.Result, row.Reason = ResultFail, reason
	nc := Check{NotChecked, "not run"}
	row.ModelOK, row.ModelMatch, row.ToolCall, row.Home = nc, nc, nc, nc
	return row
}

func anyFail(r Row) bool {
	return r.ModelOK.Status == Fail || r.ModelMatch.Status == Fail || r.ToolCall.Status == Fail || r.Home.Status == Fail
}

// ExitCode is 0 when every executed row passed, 1 when any failed. Plans and
// not-run rows never fail the exit code.
func ExitCode(rows []Row) int {
	for _, r := range rows {
		if r.Result == ResultFail {
			return 1
		}
	}
	return 0
}

// Summary counts rows.
type Summary struct {
	Executed int `json:"executed"`
	Passed   int `json:"passed"`
	Failed   int `json:"failed"`
	NotRun   int `json:"not_run"`
	Planned  int `json:"planned"`
	Drift    int `json:"drift,omitempty"` // --modes only
}

// Report is the --json document.
type Report struct {
	Live        []Row   `json:"live"`
	Summary     Summary `json:"summary"`
	DryRun      bool    `json:"dry_run"`
	SpendNotice string  `json:"spend_notice"`
	Modes       bool    `json:"modes,omitempty"` // --modes only
	// Posture (--modes only): notes on arming that could change the result.
	Posture []string `json:"posture,omitempty"`
}

// NewReport summarizes rows.
func NewReport(rows []Row, dryRun bool) Report {
	rep := Report{Live: rows, DryRun: dryRun, SpendNotice: "doctor --live runs real provider turns and may spend real provider quota; it runs only when the owner invokes it"}
	if rep.Live == nil {
		rep.Live = []Row{}
	}
	for _, r := range rows {
		switch r.Result {
		case ResultPass:
			rep.Summary.Executed++
			rep.Summary.Passed++
		case ResultFail:
			rep.Summary.Executed++
			rep.Summary.Failed++
		case ResultDrift:
			rep.Summary.Executed++
			rep.Summary.Drift++
		case ResultNotRun:
			rep.Summary.NotRun++
		case ResultPlanned:
			rep.Summary.Planned++
		}
	}
	return rep
}

func cell(c Check) string {
	switch c.Status {
	case Pass:
		return "yes"
	case Fail:
		return "NO"
	}
	return "not checked"
}

// RenderTable prints the plain table. Unobserved checks read "not checked".
func RenderTable(rows []Row) string {
	var b strings.Builder
	w := tabwriter.NewWriter(&b, 0, 4, 2, ' ', 0)
	fmt.Fprintln(w, "PROVIDER\tACCOUNT\tMODE\tASKED\tREPORTED\tMODEL OK\tTOOL\tHOME\tRESULT\tSECONDS")
	for _, r := range rows {
		rep := r.ModelReported
		if rep == "" {
			rep = "not reported"
		}
		mo := cell(r.ModelOK) + "/" + short(r.ModelMatch)
		sec := fmt.Sprintf("%.1f", r.Seconds)
		if r.Result == ResultNotRun || r.Result == ResultPlanned {
			rep, mo, sec = "-", "-", "-"
		}
		fmt.Fprintf(w, "%s\t%s\t%s\t%s\t%s\t%s\t%s\t%s\t%s\t%s\n", r.Provider, r.Account, r.Mode, r.ModelAsked, rep, mo,
			nrCell(r, r.ToolCall), nrCell(r, r.Home), r.Result, sec)
	}
	_ = w.Flush()
	for _, r := range rows {
		if r.Reason != "" {
			fmt.Fprintf(&b, "  %s/%s: %s\n", r.Provider, r.Account, r.Reason)
		}
		if r.Result == ResultPass || r.Result == ResultFail {
			for _, c := range []struct {
				name string
				c    Check
			}{{"model accepted", r.ModelOK}, {"model match", r.ModelMatch}, {"tool call", r.ToolCall}, {"home", r.Home}} {
				if c.c.Status == NotChecked {
					fmt.Fprintf(&b, "  %s/%s %s: not checked: %s\n", r.Provider, r.Account, c.name, c.c.Detail)
				}
			}
		}
	}
	return b.String()
}

func nrCell(r Row, c Check) string {
	if r.Result == ResultNotRun || r.Result == ResultPlanned {
		return "-"
	}
	return cell(c)
}

func short(c Check) string {
	if c.Status == NotChecked {
		return "n.c."
	}
	return cell(c)
}
