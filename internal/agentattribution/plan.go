package agentattribution

import (
	"bytes"
	"context"
	"fmt"
)

type service struct{}

func NewService() Service { return service{} }

func NewObservation(agent Agent, scope Scope, installation Installation, version VersionEvidence, snapshot Snapshot) Observation {
	snapshot.document = append([]byte(nil), snapshot.document...)
	return Observation{Agent: agent, Scope: scope, Installation: installation, Version: version, snapshot: snapshot}
}

func normalVersion(v VersionEvidence) string {
	if v.State != Known {
		return ""
	}
	return fmt.Sprintf("%d.%d.%d", v.Version.Major, v.Version.Minor, v.Version.Patch)
}

func (service) Observe(ctx context.Context, req Request, observations []Observation) (Report, error) {
	result := Report{SchemaVersion: 1, Mode: "attribution", Items: []ReportItem{}}
	if ctx.Err() != nil {
		return result, safe(Cancelled)
	}
	if !validScope(req.Scope) {
		return result, safe(ScopeUnsupported)
	}
	selected := map[Agent]bool{}
	for _, a := range req.Agents {
		if !knownAgent(a) || selected[a] {
			return result, safe(ExplicitSelectionRequired)
		}
		selected[a] = true
	}
	if len(selected) == 0 {
		for _, a := range agentOrder {
			selected[a] = true
		}
	}
	found := map[Agent]Observation{}
	for _, obs := range observations {
		if !knownAgent(obs.Agent) || !selected[obs.Agent] {
			return result, safe(ExplicitSelectionRequired)
		}
		if _, duplicate := found[obs.Agent]; duplicate {
			return result, safe(ExplicitSelectionRequired)
		}
		found[obs.Agent] = obs
	}
	for _, a := range agentOrder {
		if !selected[a] {
			continue
		}
		obs, exists := found[a]
		if !exists {
			obs = NewObservation(a, req.Scope, InstallationUnknown, VersionEvidence{State: NotObserved}, Snapshot{})
		}
		if obs.Scope != req.Scope && !(req.Scope == Effective && obs.Scope == User) {
			return result, safe(ScopeUnsupported)
		}
		c := capability(a)
		support := versionSupport(a, obs.Scope, obs.Version)
		item := ReportItem{Agent: a, Profile: req.Profile, Project: req.Project, Scope: req.Scope,
			Installation: obs.Installation, VersionState: obs.Version.State, Version: normalVersion(obs.Version),
			Capability: CapabilityReport{ContractID: c.ID, CommitControl: c.CommitControl, PRControl: c.PRControl, InstalledSupport: support},
			Commit:     LeafState{Configured: ConfigUnknown, Effective: EffectiveUnknown},
			PR:         LeafState{Configured: ConfigUnknown, Effective: EffectiveUnknown}}
		if item.Installation != Installed && item.Installation != NotInstalled {
			item.Installation = InstallationUnknown
		}
		switch {
		case !c.DecoderImplemented:
			item.Reason = ControlNotEstablished
			if a == Aider {
				item.Reason = AdapterNotImplemented
			}
		case support != Supported || obs.Installation != Installed:
			item.Reason = VersionNotObserved
			if support == Unsupported {
				item.Reason = VersionUnsupported
			}
			if a == Copilot && obs.Scope != User {
				item.Reason = ScopeUnsupported
			}
		case obs.snapshot.state == FileRefused:
			return result, safe(obs.snapshot.reason)
		case obs.snapshot.state != FileMissing && obs.snapshot.state != FilePresent:
			item.Reason = IORefused
		default:
			raw := obs.snapshot.document
			if obs.snapshot.state == FileMissing {
				raw = []byte("{}")
			}
			var err error
			if a == Claude {
				item.Commit.Configured, item.PR.Configured, err = claudeStates(raw, obs.Version)
			} else {
				item.Commit.Configured, item.Reason, err = copilotState(raw, obs.Version)
				item.PR.Reason = ControlNotEstablished
			}
			if err != nil {
				return result, err
			}
			item.ApplySupported = a == Claude && concreteScope(req.Scope) && req.Scope == obs.Scope && obs.snapshot.token != (SnapshotToken{}) && obs.snapshot.location != (LocationID{})
			if item.Reason == NoReason {
				item.Reason = HigherScopeUnverified
			}
			// No collector currently proves session/instruction completeness.
			// Keep effective UNKNOWN even for a successful configured read.
		}
		item.Commit.Reason = item.Reason
		if item.PR.Reason == NoReason {
			item.PR.Reason = item.Reason
		}
		result.Items = append(result.Items, item)
		result.Summary.Unknown++
	}
	result.Summary.Items = len(result.Items)
	return result, nil
}

