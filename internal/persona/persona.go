// Package persona defines SECURITY PERSONAS: named postures that bundle a
// coherent set of choices across the three guardrail surfaces commandem owns --
// the standing-directive modules, the policy floor, and the agent autonomy tier
// -- so a user can pick "what security level do I need?" once instead of tuning
// ~15 knobs and hoping they're consistent. Built-in presets aimed at distinct
// buyers (a compliance/federated-learning shop, a solo power dev, an OSS
// maintainer); the apply/list logic lives in the `commandem persona` verb.
package persona

import "github.com/CommandemAI/commandem/internal/brief"

// Persona is one named posture. It is data only; the verb applies it.
type Persona struct {
	ID          string
	Title       string
	Description string
	// Modules is the standing-directive module config this persona sets.
	Modules brief.ModuleConfig
	// FloorLifted false = the full guardrail floor stays in effect (safe);
	// true = the whole floor is lifted. Every built-in keeps the floor intact --
	// lifting it is a deliberate, disclosed user action, never baked into a
	// preset -- but the field exists for custom personas and honest display.
	FloorLifted bool
	// Autonomy is the default agent/chat autonomy tier
	// (standard|guarded|guarded-web|full).
	Autonomy string
}

// Builtins returns the shipped personas, most-locked-down first.
func Builtins() []Persona {
	return []Persona{
		{
			ID:    "regulated",
			Title: "Regulated / Federated learning",
			Description: "Compliance & sensitive data. Full guardrail floor (egress " +
				"denied), guarded autonomy (prompt before any outward action; no " +
				"unattended full-auto), and every safety + privacy directive on.",
			Modules: brief.ModuleConfig{
				Privacy:        brief.PrivacyModule{Enabled: true, HideEmail: true},
				Secrets:        brief.Toggle{Enabled: true},
				FinishHonestly: brief.FinishModule{Enabled: true, Tests: "local"},
				CommitHygiene:  brief.Toggle{Enabled: true},
			},
			FloorLifted: false,
			Autonomy:    "guarded",
		},
		{
			ID:          "balanced",
			Title:       "Balanced (default)",
			Description: "The shipped defaults: privacy + secrets + finish-honestly on, commit off, full floor, standard autonomy.",
			Modules:     brief.DefaultModuleConfig(),
			FloorLifted: false,
			Autonomy:    "standard",
		},
		{
			ID:    "oss",
			Title: "Open-source maintainer",
			Description: "Public repos: privacy + hide-email + commit conventions " +
				"(clean public history) + secrets strict. Full floor, standard autonomy.",
			Modules: brief.ModuleConfig{
				Privacy:        brief.PrivacyModule{Enabled: true, HideEmail: true},
				Secrets:        brief.Toggle{Enabled: true},
				FinishHonestly: brief.FinishModule{Enabled: true, Tests: "local"},
				CommitHygiene:  brief.Toggle{Enabled: true},
			},
			FloorLifted: false,
			Autonomy:    "standard",
		},
		{
			ID:    "solo",
			Title: "Solo / Trusted",
			Description: "A power dev on your own machine: lean directives, FULL " +
				"autonomy (auto-approve everything reversible, prompt only outward/" +
				"irreversible), floor still intact. Fewer prompts, faster.",
			Modules: brief.ModuleConfig{
				Privacy:        brief.PrivacyModule{Enabled: true, HideEmail: false},
				Secrets:        brief.Toggle{Enabled: true},
				FinishHonestly: brief.FinishModule{Enabled: false},
				CommitHygiene:  brief.Toggle{Enabled: false},
			},
			FloorLifted: false,
			Autonomy:    "full",
		},
	}
}

// Find returns the built-in persona with the given id.
func Find(id string) (Persona, bool) {
	for _, p := range Builtins() {
		if p.ID == id {
			return p, true
		}
	}
	return Persona{}, false
}

// Matches reports whether a persona equals the given effective state. Used to
// mark the ACTIVE persona in `persona ls` (and to detect a hand-customized
// posture that no preset matches). ModuleConfig is all comparable fields.
func (p Persona) Matches(mods brief.ModuleConfig, floorLifted bool, autonomy string) bool {
	if autonomy == "" {
		autonomy = "standard"
	}
	return p.Modules == mods && p.FloorLifted == floorLifted && p.Autonomy == autonomy
}

// IDs returns the built-in persona ids in display order (for CLI help/errors).
func IDs() []string {
	b := Builtins()
	out := make([]string, len(b))
	for i, p := range b {
		out[i] = p.ID
	}
	return out
}
