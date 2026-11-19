package setupstate

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/CommandemAI/commandem/internal/agentaccount"
)

const InventorySchemaVersion = 1

// AgentProfile carries runtime-only identity. Home is deliberately not emitted.
type AgentProfile struct {
	Agent            string
	Profile          agentaccount.Profile
	InheritedDefault bool
}
type ProbeResult struct {
	LoggedIn    *bool
	BillingKind string
	Reason      string
	Configured  *bool
}
type ItemEvidence struct {
	Probe            string     `json:"probe"`
	Free             bool       `json:"free"`
	CheckedAt        time.Time  `json:"checked_at"`
	LastRealUseOKAt  *time.Time `json:"last_real_use_ok_at,omitempty"`
	LastRealUseState string     `json:"last_real_use_state"`
}
type AgentItem struct {
	ID          string       `json:"id"`
	Kind        string       `json:"kind"`
	Vendor      string       `json:"vendor"`
	Profile     string       `json:"profile"`
	State       string       `json:"state"`
	Reason      string       `json:"reason"`
	BillingKind string       `json:"billing_kind"`
	Posture     string       `json:"posture"`
	Configured  *bool        `json:"configured,omitempty"`
	Evidence    ItemEvidence `json:"evidence"`
	Fix         string       `json:"fix,omitempty"`
}
type InventoryReport struct {
	SchemaVersion  int         `json:"schema_version"`
	InventoryScope string      `json:"inventory_scope"`
	OmittedKinds   []string    `json:"omitted_kinds"`
	Items          []AgentItem `json:"items"`
}
type InventoryRequest struct {
	Only string
	Now  time.Time
}
type InventoryDependencies struct {
	Profiles []AgentProfile
	Probe    func(context.Context, AgentProfile) ProbeResult
	Receipts []UseEvidence
}

// AgentSelector accepts only implemented scope. No broad selector silently
// claims provider, infrastructure, permission or device readiness.
func AgentSelector(selector string) (func(AgentProfile) bool, error) {
	tokens := strings.Split(selector, ",")
	for _, token := range tokens {
		if token == "" {
			if selector == "" {
				continue
			}
			return nil, errors.New("empty setup selector")
		}
		if token == "agent" || token == "agents" || token == "claude" || token == "codex" || token == "gemini" {
			continue
		}
		parts := strings.SplitN(token, ".", 3)
		if len(parts) != 3 || parts[0] != "agent" || !agentaccount.Supports(parts[1]) || parts[2] == "" {
			return nil, errors.New("setup currently supports agents, vendor names, or exact agent.vendor.profile selectors")
		}
	}
	return func(p AgentProfile) bool {
		if selector == "" {
			return true
		}
		for _, token := range tokens {
			if token == "agent" || token == "agents" || token == p.Agent || token == agentItemID(p) {
				return true
			}
		}
		return false
	}, nil
}

func agentItemID(p AgentProfile) string { return "agent." + p.Agent + "." + p.Profile.Name }

