package brief

// Standard directive MODULES: the opt-in, configurable fleet rules that render
// ABOVE the user's hand-written directives.md prose and propagate through
// `commandem brief` into every project's CLAUDE.md. Unlike directives.md (free
// user prose), these are toggles with parameters -- "use a pseudonym or not",
// "test locally or on remote CI", "enforce commit conventions or not" -- because
// those are per-user/per-fleet CHOICES, not universal truths. Configured via
// `commandem onboard`; stored as machine-managed TOML beside the other state.

import (
	"fmt"
	"os"
	"sort"
	"strings"

	"github.com/BurntSushi/toml"

	"github.com/CommandemAI/commandem/internal/commitidentity"
	"github.com/CommandemAI/commandem/internal/store"
	"github.com/CommandemAI/commandem/internal/support"
)

// ModuleConfigPath is the machine-managed config for the standard modules.
// Separate from directives.md (which stays pure user prose) so `onboard` can
// rewrite it cleanly without comment-preserving surgery.
func ModuleConfigPath() string { return support.Path("directives-config.toml") }

// ModuleConfig is the enabled/parameterized state of every standard module.
type ModuleConfig struct {
	Privacy        PrivacyModule `toml:"privacy"`
	Secrets        Toggle        `toml:"secrets"`
	FinishHonestly FinishModule  `toml:"finish_honestly"`
	CommitHygiene  Toggle        `toml:"commit_hygiene"`

	// Bundled workflow modules (modules_extra.go). Additive: a config file
	// written before these existed simply lacks the keys.
	AskOptions       Toggle `toml:"ask_options"`
	Workbench        Toggle `toml:"workbench"`
	RoadmapCurrent   Toggle `toml:"roadmap_current"`
	BoardScope       Toggle `toml:"board_scope"`
	NoPublish        Toggle `toml:"no_publish"`
	BackgroundWait   Toggle `toml:"background_wait"`
	RenameFolder     Toggle `toml:"rename_folder"`
	Causal           Toggle `toml:"causal"`
	ValidateSample   Toggle `toml:"validate_sample"`
	Lanes            Toggle `toml:"lanes"`
	AmericanSpelling Toggle `toml:"american_spelling"`
	ReplyHeadings    Toggle `toml:"reply_headings"`
	FanOut           Toggle `toml:"fan_out"`

	// The three chat rules added with migration chat-rules-2026-12-08.
	NameSubagents    Toggle `toml:"name_subagents_by_role"`
	NameThings       Toggle `toml:"name_things_not_ids"`
	ScannableReplies Toggle `toml:"scannable_replies"`

	// Migrations lists the one-time config migrations already applied
	// (space separated; a string keeps ModuleConfig comparable).
	Migrations string `toml:"migrations"`
}

// Toggle is a plain on/off module.
type Toggle struct {
	Enabled bool `toml:"enabled"`
}

// PrivacyModule: don't leak personal identifying info. Two INDEPENDENT knobs:
// a pseudonym (empty = free to use a real name) and hide_email (use a GitHub
// noreply address in commits). You can hide your email without adopting a
// pseudonym, and vice versa.
type PrivacyModule struct {
	Enabled   bool   `toml:"enabled"`
	Pseudonym string `toml:"pseudonym"`  // "" = no pseudonym requirement
	HideEmail bool   `toml:"hide_email"` // commit with a GitHub noreply email
}

// FinishModule: verify before claiming done. Tests run "local" (default; the
// user cares about burning CI minutes) or "remote" (CI, for those who don't).
type FinishModule struct {
	Enabled bool   `toml:"enabled"`
	Tests   string `toml:"tests"` // "local" | "remote"
}

// DefaultModuleConfig reflects the sensible fleet default: the two pure-safety
// modules on, finish-honestly on with LOCAL tests, commit-hygiene off (opt-in,
// since it feels heavy in throwaway/course repos). Every choice is editable.
func DefaultModuleConfig() ModuleConfig {
	c := ModuleConfig{
		Privacy:        PrivacyModule{Enabled: true, Pseudonym: ""},
		Secrets:        Toggle{Enabled: true},
		FinishHonestly: FinishModule{Enabled: true, Tests: "local"},
		CommitHygiene:  Toggle{Enabled: false},
	}
	for _, m := range extraModules {
		m.get(&c).Enabled = m.DefaultOn
	}
	// A fresh install already has every default, so it needs no migration.
	c.Migrations = chatRulesMigration
	return c
}