func copilotState(raw []byte, version VersionEvidence) (ConfiguredState, Reason, error) {
	n, err := parseSettings(raw)
	if err != nil {
		return ConfigUnknown, NoReason, err
	}
	modern, legacy := n.members["includeCoAuthoredBy"], n.members["include_coauthor"]
	if modern != nil && legacy != nil {
		return ConfigUnknown, ConflictingAliases, nil
	}
	chosen := modern
	if modern != nil && !atLeast(version.Version, Version{1, 0, 10}) {
		return ConfigUnknown, VersionUnsupported, nil
	}
	if chosen == nil {
		chosen = legacy
	}
	if chosen == nil {
		return ConfigDefault, NoReason, nil
	}
	switch string(raw[chosen.start:chosen.end]) {
	case "true":
		return ConfigEnabled, NoReason, nil
	case "false":
		return ConfigDisabled, NoReason, nil
	default:
		return ConfigUnknown, NoReason, safe(InvalidShape)
	}
}

func (service) Plan(ctx context.Context, req ApplyRequest, obs Observation) (PlanResult, error) {
	refuse := func(r Reason) (PlanResult, error) {
		return PlanResult{Disposition: PlanRefused, ChangedKeys: []string{}, Reason: r}, safe(r)
	}
	if ctx.Err() != nil {
		return refuse(Cancelled)
	}
	if !req.AgentExplicit || !req.ScopeExplicit || !concreteScope(req.Scope) || req.Agent != obs.Agent || req.Scope != obs.Scope {
		return refuse(ExplicitSelectionRequired)
	}
	if req.Scope != User && (req.Project == "" || !req.ProjectExact) {
		return refuse(ExplicitSelectionRequired)
	}
	if req.Agent != Claude {
		return refuse(ApplyNotSupported)
	}
	if obs.Installation != Installed || versionSupport(Claude, req.Scope, obs.Version) != Supported {
		return refuse(VersionUnsupported)
	}
	s := obs.snapshot
	if s.location == (LocationID{}) || s.token == (SnapshotToken{}) {
		return refuse(UnsafePath)
	}
	if s.state != FilePresent && s.state != FileMissing {
		return refuse(IORefused)
	}
	raw := s.document
	if s.state == FileMissing {
		raw = nil
	}
	classifyRaw := raw
	if len(classifyRaw) == 0 && s.state == FileMissing {
		classifyRaw = []byte("{}")
	}
	commit, pr, err := claudeStates(classifyRaw, obs.Version)
	if err != nil {
		return PlanResult{Disposition: PlanRefused, ChangedKeys: []string{}}, err
	}
	p := EditPlan{agent: Claude, scope: req.Scope, contractID: ClaudeContract, location: s.location, preimage: s.token}
	keys := []string{}
	if commit == ConfigDisabled && pr == ConfigDisabled {
		p.disposition = AlreadyDisabled
		p.replacement = append([]byte(nil), raw...)
	} else {
		p.replacement, p.edits, err = claudeReplacement(raw)
		if err != nil {
			return PlanResult{Disposition: PlanRefused, ChangedKeys: []string{}}, err
		}
		p.disposition = WouldChange
		for _, edit := range p.edits {
			if edit == ClaudeCommitEmpty {
				keys = append(keys, "attribution.commit")
			} else {
				keys = append(keys, "attribution.pr")
			}
		}
	}
	return PlanResult{Disposition: p.disposition, ChangedKeys: keys, plan: p}, nil
}

func (service) Apply(ctx context.Context, store StrictStore, result PlanResult) (ApplyOutcome, error) {
	p := result.plan
	if ctx.Err() != nil {
		return ApplyOutcome{State: Refused, ChangedKeys: []string{}, Reason: Cancelled}, safe(Cancelled)
	}
	if store == nil || p.agent != Claude || !concreteScope(p.scope) || p.contractID != ClaudeContract ||
		p.location == (LocationID{}) || p.preimage == (SnapshotToken{}) ||
		p.disposition != result.Disposition || (p.disposition != AlreadyDisabled && p.disposition != WouldChange) {
		return ApplyOutcome{State: Refused, ChangedKeys: []string{}, Reason: ApplyNotSupported}, safe(ApplyNotSupported)
	}
	return store.Commit(ctx, p)
}

// renderClaudeEdits independently recomputes the allowed replacement for IO.
// Empty edits are a literal no-op; Commit must still validate the preimage.
func renderClaudeEdits(original []byte, edits []LeafEdit) ([]byte, error) {
	if len(edits) == 0 {
		return append([]byte(nil), original...), nil
	}
	out, expected, err := claudeReplacement(original)
	if err != nil {
		return nil, err
	}
	if len(edits) != len(expected) {
		return nil, safe(ApplyNotSupported)
	}
	for i := range edits {
		if edits[i] != expected[i] {
			return nil, safe(ApplyNotSupported)
		}
	}
	return out, nil
}

func validatePlanReplacement(original []byte, plan EditPlan) error {
	out, err := renderClaudeEdits(original, plan.edits)
	if err != nil {
		return err
	}
	if !bytes.Equal(out, plan.replacement) {
		return safe(ApplyNotSupported)
	}
	return nil
}
