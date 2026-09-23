package main

import (
	"strings"

	"github.com/CommandemAI/commandem/internal/agentaccount"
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
	selected, err := resolveDispatchAccount(row.Agent, requested)
	if err != nil {
		return row, err
	}
	row.Account = selected.Name
	row.accountHome = selected.Home
	return row, nil
}
