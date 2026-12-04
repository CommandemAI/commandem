package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/CommandemAI/commandem/internal/agentaccount"
	"github.com/CommandemAI/commandem/internal/agents"
	"github.com/CommandemAI/commandem/internal/autopilot"
	"github.com/CommandemAI/commandem/internal/continuationrelay"
	"github.com/CommandemAI/commandem/internal/limitpolicy"
	"github.com/CommandemAI/commandem/internal/privacygate"
	"github.com/CommandemAI/commandem/internal/roles"
	"github.com/CommandemAI/commandem/internal/transitionplan"
)

// dispatchAccount is the non-secret result of resolving one provider Profile.
// Home is runtime-only and must never be written to AgentRun or receipts: the
// profile name is the durable join key, while the provider owns everything in
// the directory.
type dispatchAccount struct {
	Name string
	Home string
}

type quotaWaitHooks struct {
	Now        func() time.Time
	Wait       func(context.Context, time.Duration) bool
	ShouldStop func() bool
	OnWait     func(resetAt, window, source string) error
	OnResume   func() error
	Log        func(string)
}

// applyLimitOutcome records the effective action chosen for one typed quota
// refusal. Callers persist it together with their next lifecycle transition.
func applyLimitOutcome(run *agents.AgentRun, quotaErr error, rule limitpolicy.Resolved) {
	if run == nil || quotaErr == nil {
		return
	}
	_, _, resetAt, exhausted := agents.QuotaDetails(quotaErr)
	if !exhausted {
		return
	}
	window := agents.QuotaWindowOf(quotaErr)
	action, source := rule.ActionFor(limitpolicy.Window(window))
	if action == limitpolicy.Wait || action == limitpolicy.Failover {
		action, source = rule.Then, rule.Sources["then"]
	}
	run.QuotaWindow, run.LimitAction, run.LimitRuleSource = window, string(action), source
	if resetAt != "" {
		run.QuotaResetAt = resetAt
	}
}

// withQuotaWait parks at a completed turn boundary. It never holds a project
// lock or provider process: the refused turn has already exited. The frozen
// rule is a value captured at authorization, so later settings edits cannot
// change this run's action.
func withQuotaWait(base autopilot.TurnFunc, rule limitpolicy.Resolved, hooks quotaWaitHooks) autopilot.TurnFunc {
	if hooks.Now == nil {
		hooks.Now = time.Now
	}
	if hooks.Wait == nil {
		hooks.Wait = func(ctx context.Context, d time.Duration) bool {
			timer := time.NewTimer(d)
			defer timer.Stop()
			tick := time.NewTicker(time.Second)
			defer tick.Stop()
			for {
				select {
				case <-ctx.Done():
					return false
				case <-timer.C:
					return true
				case <-tick.C:
					if hooks.ShouldStop != nil && hooks.ShouldStop() {
						return false
					}
				}
			}
		}
	}
	return func(ctx context.Context, task, resumeID string) (string, string, float64, error) {
		result, session, cost, err := base(ctx, task, resumeID)
		// Classify a capacity refusal ("at capacity" / HTTP 529 / overloaded,
		// unit G6) here so it is TYPED on the same turn boundary a quota
		// refusal already is -- classification only, no new behavior:
		// agents.QuotaDetails never recognizes a *CapacityError, so the
		// exhausted check just below still returns immediately for one,
		// exactly as an unclassified error would have. A capacity error gets
		// NO automatic fallback/wait here (docs/design-accounts-wizard.md D4
		// -- that stays a deliberate, separate opt-in, not this quick win).
		err = agents.ClassifyCapacityError("", err)
		// One turn may span SEVERAL windows (owner 2026-09-27: "queuing
		// tasks through multiple 5-hour limits"): a turn resumed at one
		// reset can exhaust the next window too. Wait again, bounded by
		// maxConsecutiveQuotaWaits so a limit that never clears cannot
		// park a run forever; each wait is logged and persisted.
		for waits := 0; waits < maxConsecutiveQuotaWaits; waits++ {
			_, _, resetAt, exhausted := agents.QuotaDetails(err)
			if !exhausted {
				return result, session, cost, err
			}
			window := agents.QuotaWindowOf(err)
			action, source := rule.ActionFor(limitpolicy.Window(window))
			if action != limitpolicy.Wait || resetAt == "" {
				return result, session, cost, err
			}
			reset, parseErr := time.Parse(time.RFC3339, resetAt)
			remaining := reset.Sub(hooks.Now())
			if parseErr != nil || remaining <= 0 || remaining > rule.WaitDuration() {
				return result, session, cost, err
			}
			if hooks.OnWait != nil {
				if persistErr := hooks.OnWait(resetAt, window, source); persistErr != nil {
					return result, session, cost, persistErr
				}
			}
			if hooks.Log != nil {
				hooks.Log(fmt.Sprintf("quota %s window exhausted; parked until %s (%s rule; wait %d of %d)",
					window, resetAt, source, waits+1, maxConsecutiveQuotaWaits))
			}
			if !hooks.Wait(ctx, remaining) {
				return result, session, cost, err
			}
			if hooks.OnResume != nil {
				if persistErr := hooks.OnResume(); persistErr != nil {
					return result, session, cost, persistErr
				}
			}
			// Resume the REFUSED turn's own session when the provider reported
			// one. The limit can land mid-turn, after the agent already ran
			// tools and built context; retrying with the pre-turn resumeID
			// (empty on turn 1) re-sent the task into a brand-new session and
			// discarded that work (2026-09-24: session 8f375191 refused at
			// 18:40 after ~90s of tool use, and the 19:10 retry opened 296e41bb
			// from scratch). The task is already in that session's history, so
			// the retry sends a continuation rather than the task a second time.
			retryTask, retryResume := task, resumeID
			if session != "" {
				retryTask, retryResume = quotaResumePrompt, session
			}
			if hooks.Log != nil {
				if retryResume != "" {
					hooks.Log(fmt.Sprintf("quota reset reached; resuming the refused turn in session %s", retryResume))
				} else {
					hooks.Log("quota reset reached; retrying the refused turn (no session to resume)")
				}
			}
			var retryCost float64
			var retrySession string
			result, retrySession, retryCost, err = base(ctx, retryTask, retryResume)
			cost += retryCost
			if retrySession != "" {
				session = retrySession
			}
		}
		return result, session, cost, err
	}
}

