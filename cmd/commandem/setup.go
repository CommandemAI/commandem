package main

import (
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/CommandemAI/commandem/internal/agentaccount"
	"github.com/CommandemAI/commandem/internal/setupstate"
	"github.com/CommandemAI/commandem/internal/support"
	"github.com/spf13/cobra"
)

func cmdSetup(cmd *cobra.Command, args []string) int {
	jsonOut, _ := cmd.Flags().GetBool("json")
	check, _ := cmd.Flags().GetBool("check")
	only, _ := cmd.Flags().GetString("only")
	if len(args) != 0 || (!jsonOut && !check) {
		fmt.Fprintln(os.Stderr, "commandem: setup currently provides a read-only agent inventory; use --json or --check (see account, doctor --deps, clis and provider).")
		return 2
	}
	if _, err := setupstate.AgentSelector(only); err != nil {
		fmt.Fprintln(os.Stderr, "commandem:", err)
		return 2
	}
	var profiles []setupstate.AgentProfile
	for _, agent := range []string{"claude", "codex", "gemini"} {
		if !setupIncludesVendor(only, agent) {
			continue
		}
		found, err := agentaccount.List(agent)
		if err != nil {
			fmt.Fprintln(os.Stderr, "commandem: setup could not read the", agent, "profile registry")
			return 1
		}
		for _, profile := range found {
			profiles = append(profiles, setupstate.AgentProfile{Agent: agent, Profile: profile, InheritedDefault: profile.Name == agentaccount.DefaultName && profile.RuntimeHome(agent) != ""})
		}
	}
	if len(profiles) > 128 {
		fmt.Fprintln(os.Stderr, "commandem: setup profile inventory exceeds the bounded 128-profile limit")
		return 1
	}
	runner := setupstate.ProbeRunner{}
	report, err := setupstate.Inventory(cmd.Context(), setupstate.InventoryRequest{Only: only, Now: time.Now().UTC()},
		setupstate.InventoryDependencies{Profiles: profiles, Probe: runner.Probe, Receipts: setupstate.ReadReceiptEvidence(support.Path("receipts.jsonl"))})
	if err != nil {
		fmt.Fprintln(os.Stderr, "commandem:", err)
		return 2
	}
	if jsonOut {
		if code := emitJSON(report); code != 0 {
			return code
		}
	} else {
		fmt.Print(report.Text())
	}
	if check && report.NeedsAttention() {
		return 1
	}
	return 0
}

func setupIncludesVendor(selector, agent string) bool {
	if selector == "" {
		return true
	}
	for _, token := range strings.Split(selector, ",") {
		if token == "agent" || token == "agents" || token == agent || strings.HasPrefix(token, "agent."+agent+".") {
			return true
		}
	}
	return false
}
