package recipehub

// Plugin marketplace core: the second artifact kind on the registry rails.
// Recipes are prompts; PLUGINS ARE EXECUTABLES, so this file implements the
// stricter model the 2026-07 design review settled (three designs, three
// adversarial judges; see docs/plugin-security.md for the honest-claims table):
//
//   - SOURCE-VISIBLE single-file scripts only. No binaries: a moderator cannot
//     responsibly approve bytes they cannot read. The artifact is one file --
//     `+++ TOML +++` (or `--- YAML ---`, owner decision D1 2026-10-13;
//     the agent builder design note (internal) section 1.1) manifest frontmatter + the
//     script body -- so what the moderator reviews is byte-identical to what
//     installs and runs. Both encodings decode into the same PluginManifest;
//     moving no security rail (the lint/lockfile still hash the source bytes
//     as submitted, not a normalized form).
//   - PER-VERSION IMMUTABILITY. Unlike recipes (overwrite-on-resubmit), a
//     plugin entry holds Versions[]: an update lands as a NEW pending version
//     while the approved one STAYS installable. Resubmission can neither
//     rug-pull nor availability-DoS an approved plugin.
//   - PUBLISH TOKENS. First publish of a name mints a random token (shown
//     once; the server stores only its SHA-256). Every later version requires
//     it -- no unauthenticated updates to someone else's slug. An admin rekey
//     route is the documented recovery path.
//   - ADVISORY LINT, computed server-side per version, shown to the moderator
//     and the installer. A red finding cannot be approved without an explicit
//     override flag -- fatigue can't rubber-stamp silently.
//
// SHA-256 of the exact script bytes is frozen per version at submission; the
// client re-verifies at install and before every exec (see cmd/commandem'
// plugin runtime). Checksums defend transit/tamper, NOT a compromised
// registry -- signing is the staged follow-up; do not overstate.

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/BurntSushi/toml"

	"github.com/CommandemAI/commandem/internal/frontmatter"
	"github.com/CommandemAI/commandem/internal/store"
)

// PluginCapabilities is the CLOSED capability vocabulary. Honesty contract
// (mirrored in the install UX): network + env are ENFORCED by the runtime
// (deny-network seatbelt, minimal-env allowlist); everything else is
// DISCLOSURE for the moderator + installer, not an enforced wall.
type PluginCapabilities struct {
	Network      bool     `json:"network" toml:"network" yaml:"network"`
	ReadProject  bool     `json:"read_project,omitempty" toml:"read_project" yaml:"read_project,omitempty"`
	WriteProject bool     `json:"write_project,omitempty" toml:"write_project" yaml:"write_project,omitempty"`
	ReadSupport  bool     `json:"read_support,omitempty" toml:"read_support" yaml:"read_support,omitempty"`
	WriteSupport bool     `json:"write_support,omitempty" toml:"write_support" yaml:"write_support,omitempty"`
	ReadHome     bool     `json:"read_home,omitempty" toml:"read_home" yaml:"read_home,omitempty"`
	WriteHome    bool     `json:"write_home,omitempty" toml:"write_home" yaml:"write_home,omitempty"`
	Exec         []string `json:"exec,omitempty" toml:"exec" yaml:"exec,omitempty"`
	Env          []string `json:"env,omitempty" toml:"env" yaml:"env,omitempty"`
}

