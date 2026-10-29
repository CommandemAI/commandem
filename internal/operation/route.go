package operation

// Frozen routes are authorization data, not dispatch-time defaults. This file
// validates and hashes values only; provider, Profile and catalog inspection
// remain at the command boundary.
import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/CommandemAI/commandem/internal/limitpolicy"
)

const (
	RouteVersion                = 1
	RouteModeFrozen             = "frozen"
	RouteModeResolvedAtDispatch = "resolved_at_dispatch"
	MaxRouteStringBytes         = 4 << 10
	MaxRouteEfforts             = 64
	MaxRouteFallbacks           = 16
	MaxRoutePayloadBytes        = 256 << 10
	MaxRouteFieldsBytes         = 16 << 20
)

// RouteBinding contains no runtime home or credential. The two digests bind
// local Profile identity and selected model evidence, not provider identity.
type RouteBinding struct {
	Role             string   `json:"role"`
	Agent            string   `json:"agent"`
	Model            string   `json:"model"`
	Effort           string   `json:"effort"`
	Account          string   `json:"account"`
	AccountSource    string   `json:"account_source"`
	ProfileBinding   string   `json:"profile_binding"`
	ModelEvidence    string   `json:"model_evidence"`
	ModelSource      string   `json:"model_source"`
	ModelFetchedAt   string   `json:"model_fetched_at,omitempty"`
	InheritedDefault bool     `json:"inherited_default,omitempty"`
	Efforts          []string `json:"efforts"`
}

type AuthorizedRoute struct {
	// ConfigurationSource is historical local provenance, never a live role lookup.
	ConfigurationSource string               `json:"configuration_source,omitempty"`
	Version             int                  `json:"version"`
	Mode                string               `json:"mode"`
	Binding             RouteBinding         `json:"binding"`
	DeclaredFallback    *RouteBinding        `json:"declared_fallback,omitempty"`
	Fallbacks           []RouteBinding       `json:"fallbacks"`
	Limits              limitpolicy.Resolved `json:"limits"`
	GateRevision        string               `json:"gate_revision,omitempty"`
	Revision            string               `json:"revision"`
}

// WithRevision returns a detached snapshot. Mutable maps, slices and the
// optional fallback are copied before the revision commits to their bytes.
func (r AuthorizedRoute) WithRevision() (AuthorizedRoute, error) {
	r.Revision = ""
	if err := r.validateFields(); err != nil {
		return AuthorizedRoute{}, err
	}
	data, err := json.Marshal(r)
	if err != nil {
		return AuthorizedRoute{}, fmt.Errorf("operation route: encode snapshot")
	}
	if len(data)+len("sha256:")+64 > MaxRoutePayloadBytes {
		return AuthorizedRoute{}, fmt.Errorf("operation route: snapshot exceeds size bound")
	}
	var out AuthorizedRoute
	if err := json.Unmarshal(data, &out); err != nil {
		return AuthorizedRoute{}, fmt.Errorf("operation route: detach snapshot")
	}
	out.Revision = routeDigest(data)
	return out, nil
}

func (r AuthorizedRoute) Validate() error {
	if !validRouteDigest(r.Revision) {
		return fmt.Errorf("operation route: missing or malformed snapshot revision")
	}
	want := r.Revision
	r.Revision = ""
	if err := r.validateFields(); err != nil {
		return err
	}
	data, err := json.Marshal(r)
	if err != nil {
		return fmt.Errorf("operation route: encode snapshot")
	}
	if len(data)+len("sha256:")+64 > MaxRoutePayloadBytes {
		return fmt.Errorf("operation route: snapshot exceeds size bound")
	}
	if routeDigest(data) != want {
		return fmt.Errorf("operation route: snapshot revision changed; authorize a new draft")
	}
	return nil
}