// maxConsecutiveQuotaWaits bounds how many back-to-back windows one turn may
// wait through (4 x a 5-hour window = 20h) -- enough for an overnight queue,
// finite for a limit that never clears.
const maxConsecutiveQuotaWaits = 4

// quotaResumePrompt continues a turn a provider usage limit cut off. The
// session already holds the task and any work done before the refusal.
const quotaResumePrompt = "Your previous turn was interrupted by a provider usage limit, which has now reset. " +
	"Continue the task from where you left off; do not restart work that is already done."

// resolveDispatchAccount fails before spawn for an unknown Profile. Supported
// providers always resolve an omitted name to the inherited "default" Profile
// so durable runs can state which identity contract applied. Providers without
// isolated Profile support accept only an omitted/default request.
func resolveDispatchAccount(agent, requested string) (dispatchAccount, error) {
	agent = strings.ToLower(strings.TrimSpace(agent))
	requested = strings.TrimSpace(requested)
	if !agentaccount.Supports(agent) {
		if requested == "" || strings.EqualFold(requested, agentaccount.DefaultName) {
			return dispatchAccount{}, nil
		}
		_, err := agentaccount.Resolve(agent, requested)
		return dispatchAccount{}, err
	}
	profile, err := agentaccount.Resolve(agent, requested)
	if err != nil {
		return dispatchAccount{}, err
	}
	return dispatchAccount{Name: profile.Name, Home: profile.RuntimeHome(agent)}, nil
}

// Account selection sources, most specific first. They are the durable
// attribution answer to "whose quota paid for this run, under whose data-use
// posture" -- a question account alone cannot answer once the inherited
// "default" can mean either the provider default or a Profile the parent
// environment already selected.
const (
	accountSourceFlag    = "flag"
	accountSourceRole    = "role"
	accountSourceStored  = "stored"
	accountSourceEnv     = "env"
	accountSourceDefault = "default"
)

// envSelectedAccount names the Profile the PARENT environment already bound,
// if any. resolveDispatchAccount reports such a run as the inherited
// "default" because that is the Profile record it resolved; the provider
// environment variable is what actually chose the credential namespace. When
// it points at a home agentaccount knows, that Profile's name is the honest
// attribution; when it points somewhere unmanaged, the identity is still not
// the provider default, so it is recorded as "env" rather than mislabeled.
func envSelectedAccount(agent, home string) (string, bool) {
	if strings.TrimSpace(home) == "" {
		return "", false
	}
	provider, err := agentaccount.ProviderFor(agent)
	if err != nil || strings.TrimSpace(os.Getenv(provider.Environment)) == "" {
		return "", false
	}
	profiles, err := agentaccount.List(agent)
	if err == nil {
		for _, p := range profiles {
			if strings.EqualFold(p.Name, agentaccount.DefaultName) {
				continue
			}
			if sameHome(p.Home, home) {
				return p.Name, true
			}
		}
	}
	return accountSourceEnv, true
}

