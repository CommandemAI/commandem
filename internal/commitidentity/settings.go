// Package commitidentity is the owner's "Commit identity" setting: which
// author name and email commits carry across registered repositories, and
// whether a managed pre-commit hook holds every commit to it.
//
// It is the one source of truth for commit authorship. The privacy directive
// module (internal/brief) only INSTRUCTS agents; when a mode other than
// "leave" is chosen here, brief derives the directive's hide_email and
// pseudonym from this setting (see Config.DirectiveOverlay), so the words
// agents read and the git config they commit under cannot disagree.
//
// Three modes:
//
//	leave           do nothing (the default): no git config is written, no
//	                hook is installed, the directive keeps its own values
//	github-noreply  <id>+<login>@users.noreply.github.com
//	custom          an email the owner supplies
//
// A fleet default applies to every registered project; a project may carry an
// override (its own mode, name, email or enforcement choice).
//
// Stored in <support>/commit-identity.toml beside directives-config.toml: a
// machine-managed file with a schema stamp, written atomically. Fields are
// additive; never rename or repurpose one.
package commitidentity

import (
	"fmt"
	"os"
	"sort"
	"strconv"
	"strings"

	"github.com/BurntSushi/toml"

	"github.com/CommandemAI/commandem/internal/store"
	"github.com/CommandemAI/commandem/internal/support"
)

const (
	ModeLeave         = "leave"
	ModeGitHubNoreply = "github-noreply"
	ModeCustom        = "custom"

	// SchemaVersion is the newest file shape this build writes. A file
	// stamped newer is read but never rewritten.
	SchemaVersion = 1
)

// Modes lists the valid mode values, in display order.
var Modes = []string{ModeLeave, ModeGitHubNoreply, ModeCustom}

// Config is the stored setting: the fleet default plus per-project overrides.
type Config struct {
	SchemaVersion int    `toml:"schema_version" json:"schema_version"`
	Mode          string `toml:"mode" json:"mode"`
	// Name is the optional author name (a pseudonym). Empty leaves
	// user.name alone.
	Name string `toml:"name,omitempty" json:"name,omitempty"`
	// Email is the address for mode "custom".
	Email string `toml:"email,omitempty" json:"email,omitempty"`
	// GitHubLogin and GitHubID build the noreply address.
	GitHubLogin string `toml:"github_login,omitempty" json:"github_login,omitempty"`
	GitHubID    int64  `toml:"github_id,omitempty" json:"github_id,omitempty"`
	// Enforce installs the managed pre-commit hook in every repository
	// the identity applies to.
	Enforce  bool                `toml:"enforce" json:"enforce"`
	Projects map[string]Override `toml:"projects,omitempty" json:"projects,omitempty"`
}

// Override is one project's departure from the fleet default. An empty Mode
// or Name and a nil Enforce inherit.
type Override struct {
	Mode    string `toml:"mode,omitempty" json:"mode,omitempty"`
	Name    string `toml:"name,omitempty" json:"name,omitempty"`
	Email   string `toml:"email,omitempty" json:"email,omitempty"`
	Enforce *bool  `toml:"enforce,omitempty" json:"enforce,omitempty"`
}

func (o Override) empty() bool {
	return o.Mode == "" && o.Name == "" && o.Email == "" && o.Enforce == nil
}

// Effective is the identity one project resolves to.
type Effective struct {
	Mode    string `json:"mode"`
	Name    string `json:"name,omitempty"`
	Email   string `json:"email,omitempty"`
	Enforce bool   `json:"enforce"`
	// Source is "fleet" or "project" (an override changed something).
	Source string `json:"source"`
}

// Path is the settings file.
func Path() string { return support.Path("commit-identity.toml") }

// Default is the setting before the owner chooses anything.
func Default() Config { return Config{SchemaVersion: SchemaVersion, Mode: ModeLeave} }

// Load reads the setting. A missing file is the default. A corrupt file is
// quarantined to <name>.corrupt and read as the default.
func Load() (Config, error) {
	p := Path()
	b, err := os.ReadFile(p)
	if err != nil {
		if os.IsNotExist(err) {
			return Default(), nil
		}
		return Default(), err
	}
	c := Default()
	if _, err := toml.Decode(string(b), &c); err != nil {
		_, _ = store.QuarantineCorrupt(p)
		return Default(), nil
	}
	if c.Mode == "" {
		c.Mode = ModeLeave
	}
	return c, nil
}

// Save validates and writes the setting atomically. It refuses to rewrite a
// file stamped with a newer schema than this build knows.
func Save(c Config) error {
	if err := c.Validate(); err != nil {
		return err
	}
	if b, err := os.ReadFile(Path()); err == nil {
		var onDisk struct {
			SchemaVersion int `toml:"schema_version"`
		}
		if _, derr := toml.Decode(string(b), &onDisk); derr == nil && onDisk.SchemaVersion > SchemaVersion {
			return fmt.Errorf("commit-identity.toml has schema %d, newer than this build's %d; update Commandem before changing it",
				onDisk.SchemaVersion, SchemaVersion)
		}
	}
	c.SchemaVersion = SchemaVersion
	for name, o := range c.Projects {
		if o.empty() {
			delete(c.Projects, name)
		}
	}
	var sb strings.Builder
	sb.WriteString("# Commandem commit identity. Edit with `commandem identity`.\n\n")
	if err := toml.NewEncoder(&sb).Encode(c); err != nil {
		return fmt.Errorf("encode commit identity: %w", err)
	}
	return store.WriteAtomic(Path(), []byte(sb.String()), 0o600)
}

