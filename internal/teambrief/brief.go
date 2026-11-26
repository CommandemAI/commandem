// Package teambrief is the fixed-shape handoff brief a delegating agent or
// launcher gives a team member: one struct, one renderer, one report parser,
// byte-identical for every engine (docs: design-team-protocol, section 3).
//
// Most fields are computed from state Commandem already holds; only the
// objective, context and scope lists are authored. Authored fields over their
// cap are refused with the field named, never truncated. Parsed reports are
// claims, never grades: pass/fail stays with the verifier.
package teambrief

import (
	"encoding/json"
	"fmt"
	"strings"
	"unicode/utf8"
)

// SchemaVersion is the stored/wire schema. Additive only: a reader refuses to
// rewrite a newer version.
const SchemaVersion = 1

// Caps. Counted in characters (runes). Authored text over a cap is refused.
const (
	MaxObjective   = 600
	MaxContext     = 2000
	MaxListItems   = 12
	MaxItemChars   = 300
	DefaultMaxChar = 6000
	MaxTotalChars  = 16000
)

// Closed vocabularies. Mirrored in contract/vocab.json as team_brief_* keys and
// asserted by Go (vocab_test.go) and Swift (WireVocabTests).
var (
	AuthorKinds    = []string{"admiral", "squad_leader", "squadron_launch", "owner", "agent"}
	RefKinds       = []string{"file", "mission", "commit", "receipt", "url", "handoff"}
	Relations      = []string{"lead", "report", "peer", "reviewer", "reviewed_by", "feeds", "fed_by"}
	GateClasses    = []string{"deliverable", "invariant"}
	GateBaseFails  = []string{"seen", "claimed", "unknown", "not_applicable"}
	GateSources    = []string{"worker_verify", "caps_verify", "mission_check", "gate_contract"}
	Channels       = []string{"squadron_beat", "announce", "swarm_report"}
	Whens          = []string{"on_start", "on_blocked", "on_done", "on_regression"}
	ReportStatuses = []string{"done", "blocked", "partial"}
	Provenances    = []string{"computed", "authored", "imported"}
	// Tiers equals roles.Role values (asserted in tests; roles is not imported
	// here to keep this package free of provider dependencies).
	Tiers = []string{"super", "worker", "research", "trivial"}
)

// ReportFormat is the only comms format today.
const ReportFormat = "report.v1"

// Vocabularies returns every closed list keyed by its contract/vocab.json key.
func Vocabularies() map[string][]string {
	return map[string][]string{
		"team_brief_author_kinds":    AuthorKinds,
		"team_brief_ref_kinds":       RefKinds,
		"team_brief_relations":       Relations,
		"team_brief_gate_classes":    GateClasses,
		"team_brief_gate_base_fails": GateBaseFails,
		"team_brief_gate_sources":    GateSources,
		"team_brief_channels":        Channels,
		"team_brief_when":            Whens,
		"team_brief_report_statuses": ReportStatuses,
		"team_brief_provenance":      Provenances,
		"team_brief_tiers":           Tiers,
	}
}

// Brief is the handoff brief. JSON names are lower_snake; see the schema in
// contract/schema/team_brief.v1.json.
type Brief struct {
	SchemaVersion int               `json:"schema_version"`
	ID            string            `json:"id"` // "tb-" + 12 hex of SHA-256 of the rendered text (see Render)
	CreatedAt     string            `json:"created_at,omitempty"`
	Author        Author            `json:"author"`
	Identity      Identity          `json:"identity"`
	Objective     string            `json:"objective"`
	Details       Details           `json:"instruction_details"`
	Scope         Scope             `json:"scope"`
	Team          []Teammate        `json:"team,omitempty"`
	Gates         []Gate            `json:"gates"`
	Comms         Comms             `json:"comms"`
	Tools         []string          `json:"useful_skills_tools,omitempty"`
	Provenance    map[string]string `json:"provenance,omitempty"`
}

type Author struct {
	Kind string `json:"kind,omitempty"`
	ID   string `json:"id,omitempty"`
}