func sameHome(a, b string) bool {
	clean := func(v string) string {
		v = filepath.Clean(strings.TrimSpace(v))
		if resolved, err := filepath.EvalSymlinks(v); err == nil {
			return filepath.Clean(resolved)
		}
		return v
	}
	return clean(a) == clean(b)
}

func bindDispatchAccount(row roleRow, requested string) (roleRow, error) {
	return bindDispatchAccountFrom(row, requested, accountSourceFlag)
}

// bindStoredDispatchAccount binds the Profile a QUEUED run already recorded.
// It is the same resolution with a different provenance label: the selection
// was made when the run was enqueued, not by the flag on this invocation.
func bindStoredDispatchAccount(row roleRow, stored string) (roleRow, error) {
	return bindDispatchAccountFrom(row, stored, accountSourceStored)
}

func bindDispatchAccountFrom(row roleRow, requested, requestedSource string) (roleRow, error) {
	primary := strings.TrimSpace(requested)
	explicit := primary != ""
	fromRole := false
	if primary == "" {
		primary = row.Account
		fromRole = primary != ""
	}
	selected, err := resolveDispatchAccount(row.Agent, primary)
	if err != nil {
		return row, err
	}
	row.Account = selected.Name
	row.accountHome = selected.Home
	switch {
	case selected.Name == "":
		row.AccountSource = ""
	case explicit:
		row.AccountSource = requestedSource
	case fromRole:
		row.AccountSource = accountSourceRole
	default:
		row.AccountSource = accountSourceDefault
		if name, ok := envSelectedAccount(row.Agent, selected.Home); ok {
			row.Account = name
			row.AccountSource = accountSourceEnv
		}
	}
	if row.FallbackAccount != "" {
		fallback, err := resolveDispatchAccount(row.Agent, row.FallbackAccount)
		if err != nil {
			return row, fmt.Errorf("fallback: %w", err)
		}
		if fallback.Name == row.Account {
			if explicit {
				// An explicit identity overrides the role declaration. Selecting
				// the declared fallback as primary does not authorize a second
				// attempt on the same identity; clear it deterministically.
				row.FallbackAccount = ""
				row.fallbackHome = ""
				return row, nil
			}
			return row, fmt.Errorf("fallback account %q is the selected primary account", fallback.Name)
		}
		row.FallbackAccount = fallback.Name
		row.fallbackHome = fallback.Home
	}
	return row, nil
}

func validateRoleAccounts(binding roles.Binding) error {
	row := roleRow{Agent: binding.Agent, Account: binding.Account, FallbackAccount: binding.FallbackAccount}
	_, err := bindDispatchAccount(row, "")
	return err
}

// dispatchFailover records the one identity transition a role binding may
// authorize. It contains Profile names only; credentials remain in the
// provider-owned homes resolved on roleRow.
type dispatchFailover struct {
	Agent           string
	Account         string
	Model           string
	FallbackAccount string
	FailoverFrom    string
	QuotaResetAt    string
	History         []agents.FailoverTransition
	accountHome     string
	attempted       bool
}

type reviewedRelayDispatch struct {
	Route          continuationrelay.Route
	Bridge         transitionplan.ReviewedBridge
	RunID          string
	TurnSequence   int
	ReviewRevision string
}

// relayDeliveryHooks are optional because task-only failover remains the
// shipped default. Task 3 supplies Prepare only after an exact reviewed bridge
// is durable; Task 4 observes the same provider TurnFunc boundary without
// creating a second spawn or retry path.
type relayDeliveryHooks struct {
	Prepare     func(agents.FailoverTransition, roleRow, roleRow) (*reviewedRelayDispatch, error)
	Persist     func(continuationrelay.DeliveryResolution) error
	OnState     func(agents.FailoverTransition) error
	OnUncertain func(agents.FailoverTransition) error
	OnSealed    func(agents.FailoverTransition) error
	Now         func() time.Time
}

type relayWriteObservation struct {
	written bool
}

func failoverIdentity(row roleRow) string {
	identity := row.Agent
	if row.Model != "" {
		identity += "/" + row.Model
	}
	if row.Account != "" {
		identity += "@" + row.Account
	}
	return identity
}

func failoverTransition(from, to roleRow, reason string) agents.FailoverTransition {
	return agents.FailoverTransition{
		FromAgent: from.Agent, FromAccount: from.Account, FromModel: from.Model,
		ToAgent: to.Agent, ToAccount: to.Account, ToModel: to.Model, Reason: reason,
	}
}