// ValidMode reports whether m is one of the three modes.
func ValidMode(m string) bool {
	return m == ModeLeave || m == ModeGitHubNoreply || m == ModeCustom
}

// ValidEmail is a deliberately small shape check: one "@", something on
// both sides, no whitespace or angle brackets. Git accepts almost anything;
// this only stops an obvious slip from reaching every repository.
func ValidEmail(e string) bool {
	if e == "" || strings.ContainsAny(e, " \t\r\n<>") || strings.Count(e, "@") != 1 {
		return false
	}
	at := strings.IndexByte(e, '@')
	return at > 0 && at < len(e)-1
}

// ValidLogin reports whether s is shaped like a GitHub login.
func ValidLogin(s string) bool {
	if s == "" || len(s) > 39 {
		return false
	}
	for _, r := range s {
		ok := r == '-' || (r >= '0' && r <= '9') || (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z')
		if !ok {
			return false
		}
	}
	return true
}

func validName(n string) error {
	if strings.ContainsAny(n, "<>\r\n") {
		return fmt.Errorf("author name must not contain <, > or a line break")
	}
	return nil
}

// Validate checks the fleet default and every override.
func (c Config) Validate() error {
	if !ValidMode(c.Mode) {
		return fmt.Errorf("mode must be one of %s (got %q)", strings.Join(Modes, ", "), c.Mode)
	}
	if err := validName(c.Name); err != nil {
		return err
	}
	needsGitHub := c.Mode == ModeGitHubNoreply
	needsCustom := c.Mode == ModeCustom
	names := make([]string, 0, len(c.Projects))
	for name := range c.Projects {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		o := c.Projects[name]
		if o.Mode != "" && !ValidMode(o.Mode) {
			return fmt.Errorf("project %s: mode must be one of %s (got %q)", name, strings.Join(Modes, ", "), o.Mode)
		}
		if err := validName(o.Name); err != nil {
			return fmt.Errorf("project %s: %w", name, err)
		}
		if o.Email != "" && !ValidEmail(o.Email) {
			return fmt.Errorf("project %s: %q is not an email address", name, o.Email)
		}
		if o.Mode == ModeGitHubNoreply {
			needsGitHub = true
		}
		if o.Mode == ModeCustom && o.Email == "" && c.Email == "" {
			return fmt.Errorf("project %s: mode custom needs an email (--email)", name)
		}
	}
	if needsGitHub && (c.GitHubID <= 0 || !ValidLogin(c.GitHubLogin)) {
		return fmt.Errorf("mode github-noreply needs your GitHub login and numeric id (--login and --id, or --detect to read them from gh)")
	}
	if needsCustom && !ValidEmail(c.Email) {
		return fmt.Errorf("mode custom needs an email address (--email)")
	}
	if c.Email != "" && !ValidEmail(c.Email) {
		return fmt.Errorf("%q is not an email address", c.Email)
	}
	return nil
}

// NoreplyEmail is GitHub's private commit address for an account.
func NoreplyEmail(id int64, login string) string {
	if id <= 0 || login == "" {
		return ""
	}
	return strconv.FormatInt(id, 10) + "+" + login + "@users.noreply.github.com"
}

// FleetEmail is the address the fleet default resolves to ("" for leave).
func (c Config) FleetEmail() string { return c.emailFor(c.Mode, "") }

func (c Config) emailFor(mode, overrideEmail string) string {
	switch mode {
	case ModeGitHubNoreply:
		return NoreplyEmail(c.GitHubID, c.GitHubLogin)
	case ModeCustom:
		if overrideEmail != "" {
			return overrideEmail
		}
		return c.Email
	}
	return ""
}

// Resolve returns the identity for one registered project name.
func (c Config) Resolve(project string) Effective {
	e := Effective{Mode: c.Mode, Name: c.Name, Enforce: c.Enforce, Source: "fleet"}
	if e.Mode == "" {
		e.Mode = ModeLeave
	}
	o, ok := c.Projects[project]
	if ok && !o.empty() {
		e.Source = "project"
		if o.Mode != "" {
			e.Mode = o.Mode
		}
		if o.Name != "" {
			e.Name = o.Name
		}
		if o.Enforce != nil {
			e.Enforce = *o.Enforce
		}
	}
	e.Email = c.emailFor(e.Mode, o.Email)
	if e.Mode == ModeLeave {
		e.Name, e.Email, e.Enforce = "", "", false
	}
	return e
}

// DirectiveOverlay is what the privacy directive must say for this setting.
// owned is false for mode "leave": the directive keeps its own stored values.
// For github-noreply hide_email is forced true. For any owned mode a chosen
// author name becomes the directive's pseudonym.
func (c Config) DirectiveOverlay() (owned, hideEmail bool, pseudonym string) {
	switch c.Mode {
	case ModeGitHubNoreply:
		return true, true, strings.TrimSpace(c.Name)
	case ModeCustom:
		return true, false, strings.TrimSpace(c.Name)
	}
	return false, false, ""
}