// existingInstallConfig is the starting point when a saved config file exists:
// the original four keep their long-standing defaults, but bundled modules
// start OFF so a file written before they existed is not silently expanded
// (which would rewrite every project's CLAUDE.md on the next brief). A key
// present in the file overrides this, so any module the user has toggled
// through `onboard` (which saves every key) is honored exactly.
func existingInstallConfig() ModuleConfig {
	c := DefaultModuleConfig()
	for _, m := range extraModules {
		m.get(&c).Enabled = false
	}
	c.Migrations = ""
	return c
}

// LoadModuleConfig reads the config, returning the default set when absent so a
// fresh install has sane modules. A corrupt file falls back to defaults (never
// blocks brief); the raw bytes are quarantined for recovery.
func LoadModuleConfig() ModuleConfig {
	c := loadStoredModuleConfig()
	applyCommitIdentity(&c)
	return c
}

func loadStoredModuleConfig() ModuleConfig {
	p := ModuleConfigPath()
	b, err := os.ReadFile(p)
	if err != nil {
		return DefaultModuleConfig()
	}
	c := existingInstallConfig()
	md, err := toml.Decode(string(b), &c)
	if err != nil {
		_, _ = store.QuarantineCorrupt(p)
		return DefaultModuleConfig()
	}
	if applyChatRulesMigration(&c, md) {
		// Persist the stamp so a later (owner request) by the owner stays off.
		_ = SaveModuleConfig(c)
	}
	return c
}

// applyCommitIdentity makes the Commit identity setting (`commandem
// identity`, internal/commitidentity) the one source of truth for the privacy
// module's two parameters. With mode github-noreply, hide_email is true no
// matter what the stored value says. With any mode other than "leave", the
// setting's author name is the pseudonym, and no name means no pseudonym
// (`identity` seeds the name from the stored pseudonym when a mode is first
// chosen, so nothing is dropped). Mode "leave" changes nothing: the
// stored directive values stand, as they did before the setting existed.
// Whether the module is enabled at all stays the directive's own choice.
func applyCommitIdentity(c *ModuleConfig) {
	ci, err := commitidentity.Load()
	if err != nil {
		return
	}
	owned, hideEmail, pseudonym := ci.DirectiveOverlay()
	if !owned {
		return
	}
	if hideEmail {
		c.Privacy.HideEmail = true
	}
	c.Privacy.Pseudonym = pseudonym
}

// SaveModuleConfig persists the config atomically.
func SaveModuleConfig(c ModuleConfig) error {
	var sb strings.Builder
	sb.WriteString("# commandem standard directive modules -- edit via `commandem onboard`.\n")
	sb.WriteString("# Rendered ABOVE your directives.md prose and propagated by `commandem brief`.\n\n")
	if err := toml.NewEncoder(&sb).Encode(c); err != nil {
		return fmt.Errorf("encode module config: %w", err)
	}
	return store.WriteAtomic(ModuleConfigPath(), []byte(sb.String()), 0o644)
}

// Render assembles the markdown for every ENABLED module, in a stable order.
// Empty when nothing is enabled (brief then propagates only the user's prose).
func (c ModuleConfig) Render() string { return c.RenderFor("") }

// renderCore renders the four original modules (unchanged text and order).
func (c ModuleConfig) renderCore() []string {
	var parts []string

	if c.Privacy.Enabled {
		b := "Never put personal identifying information -- a real full name, a personal " +
			"email address, home address, or phone number -- into code identifiers, commit " +
			"authorship, filenames, or any committed or published artifact. This holds in " +
			"every repo, public or private."
		p := strings.TrimSpace(c.Privacy.Pseudonym)
		switch {
		case p != "" && c.Privacy.HideEmail:
			b += fmt.Sprintf(" Author commits as %q with a GitHub noreply email, never a "+
				"personal address (enable GitHub's \"Keep my email private\" and set git "+
				"user.email to your <id>@users.noreply.github.com).", p)
		case p != "":
			b += fmt.Sprintf(" Author commits as %q.", p)
		case c.Privacy.HideEmail:
			b += " Commit with a GitHub noreply email, never a personal address (enable " +
				"GitHub's \"Keep my email private\" and set git user.email to your " +
				"<id>@users.noreply.github.com)."
		}
		parts = append(parts, "## Identity & privacy\n\n"+b)
	}

	if c.Secrets.Enabled {
		parts = append(parts, "## Secrets hygiene\n\n"+
			"Never commit API keys, tokens, or credentials. Keep them in gitignored env "+
			"files (0600 for local state files) and never echo a secret value into logs "+
			"or chat. If a secret is exposed in history, treat it as compromised and rotate it.")
	}

	if c.FinishHonestly.Enabled {
		verify := "Run the project's tests / build LOCALLY before claiming done"
		if strings.EqualFold(strings.TrimSpace(c.FinishHonestly.Tests), "remote") {
			verify = "Push and let CI run the tests; wait for the run to go green before claiming done"
		}
		parts = append(parts, "## Finish the work honestly\n\n"+
			"Don't report a task done without verifying it. "+verify+". If tests fail, say "+
			"so with the output; if a step was skipped, say that. For a UI change, verify with "+
			"a scripted check or screenshot -- don't ask the user to click through it.")
	}

	if c.CommitHygiene.Enabled {
		parts = append(parts, "## Commit hygiene\n\n"+
			"Conventional Commits (type(scope): subject). Small, atomic commits over "+
			"mega-commits. Trunk-based: commit to the default branch; branch only for "+
			"speculative work. Never bypass a failing pre-commit hook -- fix the issue and "+
			"commit again. Mark a breaking change with a `!` after the type/scope or a "+
			"`BREAKING CHANGE:` footer -- never leave a broken public API unmarked.")
	}

	return parts
}