func stampTaskOnlyRelay(transition *agents.FailoverTransition, sourceSession, resetAt string) {
	if transition == nil || transition.Reason != "quota_exhausted" {
		return
	}
	transition.RelayID = "relay:" + agents.NewRunID()
	transition.SourceSessionID = sourceSession
	transition.ContextPolicy = continuationrelay.PolicyTaskOnly
	if sourceSession == "" {
		transition.ContextState = continuationrelay.StateNotNeeded
		transition.ContextReason = "source_session_unavailable"
		transition.HandbackState = "ineligible"
		return
	}
	transition.ContextState = continuationrelay.StateNotTransferred
	transition.ContextReason = "provider_session_not_portable"
	if resetAt == "" {
		transition.HandbackState = "reset_unknown"
		return
	}
	transition.HandbackAfter = resetAt
	transition.HandbackState = "eligible_after_reset"
}

// finalizeFailoverHistory replaces the pre-spawn transition written by the
// persistence callback with the same relay's post-spawn evidence (notably the
// destination session id). It also preserves transitions from an earlier plan
// or execution stage instead of treating one wrapper's local history as the
// entire run history.
func finalizeFailoverHistory(existing, finalized []agents.FailoverTransition) []agents.FailoverTransition {
	out := append([]agents.FailoverTransition(nil), existing...)
	for _, transition := range finalized {
		replaced := false
		for i := range out {
			if transition.RelayID != "" && out[i].RelayID == transition.RelayID {
				out[i] = transition
				replaced = true
				break
			}
		}
		if !replaced {
			out = append(out, transition)
		}
	}
	return out
}

func applyRelayRoute(transition *agents.FailoverTransition, route continuationrelay.Route) {
	transition.RelayID = route.RelayID
	transition.ContextPolicy = route.ContextPolicy
	transition.ContextState = route.ContextState
	transition.ContextReason = route.ContextReason
	transition.TransitionID = route.TransitionID
	transition.PlanRevision = route.PlanRevision
	transition.PreviewRevision = route.PreviewRevision
	transition.PayloadRevision = route.PayloadRevision
	transition.ReviewRevision = route.ReviewRevision
	transition.RequestWrittenAt = route.RequestWrittenAt
	transition.ManifestID = route.ManifestID
	transition.DestinationSessionID = route.DestinationSessionID
	transition.HandbackAfter = route.Handback.EligibleAt
	transition.HandbackState = route.Handback.State
}

func markRelayDispatching(transition agents.FailoverTransition, prepared *reviewedRelayDispatch) agents.FailoverTransition {
	if prepared == nil {
		return transition
	}
	transition.ContextState = continuationrelay.StateDeliveryUncertain
	transition.ContextReason = "provider_request_dispatching"
	transition.ReviewRevision = prepared.ReviewRevision
	transition.RequestWrittenAt = ""
	return transition
}

func relayNow(hooks *relayDeliveryHooks) time.Time {
	now := time.Now().UTC()
	if hooks != nil && hooks.Now != nil {
		now = hooks.Now().UTC()
	}
	return now
}

func observeRelayWrite(ctx context.Context, transition *agents.FailoverTransition,
	observation *relayWriteObservation, hooks *relayDeliveryHooks,
) context.Context {
	if transition == nil || observation == nil {
		return ctx
	}
	return agents.WithProviderRequestWriteHook(ctx, func() error {
		observation.written = true
		transition.ContextState = continuationrelay.StateDeliveryUncertain
		transition.ContextReason = "provider_request_written_acceptance_unknown"
		transition.RequestWrittenAt = relayNow(hooks).Format(time.RFC3339Nano)
		if hooks != nil && hooks.OnState != nil {
			return hooks.OnState(*transition)
		}
		return nil
	})
}

// recoverDeliveredRelayHistory repairs the narrow crash window after the
// atomic delivery record lands but before AgentRun is rewritten. A missing
// record means the reviewed request may not have been accepted and remains
// prospective; malformed or identity-mismatched evidence fails closed.
func recoverDeliveredRelayHistory(project string, history []agents.FailoverTransition) ([]agents.FailoverTransition, bool, error) {
	out := append([]agents.FailoverTransition(nil), history...)
	changed := false
	for i := range out {
		transition := &out[i]
		if transition.RelayID == "" || transition.ContextPolicy != continuationrelay.PolicyReviewedMatrix ||
			(transition.ContextState != continuationrelay.StateReviewed &&
				transition.ContextState != continuationrelay.StateDeliveryUncertain) || transition.ManifestID != "" {
			continue
		}
		record, err := continuationrelay.ReadDelivery(transition.RelayID)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return history, false, fmt.Errorf("read relay %s delivery: %w", transition.RelayID, err)
		}
		route := record.Route
		if route.Source.ProjectID != project || route.Destination.ProjectID != project ||
			route.Source.Provider != transition.FromAgent || route.Source.Account != transition.FromAccount ||
			route.Source.Session.NativeSessionID != transition.SourceSessionID ||
			route.Destination.Provider != transition.ToAgent || route.Destination.Account != transition.ToAccount ||
			(route.Source.RequestedModel != "" && transition.FromModel != "" && route.Source.RequestedModel != transition.FromModel) ||
			(route.Destination.RequestedModel != "" && transition.ToModel != "" && route.Destination.RequestedModel != transition.ToModel) {
			return history, false, fmt.Errorf("relay %s delivery identity does not match run history", transition.RelayID)
		}
		applyRelayRoute(transition, route)
		changed = true
	}
	return out, changed, nil
}