func (r AuthorizedRoute) validateFields() error {
	if r.ConfigurationSource != "" && r.ConfigurationSource != "manifest" && r.ConfigurationSource != "registry_only_no_manifest" {
		return fmt.Errorf("operation route: unknown configuration source")
	}
	if r.Version != RouteVersion {
		return fmt.Errorf("operation route: unsupported snapshot version")
	}
	switch r.Mode {
	case RouteModeResolvedAtDispatch:
		if !routeText(r.Binding.Agent, true) {
			return fmt.Errorf("operation route: missing or malformed dispatch agent hint")
		}
		switch strings.ToLower(r.Binding.Agent) {
		case "claude", "codex":
			return fmt.Errorf("operation route: editable agent requires frozen authorization")
		}
		b := r.Binding
		b.Agent = ""
		if !reflect.DeepEqual(b, RouteBinding{}) || r.DeclaredFallback != nil || len(r.Fallbacks) != 0 || !reflect.DeepEqual(r.Limits, limitpolicy.Resolved{}) || r.GateRevision != "" {
			return fmt.Errorf("operation route: late-resolution hint must not contain a frozen binding")
		}
		return nil
	case RouteModeFrozen:
	default:
		return fmt.Errorf("operation route: unknown resolution mode")
	}
	if err := validateRouteBinding(r.Binding); err != nil {
		return err
	}
	if len(r.Fallbacks) > MaxRouteFallbacks {
		return fmt.Errorf("operation route: fallback chain exceeds bound")
	}
	if r.DeclaredFallback != nil {
		if err := validateRouteBinding(*r.DeclaredFallback); err != nil {
			return fmt.Errorf("operation route: invalid declared fallback: %w", err)
		}
		b := r.DeclaredFallback
		if b.Role != r.Binding.Role || b.Agent != r.Binding.Agent || b.Model != r.Binding.Model || b.Effort != r.Binding.Effort || strings.EqualFold(b.Account, r.Binding.Account) {
			return fmt.Errorf("operation route: declared fallback may change only to a distinct Profile")
		}
	}
	seen := map[string]bool{routeBindingIdentity(r.Binding): true}
	for _, b := range r.Fallbacks {
		if err := validateRouteBinding(b); err != nil {
			return fmt.Errorf("operation route: invalid ordered fallback: %w", err)
		}
		key := routeBindingIdentity(b)
		if seen[key] {
			return fmt.Errorf("operation route: repeated fallback identity")
		}
		seen[key] = true
	}
	if r.GateRevision != "" && !validRouteDigest(r.GateRevision) {
		return fmt.Errorf("operation route: malformed gate revision")
	}
	if r.Binding.Agent != "claude" && r.GateRevision == "" {
		return fmt.Errorf("operation route: non-Claude binding requires its reviewed Mission gate")
	}
	if r.DeclaredFallback != nil && r.DeclaredFallback.Agent != "claude" && r.GateRevision == "" {
		return fmt.Errorf("operation route: non-Claude fallback requires its reviewed Mission gate")
	}
	for _, b := range r.Fallbacks {
		if b.Agent != "claude" && r.GateRevision == "" {
			return fmt.Errorf("operation route: non-Claude fallback requires its reviewed Mission gate")
		}
	}
	if err := validateRouteLimits(r.Limits); err != nil {
		return err
	}
	if len(r.Fallbacks) != len(r.Limits.Failover) {
		return fmt.Errorf("operation route: frozen fallback chain differs from declared limits")
	}
	active := r.Binding
	for i, next := range r.Fallbacks {
		if err := validateRouteTransition(active, next, r.Limits.Failover[i]); err != nil {
			return err
		}
		active = next
	}
	return nil
}