// --- generic accessors for the `onboard` verb (list/enable/disable/set) ------

// ModuleIDs are the stable identifiers the CLI accepts, in display order.
var ModuleIDs = func() []string {
	ids := []string{"privacy", "secrets", "finish", "commit"}
	for _, m := range extraModules {
		ids = append(ids, m.ID)
	}
	return ids
}()

// ModuleState is one module's UI-facing state (for `onboard --list [--json]`).
type ModuleState struct {
	ID      string            `json:"id"`
	Title   string            `json:"title"`
	Enabled bool              `json:"enabled"`
	Params  map[string]string `json:"params,omitempty"`
}

// States returns every module's current state for display.
func (c ModuleConfig) States() []ModuleState {
	out := []ModuleState{
		{ID: "privacy", Title: "Identity & privacy", Enabled: c.Privacy.Enabled,
			Params: map[string]string{
				"pseudonym":  c.Privacy.Pseudonym,
				"hide_email": boolStr(c.Privacy.HideEmail),
			}},
		{ID: "secrets", Title: "Secrets hygiene", Enabled: c.Secrets.Enabled},
		{ID: "finish", Title: "Finish the work honestly", Enabled: c.FinishHonestly.Enabled,
			Params: map[string]string{"tests": defaultStr(c.FinishHonestly.Tests, "local")}},
		{ID: "commit", Title: "Commit hygiene", Enabled: c.CommitHygiene.Enabled},
	}
	for _, m := range extraModules {
		out = append(out, ModuleState{ID: m.ID, Title: m.Heading, Enabled: m.get(&c).Enabled})
	}
	return out
}

func defaultStr(v, def string) string {
	if strings.TrimSpace(v) == "" {
		return def
	}
	return v
}

// SetEnabled toggles a module by id. Returns an error for an unknown id.
func (c *ModuleConfig) SetEnabled(id string, on bool) error {
	switch id {
	case "privacy":
		c.Privacy.Enabled = on
	case "secrets":
		c.Secrets.Enabled = on
	case "finish":
		c.FinishHonestly.Enabled = on
	case "commit":
		c.CommitHygiene.Enabled = on
	default:
		if m, ok := extraByID(id); ok {
			m.get(c).Enabled = on
			return nil
		}
		return fmt.Errorf("unknown module %q (one of: %s)", id, strings.Join(ModuleIDs, ", "))
	}
	return nil
}

// SetParam sets a module parameter ("privacy.pseudonym", "finish.tests").
func (c *ModuleConfig) SetParam(id, key, val string) error {
	switch id + "." + key {
	case "privacy.pseudonym":
		c.Privacy.Pseudonym = strings.TrimSpace(val)
	case "privacy.hide_email":
		on, err := parseBoolParam(val)
		if err != nil {
			return err
		}
		c.Privacy.HideEmail = on
	case "finish.tests":
		v := strings.ToLower(strings.TrimSpace(val))
		if v != "local" && v != "remote" {
			return fmt.Errorf("finish.tests must be \"local\" or \"remote\", got %q", val)
		}
		c.FinishHonestly.Tests = v
	default:
		return fmt.Errorf("unknown parameter %q.%q (one of: %s)", id, key, strings.Join(knownParamKeys(), " | "))
	}
	return nil
}

// parseBoolParam accepts the common truthy/falsy spellings for a bool param.
func parseBoolParam(v string) (bool, error) {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "true", "yes", "on", "1":
		return true, nil
	case "false", "no", "off", "0":
		return false, nil
	}
	return false, fmt.Errorf("expected true/false (got %q)", v)
}

func boolStr(b bool) string {
	if b {
		return "true"
	}
	return "false"
}

// knownParamKeys lists settable params (for onboard help + validation).
func knownParamKeys() []string {
	keys := []string{"privacy.pseudonym", "privacy.hide_email", "finish.tests"}
	sort.Strings(keys)
	return keys
}
