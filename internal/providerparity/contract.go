// Package providerparity defines the evidence-graded provider contract used
// while Commandem removes provider-specific defaults from shared surfaces.
//
// The contract is deliberately descriptive, not aspirational. A surface stays
// unavailable or unknown until a deterministic adapter test proves otherwise.
// Product code can therefore ask one explicit provider/Profile identity what
// is known without silently treating an omitted provider as Claude.
package providerparity

import (
	"errors"
	"fmt"
	"sort"
	"strings"
)

const SchemaVersion = 1

type Level string

const (
	Supported   Level = "supported"
	Degraded    Level = "degraded"
	Unavailable Level = "unavailable"
	Unknown     Level = "unknown"
)

type Surface string

const (
	HistoryList   Surface = "history_list"
	HistoryView   Surface = "history_view"
	HistoryResume Surface = "history_resume"
	Trace         Surface = "trace"
	Replay        Surface = "replay"
	Stats         Surface = "stats"
	Memory        Surface = "memory"
	Images        Surface = "images"
	Compact       Surface = "compact"
	ForkRewind    Surface = "fork_rewind"
	QuickAnswer   Surface = "quick_answer"
	Incognito     Surface = "incognito"
	Continuity    Surface = "continuity"
	Usage         Surface = "usage"
	// SignIn and AccountCheck (Mission m-0dbd288f grok-signin follow-up) are
	// `commandem model --agent <provider> --sign-in`/`--check-account`:
	// whether commandem can open the provider's own native interactive login,
	// and whether it can report a non-secret logged-in/out signal afterward.
	// Distinct from every surface above, which all assume an existing
	// session/archive; these two are about ESTABLISHING one in the first
	// place.
	SignIn       Surface = "sign_in"
	AccountCheck Surface = "account_check"
	// TranscriptCondensing is the menubar's chat-step condensing (a run of
	// consecutive tool-call rows folds to one "N steps" summary;
	// menubar/Sources/CommandemMenuBar/ChatTranscriptDoc.swift's
	// toolRunHeads). It was previously untested across providers (owner
	// report 2026-10-30, "does our uniformity check include this?" --
	// answer at the time was no), which let Codex regress silently: its
	// own short, frequent inter-tool-call narration broke the fold on
	// every step, where Claude's quieter narration style did not.
	TranscriptCondensing Surface = "transcript_condensing"
)

var Providers = []string{"claude", "codex", "gemini", "local"}

// UnmodeledProviders are agents Commandem dispatches to that are deliberately
// NOT parity providers yet, each with the reason (Mission m-8edbf066,
// 2026-12-04). Identity.Validate accepts only Providers, and the trace and
// stats verbs gate on it, so adding a name there changes those verbs'
// behavior and needs a full claim set (every Surface, default and named)
// audited against the real adapter. Add one only with that evidence; until
// then absence is stated here rather than implied.
var UnmodeledProviders = map[string]string{
	"antigravity": "no verified claim set: its transcript carries per-step tokens but no working directory (see archiveNotReadAgents), and no Profile-scoped history, trace or replay adapter has been audited against the claim grid",
	"grok":        "no verified claim set: sign-in and account status exist (internal/agentaccount grok_*_test.go) but history, trace, replay and usage readers do not, so most of the 17 surfaces would be unavailable placeholders",
}

var Surfaces = []Surface{
	HistoryList, HistoryView, HistoryResume, Trace, Replay, Stats, Memory,
	Images, Compact, ForkRewind, QuickAnswer, Incognito, Continuity, Usage,
	SignIn, AccountCheck,
	TranscriptCondensing,
}

type Identity struct {
	Provider string `json:"provider"`
	Profile  string `json:"profile"`
}

func (i Identity) Validate() error {
	if strings.TrimSpace(i.Provider) == "" {
		return errors.New("provider identity is required; implicit Claude is forbidden")
	}
	if strings.TrimSpace(i.Profile) == "" {
		return errors.New("Profile identity is required; use default explicitly")
	}
	if !contains(Providers, i.Provider) {
		return fmt.Errorf("unknown provider %q", i.Provider)
	}
	return nil
}

