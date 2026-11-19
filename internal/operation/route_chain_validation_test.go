package operation

// Existing route APIs deliberately construct fresh, self-consistent revisions.
// A malformed semantic chain must refuse even when its checksum is correct.
import (
	"encoding/json"
	"testing"

	"github.com/CommandemAI/commandem/internal/limitpolicy"
	"github.com/CommandemAI/commandem/internal/support"
)

func routeChainBase(t *testing.T, links ...string) AuthorizedRoute {
	t.Helper()
	limits, err := limitpolicy.Resolve(support.LimitsConfig{Failover: links}, support.LimitsConfig{}, limitpolicy.Session{})
	if err != nil {
		t.Fatalf("INVALID fixture: limits declaration not admitted: %v", err)
	}
	return AuthorizedRoute{Version: RouteVersion, Mode: RouteModeFrozen, Limits: limits,
		GateRevision: routeDigest([]byte("synthetic reviewed gate revision marker")),
		Binding: RouteBinding{Role: "worker", Agent: "claude", Model: "sonnet", Effort: "low", Account: "Work", AccountSource: "role",
			ProfileBinding: routeDigest([]byte("synthetic Work directory")), ModelEvidence: routeDigest([]byte("synthetic sonnet Work evidence")),
			ModelSource: "claude-cache", Efforts: []string{"low", "high"}}}
}

func routeChainHealthy(t *testing.T, route AuthorizedRoute) AuthorizedRoute {
	t.Helper()
	frozen, err := route.WithRevision()
	if err != nil {
		t.Fatalf("CHAIN_HEALTHY_REFUSED: exact admitted transition refused: %v", err)
	}
	if err := frozen.Validate(); err != nil {
		t.Fatalf("CHAIN_HEALTHY_INVALID: newly constructed healthy revision is invalid: %v", err)
	}
	return frozen
}

func routeChainProfile(primary RouteBinding, name string) RouteBinding {
	next := primary
	next.Account = name
	next.ProfileBinding = routeDigest([]byte("synthetic " + name + " directory"))
	next.ModelEvidence = routeDigest([]byte("synthetic " + next.Model + " " + name + " evidence"))
	return next
}

func routeChainModel(primary RouteBinding, model string) RouteBinding {
	next := primary
	next.Model = model
	next.ModelEvidence = routeDigest([]byte("synthetic " + model + " " + next.Account + " evidence"))
	return next
}

func routeChainMustRefuse(t *testing.T, r AuthorizedRoute, signature string) {
	t.Helper()
	// Every field value has an admitted shape; reject the semantic relationship,
	// not a stale checksum, missing digest or unavailable provider.
	if frozen, err := r.WithRevision(); err == nil {
		if err := frozen.Validate(); err != nil {
			t.Errorf("%s: constructor returned a malformed snapshot that Validate alone refuses", signature)
		} else {
			data, _ := json.Marshal(frozen)
			t.Errorf("%s: self-consistent malformed chain accepted (%d encoded bytes)", signature, len(data))
		}
	}
}

func TestAuthorizedRouteDeclaredFallbackHealthyProfileOnly(t *testing.T) {
	r := routeChainBase(t)
	backup := routeChainProfile(r.Binding, "Backup")
	r.DeclaredFallback = &backup
	frozen := routeChainHealthy(t, r)
	if frozen.DeclaredFallback.Account != "Backup" || frozen.DeclaredFallback.Model != frozen.Binding.Model || frozen.DeclaredFallback.Effort != frozen.Binding.Effort {
		t.Fatal("healthy Profile-only fallback changed its frozen route")
	}
}

func TestAuthorizedRouteDeclaredProfileFallbackCannotChangeRoute(t *testing.T) {
	for _, tc := range []struct {
		name string
		edit func(*RouteBinding)
	}{
		{"role", func(b *RouteBinding) { b.Role = "research" }},
		{"agent", func(b *RouteBinding) { b.Agent = "codex" }},
		{"model", func(b *RouteBinding) { b.Model = "opus" }},
		{"effort", func(b *RouteBinding) { b.Effort = "high" }},
		{"repeated-profile", func(b *RouteBinding) { b.Account = "Work" }},
		{"case-alias-of-primary", func(b *RouteBinding) { b.Account = "wOrK" }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := routeChainBase(t)
			backup := routeChainProfile(r.Binding, "Backup")
			r.DeclaredFallback = &backup
			routeChainHealthy(t, r) // known-good same-route/different-Profile opposite
			tc.edit(r.DeclaredFallback)
			routeChainMustRefuse(t, r, "DECLARED_PROFILE_ROUTE_MISMATCH")
		})
	}
}