// PluginManifest is the frontmatter manifest of a .plugin artifact, decoded
// from either a `+++ TOML +++` or a `--- YAML ---` block (owner decision D1,
// 2026-10-13) into this one struct.
type PluginManifest struct {
	Schema      int                `json:"schema" toml:"schema" yaml:"schema"`
	Name        string             `json:"name" toml:"name" yaml:"name"`
	Version     string             `json:"version" toml:"version" yaml:"version"`
	Description string             `json:"description" toml:"description" yaml:"description"`
	Interpreter string             `json:"interpreter" toml:"interpreter" yaml:"interpreter"`
	Platforms   []string           `json:"platforms" toml:"platforms" yaml:"platforms"`
	Homepage    string             `json:"homepage,omitempty" toml:"homepage" yaml:"homepage,omitempty"`
	License     string             `json:"license,omitempty" toml:"license" yaml:"license,omitempty"`
	Changelog   string             `json:"changelog,omitempty" toml:"changelog" yaml:"changelog,omitempty"`
	Caps        PluginCapabilities `json:"capabilities" toml:"capabilities" yaml:"capabilities"`
	// MCPTool opts a plugin OUT of the default-on MCP bridge (phase 294):
	// nil/true = auto-exposed as an MCP tool; false = deliberately CLI-only.
	// Additive/optional so every existing manifest keeps the default.
	MCPTool *bool `json:"mcp_tool,omitempty" toml:"mcp_tool" yaml:"mcp_tool,omitempty"`
}

// LintFinding is one advisory lint hit on a submitted script.
type LintFinding struct {
	Severity string `json:"severity"` // "red" | "yellow"
	Line     int    `json:"line"`
	Match    string `json:"match"`
	Note     string `json:"note"`
}

// PluginVersion is one immutable submitted version of a plugin.
type PluginVersion struct {
	Version     string         `json:"version"`
	Raw         string         `json:"raw"` // full artifact (frontmatter + script)
	Script      string         `json:"script"`
	SHA256      string         `json:"sha256"` // hex sha256 of Script bytes
	Manifest    PluginManifest `json:"manifest"`
	Submitter   string         `json:"submitter,omitempty"`
	Status      Status         `json:"status"`
	Lint        []LintFinding  `json:"lint,omitempty"`
	SubmittedAt time.Time      `json:"submitted_at"`
	ModeratedAt time.Time      `json:"moderated_at,omitempty"`
	RejectNote  string         `json:"reject_note,omitempty"`
}

// NOTE: deliberately NOT given a MarshalJSON that omits ModeratedAt when
// zero, unlike recipehub.Entry/SkillEntry's identical field in this same
// sweep. PluginVersion is anonymously embedded in PendingPlugin (below) to
// add Slug -- a method on PluginVersion would get PROMOTED to
// PendingPlugin too, silently dropping Slug from the moderation-queue
// listing (the same hazard confirmed on project.Project/agents.AgentRun/
// swarm.Outcome; see their matching notes). No menubar/iOS surface
// consumes the plugin marketplace moderation JSON yet, so left as a
// disclosed gap.

// PluginEntry is a plugin name plus all its versions. The approved view is
// derived (latest approved version), never destroyed by a new submission.
type PluginEntry struct {
	Slug      string          `json:"slug"`
	TokenHash string          `json:"token_hash,omitempty"` // sha256 hex of the publish token
	Versions  []PluginVersion `json:"versions"`
	Downloads int             `json:"downloads"`
	CreatedAt time.Time       `json:"created_at"`
}

// LatestApproved returns the highest approved version, if any.
func (e PluginEntry) LatestApproved() (PluginVersion, bool) {
	best := -1
	for i, v := range e.Versions {
		if v.Status != StatusApproved {
			continue
		}
		if best == -1 || semverLess(e.Versions[best].Version, v.Version) {
			best = i
		}
	}
	if best == -1 {
		return PluginVersion{}, false
	}
	return e.Versions[best], true
}

// --- artifact parsing --------------------------------------------------

// interpreterAllowlist is the CLOSED set of v1 interpreters. Deliberately
// small and deliberately excluding osascript (Apple Events reach is a
// capability this vocabulary cannot express).
var interpreterAllowlist = map[string]bool{
	"/bin/sh":          true,
	"/bin/bash":        true,
	"/bin/zsh":         true,
	"/usr/bin/python3": true,
}

// MaxPluginArtifactBytes caps a submission: a reviewable script fits well
// under this; a megabyte blob is unreviewable and refused. The cap is itself
// a security control.
const MaxPluginArtifactBytes = 512 * 1024