func prepareRelayDispatch(transition agents.FailoverTransition, from, to roleRow, hooks *relayDeliveryHooks) (*reviewedRelayDispatch, agents.FailoverTransition, error) {
	if hooks == nil || hooks.Prepare == nil {
		return nil, transition, nil
	}
	prepared, err := hooks.Prepare(transition, from, to)
	if err != nil || prepared == nil {
		return prepared, transition, err
	}
	route := prepared.Route
	if route.RelayID != transition.RelayID || route.Source.Session.NativeSessionID != transition.SourceSessionID ||
		route.Source.Provider != from.Agent || route.Source.Account != from.Account ||
		route.Destination.Provider != to.Agent || route.Destination.Account != to.Account ||
		(route.Source.RequestedModel != "" && from.Model != "" && route.Source.RequestedModel != from.Model) ||
		(route.Destination.RequestedModel != "" && to.Model != "" && route.Destination.RequestedModel != to.Model) {
		return nil, transition, errors.New("reviewed relay does not bind the declared failover identities")
	}
	if route.Status != "ready" || route.ContextPolicy != continuationrelay.PolicyReviewedMatrix ||
		route.ContextState != continuationrelay.StateReviewed || prepared.Bridge.Status != "ready" ||
		prepared.Bridge.Payload == "" || prepared.RunID == "" || prepared.TurnSequence < 1 || prepared.ReviewRevision == "" {
		return nil, transition, errors.New("reviewed relay is not ready for provider delivery")
	}
	applyRelayRoute(&transition, route)
	transition.ReviewRevision = prepared.ReviewRevision
	return prepared, transition, nil
}

func sealRelayDispatch(prepared *reviewedRelayDispatch, transition agents.FailoverTransition,
	sessionID string, providerErr error, observation *relayWriteObservation, hooks *relayDeliveryHooks) (agents.FailoverTransition, error) {
	if prepared == nil {
		return transition, nil
	}
	if observation == nil || !observation.written {
		if providerErr != nil {
			// Process start failed before the adapter observed a write. Restore the
			// reviewed state so an explicit retry cannot be mistaken for a duplicate.
			applyRelayRoute(&transition, prepared.Route)
			transition.ReviewRevision = prepared.ReviewRevision
			transition.RequestWrittenAt = ""
			if hooks != nil && hooks.OnState != nil {
				if err := hooks.OnState(transition); err != nil {
					return transition, fmt.Errorf("persist reviewed relay pre-write failure: %w", err)
				}
			}
			return transition, nil
		}
		transition.ContextState = continuationrelay.StateDeliveryUncertain
		transition.ContextReason = "provider_request_boundary_unobserved"
	} else if sessionID == "" {
		transition.ContextState = continuationrelay.StateDeliveryUncertain
		transition.ContextReason = "provider_request_written_acceptance_unknown"
	}
	if sessionID == "" || observation == nil || !observation.written {
		if hooks != nil && hooks.OnState != nil {
			if err := hooks.OnState(transition); err != nil {
				return transition, fmt.Errorf("persist uncertain reviewed relay delivery: %w", err)
			}
		}
		if hooks != nil && hooks.OnUncertain != nil {
			if err := hooks.OnUncertain(transition); err != nil {
				return transition, err
			}
		}
		return transition, errors.New("reviewed relay delivery is uncertain after provider request write")
	}
	now := relayNow(hooks)
	providerBoundRoute := prepared.Route
	providerBoundRoute.ReviewRevision = transition.ReviewRevision
	providerBoundRoute.RequestWrittenAt = transition.RequestWrittenAt
	sealed := continuationrelay.SealDelivery(providerBoundRoute, prepared.Bridge, continuationrelay.DeliveryAcceptance{
		SchemaVersion: continuationrelay.SchemaVersion, RelayID: prepared.Route.RelayID,
		TransitionID: prepared.Route.TransitionID, PayloadRevision: prepared.Route.PayloadRevision,
		RunID: prepared.RunID, DestinationSessionID: sessionID, TurnSequence: prepared.TurnSequence,
		WrittenAt: parseRelayWrittenAt(transition.RequestWrittenAt), AcceptedAt: now, Accepted: true,
	})
	if sealed.Error != nil {
		return transition, fmt.Errorf("seal reviewed relay: %s", sealed.Error.Code)
	}
	persist := func(resolution continuationrelay.DeliveryResolution) error {
		_, err := continuationrelay.WriteDelivery(resolution)
		return err
	}
	if hooks != nil && hooks.Persist != nil {
		persist = hooks.Persist
	}
	if err := persist(sealed); err != nil {
		return transition, fmt.Errorf("persist reviewed relay delivery: %w", err)
	}
	applyRelayRoute(&transition, sealed.Route)
	if hooks != nil && hooks.OnSealed != nil {
		if err := hooks.OnSealed(transition); err != nil {
			return transition, fmt.Errorf("project reviewed relay delivery: %w", err)
		}
	}
	return transition, nil
}