// Inventory runs at most two free probes. Identity and metadata are supplied by
// the trusted profile registry adapter; native output never crosses this API.
func Inventory(ctx context.Context, request InventoryRequest, deps InventoryDependencies) (InventoryReport, error) {
	report := InventoryReport{SchemaVersion: InventorySchemaVersion, InventoryScope: "agents",
		OmittedKinds: []string{"api", "local", "forge", "infra", "device", "permission"}, Items: []AgentItem{}}
	selected, err := AgentSelector(request.Only)
	if err != nil {
		return report, err
	}
	if request.Now.IsZero() || deps.Probe == nil {
		return report, errors.New("setup inventory context unavailable")
	}
	profiles := append([]AgentProfile(nil), deps.Profiles...)
	sort.Slice(profiles, func(i, j int) bool { return agentItemID(profiles[i]) < agentItemID(profiles[j]) })
	for _, p := range profiles {
		if !selected(p) {
			continue
		}
		if !agentaccount.Supports(p.Agent) || p.Profile.Name == "" {
			return report, errors.New("invalid setup profile identity")
		}
		if len(report.Items) > 0 && report.Items[len(report.Items)-1].ID == agentItemID(p) {
			return report, errors.New("duplicate setup profile identity")
		}
		report.Items = append(report.Items, AgentItem{ID: agentItemID(p), Kind: "agent", Vendor: p.Agent, Profile: p.Profile.Name})
	}
	if request.Only != "" && len(report.Items) == 0 {
		return report, errors.New("setup selector matched no registered agent profile")
	}
	var wg sync.WaitGroup
	jobs := make(chan int)
	for range 2 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for index := range jobs {
				item := &report.Items[index]
				var profile AgentProfile
				for _, p := range profiles {
					if agentItemID(p) == item.ID {
						profile = p
						break
					}
				}
				result := deps.Probe(ctx, profile)
				item.State, item.Reason = "unknown", safeProbeReason(result.Reason)
				item.BillingKind = "unknown"
				switch result.BillingKind {
				case "subscription", "api_credits", "free_tier", "local":
					item.BillingKind = result.BillingKind
				}
				item.Configured = result.Configured
				item.Posture = string(agentaccount.EffectiveDataUse(profile.Agent, profile.Profile, request.Now).Status)
				item.Evidence = ItemEvidence{Probe: probeLabel(profile.Agent), Free: true, CheckedAt: request.Now, LastRealUseState: "unknown"}
				if result.LoggedIn != nil {
					if *result.LoggedIn {
						item.State, item.Reason = "ok", "native_status_signed_in"
					} else {
						item.State, item.Reason = "needs_setup", "native_status_signed_out"
					}
				}
				last := LastUseEvidence{State: "unknown"}
				if !profile.InheritedDefault {
					last = LastUse(profile.Agent, profile.Profile.Name, deps.Receipts, request.Now)
				}
				item.Evidence.LastRealUseOKAt = last.LastOKAt
				item.Evidence.LastRealUseState = last.State
				if last.State == "auth_failed" {
					item.State, item.Reason = "needs_attention", "last_real_use_auth_failed"
				}
				if last.State == "ambiguous" {
					item.State, item.Reason = "unknown", "last_real_use_ambiguous"
				}
				item.Fix = suggestedAgentSignIn(profile, *item)
			}
		}()
	}
	for i := range report.Items {
		jobs <- i
	}
	close(jobs)
	wg.Wait()
	return report, nil
}

var remediationProfileName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.-]{0,47}$`)

// suggestedAgentSignIn prints an existing manual command, never executing it or
// promising that sign-in repairs every native cause. The trusted registry
// adapter supplies profile identity; inherited/unsafe identities stay unknown.
func suggestedAgentSignIn(profile AgentProfile, item AgentItem) string {
	if profile.Agent != "claude" && profile.Agent != "codex" {
		return ""
	}
	name := profile.Profile.Name
	if profile.InheritedDefault || name == "env" || !remediationProfileName.MatchString(name) ||
		(name != agentaccount.DefaultName && !filepath.IsAbs(profile.Profile.Home)) {
		return ""
	}
	if (item.State != "needs_setup" || item.Reason != "native_status_signed_out") &&
		(item.State != "needs_attention" || item.Reason != "last_real_use_auth_failed") {
		return ""
	}
	// No --console or other billing/authentication option is inferred.
	return fmt.Sprintf("commandem account --agent %s login %s", profile.Agent, name)
}
func safeProbeReason(reason string) string {
	switch reason {
	case "probe_timeout", "probe_failed", "probe_unavailable", "probe_output_invalid", "profile_configured", "profile_configuration_unknown", "probe_cancelled":
		return reason
	}
	return "probe_unknown"
}
func probeLabel(agent string) string {
	switch agent {
	case "claude":
		return "claude auth status --json"
	case "codex":
		return "codex login status"
	case "gemini":
		return "selected profile settings"
	}
	return "unknown"
}

func (r InventoryReport) NeedsAttention() bool {
	for _, item := range r.Items {
		if item.State != "ok" && item.State != "not_used" {
			return true
		}
	}
	return false
}
func (r InventoryReport) Text() string {
	var b strings.Builder
	b.WriteString("Agent setup inventory (permissions and other kinds not checked)\n")
	for _, i := range r.Items {
		fmt.Fprintf(&b, "%s: %s (%s; billing %s)\n", i.ID, i.State, i.Reason, i.BillingKind)
		if i.Fix != "" {
			fmt.Fprintf(&b, "  Suggested manual action: %s\n", i.Fix)
		}
	}
	return b.String()
}