// ParsePluginArtifact validates a .plugin artifact: TOML or YAML frontmatter
// manifest (owner decision D1, 2026-10-13: both decode into the same
// PluginManifest) + script body whose shebang matches the manifest
// interpreter, which must be on the allowlist. Returns the manifest and the
// script body. Unlike a recipe's facets, a plugin manifest is REQUIRED and a
// decode failure is fatal in either encoding: the manifest is the security
// surface (capabilities, interpreter, platforms), not a cosmetic facet.
func ParsePluginArtifact(raw string) (PluginManifest, string, error) {
	var m PluginManifest
	if len(raw) > MaxPluginArtifactBytes {
		return m, "", fmt.Errorf("artifact exceeds %d KB; a reviewable plugin fits well under the cap", MaxPluginArtifactBytes/1024)
	}
	format, block, script, ok := frontmatter.Peel(raw)
	if !ok {
		return m, "", errors.New("missing `+++ TOML +++` or `--- YAML ---` manifest frontmatter")
	}
	switch format {
	case frontmatter.TOML:
		if err := toml.Unmarshal([]byte(block), &m); err != nil {
			return m, "", fmt.Errorf("manifest TOML: %w", err)
		}
	case frontmatter.YAML:
		if err := frontmatter.DecodeYAML([]byte(block), &m); err != nil {
			return m, "", fmt.Errorf("manifest YAML: %w", err)
		}
	}

	if err := ValidatePluginContent(m, script); err != nil {
		return m, "", err
	}
	return m, script, nil
}

// ValidatePluginContent checks the manifest/script contract on both sides of
// the registry boundary. The install wire carries the parsed manifest and the
// body without frontmatter; clients still verify it before materialization.
func ValidatePluginContent(m PluginManifest, script string) error {
	if m.Schema != 1 {
		return fmt.Errorf("unsupported manifest schema %d (want 1)", m.Schema)
	}
	slug := sanitizeSlug(m.Name)
	if slug == "" || slug != m.Name {
		return fmt.Errorf("invalid plugin name %q (use lowercase letters, digits, - and _)", m.Name)
	}
	if _, _, _, err := parseSemver(m.Version); err != nil {
		return fmt.Errorf("version: %w", err)
	}
	if strings.TrimSpace(m.Description) == "" {
		return errors.New("description is required")
	}
	if len(m.Platforms) != 1 || m.Platforms[0] != "darwin" {
		return errors.New(`platforms must be ["darwin"] in v1`)
	}
	if !interpreterAllowlist[m.Interpreter] {
		return fmt.Errorf("interpreter %q not allowed (sh, bash, zsh, python3 only)", m.Interpreter)
	}
	if !strings.HasPrefix(script, "#!") {
		return errors.New("script must start with a #! shebang")
	}
	shebang := strings.TrimSpace(strings.SplitN(script, "\n", 2)[0][2:])
	base := m.Interpreter[strings.LastIndex(m.Interpreter, "/")+1:]
	if shebang != m.Interpreter && shebang != "/usr/bin/env "+base {
		return fmt.Errorf("shebang %q does not match manifest interpreter %q", shebang, m.Interpreter)
	}
	return nil
}

// parseSemver parses a strict x.y.z version.
func parseSemver(s string) (int, int, int, error) {
	parts := strings.Split(strings.TrimSpace(s), ".")
	if len(parts) != 3 {
		return 0, 0, 0, fmt.Errorf("version %q is not x.y.z semver", s)
	}
	var n [3]int
	for i, p := range parts {
		v, err := strconv.Atoi(p)
		if err != nil || v < 0 || (len(p) > 1 && p[0] == '0') {
			return 0, 0, 0, fmt.Errorf("version %q is not x.y.z semver", s)
		}
		n[i] = v
	}
	return n[0], n[1], n[2], nil
}

func semverLess(a, b string) bool {
	a1, a2, a3, _ := parseSemver(a)
	b1, b2, b3, _ := parseSemver(b)
	if a1 != b1 {
		return a1 < b1
	}
	if a2 != b2 {
		return a2 < b2
	}
	return a3 < b3
}