// Each resolved row must implement exactly its cumulative policy link. An
// agent: link resets the model in the existing policy, so editable v1 cannot
// invent a known selector for it. Command capture already refuses that case.
func validateRouteTransition(previous, next RouteBinding, link string) error {
	kind, value, ok := strings.Cut(strings.TrimSpace(link), ":")
	value = strings.TrimSpace(value)
	if !ok || value == "" {
		return fmt.Errorf("operation route: malformed ordered fallback declaration")
	}
	if kind == "agent" {
		return fmt.Errorf("operation route: agent fallback has no admitted model selector; review a new explicit route")
	}
	if previous.Role != next.Role || previous.Agent != next.Agent || previous.Effort != next.Effort {
		return fmt.Errorf("operation route: ordered fallback changes an undeclared execution binding")
	}
	switch kind {
	case "account":
		if next.Model != previous.Model || !strings.EqualFold(next.Account, value) || strings.EqualFold(next.Account, previous.Account) {
			return fmt.Errorf("operation route: ordered Profile fallback differs from its declaration")
		}
	case "model":
		if next.Account != previous.Account || next.ProfileBinding != previous.ProfileBinding || next.InheritedDefault != previous.InheritedDefault || next.Model != value || next.Model == previous.Model {
			return fmt.Errorf("operation route: ordered model fallback differs from its declaration")
		}
	default:
		return fmt.Errorf("operation route: unknown ordered fallback declaration")
	}
	return nil
}

func validateRouteBinding(b RouteBinding) error {
	if b.Agent != "claude" && b.Agent != "codex" {
		return fmt.Errorf("operation route: agent is outside editable route scope")
	}
	switch b.Role {
	case "super", "worker", "research", "trivial":
	default:
		return fmt.Errorf("operation route: unknown execution role")
	}
	switch b.AccountSource {
	case "flag", "role", "stored", "env", "default":
	default:
		return fmt.Errorf("operation route: unknown Profile source")
	}
	if !routeText(b.Model, true) || !routeText(b.Account, true) || !routeText(b.Effort, false) || !routeText(b.ModelSource, true) || !routeText(b.ModelFetchedAt, false) {
		return fmt.Errorf("operation route: missing or malformed route field")
	}
	if !validRouteDigest(b.ProfileBinding) || !validRouteDigest(b.ModelEvidence) {
		return fmt.Errorf("operation route: missing or malformed Profile/model evidence digest")
	}
	if len(b.Efforts) > MaxRouteEfforts {
		return fmt.Errorf("operation route: effort vocabulary exceeds bound")
	}
	seen := map[string]bool{}
	for _, effort := range b.Efforts {
		if !routeText(effort, true) || seen[effort] {
			return fmt.Errorf("operation route: malformed effort vocabulary")
		}
		seen[effort] = true
	}
	if b.Effort != "" && !seen[b.Effort] {
		return fmt.Errorf("operation route: effort is absent from selected model evidence")
	}
	return nil
}

func validateRouteLimits(r limitpolicy.Resolved) error {
	if err := r.Validate(); err != nil {
		return fmt.Errorf("operation route: invalid frozen limits")
	}
	if !validRouteDigest(r.Revision) {
		return fmt.Errorf("operation route: missing or malformed limits revision")
	}
	if len(r.Failover) > MaxRouteFallbacks || len(r.Windows) > 4 || len(r.Near.Thresholds) > 4 || len(r.Sources) > 64 {
		return fmt.Errorf("operation route: limits metadata exceeds bound")
	}
	for _, link := range r.Failover {
		if !routeText(link, true) {
			return fmt.Errorf("operation route: malformed fallback declaration")
		}
	}
	for k, v := range r.Sources {
		if !validRouteLimitSourceKey(k) {
			return fmt.Errorf("operation route: unknown limits source key")
		}
		switch v {
		case "built-in", "all", "project", "session":
		default:
			return fmt.Errorf("operation route: unknown limits source")
		}
	}
	return nil
}

func validRouteLimitSourceKey(k string) bool {
	switch k {
	case "on_exhausted", "wait_max", "failover", "then", "notify", "near.action", "near.max_signal_age", "near.destination_max_used_pct", "handback.mode", "handback.max_signal_age":
		return true
	}
	for _, prefix := range []string{"windows.", "near.thresholds."} {
		if strings.HasPrefix(k, prefix) {
			switch strings.TrimPrefix(k, prefix) {
			case "five_hour", "seven_day", "daily", "unknown":
				return true
			}
		}
	}
	return false
}

func routeText(s string, required bool) bool {
	if s == "" {
		return !required
	}
	if len(s) > MaxRouteStringBytes || !utf8.ValidString(s) || strings.TrimSpace(s) != s {
		return false
	}
	for _, r := range s {
		if unicode.IsControl(r) {
			return false
		}
	}
	return true
}

