package main

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/CommandemAI/commandem/internal/agentaccount"
	"github.com/CommandemAI/commandem/internal/agents"
	"github.com/CommandemAI/commandem/internal/autopilot"
	"github.com/CommandemAI/commandem/internal/limitpolicy"
	"github.com/CommandemAI/commandem/internal/roles"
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
			hooks.Log(fmt.Sprintf("quota %s window exhausted; parked until %s (%s rule)", window, resetAt, source))
		}
		if !hooks.Wait(ctx, remaining) {
			return result, session, cost, err
		}
		if hooks.OnResume != nil {
			if persistErr := hooks.OnResume(); persistErr != nil {
				return result, session, cost, persistErr
			}
		}
		if hooks.Log != nil {
			hooks.Log("quota reset reached; resuming the refused turn")
		}
		retryResult, retrySession, retryCost, retryErr := base(ctx, task, resumeID)
		return retryResult, retrySession, cost + retryCost, retryErr
	}
}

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

func bindDispatchAccount(row roleRow, requested string) (roleRow, error) {
	primary := strings.TrimSpace(requested)
	explicit := primary != ""
	if primary == "" {
		primary = row.Account
	}
	selected, err := resolveDispatchAccount(row.Agent, primary)
	if err != nil {
		return row, err
	}
	row.Account = selected.Name
	row.accountHome = selected.Home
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
	Account         string
	FallbackAccount string
	FailoverFrom    string
	QuotaResetAt    string
	attempted       bool
}

// withDeclaredFailover retries a turn exactly once and only when all three
// conditions hold: this is turn 1, the provider returned typed quota
// exhaustion, and the role declared a fallback Profile. onSwitch must persist
// the identity transition before the fallback process starts; a failed write
// fails closed rather than creating an invisible switch.
func withDeclaredFailover(row roleRow, makeTurn func(roleRow) autopilot.TurnFunc,
	onSwitch func(from roleRow, to roleRow, resetAt string) error, logf func(string),
) (autopilot.TurnFunc, *dispatchFailover) {
	state := &dispatchFailover{Account: row.Account, FallbackAccount: row.FallbackAccount}
	active := makeTurn(row)
	return func(ctx context.Context, task, resumeID string) (string, string, float64, error) {
		result, session, cost, err := active(ctx, task, resumeID)
		_, _, resetAt, exhausted := agents.QuotaDetails(err)
		if err == nil || !exhausted || resumeID != "" || state.attempted || row.FallbackAccount == "" {
			return result, session, cost, err
		}
		state.attempted = true
		fallback := row
		fallback.Account = row.FallbackAccount
		fallback.accountHome = row.fallbackHome
		fallback.FallbackAccount = ""
		fallback.fallbackHome = ""
		if onSwitch != nil {
			if persistErr := onSwitch(row, fallback, resetAt); persistErr != nil {
				return result, session, cost, fmt.Errorf("record declared Profile failover: %w", persistErr)
			}
		}
		state.Account = fallback.Account
		state.FailoverFrom = row.Account
		state.QuotaResetAt = resetAt
		if logf != nil {
			logf(fmt.Sprintf("quota exhausted for Profile %s; retrying once with declared fallback %s", row.Account, fallback.Account))
		}
		active = makeTurn(fallback)
		fallbackResult, fallbackSession, fallbackCost, fallbackErr := active(ctx, task, "")
		if _, _, fallbackReset, fallbackExhausted := agents.QuotaDetails(fallbackErr); fallbackExhausted && fallbackReset != "" {
			state.QuotaResetAt = fallbackReset
		}
		return fallbackResult, fallbackSession, cost + fallbackCost, fallbackErr
	}, state
}