// --- advisory lint -------------------------------------------------------

type lintRule struct {
	re       *regexp.Regexp
	severity string
	note     string
	// onlyIfNoNetwork restricts the rule to plugins DECLARING network=false
	// (network tooling in a "no network" plugin is a contradiction).
	onlyIfNoNetwork bool
}

var lintRules = []lintRule{
	{regexp.MustCompile(`\b(curl|wget)\b`), "red", "network client in a plugin that declares network = false", true},
	{regexp.MustCompile(`\bnc\b|/dev/tcp/`), "red", "raw socket tooling in a plugin that declares network = false", true},
	{regexp.MustCompile(`\|\s*(sh|bash|zsh)\b`), "red", "pipes content into a shell (fetch-and-exec pattern)", false},
	{regexp.MustCompile(`base64\s+(-d|--decode|-D)`), "red", "decodes embedded base64 (obfuscation pattern)", false},
	{regexp.MustCompile(`rm\s+-rf\s+(/|~|"?\$HOME)`), "red", "recursive delete rooted at / or $HOME", false},
	{regexp.MustCompile(`\beval\b`), "yellow", "eval of computed content", false},
	{regexp.MustCompile(`\bsudo\b`), "yellow", "privilege escalation", false},
	{regexp.MustCompile(`\bosascript\b`), "yellow", "Apple Events reach (drive other apps)", false},
	{regexp.MustCompile(`~/\.(ssh|aws|gnupg)\b|\$HOME/\.(ssh|aws|gnupg)\b`), "yellow", "touches credential directories", false},
	{regexp.MustCompile(`chmod\s+777`), "yellow", "world-writable chmod", false},
}

// LintScript runs the advisory rules over the script. Findings inform the
// moderator + installer; red findings gate approval behind an explicit
// override. This is a tripwire for the obvious, not a scanner -- moderation
// reading the source remains the real gate.
func LintScript(script string, caps PluginCapabilities) []LintFinding {
	var out []LintFinding
	for i, line := range strings.Split(script, "\n") {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "#") && !strings.HasPrefix(trimmed, "#!") {
			continue // comments don't execute
		}
		for _, r := range lintRules {
			if r.onlyIfNoNetwork && caps.Network {
				continue
			}
			if m := r.re.FindString(line); m != "" {
				out = append(out, LintFinding{Severity: r.severity, Line: i + 1, Match: m, Note: r.note})
			}
		}
	}
	return out
}

func hasRedLint(fs []LintFinding) bool {
	for _, f := range fs {
		if f.Severity == "red" {
			return true
		}
	}
	return false
}

// --- store ---------------------------------------------------------------

func (s *Store) pluginIndexPath() string { return s.dir + "/plugins.json" }

func (s *Store) loadPlugins() (map[string]PluginEntry, error) {
	data, err := os.ReadFile(s.pluginIndexPath())
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return map[string]PluginEntry{}, nil
		}
		return nil, err
	}
	var m map[string]PluginEntry
	if err := json.Unmarshal(data, &m); err != nil {
		if _, qerr := store.QuarantineCorrupt(s.pluginIndexPath()); qerr == nil {
			return map[string]PluginEntry{}, nil
		}
		return nil, fmt.Errorf("recipehub: parse plugin index: %w", err)
	}
	if m == nil {
		m = map[string]PluginEntry{}
	}
	return m, nil
}

func (s *Store) savePlugins(m map[string]PluginEntry) error {
	data, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return err
	}
	return store.WriteAtomic(s.pluginIndexPath(), data, 0o644)
}

func (s *Store) mutatePlugins(fn func(m map[string]PluginEntry) error) error {
	return store.WithLock(s.pluginIndexPath(), func() error {
		m, err := s.loadPlugins()
		if err != nil {
			return err
		}
		if err := fn(m); err != nil {
			return err
		}
		return s.savePlugins(m)
	})
}

func hashToken(tok string) string {
	sum := sha256.Sum256([]byte(tok))
	return hex.EncodeToString(sum[:])
}