func routeBindingIdentity(b RouteBinding) string {
	data, _ := json.Marshal(struct{ Agent, Model, Effort, Account string }{b.Agent, b.Model, b.Effort, b.Account})
	return string(data)
}

func routeDigest(data []byte) string {
	sum := sha256.Sum256(data)
	return "sha256:" + hex.EncodeToString(sum[:])
}

func validRouteDigest(s string) bool {
	if len(s) != len("sha256:")+64 || !strings.HasPrefix(s, "sha256:") {
		return false
	}
	for _, r := range s[len("sha256:"):] {
		if !(r >= '0' && r <= '9' || r >= 'a' && r <= 'f') {
			return false
		}
	}
	return true
}

// RouteSelectionRevision binds authored lane selection and work identity.
// Projection fields, authorization snapshots and dispatch outcomes are omitted.
//
// Theater is included (theater synergy #5): it changes which binding
// opRouteResolveRole picks (manifest > theater > global > default) exactly
// as much as Agent/Model/Account already do, so a Theater edit after
// authorization must stale the frozen route the same way an Agent edit
// already does.
func RouteSelectionRevision(lane Lane) string {
	gate := ""
	if lane.GateContract != nil {
		gate = lane.GateContract.Revision
	}
	data, _ := json.Marshal(struct{ ID, Project, MissionRef, Task, Agent, Model, Account, Theater, GateRevision string }{
		lane.ID, lane.Project, lane.MissionRef, lane.Task, lane.Agent, lane.Model, lane.Account, lane.Theater, gate,
	})
	return routeDigest(data)
}

func validateRoutePayloads(op *Operation) error {
	if op.RouteVersion < 0 || op.RouteVersion > RouteVersion {
		return fmt.Errorf("operation route: unsupported authorization version")
	}
	total := 0
	for _, stage := range op.Stages {
		for _, lane := range stage.Lanes {
			if lane.RouteEscalationRefusals < 0 {
				return fmt.Errorf("operation route: invalid escalation-refusal count")
			}
			if lane.RouteMode != "" && lane.RouteMode != RouteModeFrozen && lane.RouteMode != RouteModeResolvedAtDispatch {
				return fmt.Errorf("operation route: unknown lane resolution mode")
			}
			if lane.RouteRevision != "" && lane.RouteRevision != RouteSelectionRevision(lane) {
				return fmt.Errorf("operation route: lane selection revision changed")
			}
			if lane.RouteRevision != "" && len(lane.Task) > MaxTaskBytes {
				return fmt.Errorf("operation route: revision-bound task exceeds size bound")
			}
			if lane.AuthorizedRoute == nil {
				if op.RouteVersion == RouteVersion && op.Status != StatusDraft && lane.State == LanePlanned {
					return fmt.Errorf("operation route: authorized planned lane has no route snapshot")
				}
				continue
			}
			if len(lane.Task) > MaxTaskBytes {
				return fmt.Errorf("operation route: frozen task exceeds bound; refuse instead of truncating")
			}
			if err := lane.AuthorizedRoute.Validate(); err != nil {
				return err
			}
			if lane.RouteMode != "" && lane.RouteMode != lane.AuthorizedRoute.Mode {
				return fmt.Errorf("operation route: lane mode differs from authorization")
			}
			if lane.AuthorizedRoute.Mode == RouteModeFrozen {
				gate := ""
				if lane.GateContract != nil {
					gate = lane.GateContract.Revision
				}
				if lane.AuthorizedRoute.GateRevision != gate {
					return fmt.Errorf("operation route: Mission gate differs from authorization")
				}
			}
			data, err := json.Marshal(lane.AuthorizedRoute)
			if err != nil || len(data) > MaxRoutePayloadBytes {
				return fmt.Errorf("operation route: snapshot exceeds size bound")
			}
			total += len(data)
			if total > MaxRouteFieldsBytes {
				return fmt.Errorf("operation route: aggregate snapshots exceed size bound")
			}
		}
	}
	return nil
}