func TestAuthorizedRouteOrderedTransitionsHealthyCumulative(t *testing.T) {
	for _, arm := range []string{"model", "account", "cumulative", "canonical-account-name"} {
		t.Run(arm, func(t *testing.T) {
			var r AuthorizedRoute
			switch arm {
			case "model":
				r = routeChainBase(t, "model:opus")
				r.Fallbacks = []RouteBinding{routeChainModel(r.Binding, "opus")}
			case "account":
				r = routeChainBase(t, "account:Backup")
				r.Fallbacks = []RouteBinding{routeChainProfile(r.Binding, "Backup")}
			case "canonical-account-name":
				r = routeChainBase(t, "account:bAcKuP")
				r.Fallbacks = []RouteBinding{routeChainProfile(r.Binding, "Backup")}
			case "cumulative":
				r = routeChainBase(t, "model:opus", "account:Backup")
				model := routeChainModel(r.Binding, "opus")
				r.Fallbacks = []RouteBinding{model, routeChainProfile(model, "Backup")}
			}
			routeChainHealthy(t, r)
		})
	}
}

func TestAuthorizedRouteOrderedModelLinkCannotChangeOtherBindings(t *testing.T) {
	for _, tc := range []struct {
		name string
		edit func(*RouteBinding)
	}{
		{"wrong-model", func(b *RouteBinding) { b.Model = "haiku" }},
		{"role", func(b *RouteBinding) { b.Role = "research" }},
		{"agent", func(b *RouteBinding) { b.Agent = "codex" }},
		{"effort", func(b *RouteBinding) { b.Effort = "high" }},
		{"account", func(b *RouteBinding) { b.Account = "Backup" }},
		{"profile-directory", func(b *RouteBinding) { b.ProfileBinding = routeDigest([]byte("unselected profile directory")) }},
		{"default-namespace-mode", func(b *RouteBinding) { b.InheritedDefault = true }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := routeChainBase(t, "model:opus")
			r.Fallbacks = []RouteBinding{routeChainModel(r.Binding, "opus")}
			routeChainHealthy(t, r)
			tc.edit(&r.Fallbacks[0])
			routeChainMustRefuse(t, r, "ORDERED_MODEL_TRANSITION_MISMATCH")
		})
	}
}

func TestAuthorizedRouteOrderedAccountLinkCannotChangeOtherBindings(t *testing.T) {
	for _, tc := range []struct {
		name string
		edit func(*RouteBinding)
	}{
		{"wrong-account", func(b *RouteBinding) { b.Account = "Other" }},
		{"role", func(b *RouteBinding) { b.Role = "research" }},
		{"agent", func(b *RouteBinding) { b.Agent = "codex" }},
		{"model", func(b *RouteBinding) { b.Model = "opus" }},
		{"effort", func(b *RouteBinding) { b.Effort = "high" }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := routeChainBase(t, "account:Backup")
			r.Fallbacks = []RouteBinding{routeChainProfile(r.Binding, "Backup")}
			routeChainHealthy(t, r)
			tc.edit(&r.Fallbacks[0])
			routeChainMustRefuse(t, r, "ORDERED_ACCOUNT_TRANSITION_MISMATCH")
		})
	}
}

func TestAuthorizedRouteAgentLinksCannotInventDefaultModel(t *testing.T) {
	for _, agent := range []string{"claude", "codex"} {
		t.Run(agent, func(t *testing.T) {
			r := routeChainBase(t, "agent:"+agent+"@Backup")
			next := routeChainProfile(r.Binding, "Backup")
			next.Agent = agent
			next.Model = "invented-default"
			next.Effort = ""
			r.Fallbacks = []RouteBinding{next}
			// A digest-shaped selector cannot supply the missing default-model
			// authorization in an agent: link. V1 capture already refuses it.
			routeChainMustRefuse(t, r, "AGENT_LINK_MODEL_UNREPRESENTABLE")
		})
	}
}