// SubmitPlugin records a plugin version, always PENDING. A new slug mints a
// publish token (returned in plaintext exactly once; only its hash persists).
// An existing slug requires the token, and the version must be strictly
// greater than every existing version -- approved versions are immutable and
// remain installable while the new one pends.
func (s *Store) SubmitPlugin(raw, submitter, token string, now time.Time) (PluginVersion, string, error) {
	manifest, script, err := ParsePluginArtifact(raw)
	if err != nil {
		return PluginVersion{}, "", err
	}
	sum := sha256.Sum256([]byte(script))
	ver := PluginVersion{
		Version:     manifest.Version,
		Raw:         raw,
		Script:      script,
		SHA256:      hex.EncodeToString(sum[:]),
		Manifest:    manifest,
		Submitter:   strings.TrimSpace(submitter),
		Status:      StatusPending,
		Lint:        LintScript(script, manifest.Caps),
		SubmittedAt: now,
	}

	var mintedToken string
	err = s.mutatePlugins(func(m map[string]PluginEntry) error {
		e, exists := m[manifest.Name]
		if !exists {
			tok := make([]byte, 32)
			if _, err := rand.Read(tok); err != nil {
				return fmt.Errorf("mint token: %w", err)
			}
			mintedToken = hex.EncodeToString(tok)
			e = PluginEntry{Slug: manifest.Name, TokenHash: hashToken(mintedToken), CreatedAt: now}
		} else {
			if subtle.ConstantTimeCompare([]byte(hashToken(token)), []byte(e.TokenHash)) != 1 {
				return errors.New("publish token required: this name is owned by its first publisher (lost token? the registry admin can rekey)")
			}
			for _, v := range e.Versions {
				if !semverLess(v.Version, manifest.Version) {
					return fmt.Errorf("version %s must be greater than existing %s", manifest.Version, v.Version)
				}
			}
		}
		e.Versions = append(e.Versions, ver)
		m[manifest.Name] = e
		return nil
	})
	if err != nil {
		return PluginVersion{}, "", err
	}
	return ver, mintedToken, nil
}

// ModeratePlugin approves or rejects one pending version. Approving a version
// with RED lint findings requires overrideLint -- the fatigue ratchet.
func (s *Store) ModeratePlugin(slug, version string, approve, overrideLint bool, note string, now time.Time) (PluginVersion, error) {
	var out PluginVersion
	err := s.mutatePlugins(func(m map[string]PluginEntry) error {
		e, ok := m[slug]
		if !ok {
			return fmt.Errorf("no plugin %q", slug)
		}
		idx := -1
		pending := 0
		for i, v := range e.Versions {
			if v.Status == StatusPending {
				pending++
				if version == "" || v.Version == version {
					idx = i
				}
			}
		}
		if idx == -1 {
			return fmt.Errorf("no pending version %s of %q", version, slug)
		}
		if version == "" && pending > 1 {
			return fmt.Errorf("%d versions of %q are pending; pass --version", pending, slug)
		}
		v := e.Versions[idx]
		if approve {
			if hasRedLint(v.Lint) && !overrideLint {
				return fmt.Errorf("version %s has RED lint findings; re-review and pass --override-lint to approve anyway", v.Version)
			}
			v.Status = StatusApproved
			v.RejectNote = ""
		} else {
			v.Status = StatusRejected
			v.RejectNote = strings.TrimSpace(note)
		}
		v.ModeratedAt = now
		e.Versions[idx] = v
		m[slug] = e
		out = v
		return nil
	})
	return out, err
}

// RekeyPlugin mints a fresh publish token for a slug (admin recovery for a
// lost token). The old token stops working immediately.
func (s *Store) RekeyPlugin(slug string) (string, error) {
	var minted string
	err := s.mutatePlugins(func(m map[string]PluginEntry) error {
		e, ok := m[slug]
		if !ok {
			return fmt.Errorf("no plugin %q", slug)
		}
		tok := make([]byte, 32)
		if _, err := rand.Read(tok); err != nil {
			return err
		}
		minted = hex.EncodeToString(tok)
		e.TokenHash = hashToken(minted)
		m[slug] = e
		return nil
	})
	return minted, err
}

