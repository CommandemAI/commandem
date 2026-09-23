package main

import (
	"fmt"
	"strings"

	"github.com/CommandemAI/commandem/internal/agentaccount"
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
			return row, fmt.Errorf("fallback account %q is the selected primary account", fallback.Name)
		}
		row.FallbackAccount = fallback.Name
		row.fallbackHome = fallback.Home
	}
	return row, nil
}

func validateRoleAccounts(binding roles.Binding) error {
	row := roleRow{Agent: binding.Agent, Account: binding.Account, FallbackAccount: binding.FallbackAccount}
	_, err := bindDispatchAccount(row, binding.Account)
	return err
}