func (i Identity) NamedProfile() bool { return i.Profile != "default" }

type Support struct {
	Level    Level  `json:"level"`
	Detail   string `json:"detail"`
	Evidence string `json:"evidence,omitempty"`
}

type Claim struct {
	Surface  Surface `json:"surface"`
	Provider string  `json:"provider"`
	Default  Support `json:"default_profile"`
	Named    Support `json:"named_profile"`
}

type Contract struct {
	SchemaVersion int     `json:"schema_version"`
	Claims        []Claim `json:"claims"`
}

// Resolve refuses missing identity instead of inheriting a current chat
// provider. That refusal is the guard against the implicit-Claude coupling
// that made History look provider-neutral while querying one archive.
func (c Contract) Resolve(surface Surface, identity Identity) (Support, error) {
	if err := identity.Validate(); err != nil {
		return Support{}, err
	}
	if !containsSurface(Surfaces, surface) {
		return Support{}, fmt.Errorf("unknown provider-parity surface %q", surface)
	}
	for _, claim := range c.Claims {
		if claim.Surface == surface && claim.Provider == identity.Provider {
			if identity.NamedProfile() {
				return claim.Named, nil
			}
			return claim.Default, nil
		}
	}
	return Support{}, fmt.Errorf("no claim for %s on %s", surface, identity.Provider)
}

func (c Contract) Validate() error {
	if c.SchemaVersion != SchemaVersion {
		return fmt.Errorf("provider-parity schema %d is unsupported", c.SchemaVersion)
	}
	want := len(Providers) * len(Surfaces)
	if len(c.Claims) != want {
		return fmt.Errorf("provider-parity contract has %d claims; want %d", len(c.Claims), want)
	}
	seen := map[string]bool{}
	for _, claim := range c.Claims {
		if !contains(Providers, claim.Provider) || !containsSurface(Surfaces, claim.Surface) {
			return fmt.Errorf("invalid claim identity %s/%s", claim.Provider, claim.Surface)
		}
		key := claim.Provider + "\x00" + string(claim.Surface)
		if seen[key] {
			return fmt.Errorf("duplicate claim %s/%s", claim.Provider, claim.Surface)
		}
		seen[key] = true
		for _, support := range []Support{claim.Default, claim.Named} {
			if !validLevel(support.Level) || strings.TrimSpace(support.Detail) == "" {
				return fmt.Errorf("invalid support claim %s/%s", claim.Provider, claim.Surface)
			}
			if (support.Level == Supported || support.Level == Degraded) && strings.TrimSpace(support.Evidence) == "" {
				return fmt.Errorf("%s claim %s/%s has no evidence", support.Level, claim.Provider, claim.Surface)
			}
		}
	}
	return nil
}

func validLevel(level Level) bool {
	return level == Supported || level == Degraded || level == Unavailable || level == Unknown
}

func contains(values []string, value string) bool {
	for _, candidate := range values {
		if candidate == value {
			return true
		}
	}
	return false
}

func containsSurface(values []Surface, value Surface) bool {
	for _, candidate := range values {
		if candidate == value {
			return true
		}
	}
	return false
}

// FixtureIdentities is the release fixture's deterministic provider/Profile
// matrix. Named Profiles are exercised even where the honest result is
// unavailable; absence must be visible rather than dropped from the fixture.
func FixtureIdentities() []Identity {
	var out []Identity
	for _, provider := range Providers {
		out = append(out,
			Identity{Provider: provider, Profile: "default"},
			Identity{Provider: provider, Profile: "named-fixture"})
	}
	return out
}

func sortedClaims(claims []Claim) []Claim {
	out := append([]Claim(nil), claims...)
	sort.Slice(out, func(i, j int) bool {
		if out[i].Provider != out[j].Provider {
			return out[i].Provider < out[j].Provider
		}
		return out[i].Surface < out[j].Surface
	})
	return out
}