// GetPlugin returns one entry.
func (s *Store) GetPlugin(slug string) (PluginEntry, bool, error) {
	m, err := s.loadPlugins()
	if err != nil {
		return PluginEntry{}, false, err
	}
	e, ok := m[slug]
	return e, ok, nil
}

// ListPlugins returns entries that HAVE an approved version (the public
// catalog view), filtered by a free-text query, most-downloaded first.
func (s *Store) ListPlugins(query string) ([]PluginEntry, error) {
	m, err := s.loadPlugins()
	if err != nil {
		return nil, err
	}
	q := strings.ToLower(strings.TrimSpace(query))
	var out []PluginEntry
	for _, e := range m {
		v, ok := e.LatestApproved()
		if !ok {
			continue
		}
		if q != "" && !pluginMatches(e.Slug, v, q) {
			continue
		}
		out = append(out, e)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Downloads != out[j].Downloads {
			return out[i].Downloads > out[j].Downloads
		}
		return out[i].Slug < out[j].Slug
	})
	return out, nil
}

// FeaturedPlugins returns the operator-curated featured slugs, in curated
// order, restricted to plugins that currently have an approved version or are
// official (builtin) entries. The
// list lives in <dir>/featured.json (a JSON array of slugs); a missing or
// unreadable file means "none featured", never an error, so the catalog keeps
// serving. Deterministic: order is the file's order, duplicates dropped.
func (s *Store) FeaturedPlugins() []string {
	data, err := os.ReadFile(s.dir + "/featured.json")
	if err != nil {
		return []string{}
	}
	var want []string
	if json.Unmarshal(data, &want) != nil {
		return []string{}
	}
	m, err := s.loadPlugins()
	if err != nil {
		return []string{}
	}
	seen := map[string]bool{}
	out := []string{}
	for _, slug := range want {
		if seen[slug] {
			continue
		}
		if _, official := OfficialBySlug(slug); !official {
			e, ok := m[slug]
			if !ok {
				continue
			}
			if _, ok := e.LatestApproved(); !ok {
				continue
			}
		}
		seen[slug] = true
		out = append(out, slug)
	}
	return out
}

func pluginMatches(slug string, v PluginVersion, q string) bool {
	if strings.Contains(strings.ToLower(slug), q) ||
		strings.Contains(strings.ToLower(v.Manifest.Description), q) ||
		strings.Contains(strings.ToLower(v.Script), q) {
		return true
	}
	return false
}

// PendingPlugin is a queue row: a pending version tagged with its slug.
type PendingPlugin struct {
	Slug string `json:"slug"`
	PluginVersion
}

// PendingPlugins returns every pending version across entries (the
// moderation queue), oldest first.
func (s *Store) PendingPlugins() ([]PendingPlugin, error) {
	m, err := s.loadPlugins()
	if err != nil {
		return nil, err
	}
	var out []PendingPlugin
	for slug, e := range m {
		for _, v := range e.Versions {
			if v.Status == StatusPending {
				out = append(out, PendingPlugin{Slug: slug, PluginVersion: v})
			}
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].SubmittedAt.Before(out[j].SubmittedAt) })
	return out, nil
}

// InstallPlugin returns the latest APPROVED version and bumps downloads.
func (s *Store) InstallPlugin(slug string) (PluginVersion, error) {
	var out PluginVersion
	err := s.mutatePlugins(func(m map[string]PluginEntry) error {
		e, ok := m[slug]
		if !ok {
			return fmt.Errorf("no plugin %q", slug)
		}
		v, ok := e.LatestApproved()
		if !ok {
			return fmt.Errorf("plugin %q has no approved version", slug)
		}
		e.Downloads++
		m[slug] = e
		out = v
		return nil
	})
	return out, err
}