func parseRelayWrittenAt(raw string) time.Time {
	parsed, _ := time.Parse(time.RFC3339Nano, raw)
	return parsed
}

func relayTask(task string, prepared *reviewedRelayDispatch) string {
	if prepared == nil {
		return task
	}
	return task + "\n\n" + prepared.Bridge.Payload
}

// resolveLimitFallbacks turns the frozen, declarative limit rule into runtime
// identities before the first provider starts. No link is inferred. Account
// homes are resolved here but remain runtime-only and never enter a receipt.
func resolveLimitFallbacks(primary roleRow, links []string) ([]roleRow, error) {
	rows := make([]roleRow, 0, len(links))
	active := primary
	for _, raw := range links {
		kind, value, _ := strings.Cut(strings.TrimSpace(raw), ":")
		next := active
		switch kind {
		case "account":
			selected, err := resolveDispatchAccount(next.Agent, value)
			if err != nil {
				return nil, fmt.Errorf("limits.failover %q: %w", raw, err)
			}
			next.Account, next.accountHome = selected.Name, selected.Home
		case "model":
			next.Model = strings.TrimSpace(value)
			if next.Model == "" {
				return nil, fmt.Errorf("limits.failover %q has an empty model", raw)
			}
		case "agent":
			agent, account, _ := strings.Cut(strings.TrimSpace(value), "@")
			next.Agent = strings.ToLower(strings.TrimSpace(agent))
			next.Model, next.Effort = "", ""
			if next.Agent == "" {
				return nil, fmt.Errorf("limits.failover %q has an empty provider", raw)
			}
			if _, err := resolveAutopilotAgent(next.Agent); err != nil && next.Agent != "claude" {
				return nil, fmt.Errorf("limits.failover %q: %w", raw, err)
			}
			selected, err := resolveDispatchAccount(next.Agent, account)
			if err != nil {
				return nil, fmt.Errorf("limits.failover %q: %w", raw, err)
			}
			next.Account, next.accountHome = selected.Name, selected.Home
		default:
			return nil, fmt.Errorf("limits.failover %q has an unknown link type", raw)
		}
		next.FallbackAccount, next.fallbackHome = "", ""
		if failoverIdentity(next) == failoverIdentity(active) {
			return nil, fmt.Errorf("limits.failover %q repeats the active identity %s", raw, failoverIdentity(active))
		}
		rows = append(rows, next)
		active = next
	}
	return rows, nil
}

