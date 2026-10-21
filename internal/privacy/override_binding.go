package privacy

import (
	"path/filepath"
	"strings"
)

// OverrideSelection is a copy of two explicit per-project owner selections.
// This unit does not load or write settings, and does not create a grant.
type OverrideSelection struct {
	SensitiveReview   bool
	ClassifiedPosture bool
}

// OverrideContext must be supplied by a future trusted authorization seam
// AFTER resolving canonical project/root/Profile identity. This pure helper
// checks shape and exact equality; it does not claim filesystem authentication
// or resolve symlinks. Mode and policy revision belong to the same snapshot.
type OverrideContext struct {
	ProjectName    string
	CanonicalRoot  string
	Provider       string
	ProfileHome    string
	Mode           Mode
	PolicyRevision string
	Unattended     bool
	AgentInvoked   bool
	PluginInvoked  bool
}

type OverrideBindingIssue string

const (
	BindingMatched         OverrideBindingIssue = ""
	BindingInvalid         OverrideBindingIssue = "invalid_binding"
	BindingUnattended      OverrideBindingIssue = "unattended"
	BindingAgent           OverrideBindingIssue = "agent_invoked"
	BindingPlugin          OverrideBindingIssue = "plugin_invoked"
	BindingProjectChanged  OverrideBindingIssue = "project_changed"
	BindingRootChanged     OverrideBindingIssue = "root_changed"
	BindingProviderChanged OverrideBindingIssue = "provider_changed"
	BindingProfileChanged  OverrideBindingIssue = "profile_changed"
	BindingModeChanged     OverrideBindingIssue = "mode_changed"
	BindingPolicyChanged   OverrideBindingIssue = "policy_changed"
)

type FrozenOverrideSelection struct {
	context   OverrideContext
	selection OverrideSelection
	valid     bool
}

func contextIssue(c OverrideContext) OverrideBindingIssue {
	switch {
	case c.Unattended:
		return BindingUnattended
	case c.AgentInvoked:
		return BindingAgent
	case c.PluginInvoked:
		return BindingPlugin
	case strings.TrimSpace(c.ProjectName) == "" || strings.TrimSpace(c.Provider) == "" || strings.TrimSpace(c.PolicyRevision) == "":
		return BindingInvalid
	case !filepath.IsAbs(c.CanonicalRoot) || filepath.Clean(c.CanonicalRoot) != c.CanonicalRoot:
		return BindingInvalid
	case !filepath.IsAbs(c.ProfileHome) || filepath.Clean(c.ProfileHome) != c.ProfileHome:
		return BindingInvalid
	case c.Mode != ModeStandard && c.Mode != ModeIncognito && c.Mode != ModeStrict:
		return BindingInvalid
	default:
		return BindingMatched
	}
}

// FreezeOverrideSelection copies caller-owned values. Future preference-file
// changes cannot widen this value. Calling this is NOT owner authentication or
// permission to send; no current launch path calls it.
func FreezeOverrideSelection(context OverrideContext, selection OverrideSelection) (FrozenOverrideSelection, OverrideBindingIssue) {
	if issue := contextIssue(context); issue != BindingMatched {
		return FrozenOverrideSelection{}, issue
	}
	return FrozenOverrideSelection{context: context, selection: selection, valid: true}, BindingMatched
}

func (f FrozenOverrideSelection) SelectionAt(current OverrideContext) (OverrideSelection, OverrideBindingIssue) {
	if !f.valid {
		return OverrideSelection{}, BindingInvalid
	}
	if issue := contextIssue(current); issue != BindingMatched {
		return OverrideSelection{}, issue
	}
	var issue OverrideBindingIssue
	switch {
	case current.ProjectName != f.context.ProjectName:
		issue = BindingProjectChanged
	case current.CanonicalRoot != f.context.CanonicalRoot:
		issue = BindingRootChanged
	case current.Provider != f.context.Provider:
		issue = BindingProviderChanged
	case current.ProfileHome != f.context.ProfileHome:
		issue = BindingProfileChanged
	case current.Mode != f.context.Mode:
		issue = BindingModeChanged
	case current.PolicyRevision != f.context.PolicyRevision:
		issue = BindingPolicyChanged
	}
	if issue != BindingMatched {
		return OverrideSelection{}, issue
	}
	return f.selection, BindingMatched
}

func (issue OverrideBindingIssue) RefusalGuidance() string {
	switch issue {
	case BindingMatched:
		return ""
	case BindingProjectChanged, BindingRootChanged:
		return "The configured privacy override no longer binds this exact project name and root. It is off here; review the project's owner privacy settings and authorize this identity again."
	case BindingUnattended, BindingAgent, BindingPlugin:
		return "Privacy overrides require interactive owner authorization. Unattended, agent-invoked and plugin-invoked requests cannot use them."
	default:
		return "The privacy override binding is invalid or its Profile, provider, mode or policy changed. Review the project's owner privacy settings and authorize the current selection again."
	}
}