type Identity struct {
	Role        string `json:"role,omitempty"`
	MemberID    string `json:"member_id,omitempty"`
	PersonaRole string `json:"persona_role,omitempty"`
	Tier        string `json:"tier,omitempty"`
	Lead        *Lead  `json:"lead,omitempty"` // nil only at the top
	SquadronID  string `json:"squadron_id,omitempty"`
	MissionRef  string `json:"mission_ref,omitempty"`
	TaskRef     string `json:"task_ref,omitempty"`
}

type Lead struct {
	ID      string `json:"id,omitempty"`
	Role    string `json:"role,omitempty"`
	Channel string `json:"channel,omitempty"`
}

type Details struct {
	Context    string `json:"context,omitempty"`
	Inputs     []Ref  `json:"inputs,omitempty"`
	References []Ref  `json:"references,omitempty"`
}

type Ref struct {
	Kind  string `json:"kind,omitempty"`
	Value string `json:"value,omitempty"`
	Note  string `json:"note,omitempty"`
}

type Scope struct {
	Do       []string `json:"do,omitempty"`
	DoNot    []string `json:"do_not,omitempty"`
	Paths    []string `json:"paths,omitempty"`
	ReadOnly bool     `json:"read_only,omitempty"` // from the Loadout mode, never authored
}

type Teammate struct {
	ID       string `json:"id,omitempty"`
	Role     string `json:"role,omitempty"`
	Agent    string `json:"agent,omitempty"`
	Relation string `json:"relation,omitempty"` // as seen by the recipient
	Ask      string `json:"ask,omitempty"`
}

type Gate struct {
	ID       string `json:"id,omitempty"`
	Command  string `json:"command,omitempty"`
	Class    string `json:"class,omitempty"`
	BaseFail string `json:"base_fail,omitempty"`
	Source   string `json:"source,omitempty"`
}

type Comms struct {
	To      string   `json:"to,omitempty"`
	Channel string   `json:"channel,omitempty"`
	When    []string `json:"when,omitempty"`
	Format  string   `json:"format,omitempty"`
}

// MarshalJSON writes an empty gates list as [] (never null): the schema
// requires the array, and an empty one is rendered explicitly to the lane.
func (b Brief) MarshalJSON() ([]byte, error) {
	type plain Brief
	p := plain(b)
	if p.Gates == nil {
		p.Gates = []Gate{}
	}
	return json.Marshal(p)
}

// FieldError names the field that broke a rule. Callers match with errors.As.
type FieldError struct {
	Field  string
	Reason string
}

func (e *FieldError) Error() string { return "teambrief: " + e.Field + ": " + e.Reason }

func fieldErr(field, format string, a ...any) error {
	return &FieldError{Field: field, Reason: fmt.Sprintf(format, a...)}
}

func chars(s string) int { return utf8.RuneCountInString(s) }

func inSet(set []string, v string) bool {
	for _, s := range set {
		if s == v {
			return true
		}
	}
	return false
}

func checkEnum(field, v string, set []string, optional bool) error {
	if v == "" && optional {
		return nil
	}
	if !inSet(set, v) {
		return fieldErr(field, "%q is not one of %s", v, strings.Join(set, ", "))
	}
	return nil
}

func checkText(field, v string, max int) error {
	if n := chars(v); n > max {
		return fieldErr(field, "%d characters exceeds the %d cap; shorten it (nothing is truncated for you)", n, max)
	}
	return nil
}

// checkList refuses a list over 12 items, or any item over 300 characters or
// spanning lines (one item per line keeps the rendered structure intact).
func checkList(field string, items []string) error {
	if len(items) > MaxListItems {
		return fieldErr(field, "%d items exceeds the %d cap", len(items), MaxListItems)
	}
	for i, it := range items {
		name := fmt.Sprintf("%s[%d]", field, i)
		if strings.ContainsAny(it, "\r\n") {
			return fieldErr(name, "must be a single line")
		}
		if err := checkText(name, it, MaxItemChars); err != nil {
			return err
		}
	}
	return nil
}