// withOrderedFailover executes only a frozen, pre-resolved chain. Each switch
// is persisted before the next provider can start. Quota exhaustion advances
// the chain; a Privacy refusal is content-free receipted by privacygate and the
// ineligible link is skipped; any other error stops without identity hunting.
func withOrderedFailover(primary roleRow, fallbacks []roleRow,
	makeTurn func(roleRow) autopilot.TurnFunc,
	shouldFailover func(error) bool,
	onSwitch func(from roleRow, to roleRow, resetAt string, transition agents.FailoverTransition) error,
	logf func(string), delivery ...relayDeliveryHooks,
) (autopilot.TurnFunc, *dispatchFailover) {
	var relayHooks *relayDeliveryHooks
	if len(delivery) > 0 {
		relayHooks = &delivery[0]
	}
	state := &dispatchFailover{Agent: primary.Agent, Account: primary.Account, Model: primary.Model}
	activeRow := primary
	activeTurn := makeTurn(primary)
	return func(ctx context.Context, task, resumeID string) (string, string, float64, error) {
		result, session, totalCost, err := activeTurn(ctx, task, resumeID)
		_, _, resetAt, exhausted := agents.QuotaDetails(err)
		allowed := shouldFailover == nil || shouldFailover(err)
		if err == nil || !exhausted || !allowed || state.attempted || len(fallbacks) == 0 {
			return result, session, totalCost, err
		}
		state.attempted = true
		noteMidRunFailover(resumeID, logf)
		state.QuotaResetAt = resetAt
		transitionReason := "quota_exhausted"
		terminalQuotaErr := err
		sourceSession := session
		if sourceSession == "" {
			sourceSession = resumeID
		}
		for _, next := range fallbacks {
			transition := failoverTransition(activeRow, next, transitionReason)
			stampTaskOnlyRelay(&transition, sourceSession, resetAt)
			prepared, reviewedTransition, prepareErr := prepareRelayDispatch(transition, activeRow, next, relayHooks)
			if prepareErr != nil {
				return result, session, totalCost, fmt.Errorf("prepare reviewed relay: %w", prepareErr)
			}
			transition = markRelayDispatching(reviewedTransition, prepared)
			if onSwitch != nil {
				if persistErr := onSwitch(activeRow, next, resetAt, transition); persistErr != nil {
					return result, session, totalCost, fmt.Errorf("record declared failover: %w", persistErr)
				}
			}
			state.Agent, state.Account, state.Model = next.Agent, next.Account, next.Model
			state.accountHome = next.accountHome
			if state.FailoverFrom == "" {
				state.FailoverFrom = failoverIdentity(activeRow)
			}
			state.History = append(state.History, transition)
			if logf != nil {
				logf(fmt.Sprintf("%s for %s; trying declared fallback %s",
					strings.ReplaceAll(transitionReason, "_", " "), failoverIdentity(activeRow), failoverIdentity(next)))
			}
			activeRow, activeTurn = next, makeTurn(next)
			var observation *relayWriteObservation
			dispatchCtx := ctx
			if prepared != nil {
				observation = &relayWriteObservation{}
				turnTransition := &state.History[len(state.History)-1]
				dispatchCtx = observeRelayWrite(ctx, turnTransition, observation, relayHooks)
			}
			result, session, cost, nextErr := activeTurn(dispatchCtx, relayTask(task, prepared), "")
			if session != "" {
				state.History[len(state.History)-1].DestinationSessionID = session
			}
			totalCost += cost
			sealedTransition, sealErr := sealRelayDispatch(prepared, state.History[len(state.History)-1], session, nextErr, observation, relayHooks)
			state.History[len(state.History)-1] = sealedTransition
			if sealErr != nil {
				return result, session, totalCost, sealErr
			}
			if nextErr == nil {
				return result, session, totalCost, nil
			}
			_, _, nextReset, nextExhausted := agents.QuotaDetails(nextErr)
			if nextReset != "" {
				state.QuotaResetAt, resetAt = nextReset, nextReset
			}
			if nextExhausted || privacygate.IsRefusal(nextErr) {
				if privacygate.IsRefusal(nextErr) {
					transitionReason = "privacy_refused"
				} else {
					transitionReason = "quota_exhausted"
					terminalQuotaErr = nextErr
					if session != "" {
						sourceSession = session
					}
				}
				continue
			}
			return result, session, totalCost, nextErr
		}
		return result, session, totalCost, terminalQuotaErr
	}, state
}

// noteMidRunFailover discloses the one cost of switching identity after turn
// one. A session id belongs to the exhausted Profile: the fallback cannot
// resume it, so the retried turn starts fresh and carries only the task text.
// Refusing to fail over at all was the older behaviour, and it was worse --
// exhaustion at turn 12 killed the run outright with a declared fallback
// sitting unused. The loss is real, so it is stated rather than hidden.
func noteMidRunFailover(resumeID string, logf func(string)) {
	if resumeID == "" || logf == nil {
		return
	}
	logf("failing over mid-run: the fallback identity cannot resume the exhausted " +
		"Profile's session, so this turn restarts from the task text without prior context")
}

// withDeclaredFailover retries a turn exactly once and only when all three
// conditions hold: this is turn 1, the provider returned typed quota
// exhaustion, and the role declared a fallback Profile. onSwitch must persist
// the identity transition before the fallback process starts; a failed write
// fails closed rather than creating an invisible switch.
func withDeclaredFailover(row roleRow, makeTurn func(roleRow) autopilot.TurnFunc,
	onSwitch func(from roleRow, to roleRow, resetAt string, transition agents.FailoverTransition) error, logf func(string),
	delivery ...relayDeliveryHooks,
) (autopilot.TurnFunc, *dispatchFailover) {
	return withDeclaredOrCapacityFailover(row, false, makeTurn, onSwitch, logf, delivery...)
}

// withDeclaredOrCapacityFailover keeps automatic Antigravity selection behind
// the runner's resolved limit policy. Other callers retain declared failover.
func withDeclaredOrCapacityFailover(row roleRow, capacity bool, makeTurn func(roleRow) autopilot.TurnFunc,
	onSwitch func(from roleRow, to roleRow, resetAt string, transition agents.FailoverTransition) error, logf func(string),
	delivery ...relayDeliveryHooks,
) (autopilot.TurnFunc, *dispatchFailover) {
	var relayHooks *relayDeliveryHooks
	if len(delivery) > 0 {
		relayHooks = &delivery[0]
	}
	state := &dispatchFailover{Agent: row.Agent, Account: row.Account, Model: row.Model, FallbackAccount: row.FallbackAccount}
	activeRow := row
	active := makeTurn(row)
	return func(ctx context.Context, task, resumeID string) (string, string, float64, error) {
		var result, session string
		var cost float64
		var err error
		automatic := capacity && activeRow.Agent == "antigravity"
		if automatic {
			err = recordedAntigravityQuota(activeRow, agents.AntigravityLimits(), time.Now())
		}
		if err == nil {
			result, session, cost, err = active(ctx, task, resumeID)
		}
		provider, account, resetAt, exhausted := agents.QuotaDetails(err)
		if !exhausted || state.attempted {
			return result, session, cost, err
		}
		fallback := row
		if automatic {
			if provider != "antigravity" || !strings.EqualFold(account, activeRow.Account) || onSwitch == nil {
				return result, session, cost, err
			}
			var ok bool
			fallback, ok = eligibleAntigravityFallback(activeRow, time.Now())
			if !ok {
				return result, session, cost, err
			}
		} else {
			if row.FallbackAccount == "" {
				return result, session, cost, err
			}
			fallback.Account, fallback.accountHome = row.FallbackAccount, row.fallbackHome
		}
		fallback.FallbackAccount, fallback.fallbackHome = "", ""
		state.attempted = true
		noteMidRunFailover(resumeID, logf)
		sourceSession := session
		if sourceSession == "" {
			sourceSession = resumeID
		}
		transition := failoverTransition(row, fallback, "quota_exhausted")
		stampTaskOnlyRelay(&transition, sourceSession, resetAt)
		prepared, reviewedTransition, prepareErr := prepareRelayDispatch(transition, row, fallback, relayHooks)
		if prepareErr != nil {
			return result, session, cost, fmt.Errorf("prepare reviewed relay: %w", prepareErr)
		}
		transition = markRelayDispatching(reviewedTransition, prepared)
		if onSwitch != nil {
			if persistErr := onSwitch(row, fallback, resetAt, transition); persistErr != nil {
				return result, session, cost, fmt.Errorf("record declared Profile failover: %w", persistErr)
			}
		}
		state.Account = fallback.Account
		state.accountHome = fallback.accountHome
		state.FailoverFrom = row.Account
		state.QuotaResetAt = resetAt
		state.History = append(state.History, transition)
		if logf != nil {
			if automatic {
				logf(fmt.Sprintf("Switched to Antigravity Profile %s (usage not reported) because %s reached its limit.", fallback.Account, row.Account))
			} else {
				logf(fmt.Sprintf("quota exhausted for Profile %s; retrying once with declared fallback %s", row.Account, fallback.Account))
			}
		}
		activeRow, active = fallback, makeTurn(fallback)
		var observation *relayWriteObservation
		dispatchCtx := ctx
		if prepared != nil {
			observation = &relayWriteObservation{}
			turnTransition := &state.History[len(state.History)-1]
			dispatchCtx = observeRelayWrite(ctx, turnTransition, observation, relayHooks)
		}
		fallbackResult, fallbackSession, fallbackCost, fallbackErr := active(dispatchCtx, relayTask(task, prepared), "")
		if fallbackSession != "" {
			state.History[len(state.History)-1].DestinationSessionID = fallbackSession
		}
		sealedTransition, sealErr := sealRelayDispatch(prepared, state.History[len(state.History)-1], fallbackSession, fallbackErr, observation, relayHooks)
		state.History[len(state.History)-1] = sealedTransition
		if sealErr != nil {
			return fallbackResult, fallbackSession, cost + fallbackCost, sealErr
		}
		if _, _, fallbackReset, fallbackExhausted := agents.QuotaDetails(fallbackErr); fallbackExhausted && fallbackReset != "" {
			state.QuotaResetAt = fallbackReset
		}
		return fallbackResult, fallbackSession, cost + fallbackCost, fallbackErr
	}, state
}