func checkRefs(field string, refs []Ref) error {
	if len(refs) > MaxListItems {
		return fieldErr(field, "%d items exceeds the %d cap", len(refs), MaxListItems)
	}
	for i, r := range refs {
		for _, p := range []struct{ sub, v string }{{"value", r.Value}, {"note", r.Note}} {
			name := fmt.Sprintf("%s[%d].%s", field, i, p.sub)
			if strings.ContainsAny(p.v, "\r\n") {
				return fieldErr(name, "must be a single line")
			}
			if err := checkText(name, p.v, MaxItemChars); err != nil {
				return err
			}
		}
		if err := checkEnum(fmt.Sprintf("%s[%d].kind", field, i), r.Kind, RefKinds, true); err != nil {
			return err
		}
	}
	return nil
}

// Validate checks vocabularies and the caps on hand-written fields. Computed
// lists (team, references) are not refused for length: Render truncates them
// with a pointer to the full list. It returns the first problem found.
func (b Brief) Validate() error {
	if b.SchemaVersion != SchemaVersion {
		return fieldErr("schema_version", "%d is not supported (this build writes %d)", b.SchemaVersion, SchemaVersion)
	}
	if strings.TrimSpace(b.Objective) == "" {
		return fieldErr("objective", "required")
	}
	if err := checkText("objective", b.Objective, MaxObjective); err != nil {
		return err
	}
	if err := checkEnum("author.kind", b.Author.Kind, AuthorKinds, true); err != nil {
		return err
	}
	if err := checkEnum("identity.tier", b.Identity.Tier, Tiers, true); err != nil {
		return err
	}
	if b.Identity.Lead != nil {
		if err := checkEnum("identity.lead.channel", b.Identity.Lead.Channel, Channels, true); err != nil {
			return err
		}
	}
	if err := checkText("instruction_details.context", b.Details.Context, MaxContext); err != nil {
		return err
	}
	if err := checkRefs("instruction_details.inputs", b.Details.Inputs); err != nil {
		return err
	}
	if err := checkRefs("instruction_details.references", b.Details.References); err != nil {
		// References are computed; over-long ones truncate at render, but a
		// bad item (newline, bad kind, over-long value) is still refused.
		if len(b.Details.References) <= MaxListItems {
			return err
		}
		if err2 := checkRefs("instruction_details.references", b.Details.References[:MaxListItems]); err2 != nil {
			return err2
		}
	}
	for _, l := range []struct {
		f string
		v []string
	}{{"scope.do", b.Scope.Do}, {"scope.do_not", b.Scope.DoNot}, {"scope.paths", b.Scope.Paths}, {"useful_skills_tools", b.Tools}} {
		if err := checkList(l.f, l.v); err != nil {
			return err
		}
	}
	for i, t := range b.Team {
		if err := checkEnum(fmt.Sprintf("team[%d].relation", i), t.Relation, Relations, true); err != nil {
			return err
		}
	}
	if len(b.Gates) > MaxListItems {
		return fieldErr("gates", "%d items exceeds the %d cap", len(b.Gates), MaxListItems)
	}
	for i, g := range b.Gates {
		p := fmt.Sprintf("gates[%d]", i)
		if err := checkEnum(p+".class", g.Class, GateClasses, false); err != nil {
			return err
		}
		if err := checkEnum(p+".base_fail", g.BaseFail, GateBaseFails, true); err != nil {
			return err
		}
		if err := checkEnum(p+".source", g.Source, GateSources, true); err != nil {
			return err
		}
		if strings.ContainsAny(g.Command, "\r\n") {
			return fieldErr(p+".command", "must be a single line")
		}
		if err := checkText(p+".command", g.Command, MaxItemChars); err != nil {
			return err
		}
	}
	if err := checkEnum("comms.channel", b.Comms.Channel, Channels, false); err != nil {
		return err
	}
	for i, w := range b.Comms.When {
		if err := checkEnum(fmt.Sprintf("comms.when[%d]", i), w, Whens, false); err != nil {
			return err
		}
	}
	if b.Comms.Format != "" && b.Comms.Format != ReportFormat {
		return fieldErr("comms.format", "%q is not %q", b.Comms.Format, ReportFormat)
	}
	for k, v := range b.Provenance {
		if err := checkEnum("provenance."+k, v, Provenances, false); err != nil {
			return err
		}
	}
	return nil
}
